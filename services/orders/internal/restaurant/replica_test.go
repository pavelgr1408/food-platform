package restaurant

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil/pgtest"
	"github.com/pavelgr1408/food-platform/pkg/restaurantavailability"
	"github.com/pavelgr1408/food-platform/services/orders/migrations"
)

func TestAvailabilityReplica(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.New(t)
	if err := pgxutil.Migrate(ctx, pool, nil,
		pgxutil.Source{Module: "orders", FS: migrations.FS}, kafka.Migrations()); err != nil {
		t.Fatal(err)
	}
	r := Replica{Pool: pool, MaxAge: 2 * time.Minute}
	const id = "a1000000-0000-4000-8000-000000000004"
	// 23:30 Friday in Moscow. The Friday shift extends into Saturday.
	now := time.Date(2026, 10, 23, 20, 30, 0, 0, time.UTC)
	if _, err := r.Get(ctx, id, now); err == nil || errors.Is(err, ErrInactive) {
		t.Fatalf("before bootstrap the snapshot must be unavailable: %v", err)
	}

	snapshot := restaurantavailability.Snapshot{
		RestaurantID: id, Version: 2, ObservedAt: now, Active: true, Timezone: "Europe/Moscow",
		Location: &restaurantavailability.Point{Lat: 55.75, Lon: 37.61}, Delivery: true, RadiusMeters: 3000,
		Hours:      []restaurantavailability.Hours{{DayOfWeek: 5, Opens: 1200, Closes: 120}},
		Exceptions: []restaurantavailability.Exception{},
	}
	event := func(s restaurantavailability.Snapshot) kafka.Event {
		t.Helper()
		ev, err := kafka.NewEvent(ctx, restaurantavailability.Topic, restaurantavailability.EventType, id, s)
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	apply := func(ev kafka.Event, wantProcessed bool) {
		t.Helper()
		if processed, err := kafka.ProcessOnce(ctx, pool, ConsumerGroup, ev, Apply); err != nil || processed != wantProcessed {
			t.Fatalf("processed %t, want %t; error %v", processed, wantProcessed, err)
		}
	}

	first := event(snapshot)
	apply(first, true)
	apply(first, false) // redelivery of the same event
	old := snapshot
	old.Version, old.Active = 1, false
	old.ObservedAt = now.Add(time.Second)
	apply(event(old), true) // a later delivery time must not beat the newer version
	old.Version = 2
	apply(event(old), true) // same version with a new event ID cannot replace the row either

	info, err := r.Get(ctx, id, now)
	if err != nil {
		t.Fatal(err)
	}
	if !info.DeliveryEnabled || info.DeliveryRadiusM != 3000 || info.Lat != 55.75 || info.Lon != 37.61 {
		t.Fatalf("delivery values: %+v", info)
	}
	if !info.Schedule.Covers(now, now.Add(150*time.Minute)) || info.Schedule.IsOpen(now.Add(150*time.Minute)) {
		t.Fatal("night shift must end at 02:00 local time without a Kafka event")
	}

	// A new snapshot adds an exception: Saturday's closure overrides the Friday night shift.
	snapshot.Version++
	snapshot.ObservedAt = now.Add(time.Minute)
	snapshot.Exceptions = []restaurantavailability.Exception{{Date: "2026-10-24", Closed: true}}
	apply(event(snapshot), true)
	info, err = r.Get(ctx, id, now.Add(time.Minute))
	if err != nil || !info.Schedule.IsOpen(now) || info.Schedule.Covers(now, now.Add(time.Hour)) {
		t.Fatalf("calendar exception was not applied: %+v, %v", info, err)
	}

	snapshot.Version++
	snapshot.ObservedAt = now.Add(2 * time.Minute)
	snapshot.Active = false
	apply(event(snapshot), true)
	if _, err := r.Get(ctx, id, snapshot.ObservedAt); !errors.Is(err, ErrInactive) {
		t.Fatalf("a fresh inactive snapshot must map to not found: %v", err)
	}
	if _, err := r.Get(ctx, id, snapshot.ObservedAt.Add(r.MaxAge)); err == nil || errors.Is(err, ErrInactive) {
		t.Fatalf("a delayed snapshot must be unavailable, including for inactive restaurants: %v", err)
	}
}

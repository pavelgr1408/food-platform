package store

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil/pgtest"
	"github.com/pavelgr1408/food-platform/pkg/restaurantavailability"
	"github.com/pavelgr1408/food-platform/pkg/restaurantschedule"
	"github.com/pavelgr1408/food-platform/services/restaurant/internal/domain"
	"github.com/pavelgr1408/food-platform/services/restaurant/internal/seed"
	"github.com/pavelgr1408/food-platform/services/restaurant/migrations"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	pool := pgtest.New(t)
	if err := pgxutil.Migrate(context.Background(), pool, nil, pgxutil.Source{Module: "restaurant", FS: migrations.FS}, kafka.Migrations()); err != nil {
		t.Fatal(err)
	}
	s := New(pool)
	rs, err := seed.Restaurants()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Upsert(context.Background(), rs); err != nil {
		t.Fatal(err)
	}
	return s
}

var (
	ctx    = context.Background()
	now    = time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)
	tverSq = domain.Point{Lat: 55.7558, Lon: 37.6173} // центр Москвы
)

func TestCandidatesSortedAndDistanceMatchesHaversine(t *testing.T) {
	s := newStore(t)
	got, err := s.Candidates(ctx, &tverSq, 50000, now.AddDate(0, 0, -2), now.AddDate(0, 0, 2))
	if err != nil {
		t.Fatal(err)
	}
	// Москва: Тверская, Арбат, Парк Горького и Сокол (неактивный не должен попасть)
	if len(got) != 4 {
		t.Fatalf("want 4 Moscow restaurants, got %d", len(got))
	}
	prev := -1
	for _, r := range got {
		if r.DistanceM == nil || *r.DistanceM < prev {
			t.Fatalf("not sorted by distance: %+v", got)
		}
		prev = *r.DistanceM
		want := domain.DistanceMeters(tverSq, r.Location)
		if diff := *r.DistanceM - want; diff < -1 || diff > 1 { // SQL и Go могут отличаться на метр при округлении
			t.Errorf("%s: SQL %d vs Go %d", r.Name, *r.DistanceM, want)
		}
		if !r.Active {
			t.Errorf("inactive restaurant leaked: %s", r.Name)
		}
		if len(r.Schedule.Hours) == 0 {
			t.Errorf("%s: schedule not loaded", r.Name)
		}
	}
}

func TestCandidatesRadiusBoundary(t *testing.T) {
	s := newStore(t)
	// Тверская (BLT) от центра ≈ 1.2 км: радиус 1000 → нет, 2000 → есть
	small, _ := s.Candidates(ctx, &tverSq, 1000, now, now)
	for _, r := range small {
		if r.Name == "BLT Тверская" {
			t.Error("Тверская вне радиуса 1000")
		}
	}
	big, _ := s.Candidates(ctx, &tverSq, 2000, now, now)
	found := false
	for _, r := range big {
		found = found || r.Name == "BLT Тверская"
	}
	if !found {
		t.Error("Тверская должна попасть в радиус 2000")
	}
}

func TestCandidatesWithoutCenter(t *testing.T) {
	s := newStore(t)
	got, err := s.Candidates(ctx, nil, 0, now, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 7 { // 8 в seed, один неактивен
		t.Fatalf("want 7 active, got %d", len(got))
	}
	for _, r := range got {
		if r.DistanceM != nil {
			t.Error("distance must be nil without center")
		}
	}
	for i := 1; i < len(got); i++ {
		if got[i-1].Name > got[i].Name {
			t.Error("must be sorted by name")
		}
	}
}

func TestGetLoadsScheduleAndHidesInactive(t *testing.T) {
	s := newStore(t)
	r, err := s.Get(ctx, "a1000000-0000-4000-8000-000000000001", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Schedule.Hours) != 7 || len(r.Schedule.Exceptions) != 2 {
		t.Fatalf("hours=%d exceptions=%d", len(r.Schedule.Hours), len(r.Schedule.Exceptions))
	}
	// короткий день 31 декабря: 10:00–18:00, 1 января закрыто
	loc := r.Schedule.Location
	if r.Schedule.IsOpen(time.Date(2026, 12, 31, 19, 0, 0, 0, loc)) || !r.Schedule.IsOpen(time.Date(2026, 12, 31, 12, 0, 0, 0, loc)) {
		t.Error("exception hours not applied")
	}
	if r.Schedule.IsOpen(time.Date(2027, 1, 1, 12, 0, 0, 0, loc)) {
		t.Error("closed day not applied")
	}

	if _, err := s.Get(ctx, "a1000000-0000-4000-8000-000000000006", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("inactive must be ErrNotFound, got %v", err)
	}
	if _, err := s.Get(ctx, "a1000000-0000-4000-8000-0000000000ff", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown must be ErrNotFound, got %v", err)
	}
}

func TestExceptionWindowFiltersByDate(t *testing.T) {
	s := newStore(t)
	got, _ := s.Candidates(ctx, nil, 0, now.AddDate(0, 0, -2), now.AddDate(0, 0, 2)) // октябрь: исключений нет
	for _, r := range got {
		if len(r.Schedule.Exceptions) != 0 {
			t.Errorf("%s: unexpected exceptions in window: %+v", r.Name, r.Schedule.Exceptions)
		}
	}
}

func TestUpsertIsIdempotentAndReplacesSchedule(t *testing.T) {
	s := newStore(t)
	rs, _ := seed.Restaurants()
	rs[0].Name = "BLT Тверская (обновлено)"
	rs[0].Schedule.Hours = rs[0].Schedule.Hours[:3]
	rs[0].Schedule.Exceptions = nil
	for i := 0; i < 2; i++ { // повторный запуск не плодит строки
		if err := s.Upsert(ctx, rs); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.Get(ctx, rs[0].ID, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "BLT Тверская (обновлено)" || len(r.Schedule.Hours) != 3 || len(r.Schedule.Exceptions) != 0 {
		t.Fatalf("not replaced: %+v", r)
	}
}

func TestAntimeridianCandidates(t *testing.T) {
	s := newStore(t)
	mk := func(id string, lat, lon float64) domain.Restaurant {
		return domain.Restaurant{ID: id, Name: id, Location: domain.Point{Lat: lat, Lon: lon}, Timezone: "UTC", Active: true,
			Schedule: restaurantschedule.Schedule{Hours: []restaurantschedule.WorkingHours{{DayOfWeek: 1, Interval: restaurantschedule.Interval{Opens: 60, Closes: 120}}}}}
	}
	east := mk("b1000000-0000-4000-8000-000000000001", 64.7, 179.9)
	west := mk("b1000000-0000-4000-8000-000000000002", 64.7, -179.9)
	if err := s.Upsert(ctx, []domain.Restaurant{east, west}); err != nil {
		t.Fatal(err)
	}
	c := domain.Point{Lat: 64.7, Lon: 180}
	got, err := s.Candidates(ctx, &c, 20000, now, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("want both sides of antimeridian, got %d", len(got))
	}
}

func TestImageURLRoundTripAndConstraint(t *testing.T) {
	s := newStore(t)
	rs, _ := seed.Restaurants()
	rs[0].ImageURL = "https://cdn.example.com/original.jpg"
	if err := s.Upsert(ctx, rs); err != nil {
		t.Fatal(err)
	}
	r, err := s.Get(ctx, rs[0].ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.ImageURL != rs[0].ImageURL {
		t.Fatalf("Get: imageUrl %q, want %q", r.ImageURL, rs[0].ImageURL)
	}
	list, err := s.Candidates(ctx, nil, 0, now, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == rs[0].ID && c.ImageURL != rs[0].ImageURL {
			t.Fatalf("Candidates: imageUrl %q", c.ImageURL)
		}
	}
	// повторный seed с другим URL обновляет, с пустым — снимает (NULL)
	rs[0].ImageURL = "https://cdn.example.com/new.jpg"
	if err := s.Upsert(ctx, rs); err != nil {
		t.Fatal(err)
	}
	if r, _ = s.Get(ctx, rs[0].ID, now); r.ImageURL != "https://cdn.example.com/new.jpg" {
		t.Fatalf("not updated: %q", r.ImageURL)
	}
	rs[0].ImageURL = ""
	if err := s.Upsert(ctx, rs); err != nil {
		t.Fatal(err)
	}
	if r, _ = s.Get(ctx, rs[0].ID, now); r.ImageURL != "" {
		t.Fatalf("not cleared: %q", r.ImageURL)
	}
	for _, bad := range []string{"http://cdn.example.com/a.jpg", "javascript:alert(1)", "https://cdn.example.com/a b.jpg"} {
		rs[0].ImageURL = bad
		if err := s.Upsert(ctx, rs); err == nil {
			t.Errorf("imageUrl %q must be rejected by CHECK", bad)
		}
	}
}

func TestRefreshAvailabilityBootstrapsExistingCatalogAndPublishesUpdates(t *testing.T) {
	pool := pgtest.New(t)
	if err := pgxutil.Migrate(ctx, pool, nil, pgxutil.Source{Module: "restaurant", FS: migrations.FS}, kafka.Migrations()); err != nil {
		t.Fatal(err)
	}
	const id = "a1000000-0000-4000-8000-000000000004"
	if _, err := pool.Exec(ctx, `INSERT INTO restaurants (id, name, city, address, lat, lon, timezone)
		VALUES ($1, 'Test', 'Test', 'Test', 55.75, 37.61, 'Europe/Moscow')`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO working_hours (restaurant_id, day_of_week, opens_min, closes_min)
		VALUES ($1, 5, 1200, 120)`, id); err != nil {
		t.Fatal(err)
	}

	st := New(pool)
	refresh := func(interval time.Duration) {
		t.Helper()
		if err := st.RefreshAvailability(ctx, interval); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() restaurantavailability.Snapshot {
		t.Helper()
		var s restaurantavailability.Snapshot
		var key, eventType string
		var payload []byte
		err := pool.QueryRow(ctx, `SELECT key, event_type, payload FROM outbox WHERE topic = $1 ORDER BY id DESC LIMIT 1`,
			restaurantavailability.Topic).Scan(&key, &eventType, &payload)
		if err != nil || key != id || eventType != restaurantavailability.EventType {
			t.Fatalf("outbox entry key=%q type=%q: %v", key, eventType, err)
		}
		if err := json.Unmarshal(payload, &s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	refresh(30 * time.Second)
	first := snapshot()
	if !first.Active || first.ObservedAt.IsZero() || first.Timezone != "Europe/Moscow" ||
		len(first.Hours) != 1 || first.Hours[0].Closes != 120 || first.Exceptions == nil {
		t.Fatalf("initial snapshot: %+v", first)
	}
	refresh(time.Microsecond)
	if got := snapshot().Version; got != first.Version {
		t.Fatalf("pending outbox batch must suppress extra snapshots: %d != %d", got, first.Version)
	}
	if _, err := pool.Exec(ctx, `UPDATE outbox SET published_at = now()`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE restaurants SET active = false WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO schedule_exceptions (restaurant_id, on_date)
		VALUES ($1, '2026-10-24')`, id); err != nil {
		t.Fatal(err)
	}
	refresh(time.Microsecond)
	second := snapshot()
	if second.Version <= first.Version || second.ObservedAt.Before(first.ObservedAt) ||
		second.Active || len(second.Exceptions) != 1 || !second.Exceptions[0].Closed {
		t.Fatalf("refreshed snapshot: %+v", second)
	}
}

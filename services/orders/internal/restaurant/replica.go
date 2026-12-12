// Package restaurant reads and updates the orders service's local availability replica.
package restaurant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/pkg/restaurantavailability"
	"github.com/pavelgr1408/food-platform/pkg/restaurantschedule"
)

const (
	ConsumerGroup = "orders-service-restaurant-availability"
	maxClockSkew  = 5 * time.Second
)

var ErrInactive = errors.New("restaurant inactive")

type Info struct {
	DeliveryEnabled bool
	Schedule        *restaurantschedule.Schedule
	Lat, Lon        float64
	HasLocation     bool
	DeliveryRadiusM int
}

type Replica struct {
	Pool   *pgxpool.Pool
	MaxAge time.Duration
}

func (r Replica) Get(ctx context.Context, id string, now time.Time) (Info, error) {
	var snapshot restaurantavailability.Snapshot
	var observedAt time.Time
	err := r.Pool.QueryRow(ctx, `SELECT snapshot, observed_at
		FROM restaurant_availability_replica WHERE restaurant_id = $1`, id).Scan(&snapshot, &observedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Info{}, errors.New("restaurant snapshot is missing")
	}
	if err != nil {
		return Info{}, err
	}
	if age := now.Sub(observedAt); age >= r.MaxAge || age < -maxClockSkew {
		return Info{}, fmt.Errorf("restaurant snapshot is outside its freshness window (age %s)", age)
	}
	if !snapshot.Active {
		return Info{}, ErrInactive
	}
	schedule, err := snapshot.Schedule()
	if err != nil {
		return Info{}, err
	}
	return Info{
		DeliveryEnabled: snapshot.Delivery, Schedule: schedule, HasLocation: true,
		Lat: snapshot.Location.Lat, Lon: snapshot.Location.Lon, DeliveryRadiusM: snapshot.RadiusMeters,
	}, nil
}

// Apply is invoked within the consumer's inbox transaction.
func Apply(ctx context.Context, tx pgx.Tx, ev kafka.Event) error {
	if ev.Type != restaurantavailability.EventType {
		return fmt.Errorf("unexpected restaurant availability event type %q", ev.Type)
	}
	var s restaurantavailability.Snapshot
	if err := json.Unmarshal(ev.Payload, &s); err != nil {
		return err
	}
	id, err := uuid.Parse(s.RestaurantID)
	if err != nil || id == uuid.Nil || s.RestaurantID != ev.Key || s.Version < 1 || s.ObservedAt.IsZero() {
		return errors.New("invalid restaurant snapshot identity, version or observation time")
	}
	if s.Location == nil || s.Location.Lat < -90 || s.Location.Lat > 90 || s.Location.Lon < -180 || s.Location.Lon > 180 ||
		s.RadiusMeters < 0 || (!s.Delivery && s.RadiusMeters != 0) {
		return errors.New("invalid restaurant snapshot location or delivery radius")
	}
	if _, err := s.Schedule(); err != nil {
		return fmt.Errorf("invalid restaurant snapshot schedule: %w", err)
	}
	_, err = tx.Exec(ctx, `
INSERT INTO restaurant_availability_replica (restaurant_id, version, observed_at, snapshot)
VALUES ($1, $2, $3, $4)
ON CONFLICT (restaurant_id) DO UPDATE SET
	version = EXCLUDED.version, observed_at = EXCLUDED.observed_at, snapshot = EXCLUDED.snapshot
WHERE restaurant_availability_replica.version < EXCLUDED.version`, id, s.Version, s.ObservedAt, ev.Payload)
	return err
}

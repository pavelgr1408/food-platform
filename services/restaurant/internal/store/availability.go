package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
	"github.com/pavelgr1408/food-platform/pkg/restaurantavailability"
)

// RefreshAvailability snapshots the existing catalog, including changes made outside
// Upsert. A pending batch is retried by the relay before another periodic batch is queued.
func (s *Store) RefreshAvailability(ctx context.Context, interval time.Duration) error {
	return pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var version int64
		err := tx.QueryRow(ctx, `
UPDATE restaurant_availability_clock
SET version = version + 1, refreshed_at = clock_timestamp()
WHERE (refreshed_at IS NULL OR refreshed_at <= clock_timestamp() - $1::interval)
  AND NOT EXISTS (SELECT 1 FROM outbox WHERE published_at IS NULL AND topic = $2)
RETURNING version`, pgtype.Interval{Microseconds: interval.Microseconds(), Valid: true}, restaurantavailability.Topic).Scan(&version)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return enqueueAvailability(ctx, tx, version)
	})
}

func enqueueAvailability(ctx context.Context, tx pgx.Tx, version int64) error {
	// All columns and both schedules are read from the same MVCC snapshot.
	rows, err := tx.Query(ctx, `
SELECT r.id::text, statement_timestamp(), r.active, r.timezone, r.lat, r.lon,
       r.delivery_enabled, r.delivery_radius_m,
       COALESCE((
           SELECT jsonb_agg(jsonb_build_object('dayOfWeek', h.day_of_week,
               'opensMinute', h.opens_min, 'closesMinute', h.closes_min)
               ORDER BY h.day_of_week, h.opens_min, h.closes_min)
           FROM working_hours h WHERE h.restaurant_id = r.id
       ), '[]'::jsonb),
       COALESCE((
           SELECT jsonb_agg(jsonb_strip_nulls(jsonb_build_object('date', e.on_date,
               'closed', e.opens_min IS NULL, 'opensMinute', e.opens_min, 'closesMinute', e.closes_min))
               ORDER BY e.on_date, e.opens_min NULLS FIRST, e.closes_min)
           FROM schedule_exceptions e WHERE e.restaurant_id = r.id
       ), '[]'::jsonb)
FROM restaurants r ORDER BY r.id`)
	if err != nil {
		return err
	}
	snapshots, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (restaurantavailability.Snapshot, error) {
		s := restaurantavailability.Snapshot{Version: version, Location: &restaurantavailability.Point{}}
		err := row.Scan(&s.RestaurantID, &s.ObservedAt, &s.Active, &s.Timezone, &s.Location.Lat, &s.Location.Lon,
			&s.Delivery, &s.RadiusMeters, &s.Hours, &s.Exceptions)
		return s, err
	})
	if err != nil {
		return err
	}
	for _, s := range snapshots {
		s.ObservedAt = s.ObservedAt.UTC()
		ev, err := kafka.NewEvent(ctx, restaurantavailability.Topic, restaurantavailability.EventType, s.RestaurantID, s)
		if err != nil {
			return err
		}
		ev.OccurredAt = s.ObservedAt
		if err := kafka.Enqueue(ctx, tx, ev); err != nil {
			return err
		}
	}
	return nil
}

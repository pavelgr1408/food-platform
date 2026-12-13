package store

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/pkg/menucatalog"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
)

func enqueueSnapshot(ctx context.Context, tx pgx.Tx, restaurantID string) error {
	m, err := getMenu(ctx, tx, restaurantID)
	if err != nil {
		return err
	}
	snapshot := menucatalog.Snapshot{Menu: m, ObservedAt: time.Now().UTC()}
	ev, err := kafka.NewEvent(ctx, menucatalog.Topic, menucatalog.EventType, restaurantID, snapshot)
	if err != nil {
		return err
	}
	return kafka.Enqueue(ctx, tx, ev)
}

// RefreshSnapshots bootstraps existing menus and periodically confirms their freshness.
// A pending snapshot is sent by the relay first, so broker downtime cannot accumulate heartbeats.
func (s *Store) RefreshSnapshots(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `SELECT restaurant_id::text FROM menus ORDER BY restaurant_id`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
			var version int64
			if err := tx.QueryRow(ctx, `SELECT version FROM menus WHERE restaurant_id = $1 FOR UPDATE`, id).Scan(&version); err != nil {
				return err
			}
			var pending bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM outbox WHERE topic = $1 AND key = $2 AND published_at IS NULL)`,
				menucatalog.Topic, id).Scan(&pending); err != nil || pending {
				return err
			}
			return enqueueSnapshot(ctx, tx, id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) RunMaintenance(ctx context.Context, log *slog.Logger, publishSnapshots bool) {
	ticker := time.NewTicker(menucatalog.RefreshInterval)
	defer ticker.Stop()
	for {
		if publishSnapshots {
			if err := s.RefreshSnapshots(ctx); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "cannot refresh menu snapshots", "error", err)
			}
		}
		if _, err := s.pool.Exec(ctx, `DELETE FROM menu_reservations WHERE expires_at <= now()`); err != nil && ctx.Err() == nil {
			log.WarnContext(ctx, "cannot clean expired menu reservations", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

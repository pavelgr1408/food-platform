package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pavelgr1408/food-platform/pkg/menucatalog"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
)

type Reservation struct {
	menucatalog.Result
	MenuVersion int64
	Currency    string
	ExpiresAt   *time.Time
}

// Reserve validates and holds all lines in one transaction. Menu writers lock the same
// restaurant row, so a reservation is based on one committed menu version.
func (s *Store) Reserve(ctx context.Context, restaurantID, orderID string, lines []menucatalog.Line, ttl time.Duration) (Reservation, error) {
	var out Reservation
	err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT version FROM menus WHERE restaurant_id = $1 FOR SHARE`, restaurantID).Scan(&out.MenuVersion); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		ids := make([]string, len(lines))
		for i, line := range lines {
			ids[i] = line.MenuItemID
		}
		_, currency, items, err := loadItems(ctx, tx, restaurantID, ids)
		if err != nil {
			return err
		}
		out.Currency = currency
		out.Result = menucatalog.Validate(items, lines)
		if !out.Valid {
			_, err := tx.Exec(ctx, `DELETE FROM menu_reservations WHERE restaurant_id = $1 AND order_id = $2`, restaurantID, orderID)
			return err
		}
		return tx.QueryRow(ctx, `
INSERT INTO menu_reservations (restaurant_id, order_id, items, expires_at)
VALUES ($1, $2, $3, clock_timestamp() + $4 * interval '1 millisecond')
ON CONFLICT (restaurant_id, order_id) DO UPDATE SET
	items = EXCLUDED.items, expires_at = GREATEST(menu_reservations.expires_at, EXCLUDED.expires_at)
RETURNING expires_at`, restaurantID, orderID, lines, ttl.Milliseconds()).Scan(&out.ExpiresAt)
	})
	return out, err
}

// Package menureplica stores and validates against a restaurant's latest complete menu.
package menureplica

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/pkg/menucatalog"
	"github.com/pavelgr1408/food-platform/services/orders/internal/clients"
	"github.com/pavelgr1408/food-platform/services/orders/internal/domain"
)

const ConsumerGroup = "orders-service-menu"

type Replica struct{ Pool *pgxpool.Pool }

func (r Replica) Validate(ctx context.Context, restaurantID string, lines []clients.MenuLineInput) (clients.MenuResult, error) {
	var snapshot menucatalog.Snapshot
	var observed time.Time
	err := r.Pool.QueryRow(ctx, `SELECT snapshot, observed_at FROM menu_replica WHERE restaurant_id = $1`, restaurantID).
		Scan(&snapshot, &observed)
	if err != nil {
		return clients.MenuResult{}, fmt.Errorf("%w: menu replica: %v", clients.ErrUnavailable, err)
	}
	if age := time.Since(observed); age >= menucatalog.MaxAge || age < -5*time.Second {
		return clients.MenuResult{}, fmt.Errorf("%w: menu snapshot is outside its freshness window (%s)", clients.ErrUnavailable, age)
	}

	items := make(map[string]menucatalog.Item)
	for _, category := range snapshot.Categories {
		for _, item := range category.Items {
			items[item.ID] = item
		}
	}
	result := menucatalog.Validate(items, lines)
	out := clients.MenuResult{Valid: result.Valid, MenuVersion: snapshot.Version, Currency: snapshot.Currency, Total: result.Total,
		Lines: make([]clients.MenuLine, len(result.Lines))}
	for i, line := range result.Lines {
		l := clients.MenuLine{MenuItemID: line.MenuItemID, Name: line.Name, Quantity: line.Quantity, Available: line.Available,
			ReasonCode: line.ReasonCode, Reason: line.Reason}
		if line.UnitPrice != nil {
			l.UnitPrice, l.LineTotal = *line.UnitPrice, *line.LineTotal
			l.Modifiers = make([]domain.LineModifier, len(line.Modifiers))
			for j, m := range line.Modifiers {
				l.Modifiers[j] = domain.LineModifier{ID: m.ID, Name: m.Name, Price: m.Price}
			}
		}
		out.Lines[i] = l
	}
	return out, nil
}

func Apply(ctx context.Context, tx pgx.Tx, ev kafka.Event) error {
	if ev.Type != menucatalog.EventType {
		return fmt.Errorf("unexpected menu event type %q", ev.Type)
	}
	s, err := menucatalog.DecodeSnapshot(ev.Payload)
	if err != nil {
		return err
	}
	id, err := uuid.Parse(s.RestaurantID)
	if err != nil || id == uuid.Nil || s.RestaurantID != ev.Key || s.Version < 1 ||
		s.ObservedAt.IsZero() || s.ObservedAt.After(time.Now().Add(5*time.Second)) || !complete(s) {
		return errors.New("invalid or incomplete menu snapshot")
	}
	_, err = tx.Exec(ctx, `
INSERT INTO menu_replica (restaurant_id, version, observed_at, snapshot)
VALUES ($1, $2, $3, $4)
ON CONFLICT (restaurant_id) DO UPDATE SET
	version = EXCLUDED.version,
	observed_at = EXCLUDED.observed_at,
	snapshot = CASE WHEN menu_replica.version < EXCLUDED.version THEN EXCLUDED.snapshot ELSE menu_replica.snapshot END
WHERE menu_replica.version < EXCLUDED.version
   OR (menu_replica.version = EXCLUDED.version AND menu_replica.observed_at < EXCLUDED.observed_at)`, id, s.Version, s.ObservedAt, ev.Payload)
	return err
}

func complete(s menucatalog.Snapshot) bool {
	if len(s.Currency) != 3 || s.Categories == nil {
		return false
	}
	for _, c := range s.Currency {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	items := make(map[string]bool)
	for _, category := range s.Categories {
		if category.Items == nil || !validID(category.ID) {
			return false
		}
		for _, item := range category.Items {
			if item.Modifiers == nil || items[item.ID] || !validID(item.ID) || item.Price < 0 || item.Price > 10_000_000_000 {
				return false
			}
			items[item.ID] = true
			modifiers := make(map[string]bool)
			for _, m := range item.Modifiers {
				if modifiers[m.ID] || !validID(m.ID) || m.Price < 0 || m.Price > 10_000_000_000 {
					return false
				}
				modifiers[m.ID] = true
			}
		}
	}
	return true
}

func validID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}

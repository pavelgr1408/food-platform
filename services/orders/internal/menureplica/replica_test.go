package menureplica

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/pkg/menucatalog"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
	"github.com/pavelgr1408/food-platform/pkg/pgxutil/pgtest"
	"github.com/pavelgr1408/food-platform/services/orders/internal/clients"
	"github.com/pavelgr1408/food-platform/services/orders/migrations"
)

func TestReplicaFullReplacementAndFreshness(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.New(t)
	if err := pgxutil.Migrate(ctx, pool, nil, pgxutil.Source{Module: "orders", FS: migrations.FS}); err != nil {
		t.Fatal(err)
	}
	replica := Replica{Pool: pool}
	restaurantID, itemID, modifierID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	lines := []menucatalog.Line{{MenuItemID: itemID, Quantity: 2, ModifierIDs: []string{modifierID}}}
	if _, err := replica.Validate(ctx, restaurantID, lines); !errors.Is(err, clients.ErrUnavailable) {
		t.Fatalf("missing snapshot: %v", err)
	}

	now := time.Now().UTC()
	initial := menucatalog.Snapshot{ObservedAt: now.Add(-menucatalog.MaxAge), Menu: menucatalog.Menu{
		RestaurantID: restaurantID, Version: 1, Currency: "RUB",
		Categories: []menucatalog.Category{{ID: uuid.NewString(), Name: "Категория", Items: []menucatalog.Item{
			{ID: itemID, Name: "Блюдо", Price: 100, Available: true, Modifiers: []menucatalog.Modifier{
				{ID: modifierID, Name: "Добавка", Price: 20, Available: true},
			}},
		}}},
	}}
	apply := func(snapshot menucatalog.Snapshot) {
		t.Helper()
		ev, err := kafka.NewEvent(ctx, menucatalog.Topic, menucatalog.EventType, restaurantID, snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if err := pgxutil.InTx(ctx, pool, func(tx pgx.Tx) error { return Apply(ctx, tx, ev) }); err != nil {
			t.Fatal(err)
		}
	}

	apply(initial)
	if _, err := replica.Validate(ctx, restaurantID, lines); !errors.Is(err, clients.ErrUnavailable) {
		t.Fatalf("expired snapshot: %v", err)
	}
	initial.ObservedAt = now
	apply(initial)
	result, err := replica.Validate(ctx, restaurantID, lines)
	if err != nil || !result.Valid || result.Total != 240 || result.Lines[0].Modifiers[0].Price != 20 {
		t.Fatalf("fresh snapshot: %+v, %v", result, err)
	}

	deleted := menucatalog.Snapshot{ObservedAt: now, Menu: menucatalog.Menu{
		RestaurantID: restaurantID, Version: 2, Currency: "RUB", Categories: []menucatalog.Category{},
	}}
	apply(deleted)
	apply(initial) // older version cannot resurrect the item
	initial.Version = 2
	initial.ObservedAt = now.Add(time.Second)
	apply(initial) // same-version refresh cannot replace content
	result, err = replica.Validate(ctx, restaurantID, lines)
	if err != nil || result.Valid || result.MenuVersion != 2 || result.Lines[0].ReasonCode != menucatalog.ReasonItemNotFound {
		t.Fatalf("deleted item: %+v, %v", result, err)
	}
}

package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/pavelgr1408/food-platform/pkg/guestaccess"
	"github.com/pavelgr1408/food-platform/services/delivery/internal/service"
)

func TestGuestDeliveryAccessAndContactPrivacy(t *testing.T) {
	e := newEnv(t)
	id := uuid.NewString()
	e.state(t, id, 1, orderOpt{})
	if err := e.cb(t, id, "assigned-fixture", "assigned", func(c *service.Callback) {
		c.CourierID = "courier-fixture"
		c.CourierName = "Курьер"
		c.CourierPhone = "+79990000001"
	}); err != nil {
		t.Fatal(err)
	}
	var result error = guestaccess.ErrDenied
	svc := service.New(service.Deps{Pool: e.pool, GuestVerifier: func(context.Context, string) error { return result }})
	if _, err := svc.Get(ctx, service.Actor{}, id); !service.IsNotFound(err) {
		t.Fatal("delivery accepted a denied guest key")
	}
	result = nil
	if got, err := svc.Get(ctx, service.Actor{}, id); err != nil || got.CourierPhone != "" || got.CourierName != "" {
		t.Fatalf("guest view exposed courier contact or failed: %v", err)
	}
	result = errors.New("orders unavailable")
	if _, err := svc.Location(ctx, service.Actor{}, id); err == nil || service.IsNotFound(err) {
		t.Fatal("verifier failure must prevent location access")
	}
	staff := service.Actor{Staff: true, Restaurants: []string{restaurantID}}
	if got, err := svc.Get(ctx, staff, id); err != nil || got.CourierName == "" {
		t.Fatalf("restaurant staff lost access to active courier contact: %v", err)
	}
}

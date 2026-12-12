package service_test

import (
	"testing"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/restaurantschedule"
	"github.com/pavelgr1408/food-platform/services/orders/internal/domain"
	"github.com/pavelgr1408/food-platform/services/orders/internal/restaurant"
	"github.com/pavelgr1408/food-platform/services/orders/internal/service"
)

func TestCartEtaFromLeadTimeAndFallback(t *testing.T) {
	e := newEnv(t)
	guest := e.cartWith(t, "").Cart
	customer := e.cartWith(t, "alice").Cart

	assertEta := func(userID, cartID string, want service.CartEta) {
		t.Helper()
		got, err := e.svc.GetCartEta(ctx, userID, cartID)
		if err != nil || got != want {
			t.Fatalf("GetCartEta: got %+v, %v; want %+v", got, err, want)
		}
	}
	fallback := service.CartEta{EstimateMinutes: 20, Approximate: true}
	assertEta("", guest.ID, fallback)
	e.mustLead(t, guest.RestaurantID, 12, e.clock.Now())
	assertEta("", guest.ID, service.CartEta{EstimateMinutes: 12})
	assertEta("alice", customer.ID, service.CartEta{EstimateMinutes: 12})
	e.clock.Advance(15 * time.Minute)
	assertEta("", guest.ID, service.CartEta{EstimateMinutes: 12})
	e.clock.Advance(time.Second)
	assertEta("", guest.ID, fallback)

	// Оценка не меняет корзину и не производит событий.
	got, err := e.svc.GetCart(ctx, "", guest.ID)
	if err != nil || got.Cart.Status != domain.CartOpen || got.Cart.Revision != guest.Revision {
		t.Fatalf("cart changed after ETA: %+v, %v", got.Cart, err)
	}
	if rows := e.outbox(t); len(rows) != 0 {
		t.Fatalf("ETA produced %d outbox events", len(rows))
	}
}

func TestCartEtaRequiresAccessibleOpenPickupCart(t *testing.T) {
	e := newEnv(t)
	c := e.cartWith(t, "alice").Cart
	_, err := e.svc.GetCartEta(ctx, "", c.ID)
	wantCode(t, err, "CART_NOT_FOUND")
	_, err = e.svc.GetCartEta(ctx, "bob", c.ID)
	wantCode(t, err, "CART_NOT_FOUND")

	empty, err := e.svc.CreateCart(ctx, "", service.CreateCartInput{RestaurantID: c.RestaurantID, Guest: true})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.GetCartEta(ctx, "", empty.Cart.ID)
	wantCode(t, err, "CART_EMPTY")

	_, err = e.svc.SetFulfillment(ctx, "alice", c.ID, service.FulfillmentInput{Type: domain.FulfillmentDelivery, Address: nearAddr("Москва")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.GetCartEta(ctx, "alice", c.ID)
	wantCode(t, err, "PICKUP_REQUIRED")

	order := e.order(t, "", domain.PayPOS)
	_, err = e.svc.GetCartEta(ctx, "", order.CartID)
	wantCode(t, err, "CART_CLOSED")
}

func TestCartEtaChecksEntireRestaurantSchedule(t *testing.T) {
	e := newEnv(t)
	c := e.cartWith(t, "").Cart
	setHours := func(windows ...restaurantschedule.Interval) {
		e.rest.Update(c.RestaurantID, func(info *restaurant.Info) {
			info.Schedule = &restaurantschedule.Schedule{Location: time.UTC}
			for _, window := range windows {
				info.Schedule.Hours = append(info.Schedule.Hours, restaurantschedule.WorkingHours{DayOfWeek: 7, Interval: window})
			}
		})
	}
	// Сейчас 09:00 UTC в воскресенье; типовая готовность — 09:20.
	setHours(restaurantschedule.Interval{Opens: 540, Closes: 560})
	_, err := e.svc.GetCartEta(ctx, "", c.ID)
	wantCode(t, err, "PICKUP_ETA_UNAVAILABLE")

	setHours(restaurantschedule.Interval{Opens: 540, Closes: 545}, restaurantschedule.Interval{Opens: 550, Closes: 570})
	_, err = e.svc.GetCartEta(ctx, "", c.ID)
	wantCode(t, err, "PICKUP_ETA_UNAVAILABLE")

	e.mustLead(t, c.RestaurantID, 0, e.clock.Now())
	if eta, err := e.svc.GetCartEta(ctx, "", c.ID); err != nil || eta != (service.CartEta{}) {
		t.Fatalf("zero-minute fresh estimate: %+v, %v", eta, err)
	}

	e.rest.Update(c.RestaurantID, func(info *restaurant.Info) { info.Schedule = nil })
	_, err = e.svc.GetCartEta(ctx, "", c.ID)
	wantCode(t, err, "RESTAURANT_UNAVAILABLE")
	_, err = e.svc.CreateOrder(ctx, "", service.CreateOrderInput{CartID: c.ID, PaymentMethod: domain.PayPOS}, nil)
	wantCode(t, err, "RESTAURANT_UNAVAILABLE")

	// Сейчас ресторан открыт, но расчётная готовность приходится на закрытие.
	setHours(restaurantschedule.Interval{Opens: 540, Closes: 560})
	e.mustLead(t, c.RestaurantID, 20, e.clock.Now())
	_, err = e.svc.GetCartEta(ctx, "", c.ID)
	wantCode(t, err, "PICKUP_ETA_UNAVAILABLE")
	if _, err := e.svc.CreateOrder(ctx, "", service.CreateOrderInput{CartID: c.ID, PaymentMethod: domain.PayPOS}, nil); err != nil {
		t.Fatalf("pickup ETA blocked checkout for an open restaurant: %v", err)
	}
}

package service

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/httpx"
	"github.com/pavelgr1408/food-platform/services/orders/internal/clients"
	"github.com/pavelgr1408/food-platform/services/orders/internal/domain"
	"github.com/pavelgr1408/food-platform/services/orders/internal/store"
)

// CartEta — ориентировочная длительность приготовления после принятия заказа.
type CartEta struct {
	EstimateMinutes int
	Approximate     bool
}

// GetCartEta оценивает готовность самовывоза по данным ресторана и локальной реплике кухни.
func (s *Service) GetCartEta(ctx context.Context, userID, id string) (CartEta, error) {
	cart, err := s.loadCart(ctx, userID, id)
	if err != nil {
		return CartEta{}, err
	}
	switch {
	case cart.Status != domain.CartOpen:
		return CartEta{}, errCartClosed
	case len(cart.Items) == 0:
		return CartEta{}, unprocessable("CART_EMPTY", "the cart is empty")
	case cart.Fulfillment != domain.FulfillmentPickup:
		return CartEta{}, unprocessable("PICKUP_REQUIRED", "choose pickup for a preparation estimate")
	}

	info, err := s.rest.Get(ctx, cart.RestaurantID)
	if errors.Is(err, clients.ErrNotFound) {
		return CartEta{}, errRestNotFound
	}
	if err != nil {
		return CartEta{}, s.upstreamErr("restaurant", err, errRestDown)
	}
	if info.Schedule == nil {
		return CartEta{}, errRestDown
	}
	now := s.now()
	eta, err := s.preparationEstimate(ctx, s.pool, cart.RestaurantID, now)
	if err != nil {
		return CartEta{}, err
	}
	ready := now.Add(time.Duration(eta.EstimateMinutes) * time.Minute)
	// Covers исключает конец интервала. Самовывоз возможен только если ресторан открыт и в момент готовности.
	if !info.Schedule.Covers(now, ready.Add(time.Nanosecond)) {
		return CartEta{}, httpx.NewError(http.StatusConflict, "PICKUP_ETA_UNAVAILABLE", "the preparation estimate is outside restaurant opening hours")
	}
	return eta, nil
}

func (s *Service) preparationEstimate(ctx context.Context, db store.DBTX, restaurantID string, now time.Time) (CartEta, error) {
	lt, found, err := s.st.GetLeadTime(ctx, db, restaurantID)
	if err != nil {
		return CartEta{}, err
	}
	if found && now.Sub(lt.MeasuredAt) <= s.cfg.LeadTimeTTL {
		return CartEta{EstimateMinutes: lt.Minutes}, nil
	}
	return CartEta{EstimateMinutes: s.cfg.PrepMinutes, Approximate: true}, nil
}

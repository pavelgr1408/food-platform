package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/httpx"
	"github.com/pavelgr1408/food-platform/pkg/menucatalog"
	"github.com/pavelgr1408/food-platform/services/payment/internal/domain"
)

var errMenuUnavailable = httpx.NewError(503, "MENU_UNAVAILABLE", "order items could not be reserved")

type UnavailableItem struct {
	LineIndex  int    `json:"lineIndex"`
	MenuItemID string `json:"menuItemId"`
	ReasonCode string `json:"reasonCode"`
	Reason     string `json:"reason,omitempty"`
}

type ItemsUnavailableError struct{ Items []UnavailableItem }

func (*ItemsUnavailableError) Error() string { return "one or more order items are unavailable" }

type MenuReserver interface {
	Reserve(ctx context.Context, order domain.Order) (time.Time, error)
}

type MenuClient struct {
	BaseURL string
	HTTP    interface {
		Do(*http.Request) (*http.Response, error)
	}
}

func (m *MenuClient) Reserve(ctx context.Context, order domain.Order) (time.Time, error) {
	if len(order.Items) == 0 {
		return time.Time{}, errors.New("order replica has no items")
	}
	body, err := json.Marshal(struct {
		Items []menucatalog.Line `json:"items"`
	}{order.Items})
	if err != nil {
		return time.Time{}, err
	}
	u := strings.TrimRight(m.BaseURL, "/") + "/internal/restaurants/" + url.PathEscape(order.Restaurant) + "/menu/reservations/" + url.PathEscape(order.ID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, bytes.NewReader(body))
	if err != nil {
		return time.Time{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return time.Time{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		var problem httpx.Problem
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&problem); err != nil || problem.Code != "MENU_NOT_FOUND" {
			return time.Time{}, errors.New("menu reservation route did not return MENU_NOT_FOUND")
		}
		var absent ItemsUnavailableError
		for i, line := range order.Items {
			absent.Items = append(absent.Items, UnavailableItem{i, line.MenuItemID, menucatalog.ReasonItemNotFound, "Меню ресторана не найдено"})
		}
		return time.Time{}, &absent
	}
	if resp.StatusCode != http.StatusOK {
		return time.Time{}, fmt.Errorf("menu reservation returned HTTP %d", resp.StatusCode)
	}
	var result struct {
		Valid     *bool     `json:"valid"`
		ExpiresAt time.Time `json:"expiresAt"`
		Lines     []struct {
			MenuItemID string `json:"menuItemId"`
			Quantity   int    `json:"quantity"`
			Available  *bool  `json:"available"`
			ReasonCode string `json:"reasonCode"`
			Reason     string `json:"reason"`
		} `json:"lines"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return time.Time{}, err
	}
	if result.Valid == nil || len(result.Lines) != len(order.Items) {
		return time.Time{}, errors.New("incomplete menu reservation response")
	}
	var unavailable ItemsUnavailableError
	for i, line := range result.Lines {
		want := order.Items[i]
		if line.MenuItemID != want.MenuItemID || line.Quantity != want.Quantity || line.Available == nil {
			return time.Time{}, fmt.Errorf("invalid menu reservation line %d", i)
		}
		if !*line.Available {
			if line.ReasonCode == "" {
				return time.Time{}, fmt.Errorf("missing reason in menu reservation line %d", i)
			}
			unavailable.Items = append(unavailable.Items, UnavailableItem{i, line.MenuItemID, line.ReasonCode, line.Reason})
		}
	}
	if *result.Valid && len(unavailable.Items) == 0 && result.ExpiresAt.After(time.Now()) {
		return result.ExpiresAt, nil
	}
	if !*result.Valid && len(unavailable.Items) > 0 && result.ExpiresAt.IsZero() {
		return time.Time{}, &unavailable
	}
	return time.Time{}, errors.New("inconsistent menu reservation response")
}

func (s *Service) reserveMenu(ctx context.Context, order domain.Order) (time.Time, error) {
	if s.menu == nil {
		return time.Time{}, errMenuUnavailable
	}
	expiresAt, err := s.menu.Reserve(ctx, order)
	var unavailable *ItemsUnavailableError
	if err != nil && !errors.As(err, &unavailable) {
		s.log.WarnContext(ctx, "cannot reserve order items", "order_id", order.ID, "error", err)
		return time.Time{}, errMenuUnavailable
	}
	return expiresAt, err
}

// RenewReservation is a heartbeat for the authorized customer of an unpaid online order.
func (s *Service) RenewReservation(ctx context.Context, userID, orderID string) (time.Time, error) {
	order, err := s.loadOrder(ctx, userID, orderID)
	if err != nil {
		return time.Time{}, err
	}
	status, err := s.st.OrderStatus(ctx, s.pool, orderID)
	if err != nil {
		return time.Time{}, err
	}
	if !payable(order, status) {
		return time.Time{}, errNotPayable
	}
	payments, err := s.st.OrderPayments(ctx, s.pool, orderID)
	if err != nil {
		return time.Time{}, err
	}
	for _, payment := range payments {
		if payment.Status != domain.StatusDeclined {
			return time.Time{}, errNotPayable
		}
	}
	return s.reserveMenu(ctx, order)
}

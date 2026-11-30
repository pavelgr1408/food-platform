// Package clients — исходящие вызовы orders-service: menu-service (validateMenuItems) и
// restaurant-service (getRestaurant). Таймаут, ретраи и circuit breaker — pkg/httpx.Client.
package clients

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

	"github.com/pavelgr1408/food-platform/pkg/restaurantschedule"
	"github.com/pavelgr1408/food-platform/services/orders/internal/domain"
)

// Ошибки upstream-вызовов.
var (
	ErrNotFound    = errors.New("clients: not found")            // 404 от upstream
	ErrUnavailable = errors.New("clients: upstream unavailable") // сеть/5xx/breaker
)

// Doer — httpx.Client (или fake в тестах).
type Doer interface {
	Do(req *http.Request) (*http.Response, error)
}

// MenuLineInput — строка для проверки.
type MenuLineInput struct {
	MenuItemID  string
	Quantity    int
	ModifierIDs []string
}

// MenuLine — результат проверки строки.
type MenuLine struct {
	MenuItemID string
	Name       string
	Quantity   int
	Available  bool
	UnitPrice  int64 // 0, если позиции нет (ReasonCode=ITEM_NOT_FOUND)
	LineTotal  int64
	// Modifiers — выбранные модификаторы с названием и ценой (menu ≥ 1.5.0); nil, если menu поля
	// не вернул (старая версия) или позиции нет.
	Modifiers  []domain.LineModifier
	ReasonCode string
	Reason     string
}

// MenuResult — ответ validateMenuItems.
type MenuResult struct {
	Valid       bool
	MenuVersion int64
	Currency    string
	Lines       []MenuLine
	Total       int64
}

// Menu — клиент menu-service.
type Menu struct {
	BaseURL string
	HTTP    Doer
}

type menuReq struct {
	Items []menuReqItem `json:"items"`
}
type menuReqItem struct {
	MenuItemID  string   `json:"menuItemId"`
	Quantity    int      `json:"quantity"`
	ModifierIDs []string `json:"modifierIds,omitempty"`
}
type moneyJSON struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}
type menuResp struct {
	Valid       bool  `json:"valid"`
	MenuVersion int64 `json:"menuVersion"`
	Lines       []struct {
		MenuItemID   string     `json:"menuItemId"`
		Name         string     `json:"name"`
		Quantity     int        `json:"quantity"`
		Available    bool       `json:"available"`
		CurrentPrice *moneyJSON `json:"currentPrice"`
		LineTotal    *moneyJSON `json:"lineTotal"`
		Modifiers    *[]struct {
			ID    string    `json:"id"`
			Name  string    `json:"name"`
			Price moneyJSON `json:"price"`
		} `json:"modifiers"`
		ReasonCode string `json:"reasonCode"`
		Reason     string `json:"reason"`
	} `json:"lines"`
	Total moneyJSON `json:"total"`
}

// Validate вызывает POST /restaurants/{id}/menu/validation. POST здесь идемпотентен по смыслу
// (read-only проверка), поэтому разрешаем ретрай заголовком Idempotency-Key.
func (m *Menu) Validate(ctx context.Context, restaurantID string, lines []MenuLineInput) (MenuResult, error) {
	body := menuReq{Items: make([]menuReqItem, len(lines))}
	for i, l := range lines {
		body.Items[i] = menuReqItem(l)
	}
	b, _ := json.Marshal(body)
	u := strings.TrimRight(m.BaseURL, "/") + "/restaurants/" + url.PathEscape(restaurantID) + "/menu/validation"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return MenuResult{}, err
	}
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b)), nil }
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "validate") // read-only: безопасно повторять (httpx.Client ретраит только «идемпотентные»)
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return MenuResult{}, fmt.Errorf("%w: menu: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return MenuResult{}, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return MenuResult{}, fmt.Errorf("%w: menu: status %d", ErrUnavailable, resp.StatusCode)
	}
	var r menuResp
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return MenuResult{}, fmt.Errorf("%w: menu: decode: %v", ErrUnavailable, err)
	}
	if len(r.Lines) != len(lines) {
		return MenuResult{}, fmt.Errorf("%w: menu: got %d lines for %d requested", ErrUnavailable, len(r.Lines), len(lines))
	}
	out := MenuResult{Valid: r.Valid, MenuVersion: r.MenuVersion, Currency: r.Total.Currency, Total: r.Total.Amount}
	for i, l := range r.Lines {
		ml := MenuLine{MenuItemID: l.MenuItemID, Name: l.Name, Quantity: l.Quantity, Available: l.Available, ReasonCode: l.ReasonCode, Reason: l.Reason}
		if l.CurrentPrice != nil {
			ml.UnitPrice = l.CurrentPrice.Amount
			if out.Currency == "" {
				out.Currency = l.CurrentPrice.Currency
			}
		}
		if l.LineTotal != nil {
			ml.LineTotal = l.LineTotal.Amount
		}
		if l.Modifiers != nil {
			ml.Modifiers = make([]domain.LineModifier, len(*l.Modifiers))
			for j, m := range *l.Modifiers {
				ml.Modifiers[j] = domain.LineModifier{ID: m.ID, Name: m.Name, Price: m.Price.Amount}
			}
		}
		// Строки приходят в порядке запроса; сверяем, чтобы чужой ответ не подменил состав.
		if ml.MenuItemID != lines[i].MenuItemID || ml.Quantity != lines[i].Quantity {
			return MenuResult{}, fmt.Errorf("%w: menu: line %d does not match request", ErrUnavailable, i)
		}
		out.Lines = append(out.Lines, ml)
	}
	return out, nil
}

// RestaurantInfo — нужное orders из карточки ресторана.
type RestaurantInfo struct {
	ID              string
	Timezone        string
	DeliveryEnabled bool
	OpenNow         bool
	Schedule        *restaurantschedule.Schedule
	// S7: точка ресторана и радиус доставки (для проверки адреса клиента). HasLocation=false — координат нет.
	Lat, Lon        float64
	HasLocation     bool
	DeliveryRadiusM int
}

// Restaurant — клиент restaurant-service.
type Restaurant struct {
	BaseURL string
	HTTP    Doer
}

// Get вызывает GET /restaurants/{id}.
func (c *Restaurant) Get(ctx context.Context, id string) (RestaurantInfo, error) {
	u := strings.TrimRight(c.BaseURL, "/") + "/restaurants/" + url.PathEscape(id)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return RestaurantInfo{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return RestaurantInfo{}, fmt.Errorf("%w: restaurant: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return RestaurantInfo{}, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return RestaurantInfo{}, fmt.Errorf("%w: restaurant: status %d", ErrUnavailable, resp.StatusCode)
	}
	var r struct {
		ID              string `json:"id"`
		Timezone        string `json:"timezone"`
		DeliveryEnabled bool   `json:"deliveryEnabled"`
		OpenNow         bool   `json:"openNow"`
		Location        *struct {
			Lat float64 `json:"lat"`
			Lon float64 `json:"lon"`
		} `json:"location"`
		DeliveryRadiusMeters int                 `json:"deliveryRadiusMeters"`
		WorkingHours         []workingHours      `json:"workingHours"`
		ScheduleExceptions   []scheduleException `json:"scheduleExceptions"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r); err != nil {
		return RestaurantInfo{}, fmt.Errorf("%w: restaurant: decode: %v", ErrUnavailable, err)
	}
	info := RestaurantInfo{ID: r.ID, Timezone: r.Timezone, DeliveryEnabled: r.DeliveryEnabled, OpenNow: r.OpenNow, DeliveryRadiusM: r.DeliveryRadiusMeters}
	if r.Location != nil {
		info.Lat, info.Lon, info.HasLocation = r.Location.Lat, r.Location.Lon, true
	}
	if r.WorkingHours != nil && r.Timezone != "" {
		info.Schedule, err = parseSchedule(r.Timezone, r.WorkingHours, r.ScheduleExceptions)
		if err != nil {
			return RestaurantInfo{}, fmt.Errorf("%w: restaurant: invalid schedule: %v", ErrUnavailable, err)
		}
	}
	return info, nil
}

type scheduleInterval struct {
	OpensAt  string `json:"opensAt"`
	ClosesAt string `json:"closesAt"`
}

func (i scheduleInterval) parse() (restaurantschedule.Interval, error) {
	opens, err := restaurantschedule.ParseClock(i.OpensAt, false)
	if err != nil {
		return restaurantschedule.Interval{}, err
	}
	closes, err := restaurantschedule.ParseClock(i.ClosesAt, true)
	return restaurantschedule.Interval{Opens: opens, Closes: closes}, err
}

type workingHours struct {
	DayOfWeek int `json:"dayOfWeek"`
	scheduleInterval
}

type scheduleException struct {
	Date   string `json:"date"`
	Closed bool   `json:"closed"`
	scheduleInterval
}

func parseSchedule(timezone string, hours []workingHours, exceptions []scheduleException) (*restaurantschedule.Schedule, error) {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return nil, err
	}
	schedule := &restaurantschedule.Schedule{Location: location}
	for _, h := range hours {
		if h.DayOfWeek < 1 || h.DayOfWeek > 7 {
			return nil, fmt.Errorf("invalid weekday %d", h.DayOfWeek)
		}
		interval, err := h.parse()
		if err != nil {
			return nil, err
		}
		schedule.Hours = append(schedule.Hours, restaurantschedule.WorkingHours{DayOfWeek: h.DayOfWeek, Interval: interval})
	}
	for _, e := range exceptions {
		if _, err := time.Parse(time.DateOnly, e.Date); err != nil {
			return nil, err
		}
		exception := restaurantschedule.Exception{Date: e.Date, Closed: e.Closed}
		if !e.Closed {
			exception.Interval, err = e.parse()
			if err != nil {
				return nil, err
			}
		}
		schedule.Exceptions = append(schedule.Exceptions, exception)
	}
	return schedule, nil
}

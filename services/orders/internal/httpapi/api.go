// Package httpapi — HTTP-слой orders-service (contracts/openapi/orders.yaml).
package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pavelgr1408/food-platform/pkg/authclient"
	"github.com/pavelgr1408/food-platform/pkg/guestaccess"
	"github.com/pavelgr1408/food-platform/pkg/httpx"
	"github.com/pavelgr1408/food-platform/pkg/idempotency"
	"github.com/pavelgr1408/food-platform/pkg/metrics"
	"github.com/pavelgr1408/food-platform/services/orders/internal/domain"
	"github.com/pavelgr1408/food-platform/services/orders/internal/service"
)

// Orders — сценарии, нужные HTTP-слою (реализация — service.Service).
type Orders interface {
	CreateCart(ctx context.Context, userID string, in service.CreateCartInput) (service.CartView, error)
	GetCart(ctx context.Context, userID, id string) (service.CartView, error)
	GetCartEta(ctx context.Context, userID, id string) (service.CartEta, error)
	UpdateCartItems(ctx context.Context, userID, id string, items []service.ItemInput) (service.CartView, error)
	SetFulfillment(ctx context.Context, userID, id string, in service.FulfillmentInput) (service.CartView, error)
	CreateOrder(ctx context.Context, userID string, in service.CreateOrderInput, commit service.CommitFunc) (domain.Order, error)
	GetOrder(ctx context.Context, userID, id string) (domain.Order, error)
	ListOrders(ctx context.Context, userID string, in service.ListOrdersInput) (service.OrderPage, error)
	GetEta(ctx context.Context, userID, id string) (service.Eta, error)
	ChoosePickup(ctx context.Context, userID, id string) (domain.Order, error)
	SetPickupSlot(ctx context.Context, userID, id string, from, to time.Time) (domain.Order, error)
	// Персонал (S6).
	SearchOrder(ctx context.Context, a service.Actor, number string) (domain.Order, error)
	ListRestaurantOrders(ctx context.Context, a service.Actor, in service.QueueInput) (service.OrderPage, error)
	IssueOrder(ctx context.Context, a service.Actor, id string) (domain.Order, error)
	CancelOrder(ctx context.Context, a service.Actor, id, reason string) (domain.Order, error)
	GuestKeyExpiry(ctx context.Context, id, key string) (time.Time, error)
	IssueGuestRecovery(ctx context.Context, a service.Actor, id string) (string, time.Time, error)
	RedeemGuestRecovery(ctx context.Context, id, code string) (string, time.Time, error)
}

// Deps — зависимости HTTP-слоя.
type Deps struct {
	Log                *slog.Logger
	Metrics            *metrics.Registry
	Auth               authclient.Authenticator
	Checks             []httpx.Check
	Idempotency        *idempotency.Store // nil в unit-тестах: тогда Idempotency-Key не обеспечивается
	Orders             Orders
	SecureGuestCookies bool
}

type handlers struct {
	log                *slog.Logger
	svc                Orders
	secureGuestCookies bool
}

// New собирает маршруты и стандартную цепочку middleware.
func New(d Deps) http.Handler {
	h := &handlers{log: d.Log, svc: d.Orders, secureGuestCookies: d.SecureGuestCookies}
	mux := http.NewServeMux()
	httpx.RegisterHealth(mux, d.Checks...)
	mux.Handle("GET /metrics", d.Metrics.Handler())

	mux.HandleFunc("POST /carts", h.createCart)
	mux.HandleFunc("GET /carts/{cartId}", h.getCart)
	mux.HandleFunc("GET /carts/{cartId}/eta", h.getCartEta)
	mux.HandleFunc("PUT /carts/{cartId}/items", h.updateItems)
	mux.HandleFunc("PUT /carts/{cartId}/fulfillment", h.setFulfillment)

	var create http.Handler = http.HandlerFunc(h.createOrder)
	if d.Idempotency != nil {
		create = d.Idempotency.Middleware(idempotency.Options{
			Required: true,
			Log:      d.Log,
			// ключ принадлежит пользователю; ключи гостей различаются телом (cartId — неугадываемый UUID)
			Scope:    func(r *http.Request) string { return authclient.FromContext(r.Context()).UserID },
			OnReplay: h.replayGuestCookie,
		})(create)
	}
	mux.Handle("POST /orders", create)
	// История заказов (долг №80): нужен вошедший пользователь (гость → 401); роль не важна, виден только свой список.
	mux.Handle("GET /orders", requireUser(http.HandlerFunc(h.listOrders)))
	mux.HandleFunc("GET /orders/{orderId}", h.getOrder)
	mux.HandleFunc("GET /orders/{orderId}/eta", h.getEta)
	mux.HandleFunc("PUT /orders/{orderId}/fulfillment", h.setOrderFulfillment)
	mux.HandleFunc("PUT /orders/{orderId}/pickup-slot", h.setPickupSlot)

	// Персонал (S6): роль проверяется здесь (гость → 401, CUSTOMER → 403), привязка к ресторану — в сервисе (чужой → 404).
	staff := authclient.RequireRole(authclient.RoleStaff, authclient.RoleFranchiseOwner, authclient.RoleHQStaff)
	mux.Handle("GET /orders/queue", staff(http.HandlerFunc(h.listRestaurantOrders)))
	mux.Handle("GET /orders/search", staff(http.HandlerFunc(h.searchOrder)))
	mux.Handle("POST /orders/{orderId}/issuance", staff(http.HandlerFunc(h.issueOrder)))
	mux.Handle("POST /orders/{orderId}/cancellation", staff(http.HandlerFunc(h.cancelOrder)))
	mux.Handle("POST /orders/{orderId}/guest-recovery", staff(http.HandlerFunc(h.issueGuestRecovery)))
	mux.HandleFunc("POST /orders/{orderId}/guest-access", h.redeemGuestRecovery)
	mux.HandleFunc("DELETE /orders/guest-access", h.clearGuestCookies)
	mux.HandleFunc("GET /internal/orders/{orderId}/guest-access", h.verifyGuestCookie)

	return httpx.Chain(httpx.TrackRoute(mux),
		httpx.RequestContext(), httpx.Recover(d.Log), httpx.AccessLog(d.Log),
		d.Metrics.Middleware(), authclient.Middleware(d.Auth))
}

// requireUser пропускает любого аутентифицированного субъекта (роль не проверяется); гость → 401.
func requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := authclient.FromContext(r.Context()); p.Guest || p.UserID == "" {
			httpx.WriteProblem(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func userID(r *http.Request) string { return authclient.FromContext(r.Context()).UserID }

// actor строит субъекта операций персонала из Principal запроса.
func actor(r *http.Request) service.Actor {
	p := authclient.FromContext(r.Context())
	return service.Actor{
		UserID:      p.UserID,
		Staff:       p.HasRole(authclient.RoleStaff, authclient.RoleFranchiseOwner, authclient.RoleHQStaff),
		HQ:          p.HasRole(authclient.RoleHQStaff),
		Restaurants: p.Restaurants,
	}
}

// outOfZoneProblem — Problem с расширениями ADDRESS_OUT_OF_ZONE (orders.yaml: OutOfZoneProblem).
type outOfZoneProblem struct {
	httpx.Problem
	DistanceMeters int    `json:"distanceMeters"`
	RadiusMeters   int    `json:"radiusMeters"`
	Hint           string `json:"hint"`
}

// unavailableProblem — Problem с расширением unavailableItems (orders.yaml: UnavailableItemsProblem).
type unavailableProblem struct {
	httpx.Problem
	UnavailableItems []unavailableDTO `json:"unavailableItems"`
}

func (h *handlers) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ue *service.ItemsUnavailableError
	if errors.As(err, &ue) {
		p := unavailableProblem{
			Problem: httpx.Problem{Type: "about:blank", Title: http.StatusText(http.StatusConflict), Status: http.StatusConflict,
				Detail: "some items are unavailable; the cart keeps only available lines", Instance: r.URL.Path, Code: "ITEMS_UNAVAILABLE"},
			UnavailableItems: make([]unavailableDTO, 0, len(ue.Items)),
		}
		for _, u := range ue.Items {
			p.UnavailableItems = append(p.UnavailableItems, unavailableDTO{u.MenuItemID, u.ReasonCode, u.Reason})
		}
		w.Header().Set("Content-Type", httpx.ContentTypeProblem)
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(p)
		return
	}
	var oz *service.OutOfZoneError
	if errors.As(err, &oz) {
		p := outOfZoneProblem{
			Problem: httpx.Problem{Type: "about:blank", Title: http.StatusText(http.StatusUnprocessableEntity), Status: http.StatusUnprocessableEntity,
				Detail: oz.Error(), Instance: r.URL.Path, Code: "ADDRESS_OUT_OF_ZONE"},
			DistanceMeters: oz.DistanceM, RadiusMeters: oz.RadiusM, Hint: "pickup",
		}
		w.Header().Set("Content-Type", httpx.ContentTypeProblem)
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(p)
		return
	}
	httpx.HandleError(w, r, h.log, err)
}

func (h *handlers) createCart(w http.ResponseWriter, r *http.Request) {
	var req cartCreateRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	v, err := h.svc.CreateCart(r.Context(), userID(r), service.CreateCartInput{
		RestaurantID: req.RestaurantID, Guest: req.Guest, Contact: req.Contact.domain()})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/carts/"+v.Cart.ID)
	httpx.WriteJSON(w, http.StatusCreated, toCart(v))
}

func (h *handlers) getCart(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.GetCart(r.Context(), userID(r), r.PathValue("cartId"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toCart(v))
}

func (h *handlers) getCartEta(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	eta, err := h.svc.GetCartEta(r.Context(), userID(r), r.PathValue("cartId"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, cartEtaDTO{EstimateMinutes: eta.EstimateMinutes, Approximate: eta.Approximate})
}

func (h *handlers) updateItems(w http.ResponseWriter, r *http.Request) {
	var req cartItemsUpdate
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.Items == nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "INVALID_PARAMETER", "items is required")
		return
	}
	items := make([]service.ItemInput, len(req.Items))
	for i, it := range req.Items {
		items[i] = service.ItemInput(it)
	}
	v, err := h.svc.UpdateCartItems(r.Context(), userID(r), r.PathValue("cartId"), items)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toCart(v))
}

func (h *handlers) setFulfillment(w http.ResponseWriter, r *http.Request) {
	var req fulfillmentRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	in := service.FulfillmentInput{Type: domain.FulfillmentType(req.Type)}
	if a := req.Address; a != nil {
		in.Address.Raw = a.Raw
		if l := a.Location; l != nil {
			if l.Lat == nil || l.Lon == nil {
				httpx.WriteProblem(w, r, http.StatusBadRequest, "INVALID_PARAMETER", "address.location needs both lat and lon")
				return
			}
			in.Address.Lat, in.Address.Lon = l.Lat, l.Lon
		}
	}
	v, err := h.svc.SetFulfillment(r.Context(), userID(r), r.PathValue("cartId"), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toCart(v))
}

func (h *handlers) createOrder(w http.ResponseWriter, r *http.Request) {
	var req orderCreateRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	var expected *service.Money
	if e := req.ExpectedTotal; e != nil {
		if e.Amount == nil || *e.Amount < 0 || len(e.Currency) != 3 {
			httpx.WriteProblem(w, r, http.StatusBadRequest, "INVALID_PARAMETER", "expectedTotal needs a non-negative integer amount (kopecks) and a 3-letter currency")
			return
		}
		expected = &service.Money{Amount: *e.Amount, Currency: e.Currency}
	}
	var body bytes.Buffer
	guestKey := req.GuestAccessKey
	if guestKey == "" {
		guestKey = guestaccess.NewKey()
	}
	hash, validKey := guestaccess.Hash(guestKey)
	if !validKey {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "INVALID_PARAMETER", "guestAccessKey must be 32 bytes encoded as base64url")
		return
	}
	claim := idempotency.ClaimFrom(r.Context())
	o, err := h.svc.CreateOrder(r.Context(), userID(r), service.CreateOrderInput{
		CartID: req.CartID, PaymentMethod: domain.PaymentMethod(req.PaymentMethod),
		Contact: req.Contact.domain(), Channel: req.Channel, ExpectedTotal: expected, Actor: actor(r), GuestKeyHash: hash,
	}, func(ctx context.Context, tx pgx.Tx, o domain.Order) error {
		// Внутри транзакции заказа: ответ сохраняется под ключом атомарно с заказом.
		if err := json.NewEncoder(&body).Encode(toCustomerOrder(o)); err != nil {
			return err
		}
		if claim == nil {
			return nil
		}
		return claim.CompleteTx(ctx, tx, idempotency.Record{Status: http.StatusCreated, Body: body.Bytes(),
			Headers: map[string]string{"Content-Type": "application/json", "Location": "/orders/" + o.ID}})
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Location", "/orders/"+o.ID)
	if o.OwnerUserID == "" && o.Channel != domain.ChannelStaffFax {
		guestaccess.SetCookie(w, o.ID, guestKey, o.CreatedAt.Add(guestaccess.Lifetime), h.secureGuestCookies)
	}
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(body.Bytes())
}

func (h *handlers) getOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("orderId")
	o, err := h.svc.GetOrder(guestaccess.WithCookie(r, id), userID(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, toCustomerOrder(o))
}

func (h *handlers) listOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	in := service.ListOrdersInput{Statuses: q["status"]}
	for _, p := range []struct {
		name string
		dst  **int
	}{{"limit", &in.Limit}, {"offset", &in.Offset}} {
		raw := q.Get(p.name)
		if raw == "" && !q.Has(p.name) {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			h.fail(w, r, httpx.NewError(http.StatusBadRequest, "INVALID_PARAMETER", p.name+" must be an integer"))
			return
		}
		*p.dst = &n
	}
	page, err := h.svc.ListOrders(r.Context(), userID(r), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toOrderPage(page))
}

func (h *handlers) listRestaurantOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	in := service.QueueInput{RestaurantID: q.Get("restaurantId"), Statuses: q["status"],
		Fulfillment: q.Get("fulfillment"), Sort: q.Get("sort")}
	for _, p := range []struct {
		name string
		dst  **int
	}{{"limit", &in.Limit}, {"offset", &in.Offset}} {
		raw := q.Get(p.name)
		if raw == "" && !q.Has(p.name) {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			h.fail(w, r, httpx.NewError(http.StatusBadRequest, "INVALID_PARAMETER", p.name+" must be an integer"))
			return
		}
		*p.dst = &n
	}
	page, err := h.svc.ListRestaurantOrders(r.Context(), actor(r), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toStaffOrderPage(page))
}

func (h *handlers) getEta(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("orderId")
	e, err := h.svc.GetEta(guestaccess.WithCookie(r, id), userID(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, etaDTO{ReadyAt: e.ReadyAt.UTC(), DeliveryAt: e.DeliveryAt, EstimateMinutes: e.EstimateMinutes, Approximate: e.Approximate})
}

func (h *handlers) setOrderFulfillment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type domain.FulfillmentType `json:"type"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.Type != domain.FulfillmentPickup {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "INVALID_PARAMETER", "type must be pickup")
		return
	}
	id := r.PathValue("orderId")
	o, err := h.svc.ChoosePickup(guestaccess.WithCookie(r, id), userID(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toCustomerOrder(o))
}

func (h *handlers) setPickupSlot(w http.ResponseWriter, r *http.Request) {
	var req pickupSlotRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	if req.From == nil || req.To == nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "INVALID_PARAMETER", "from and to are required")
		return
	}
	id := r.PathValue("orderId")
	o, err := h.svc.SetPickupSlot(guestaccess.WithCookie(r, id), userID(r), id, *req.From, *req.To)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toCustomerOrder(o))
}

func (h *handlers) searchOrder(w http.ResponseWriter, r *http.Request) {
	o, err := h.svc.SearchOrder(r.Context(), actor(r), r.URL.Query().Get("number"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toStaffOrder(o))
}

func (h *handlers) issueOrder(w http.ResponseWriter, r *http.Request) {
	o, err := h.svc.IssueOrder(r.Context(), actor(r), r.PathValue("orderId"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toOrder(o))
}

func (h *handlers) cancelOrder(w http.ResponseWriter, r *http.Request) {
	var req cancelRequest
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	o, err := h.svc.CancelOrder(r.Context(), actor(r), r.PathValue("orderId"), req.Reason)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toOrder(o))
}

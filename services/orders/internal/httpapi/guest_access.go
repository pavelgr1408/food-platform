package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/guestaccess"
	"github.com/pavelgr1408/food-platform/pkg/httpx"
	"github.com/pavelgr1408/food-platform/pkg/idempotency"
)

func (h *handlers) replayGuestCookie(w http.ResponseWriter, r *http.Request, rec idempotency.Record) bool {
	if rec.Status != http.StatusCreated {
		return true
	}
	var req orderCreateRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	id := strings.TrimPrefix(rec.Headers["Location"], "/orders/")
	ctx := guestaccess.WithCookie(r, id)
	if req.GuestAccessKey != "" {
		ctx = guestaccess.WithKey(ctx, req.GuestAccessKey)
	}
	order, err := h.svc.GetOrder(ctx, userID(r), id)
	if err != nil {
		w.Header().Del("Location")
		h.fail(w, r, err)
		return false
	}
	if order.OwnerUserID != "" || req.GuestAccessKey == "" {
		return true
	}
	until, err := h.svc.GuestKeyExpiry(ctx, id, req.GuestAccessKey)
	if err == nil {
		guestaccess.SetCookie(w, id, req.GuestAccessKey, until, h.secureGuestCookies)
	}
	return true
}

func (h *handlers) issueGuestRecovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	code, until, err := h.svc.IssueGuestRecovery(r.Context(), actor(r), r.PathValue("orderId"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, struct {
		Code      string    `json:"code"`
		ExpiresAt time.Time `json:"expiresAt"`
	}{code, until})
}

func (h *handlers) redeemGuestRecovery(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var req struct {
		Code string `json:"code"`
	}
	if !httpx.DecodeJSON(w, r, &req) {
		return
	}
	id := r.PathValue("orderId")
	key, until, err := h.svc.RedeemGuestRecovery(r.Context(), id, req.Code)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	guestaccess.SetCookie(w, id, key, until, h.secureGuestCookies)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) clearGuestCookies(w http.ResponseWriter, r *http.Request) {
	guestaccess.ClearCookies(w, r, h.secureGuestCookies)
	w.WriteHeader(http.StatusNoContent)
}

func (h *handlers) verifyGuestCookie(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("orderId")
	ctx := guestaccess.WithCookie(r, id)
	if _, err := h.svc.GuestKeyExpiry(ctx, id, guestaccess.Key(ctx)); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

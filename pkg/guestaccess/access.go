// Package guestaccess передаёт ограниченный ключ доступа к гостевому заказу.
package guestaccess

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pavelgr1408/food-platform/pkg/httpx"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	cookiePrefix = "fp_guest_"
	Lifetime     = 7 * 24 * time.Hour
	RecoveryTTL  = 15 * time.Minute
)

var ErrDenied = errors.New("guest order access denied")

func NewKey() string {
	var value [32]byte
	rand.Read(value[:])
	return base64.RawURLEncoding.EncodeToString(value[:])
}

func Hash(key string) ([]byte, bool) {
	if len(key) != 43 {
		return nil, false
	}
	value, err := base64.RawURLEncoding.Strict().DecodeString(key)
	if err != nil || len(value) != 32 {
		return nil, false
	}
	digest := sha256.Sum256(value)
	return digest[:], true
}

func SetCookie(w http.ResponseWriter, orderID, key string, until time.Time, secure bool) {
	w.Header().Set("Cache-Control", "no-store")
	http.SetCookie(w, &http.Cookie{Name: cookiePrefix + orderID, Value: key, Path: "/",
		HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, Expires: until})
}

func ClearCookies(w http.ResponseWriter, r *http.Request, secure bool) {
	for _, cookie := range r.Cookies() {
		id, found := strings.CutPrefix(cookie.Name, cookiePrefix)
		if !found {
			continue
		}
		if _, err := uuid.Parse(id); err == nil {
			http.SetCookie(w, &http.Cookie{Name: cookie.Name, Path: "/", MaxAge: -1,
				HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode})
		}
	}
	w.Header().Set("Cache-Control", "no-store")
}

type contextKey struct{}

func WithCookie(r *http.Request, orderID string) context.Context {
	cookie, err := r.Cookie(cookiePrefix + orderID)
	if err != nil {
		return r.Context()
	}
	return WithKey(r.Context(), cookie.Value)
}

func WithKey(ctx context.Context, key string) context.Context {
	return context.WithValue(ctx, contextKey{}, key)
}

func Key(ctx context.Context) string {
	key, _ := ctx.Value(contextKey{}).(string)
	return key
}

// Verify запрашивает актуальное решение orders. Ответы не кэшируются: это сохраняет немедленный отзыв.
type Verify func(ctx context.Context, orderID string) error

func NewVerifier(baseURL string, registerer ...prometheus.Registerer) Verify {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	if len(registerer) > 0 {
		client.Transport = httpx.ObserveTransport(transport, registerer[0], "orders-guest-access")
	}
	return func(ctx context.Context, orderID string) error {
		key := Key(ctx)
		if _, ok := Hash(key); !ok {
			return ErrDenied
		}
		if _, err := uuid.Parse(orderID); err != nil {
			return ErrDenied
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet,
			strings.TrimRight(baseURL, "/")+"/internal/orders/"+orderID+"/guest-access", nil)
		if err != nil {
			return err
		}
		req.AddCookie(&http.Cookie{Name: cookiePrefix + orderID, Value: key})
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusNoContent:
			return nil
		case http.StatusNotFound:
			return ErrDenied
		default:
			return fmt.Errorf("guest access verifier returned HTTP %d", resp.StatusCode)
		}
	}
}

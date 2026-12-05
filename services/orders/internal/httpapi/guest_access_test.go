package httpapi_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/authclient"
	"github.com/pavelgr1408/food-platform/pkg/guestaccess"
	"github.com/pavelgr1408/food-platform/pkg/idempotency"
	"github.com/pavelgr1408/food-platform/pkg/metrics"
	"github.com/pavelgr1408/food-platform/services/orders/internal/domain"
	"github.com/pavelgr1408/food-platform/services/orders/internal/httpapi"
	"github.com/pavelgr1408/food-platform/services/orders/internal/service"
	"github.com/pavelgr1408/food-platform/services/orders/internal/testkit"
)

func TestGuestOrderKeyLifecycle(t *testing.T) {
	pool := testkit.Pool(t)
	log := testkit.Log()
	clock := testkit.NewClock()
	svc := service.New(service.Deps{Pool: pool, Menu: testkit.NewMenu(), Restaurants: testkit.NewRestaurants(), Log: log,
		Clock: clock.Now, Config: service.Config{RequireGuestAccess: true}})
	h := httpapi.New(httpapi.Deps{Log: log, Metrics: metrics.New("orders"), Auth: authclient.DevAuthenticator{},
		Idempotency: idempotency.NewStore(pool), Orders: svc, SecureGuestCookies: true})
	call := func(method, path, body string, headers map[string]string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: got status %d, want %d", method, path, rec.Code, want)
		}
		return rec
	}
	ctx := t.Context()
	cart, err := svc.CreateCart(ctx, "", service.CreateCartInput{
		Guest: true, RestaurantID: testkit.Restaurant1, Contact: domain.Contact{Phone: "+79990000001"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateCartItems(ctx, "", cart.Cart.ID, []service.ItemInput{{MenuItemID: testkit.Burger, Quantity: 1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetFulfillment(ctx, "", cart.Cart.ID, service.FulfillmentInput{Type: domain.FulfillmentPickup}); err != nil {
		t.Fatal(err)
	}
	originalKey := guestaccess.NewKey()
	createBody := `{"cartId":"` + cart.Cart.ID + `","paymentMethod":"pos","guestAccessKey":"` + originalKey + `"}`
	idem := map[string]string{idempotency.Header: "guest-lifecycle-fixture"}
	created := call(http.MethodPost, "/orders", createBody, idem, nil, 201)
	path := created.Header().Get("Location")
	id := strings.TrimPrefix(path, "/orders/")
	original := guestTestCookie(t, created, originalKey, clock.Now().Add(guestaccess.Lifetime))
	if strings.Contains(created.Body.String(), originalKey) {
		t.Fatal("access key returned in the order body")
	}
	call(http.MethodGet, path, "", nil, nil, 404)
	call(http.MethodGet, path, "", nil, original, 200)
	call(http.MethodGet, "/internal"+path+"/guest-access", "", nil, original, 204)
	verifierServer := httptest.NewServer(h)
	t.Cleanup(verifierServer.Close)
	verifier := guestaccess.NewVerifier(verifierServer.URL)
	checkKey := func(cookie *http.Cookie) error {
		return verifier(guestaccess.WithKey(ctx, cookie.Value), id)
	}
	if err := checkKey(original); err != nil {
		t.Fatal(err)
	}
	replay := call(http.MethodPost, "/orders", createBody, idem, nil, 201)
	guestTestCookie(t, replay, originalKey, original.Expires)
	if replay.Header().Get("Idempotent-Replay") != "true" {
		t.Fatal("checkout was not replayed")
	}

	staff := map[string]string{"X-User-Id": "staff-fixture", "X-User-Roles": "STAFF", "X-Restaurant-Ids": testkit.Restaurant1}
	otherStaff := map[string]string{"X-User-Id": "other-staff-fixture", "X-User-Roles": "STAFF", "X-Restaurant-Ids": testkit.Restaurant2}
	call(http.MethodPost, path+"/guest-recovery", "", nil, nil, 401)
	call(http.MethodPost, path+"/guest-recovery", "", otherStaff, nil, 404)
	recovery := func() string {
		t.Helper()
		rec := call(http.MethodPost, path+"/guest-recovery", "", staff, nil, 201)
		code, _ := (resp{Body: rec.Body.Bytes()}).json(t)["code"].(string)
		return `{"code":"` + code + `"}`
	}
	expiredCode := recovery()
	clock.Advance(guestaccess.RecoveryTTL)
	call(http.MethodPost, path+"/guest-access", expiredCode, nil, nil, 404)
	code := recovery()
	redeemed := call(http.MethodPost, path+"/guest-access", code, nil, nil, 204)
	current := guestTestCookie(t, redeemed, "", clock.Now().Add(guestaccess.Lifetime))
	call(http.MethodPost, path+"/guest-access", code, nil, nil, 404)
	call(http.MethodGet, path, "", nil, original, 404)
	if err := checkKey(original); !errors.Is(err, guestaccess.ErrDenied) {
		t.Fatalf("old key accepted by the HTTP verifier: %v", err)
	}
	if err := checkKey(current); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPost, "/orders", createBody, idem, nil, 404)
	call(http.MethodGet, path, "", nil, current, 200)
	call(http.MethodGet, "/internal/orders/"+id+"/guest-access", "", nil, current, 204)

	cleared := call(http.MethodDelete, "/orders/guest-access", "", nil, current, 204)
	if cookies := cleared.Result().Cookies(); len(cookies) != 1 || cookies[0].Name != current.Name || cookies[0].MaxAge >= 0 {
		t.Fatal("browser did not receive an expired cookie")
	}
	clock.Advance(guestaccess.Lifetime)
	call(http.MethodGet, path, "", nil, current, 404)
	call(http.MethodGet, path, "", staff, nil, 200)
}

func guestTestCookie(t *testing.T, rec *httptest.ResponseRecorder, want string, until time.Time) *http.Cookie {
	t.Helper()
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1", len(cookies))
	}
	cookie := cookies[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode ||
		!cookie.Expires.Equal(until) || (want != "" && cookie.Value != want) || cookie.Path != "/" {
		t.Fatal("invalid guest access cookie")
	}
	return cookie
}

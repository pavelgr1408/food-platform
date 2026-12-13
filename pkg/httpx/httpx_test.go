package httpx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/logging"
)

func discard() *slog.Logger { return slog.New(slog.NewJSONHandler(io.Discard, nil)) }

func TestHealthEndpoints(t *testing.T) {
	mux := http.NewServeMux()
	RegisterHealth(mux, Check{"db", func(context.Context) error { return nil }})
	for _, p := range []string{"/health", "/health/"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", p, nil))
		if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"status":"OK"}` {
			t.Fatalf("%s: %d %q", p, rec.Code, rec.Body.String())
		}
	}
	bad := http.NewServeMux()
	RegisterHealth(bad, Check{"db", func(context.Context) error { return errors.New("down") }})
	rec := httptest.NewRecorder()
	bad.ServeHTTP(rec, httptest.NewRequest("GET", "/actuator/health", nil))
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), `"DOWN"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestStandardMiddlewareRecoverAndRequestID(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(logging.Options{Writer: &buf, Level: "debug"})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("x") })
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, r *http.Request) {
		if logging.RequestID(r.Context()) == "" || len(logging.TraceID(r.Context())) != 32 {
			t.Errorf("ctx ids: %q %q", logging.RequestID(r.Context()), logging.TraceID(r.Context()))
		}
		w.WriteHeader(204)
	})
	h := Standard(log)(TrackRoute(mux))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/boom", nil))
	if rec.Code != 500 || rec.Header().Get("Content-Type") != ContentTypeProblem || rec.Header().Get(HeaderRequestID) == "" {
		t.Fatalf("recover: %d %v", rec.Code, rec.Header())
	}
	req := httptest.NewRequest("GET", "/ok", nil)
	req.Header.Set(HeaderRequestID, "abc-1")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 204 || rec.Header().Get(HeaderRequestID) != "abc-1" {
		t.Fatalf("%d", rec.Code)
	}
	if !strings.Contains(buf.String(), `"route":"GET /ok"`) {
		t.Fatalf("access log lacks route: %s", buf.String())
	}
	// небезопасный request id заменяется
	req = httptest.NewRequest("GET", "/ok", nil)
	req.Header.Set(HeaderRequestID, "bad id\r\n")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get(HeaderRequestID); got == "" || strings.ContainsAny(got, " \r\n") {
		t.Fatalf("unsafe id passed: %q", got)
	}
}

func TestDecodeJSON(t *testing.T) {
	type in struct{ A int }
	cases := []struct {
		name, body, ct string
		want           int
	}{
		{"ok", `{"A":1}`, "application/json", 0},
		{"unknown field", `{"A":1,"B":2}`, "application/json", 400},
		{"trailing", `{"A":1}{"A":2}`, "application/json", 400},
		{"bad ct", `{"A":1}`, "text/plain", 415},
		{"garbage", `{`, "application/json", 400},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/", strings.NewReader(c.body))
		req.Header.Set("Content-Type", c.ct)
		var v in
		ok := DecodeJSON(rec, req, &v)
		if (c.want == 0) != ok || (!ok && rec.Code != c.want) {
			t.Errorf("%s: ok=%v code=%d", c.name, ok, rec.Code)
		}
	}
}

func TestHandleError(t *testing.T) {
	rec := httptest.NewRecorder()
	HandleError(rec, httptest.NewRequest("GET", "/x", nil), discard(), NewError(409, "ITEM_UNAVAILABLE", "gone"))
	if rec.Code != 409 || !strings.Contains(rec.Body.String(), `"code":"ITEM_UNAVAILABLE"`) {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	HandleError(rec, httptest.NewRequest("GET", "/x", nil), discard(), errors.New("secret db failure"))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("leak: %s", rec.Body.String())
	}
}

func fastCfg() ClientConfig {
	return ClientConfig{Timeout: time.Second, MaxRetries: 2, BackoffBase: time.Millisecond, BackoffMax: 2 * time.Millisecond, BreakerThreshold: 3, BreakerOpenFor: time.Hour}
}

func TestClientRetriesIdempotent(t *testing.T) {
	var n atomic.Int32
	var gotReqID, gotTP string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReqID, gotTP = r.Header.Get(HeaderRequestID), r.Header.Get("traceparent")
		if n.Add(1) < 2 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	c := NewClient(fastCfg())
	ctx := logging.WithTraceID(logging.WithRequestID(context.Background(), "rid"), strings.Repeat("a", 32))
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	resp, err := c.Do(req)
	if err != nil || resp.StatusCode != 200 || n.Load() != 2 {
		t.Fatalf("err=%v resp=%v calls=%d", err, resp, n.Load())
	}
	resp.Body.Close()
	if gotReqID != "rid" || !strings.HasPrefix(gotTP, "00-"+strings.Repeat("a", 32)+"-") {
		t.Fatalf("propagation: %q %q", gotReqID, gotTP)
	}
}

func TestClientRequiresExplicitPOSTRetryOptIn(t *testing.T) {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if string(b) != "payload" {
			t.Errorf("body lost on retry: %q", b)
		}
		n.Add(1)
		w.WriteHeader(503)
	}))
	defer srv.Close()
	cfg := fastCfg()
	cfg.BreakerThreshold = 100
	cfg.Retryable = func(r *http.Request) bool { return r.Header.Get("Idempotency-Key") == "supported-key" }
	c := NewClient(cfg)
	req, _ := http.NewRequest("POST", srv.URL, strings.NewReader("payload"))
	resp, _ := c.Do(req)
	resp.Body.Close()
	if n.Load() != 1 {
		t.Fatalf("plain POST retried: %d", n.Load())
	}
	n.Store(0)
	req, _ = http.NewRequest("POST", srv.URL, strings.NewReader("payload"))
	req.Header.Set("Idempotency-Key", "supported-key")
	resp, _ = c.Do(req)
	resp.Body.Close()
	if n.Load() != 2 {
		t.Fatalf("opted-in POST calls=%d want 2", n.Load())
	}
}

func TestCircuitBreakerOpensAndRecovers(t *testing.T) {
	var n atomic.Int32
	healthy := atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		if healthy.Load() {
			w.WriteHeader(200)
			return
		}
		w.WriteHeader(500)
	}))
	defer srv.Close()
	cfg := fastCfg()
	cfg.MaxRetries = -1 // без ретраев: считаем попытки точно
	c := NewClient(cfg)
	now := time.Now()
	c.br.now = func() time.Time { return now }
	do := func() error {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		resp, err := c.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		return err
	}
	for i := 0; i < 3; i++ {
		_ = do()
	}
	before := n.Load()
	if err := do(); !errors.Is(err, ErrCircuitOpen) || n.Load() != before {
		t.Fatalf("breaker should short-circuit: err=%v calls %d→%d", err, before, n.Load())
	}
	now = now.Add(2 * time.Hour) // half-open
	healthy.Store(true)
	if err := do(); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if err := do(); err != nil {
		t.Fatalf("closed again: %v", err)
	}
}

func TestRunGracefulShutdown(t *testing.T) {
	srv := NewServer("127.0.0.1:0", http.NewServeMux())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, srv, discard(), time.Second) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown timeout")
	}
}

type ctxProbe struct{}

// Регрессия: middleware, копирующий запрос (r.WithContext), не должен ломать метку маршрута
// во внешних слоях, если mux обёрнут в TrackRoute.
func TestRouteSurvivesRequestCopy(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(logging.Options{Writer: &buf})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /orders/{id}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	copying := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxProbe{}, 1)))
		})
	}
	var seen string
	probe := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { next.ServeHTTP(w, r); seen = RouteOf(r) })
	}
	h := Chain(TrackRoute(mux), RequestContext(), Recover(log), AccessLog(log), probe, copying)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/orders/42", nil))
	if seen != "GET /orders/{id}" || !strings.Contains(buf.String(), `"route":"GET /orders/{id}"`) {
		t.Fatalf("route=%q log=%s", seen, buf.String())
	}
}

func TestBreakerCountsHalfOpenFailureAndIgnoresOldCompletions(t *testing.T) {
	cfg := fastCfg()
	cfg.BreakerThreshold = 1
	cfg.defaults()
	now := time.Now()
	opens := 0
	b := breaker{cfg: cfg, now: func() time.Time { return now }, opened: func(time.Time) { opens++ }}
	first, _ := b.allow()
	stale, _ := b.allow()
	b.record(first, true, false)
	b.record(stale, false, false)
	if _, allowed := b.allow(); allowed || opens != 1 {
		t.Fatal("late success closed a breaker opened by a different request")
	}
	now = now.Add(cfg.BreakerOpenFor)
	probe, allowed := b.allow()
	if !allowed || !probe.probe {
		t.Fatal("expected a half-open probe")
	}
	if _, allowed := b.allow(); allowed {
		t.Fatal("half-open admitted a second probe")
	}
	b.record(probe, true, false)
	if b.state() != "open" || opens != 2 {
		t.Fatalf("state=%s transitions=%d", b.state(), opens)
	}
}

func TestClientIsolatesSaturatedIntegration(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	defer srv.Close()
	cfg := ClientConfig{MaxInFlight: 1}
	a, b := NewClient(cfg), NewClient(cfg)
	request := func(c *Client) (*http.Response, error) {
		req, _ := http.NewRequest("GET", srv.URL, nil)
		return c.Do(req)
	}
	held, err := request(a)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Body.Close()
	if _, err := request(a); !errors.Is(err, ErrUpstreamBusy) {
		t.Fatalf("saturated integration returned %v", err)
	}
	response, err := request(b)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
}

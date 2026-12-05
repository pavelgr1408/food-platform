package mock

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pavelgr1408/food-platform/pkg/kafka"
)

type capture struct {
	mu  sync.Mutex
	got []kafka.Event
}

func (c *capture) Publish(_ context.Context, evs ...kafka.Event) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, evs...)
	return nil
}

func (c *capture) topic(t string) []kafka.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []kafka.Event
	for _, e := range c.got {
		if e.Topic == t {
			out = append(out, e)
		}
	}
	return out
}

type dishSnap struct {
	OrderID string `json:"orderId"`
	Dishes  []struct {
		DishID string `json:"dishId"`
		Status string `json:"status"`
	} `json:"dishes"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (d dishSnap) statuses() string {
	var b []string
	for _, x := range d.Dishes {
		b = append(b, x.Status)
	}
	return strings.Join(b, ",")
}

func (c *capture) snaps(t *testing.T, orderID string) []dishSnap {
	var out []dishSnap
	for _, e := range c.topic(topicDishStatus) {
		var s dishSnap
		if err := json.Unmarshal(e.Payload, &s); err != nil {
			t.Fatal(err)
		}
		if s.OrderID == orderID {
			out = append(out, s)
		}
	}
	return out
}

func newProd(t *testing.T, queue, cook, stagger, stateFile string) (*productionMock, *capture, *http.ServeMux, func()) {
	t.Helper()
	t.Setenv("MOCK_PRODUCTION_QUEUE_DELAY", queue)
	t.Setenv("MOCK_PRODUCTION_COOK_TIME", cook)
	t.Setenv("MOCK_PRODUCTION_STAGGER", stagger)
	t.Setenv("MOCK_PRODUCTION_STATE_FILE", stateFile)
	ctx, cancel := context.WithCancel(context.Background())
	env := NewEnv(slog.New(slog.NewTextHandler(io.Discard, nil)), nil, time.Millisecond)
	m := &productionMock{}
	mux := http.NewServeMux()
	m.Register(mux, env)
	cap := &capture{}
	stop := func() { cancel(); env.Wait() }
	t.Cleanup(stop)
	orders, err := m.store.load()
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.ctx, m.pub = ctx, cap
	m.restoreLocked(orders)
	m.mu.Unlock()
	return m, cap, mux, stop
}

func productionRequest(handler http.Handler, method, target string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(method, target, nil))
	return w
}

func state(orderID, rid, method, pay string, revision int, dishes ...string) []byte {
	items := make([]map[string]any, 0, len(dishes))
	for _, d := range dishes {
		items = append(items, map[string]any{"dishId": d, "quantity": 1})
	}
	b, _ := json.Marshal(map[string]any{"orderId": orderID, "revision": revision, "restaurantId": rid,
		"paymentMethod": method, "paymentStatus": pay, "items": items})
	return b
}

func applyProductionState(t *testing.T, m *productionMock, raw []byte) {
	t.Helper()
	if err := m.onState(raw); err != nil {
		t.Fatal(err)
	}
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout: %s", what)
}

func TestProductionRuleADR10(t *testing.T) {
	m, cap, _, _ := newProd(t, "10ms", "10ms", "0s", "")
	applyProductionState(t, m, state("o-unpaid", "r1", "online", "pending", 1, "d1"))
	applyProductionState(t, m, state("o-courier", "r1", "courier", "pending", 1, "d1"))
	applyProductionState(t, m, state("o-pos", "r1", "restaurant", "pending", 1, "d1"))
	applyProductionState(t, m, state("o-paid", "r1", "online", "paid", 1, "d1"))
	applyProductionState(t, m, []byte(`{"orderId":"o-paid-v1","revision":1,"restaurantId":"r1","paymentStatus":"paid","items":[{"dishId":"d1"}]}`))

	if got := cap.snaps(t, "o-unpaid"); len(got) != 0 {
		t.Fatalf("unpaid online order must not go to production, got %d snapshots", len(got))
	}
	for _, id := range []string{"o-courier", "o-pos", "o-paid", "o-paid-v1"} {
		id := id
		waitUntil(t, id+" ready", func() bool {
			s := cap.snaps(t, id)
			return len(s) > 0 && s[len(s)-1].statuses() == "ready"
		})
	}
	// оплата пришла вторым состоянием (revision 2) — теперь заказ берётся в работу
	applyProductionState(t, m, state("o-unpaid", "r1", "online", "paid", 2, "d1"))
	waitUntil(t, "late paid order", func() bool { return len(cap.snaps(t, "o-unpaid")) > 0 })
}

func TestProductionDedupAndTimeline(t *testing.T) {
	m, cap, _, _ := newProd(t, "20ms", "20ms", "0s", "")
	st := state("o1", "r1", "online", "paid", 1, "d1", "d2", "d1") // дубликат блюда схлопывается
	applyProductionState(t, m, st)
	applyProductionState(t, m, st)
	applyProductionState(t, m, state("o1", "r1", "restaurant", "paid", 2, "d1", "d2"))
	waitUntil(t, "ready", func() bool {
		s := cap.snaps(t, "o1")
		return len(s) > 0 && s[len(s)-1].statuses() == "ready,ready"
	})
	time.Sleep(60 * time.Millisecond)
	s := cap.snaps(t, "o1")
	var seq []string
	for _, x := range s {
		seq = append(seq, x.statuses())
	}
	want := "queued,queued|cooking,cooking|ready,ready"
	if strings.Join(seq, "|") != want {
		t.Fatalf("timeline = %v, want %s", seq, want)
	}
	for i := 1; i < len(s); i++ {
		if s[i].UpdatedAt.Before(s[i-1].UpdatedAt) {
			t.Fatalf("updatedAt went backwards: %v", s)
		}
	}
}

func TestProductionStaggerGivesPartialSnapshots(t *testing.T) {
	m, cap, _, _ := newProd(t, "10ms", "10ms", "40ms", "")
	applyProductionState(t, m, state("o1", "r1", "online", "paid", 1, "a", "b"))
	waitUntil(t, "all ready", func() bool {
		s := cap.snaps(t, "o1")
		return len(s) > 0 && s[len(s)-1].statuses() == "ready,ready"
	})
	var seq []string
	for _, x := range cap.snaps(t, "o1") {
		seq = append(seq, x.statuses())
	}
	if got := strings.Join(seq, "|"); got != "queued,queued|cooking,cooking|ready,cooking|ready,ready" {
		t.Fatalf("timeline = %s", got)
	}
}

func leadMinutes(t *testing.T, cap *capture, rid string) []int {
	var out []int
	for _, e := range cap.topic(topicLeadTime) {
		var p struct {
			RestaurantID    string `json:"restaurantId"`
			LeadTimeMinutes int    `json:"leadTimeMinutes"`
		}
		if err := json.Unmarshal(e.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.RestaurantID == rid {
			out = append(out, p.LeadTimeMinutes)
		}
	}
	return out
}

func TestProductionLeadTimeLoadAndOverride(t *testing.T) {
	m, cap, handler, _ := newProd(t, "50ms", "50ms", "0s", "")
	applyProductionState(t, m, state("o-unpaid", "r1", "online", "pending", 1, "d1"))
	if got := leadMinutes(t, cap, "r1"); len(got) != 1 || got[0] != 15 {
		t.Fatalf("first lead time = %v, want [15]", got)
	}
	applyProductionState(t, m, state("o1", "r1", "online", "paid", 1, "d1"))
	got := leadMinutes(t, cap, "r1")
	if got[len(got)-1] != 17 { // 15 + 1 активный заказ × 2
		t.Fatalf("lead time under load = %v", got)
	}
	waitUntil(t, "load released", func() bool {
		g := leadMinutes(t, cap, "r1")
		return g[len(g)-1] == 15
	})

	resp := productionRequest(handler, http.MethodPost, "/_admin/production/leadtime?restaurantId=r1&minutes=40")
	if resp.Code != 200 {
		t.Fatalf("leadtime override: %d", resp.Code)
	}
	g := leadMinutes(t, cap, "r1")
	if g[len(g)-1] != 40 {
		t.Fatalf("override not published: %v", g)
	}
	for _, bad := range []string{"restaurantId=r1&minutes=-1", "restaurantId=r1&minutes=x", "minutes=5"} {
		resp := productionRequest(handler, http.MethodPost, "/_admin/production/leadtime?"+bad)
		if resp.Code != 400 {
			t.Fatalf("%s → %d, want 400", bad, resp.Code)
		}
	}
	// снять фиксацию
	productionRequest(handler, http.MethodPost, "/_admin/production/leadtime?restaurantId=r1")
	g = leadMinutes(t, cap, "r1")
	if g[len(g)-1] != 15 {
		t.Fatalf("override not cleared: %v", g)
	}
}

func TestProductionResetStopsOldTimers(t *testing.T) {
	file := filepath.Join(t.TempDir(), "production.json")
	m, cap, handler, _ := newProd(t, "1h", "1h", "0s", file)
	applyProductionState(t, m, state("o1", "r1", "online", "paid", 1, "d1"))
	previous := m.orders["o1"]
	resp := productionRequest(handler, http.MethodPost, "/_admin/production/reset")
	if resp.Code != 204 {
		t.Fatalf("reset → %d", resp.Code)
	}
	if stored, err := m.store.load(); err != nil || len(stored) != 0 {
		t.Fatalf("stored orders after reset = %d, err = %v", len(stored), err)
	}
	m.advance(previous, -1, "cooking")
	if s := cap.snaps(t, "o1"); len(s) != 1 {
		t.Fatalf("after reset old timers must be silent, got %d snapshots", len(s))
	}
	resp = productionRequest(handler, http.MethodGet, "/_inspect/production")
	var v map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&v)
	if len(v["orders"].([]any)) != 0 {
		t.Fatalf("orders not cleared: %v", v)
	}
}

func TestProductionAdminValidation(t *testing.T) {
	_, _, handler, _ := newProd(t, "1s", "1s", "0s", "")
	for _, c := range []struct{ path string }{
		{"/_admin/production/mode?queue=maybe"},
		{"/_admin/production/timing?queue=abc"},
		{"/_admin/production/timing?cook=-1s"},
		{"/_admin/production/timing?stagger=48h"},
	} {
		resp := productionRequest(handler, http.MethodPost, c.path)
		if resp.Code != 400 {
			t.Fatalf("%s → %d, want 400", c.path, resp.Code)
		}
	}
	resp := productionRequest(handler, http.MethodPost, "/_admin/production/timing?queue=5ms&cook=7ms")
	if resp.Code != 200 {
		t.Fatalf("timing → %d", resp.Code)
	}
}

func TestProductionIgnoresGarbage(t *testing.T) {
	m, cap, _, _ := newProd(t, "5ms", "5ms", "0s", "")
	applyProductionState(t, m, []byte("not json"))
	applyProductionState(t, m, []byte(`{"orderId":"","restaurantId":"r"}`))
	applyProductionState(t, m, state("o-empty", "r1", "online", "paid", 1))
	applyProductionState(t, m, state("o-no-method", "r1", "", "pending", 1, "d1"))
	time.Sleep(30 * time.Millisecond)
	if n := len(cap.topic(topicDishStatus)); n != 0 {
		t.Fatalf("garbage produced %d dish events", n)
	}
}

type productionPublisherFunc func(context.Context, ...kafka.Event) error

func (f productionPublisherFunc) Publish(ctx context.Context, events ...kafka.Event) error {
	return f(ctx, events...)
}

func TestProductionRestoresProgressAndRetriesSameSnapshot(t *testing.T) {
	file := filepath.Join(t.TempDir(), "production.json")
	m, first, _, stop := newProd(t, "0s", "0s", "1ms", file)
	rejected := make(chan kafka.Event, 1)
	m.mu.Lock()
	m.pub = productionPublisherFunc(func(ctx context.Context, events ...kafka.Event) error {
		event := events[0]
		if event.Topic == topicDishStatus && strings.Contains(string(event.Payload), `"status":"cooking"`) {
			select {
			case rejected <- event:
			default:
			}
			return errors.New("test: broker unavailable")
		}
		return first.Publish(ctx, events...)
	})
	m.mu.Unlock()
	applyProductionState(t, m, state("o1", "r1", "online", "paid", 2, "a", "b"))
	var failed kafka.Event
	select {
	case failed = <-rejected:
	case <-time.After(3 * time.Second):
		t.Fatal("expected the cooking snapshot to fail publication")
	}
	stop()
	if got := first.snaps(t, "o1"); len(got) != 1 || got[0].statuses() != "queued,queued" {
		t.Fatalf("before restart: %v", got)
	}

	restarted, after, _, _ := newProd(t, "1h", "1h", "0s", file)
	applyProductionState(t, restarted, state("o1", "r1", "online", "paid", 2, "a", "b"))
	applyProductionState(t, restarted, state("o1", "r1", "restaurant", "pending", 3, "a", "b"))
	waitUntil(t, "restored order ready", func() bool { return len(after.topic(topicDishStatus)) >= 3 })
	got := after.topic(topicDishStatus)
	if got[0].ID != failed.ID || string(got[0].Payload) != string(failed.Payload) {
		t.Fatal("restart must retry the same event with the same payload")
	}
	snaps := after.snaps(t, "o1")
	if len(snaps) != 3 || snaps[0].statuses() != "cooking,cooking" ||
		snaps[1].statuses() != "ready,cooking" || snaps[2].statuses() != "ready,ready" {
		t.Fatalf("after restart: %v", snaps)
	}
	if !snaps[1].UpdatedAt.After(snaps[0].UpdatedAt) || !snaps[2].UpdatedAt.After(snaps[1].UpdatedAt) {
		t.Fatal("updatedAt must increase after restart")
	}
}

func TestProductionRestoresLastRevisionBeforeAdmission(t *testing.T) {
	file := filepath.Join(t.TempDir(), "production.json")
	m, _, _, stop := newProd(t, "1h", "1h", "0s", file)
	applyProductionState(t, m, state("o1", "r1", "online", "pending", 2, "a"))
	stop()

	restarted, after, _, _ := newProd(t, "1h", "1h", "0s", file)
	applyProductionState(t, restarted, state("o1", "r1", "online", "paid", 1, "a"))
	if got := after.topic(topicDishStatus); len(got) != 0 {
		t.Fatal("older paid revision must not admit an order")
	}
	applyProductionState(t, restarted, state("o1", "r1", "online", "paid", 3, "a"))
	if got := after.snaps(t, "o1"); len(got) != 1 || got[0].statuses() != "queued" {
		t.Fatalf("new paid revision: %v", got)
	}
}

func TestProductionRetriesAdmissionAfterStateWriteFailure(t *testing.T) {
	file := filepath.Join(t.TempDir(), "production.json")
	m, cap, _, _ := newProd(t, "1h", "1h", "0s", file)
	m.store = productionStore(filepath.Join(t.TempDir(), "missing", "production.json"))
	paid := state("o1", "r1", "online", "paid", 1, "a")
	if err := m.onState(paid); err == nil {
		t.Fatal("admission must report a storage failure")
	}
	if len(m.orders) != 0 || len(cap.topic(topicDishStatus)) != 0 {
		t.Fatal("storage failure admitted the order")
	}
	m.store = productionStore(file)
	applyProductionState(t, m, paid)
	if got := cap.snaps(t, "o1"); len(got) != 1 || got[0].statuses() != "queued" {
		t.Fatalf("after retry: %v", got)
	}
}

func TestProductionCancellationBeforeAdmissionSurvivesRestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "production.json")
	m, _, _, stop := newProd(t, "1h", "1h", "0s", file)
	cancel := []byte(`{"orderId":"o1","status":"cancelled"}`)
	if err := m.handleOrderEvent(topicOrdersStatus, cancel); err != nil {
		t.Fatal(err)
	}
	stop()

	restarted, cap, _, _ := newProd(t, "0s", "0s", "0s", file)
	applyProductionState(t, restarted, state("o1", "r1", "online", "paid", 2, "a"))
	if got := cap.topic(topicDishStatus); len(got) != 0 {
		t.Fatal("late paid revision queued an already cancelled order")
	}
}

func TestProductionCancellationAfterAdmissionStopsProgress(t *testing.T) {
	m, cap, _, _ := newProd(t, "1h", "1h", "0s", "")
	applyProductionState(t, m, state("o1", "r1", "restaurant", "pending", 1, "a"))
	order := m.orders["o1"]
	cancel := []byte(`{"orderId":"o1","status":"cancelled"}`)
	for i := 0; i < 2; i++ {
		if err := m.handleOrderEvent(topicOrdersStatus, cancel); err != nil {
			t.Fatal(err)
		}
	}
	m.advance(order, -1, "cooking")
	applyProductionState(t, m, state("o1", "r1", "restaurant", "paid", 2, "a"))
	if got := cap.snaps(t, "o1"); len(got) != 1 || got[0].statuses() != "queued" {
		t.Fatalf("after cancellation: %v", got)
	}
	if got := m.leads["r1"].Active; got != 0 {
		t.Fatalf("active after cancellation = %d, want 0", got)
	}
}

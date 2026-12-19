package mock

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/pavelgr1408/food-platform/pkg/config"
	"github.com/pavelgr1408/food-platform/pkg/kafka"
)

// Мок системы производства (:9092). Внешняя система без REST API: общается с платформой только через Kafka.
//
//	orders.state  ──►  production  ──►  orders.dish.status   (снимок статусов всех блюд заказа)
//	orders.status ──►                 (отмена заказа)
//	                               ──►  production.lead.time  (время приготовления по ресторанам)
//
// Правило ADR-10: для online требуется paid, для courier/restaurant достаточно pending.
// Допуск проверяется по последней ревизии, постановка в очередь дедуплицируется по orderId.
//
// Ход заказа: queued (сразу) → через QUEUE_DELAY все блюда cooking → через COOK_TIME (+ i×STAGGER для i-го
// блюда) блюдо ready. Каждое изменение публикуется снимком всех блюд; updatedAt монотонен.
//
// Время приготовления: BASE_LEAD_MINUTES + PER_ORDER_MINUTES × активные заказы ресторана (currentLoad —
// доля от LOAD_CAPACITY); публикуется при первом заказе ресторана, при смене загрузки и каждые LEAD_INTERVAL.
//
// Env (все необязательны): MOCK_PRODUCTION_QUEUE_DELAY=2s, MOCK_PRODUCTION_COOK_TIME=3s, MOCK_PRODUCTION_STAGGER=0,
// MOCK_PRODUCTION_BASE_LEAD_MINUTES=15, MOCK_PRODUCTION_PER_ORDER_MINUTES=2, MOCK_PRODUCTION_LOAD_CAPACITY=10,
// MOCK_PRODUCTION_LEAD_INTERVAL=10s. MOCK_PRODUCTION_STATE_FILE включает восстановление очереди.
//
// Управление сценарием (Postman/newman):
//
//	POST /_admin/production/mode?queue=on|off            off — «авария очереди» (E3): консьюмер orders.state приостановлен
//	POST /_admin/production/timing?queue=&cook=&stagger= длительности для новых заказов (Go-формат, напр. 500ms)
//	POST /_admin/production/leadtime?restaurantId=&minutes=  зафиксировать время приготовления ресторана
//	                                                         (без minutes — снять фиксацию); публикуется сразу
//	POST /_admin/production/reset                        забыть заказы и настройки (204)
//	GET  /_inspect/production                            режим, тайминги, заказы, время приготовления
type productionMock struct {
	mu  sync.Mutex
	ctx context.Context
	env *Env
	pub kafka.Publisher
	cl  *kgo.Client // консьюмер orders.state и orders.status (nil в unit-тестах)

	cfg     prodTiming
	store   productionStore
	paused  bool
	orders  map[string]*prodOrder
	leads   map[string]*prodLead
	ignored int
	lastAt  map[string]time.Time // монотонность measuredAt по ресторану
}

type prodTiming struct {
	Queue, Cook, Stagger         time.Duration
	BaseLead, PerOrder, Capacity int
	LeadInterval                 time.Duration
}

type prodOrder struct {
	ID, RestaurantID     string
	Revision             int
	Dishes               []prodDish // пусто до допуска на кухню
	StartedAt            time.Time
	Queue, Cook, Stagger time.Duration
	Done                 bool
	Cancelled            bool
	UpdatedAt            time.Time
	Pending              *kafka.Event
}

type prodDish struct {
	ID     string `json:"dishId"`
	Status string `json:"status"`
}

type prodLead struct {
	RestaurantID string
	Active       int
	Override     *int
}

// Топики и типы событий производства.
const (
	topicOrdersState  = "orders.state"
	topicOrdersStatus = "orders.status"
	topicDishStatus   = "orders.dish.status"
	topicLeadTime     = "production.lead.time"
	productionRetry   = time.Second
)

func init() { Register("production", func() Module { return &productionMock{} }) }

func (*productionMock) Name() string        { return "production" }
func (*productionMock) DefaultAddr() string { return ":9092" }

func (m *productionMock) defaultTiming(r *config.Reader) prodTiming {
	return prodTiming{
		Queue:        r.Duration("MOCK_PRODUCTION_QUEUE_DELAY", 2*time.Second),
		Cook:         r.Duration("MOCK_PRODUCTION_COOK_TIME", 3*time.Second),
		Stagger:      r.Duration("MOCK_PRODUCTION_STAGGER", 0),
		BaseLead:     r.Int("MOCK_PRODUCTION_BASE_LEAD_MINUTES", 15),
		PerOrder:     r.Int("MOCK_PRODUCTION_PER_ORDER_MINUTES", 2),
		Capacity:     r.Int("MOCK_PRODUCTION_LOAD_CAPACITY", 10),
		LeadInterval: r.Duration("MOCK_PRODUCTION_LEAD_INTERVAL", 10*time.Second),
	}
}

func (m *productionMock) resetLocked(def prodTiming) {
	m.orders, m.leads, m.lastAt = map[string]*prodOrder{}, map[string]*prodLead{}, map[string]time.Time{}
	m.cfg, m.paused, m.ignored = def, false, 0
}

// Register вешает админ-ручки и инициализирует состояние.
func (m *productionMock) Register(mux *http.ServeMux, env *Env) {
	r := config.FromEnv()
	m.env, m.ctx = env, context.Background()
	def := m.defaultTiming(r)
	m.store = productionStore(r.String("MOCK_PRODUCTION_STATE_FILE", ""))
	if err := r.Err(); err != nil {
		env.Log.Error("production mock: configuration error, defaults used", "error", err)
	}
	m.mu.Lock()
	m.resetLocked(def)
	m.mu.Unlock()

	mux.HandleFunc("POST /_admin/production/mode", func(w http.ResponseWriter, req *http.Request) {
		switch v := req.URL.Query().Get("queue"); v {
		case "on", "off":
			m.mu.Lock()
			m.setPausedLocked(v == "off")
			m.mu.Unlock()
			writeJSON(w, http.StatusOK, map[string]string{"queue": v})
		default:
			http.Error(w, "queue must be on|off", http.StatusBadRequest)
		}
	})
	mux.HandleFunc("POST /_admin/production/timing", func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query()
		m.mu.Lock()
		defer m.mu.Unlock()
		next := m.cfg
		for name, dst := range map[string]*time.Duration{"queue": &next.Queue, "cook": &next.Cook, "stagger": &next.Stagger} {
			if v := q.Get(name); v != "" {
				d, err := time.ParseDuration(v)
				if err != nil || d < 0 || d > time.Hour {
					http.Error(w, name+" must be a duration between 0 and 1h", http.StatusBadRequest)
					return
				}
				*dst = d
			}
		}
		m.cfg = next
		writeJSON(w, http.StatusOK, m.timingView())
	})
	mux.HandleFunc("POST /_admin/production/leadtime", func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query()
		rid := q.Get("restaurantId")
		if rid == "" {
			http.Error(w, "restaurantId is required", http.StatusBadRequest)
			return
		}
		var override *int
		if v := q.Get("minutes"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 1440 {
				http.Error(w, "minutes must be an integer between 0 and 1440", http.StatusBadRequest)
				return
			}
			override = &n
		}
		m.mu.Lock()
		l := m.leadLocked(rid)
		l.Override = override
		minutes := m.publishLeadLocked(rid)
		m.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"restaurantId": rid, "leadTimeMinutes": minutes, "fixed": override != nil})
	})
	mux.HandleFunc("POST /_admin/production/reset", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		if err := m.store.save(nil); err != nil {
			m.mu.Unlock()
			m.env.Log.Error("production mock: reset state failed", "error", err)
			http.Error(w, "could not reset production state", http.StatusInternalServerError)
			return
		}
		m.resetLocked(def)
		m.setPausedLocked(false)
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /_inspect/production", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, m.inspect())
	})
}

func (m *productionMock) timingView() map[string]any {
	return map[string]any{"queue": m.cfg.Queue.String(), "cook": m.cfg.Cook.String(), "stagger": m.cfg.Stagger.String(),
		"baseLeadMinutes": m.cfg.BaseLead, "perOrderMinutes": m.cfg.PerOrder}
}

func (m *productionMock) inspect() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	orders := make([]map[string]any, 0, len(m.orders))
	for _, o := range m.orders {
		if len(o.Dishes) == 0 {
			continue
		}
		ds := make([]map[string]string, 0, len(o.Dishes))
		for _, d := range o.Dishes {
			ds = append(ds, map[string]string{"dishId": d.ID, "status": d.Status})
		}
		orders = append(orders, map[string]any{"orderId": o.ID, "restaurantId": o.RestaurantID, "dishes": ds,
			"startedAt": o.StartedAt, "done": o.Done, "cancelled": o.Cancelled})
	}
	sort.Slice(orders, func(i, j int) bool { return orders[i]["orderId"].(string) < orders[j]["orderId"].(string) })
	leads := make([]map[string]any, 0, len(m.leads))
	for _, l := range m.leads {
		leads = append(leads, map[string]any{"restaurantId": l.RestaurantID, "active": l.Active,
			"leadTimeMinutes": m.leadMinutes(l), "fixed": l.Override != nil})
	}
	sort.Slice(leads, func(i, j int) bool { return leads[i]["restaurantId"].(string) < leads[j]["restaurantId"].(string) })
	mode := "on"
	if m.paused {
		mode = "off"
	}
	return map[string]any{"queue": mode, "timing": m.timingView(), "orders": orders, "leadTimes": leads, "ignoredStates": m.ignored}
}

// Start запускает консьюмер событий заказа и периодическую публикацию времени приготовления.
func (m *productionMock) Start(ctx context.Context, env *Env) error {
	if len(env.Brokers) == 0 {
		return fmt.Errorf("production mock needs KAFKA_BROKERS")
	}
	orders, err := m.store.load()
	if err != nil {
		return err
	}
	prod, err := kafka.NewProducer(env.Brokers, "mock-production")
	if err != nil {
		return err
	}
	if env.Metrics != nil {
		prod.RegisterMetrics(env.Metrics)
	}
	cl, err := kgo.NewClient(kgo.SeedBrokers(env.Brokers...), kgo.ClientID("mock-production"),
		kgo.ConsumerGroup("mock-production"), kgo.ConsumeTopics(topicOrdersState, topicOrdersStatus),
		kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll(),
		kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()))
	if err != nil {
		prod.Close()
		return err
	}
	m.mu.Lock()
	m.ctx, m.pub, m.cl = ctx, prod, cl
	m.restoreLocked(orders)
	m.mu.Unlock()
	env.wg.Add(2)
	go func() {
		defer env.wg.Done()
		defer prod.Close()
		defer cl.CloseAllowingRebalance()
		m.run(ctx, cl)
	}()
	go func() {
		defer env.wg.Done()
		m.runLeadTime(ctx)
	}()
	return nil
}

func (m *productionMock) run(ctx context.Context, cl *kgo.Client) {
	for ctx.Err() == nil {
		f := cl.PollRecords(ctx, 1)
		if f.IsClientClosed() || ctx.Err() != nil {
			return
		}
		f.EachError(func(t string, p int32, err error) {
			m.env.Log.Error("production mock: fetch error", "topic", t, "partition", p, "error", err)
		})
		f.EachRecord(func(r *kgo.Record) {
			for ctx.Err() == nil {
				if err := m.handleOrderEvent(r.Topic, r.Value); err != nil {
					m.env.Log.Error("production mock: save order state failed", "error", err)
					select {
					case <-time.After(productionRetry):
					case <-ctx.Done():
					}
					continue
				}
				if err := cl.CommitRecords(ctx, r); err != nil && ctx.Err() == nil {
					m.env.Log.Error("production mock: commit failed", "error", err)
				}
				break
			}
		})
		cl.AllowRebalance()
	}
}

func (m *productionMock) handleOrderEvent(topic string, raw []byte) error {
	if topic == topicOrdersStatus {
		return m.onOrderStatus(raw)
	}
	return m.onState(raw)
}

func (m *productionMock) onOrderStatus(raw []byte) error {
	var status struct {
		OrderID string `json:"orderId"`
		Status  string `json:"status"`
	}
	if err := json.Unmarshal(raw, &status); err != nil || status.OrderID == "" {
		m.env.Log.Warn("production mock: bad orders.status payload", "error", err)
		return nil
	}
	if status.Status != "cancelled" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := prodOrder{ID: status.OrderID, Cancelled: true}
	previous := m.orders[status.OrderID]
	if previous != nil {
		if previous.Cancelled {
			return nil
		}
		next = *previous
		next.Cancelled, next.Pending = true, nil
	}
	if _, err := m.saveOrderLocked(next); err != nil {
		return err
	}
	if len(next.Dishes) > 0 && !next.Done {
		m.leadLocked(next.RestaurantID).Active--
		m.publishLeadLocked(next.RestaurantID)
	}
	return nil
}

func (m *productionMock) runLeadTime(ctx context.Context) {
	tick := time.NewTicker(m.leadInterval())
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			m.publishAllLeads()
		}
	}
}

func (m *productionMock) leadInterval() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.LeadInterval <= 0 {
		return 10 * time.Second
	}
	return m.cfg.LeadInterval
}

// setPausedLocked приостанавливает или возобновляет чтение orders.state.
func (m *productionMock) setPausedLocked(p bool) {
	m.paused = p
	if m.cl == nil {
		return
	}
	if p {
		m.cl.PauseFetchTopics(topicOrdersState)
	} else {
		m.cl.ResumeFetchTopics(topicOrdersState)
	}
}

type stateIn struct {
	OrderID       string `json:"orderId"`
	Revision      int    `json:"revision"`
	RestaurantID  string `json:"restaurantId"`
	PaymentMethod string `json:"paymentMethod"`
	PaymentStatus string `json:"paymentStatus"`
	Items         []struct {
		DishID string `json:"dishId"`
	} `json:"items"`
}

// eligible — правило ADR-10: производство действует, только если оплачено или предоплаты нет.
func (s stateIn) eligible() bool {
	// В v1 способ оплаты необязателен. Для допуска без него нужен paid.
	return s.PaymentStatus == "paid" ||
		s.PaymentStatus == "pending" && (s.PaymentMethod == "courier" || s.PaymentMethod == "restaurant")
}

// onState возвращает nil только после сохранения обработанной ревизии или пропуска записи.
func (m *productionMock) onState(raw []byte) error {
	var s stateIn
	if err := json.Unmarshal(raw, &s); err != nil || s.OrderID == "" || s.RestaurantID == "" || s.Revision < 1 {
		m.env.Log.Warn("production mock: bad orders.state payload", "error", err)
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := prodOrder{ID: s.OrderID, RestaurantID: s.RestaurantID, Revision: s.Revision}
	if order := m.orders[s.OrderID]; order != nil {
		if order.Cancelled || s.Revision <= order.Revision {
			return nil
		}
		next = *order
		next.Revision = s.Revision
	}
	if len(next.Dishes) > 0 {
		_, err := m.saveOrderLocked(next) // новая ревизия уже поставленного заказа
		return err
	}
	if s.eligible() {
		seen := map[string]bool{}
		for _, it := range s.Items {
			if it.DishID != "" && !seen[it.DishID] {
				seen[it.DishID] = true
				next.Dishes = append(next.Dishes, prodDish{ID: it.DishID, Status: "queued"})
			}
		}
	}
	if len(next.Dishes) == 0 {
		if _, err := m.saveOrderLocked(next); err != nil {
			return err
		}
		// Оценка времени нужна и для ресторана с заказом, ожидающим оплаты.
		if _, known := m.leads[next.RestaurantID]; !known {
			m.publishLeadLocked(next.RestaurantID)
		}
		m.ignored++
		return nil
	}

	next.StartedAt = time.Now().UTC()
	next.Queue, next.Cook, next.Stagger = m.cfg.Queue, m.cfg.Cook, m.cfg.Stagger
	order, err := m.saveSnapshotLocked(next)
	if err != nil {
		return err
	}
	m.leadLocked(order.RestaurantID).Active++
	m.scheduleLocked(order)
	m.publishLeadLocked(order.RestaurantID)
	return nil
}

func (m *productionMock) restoreLocked(orders map[string]*prodOrder) {
	m.orders = orders
	for _, o := range orders {
		if o.Cancelled {
			continue
		}
		lead := m.leadLocked(o.RestaurantID)
		if len(o.Dishes) == 0 {
			continue
		}
		if !o.Done {
			lead.Active++
		}
		m.env.AfterD(m.ctx, 0, func() { m.resume(o) })
	}
}

func (m *productionMock) resume(o *prodOrder) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.orders[o.ID] == o {
		m.scheduleLocked(o)
	}
}

// scheduleLocked продолжает работу после публикации текущего снимка. Повтор использует тот же event-id.
func (m *productionMock) scheduleLocked(o *prodOrder) {
	if m.ctx.Err() != nil || o.Cancelled {
		return
	}
	if o.Pending != nil {
		if !m.publishEventLocked(*o.Pending) {
			m.env.AfterD(m.ctx, productionRetry, func() { m.resume(o) })
			return
		}
		// Файл может содержать уже опубликованный снимок. При рестарте его повтор
		// с тем же event-id безопасен для inbox orders.
		o.Pending = nil
	}
	if o.Done {
		return
	}
	index, status, at := o.nextStep()
	m.env.AfterD(m.ctx, time.Until(at), func() { m.advance(o, index, status) })
}

func (o *prodOrder) nextStep() (int, string, time.Time) {
	cookingAt := o.StartedAt.Add(o.Queue)
	if o.Dishes[0].Status == "queued" {
		return -1, "cooking", cookingAt
	}
	readyAt := cookingAt.Add(o.Cook)
	if o.Stagger != 0 {
		for i, d := range o.Dishes {
			if d.Status == "cooking" {
				return i, "ready", readyAt.Add(time.Duration(i) * o.Stagger)
			}
		}
	}
	return -1, "ready", readyAt
}

// advance применяет только следующий шаг. После reset старый таймер теряет ссылку на заказ.
func (m *productionMock) advance(o *prodOrder, i int, status string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil || o.Cancelled || m.orders[o.ID] != o {
		return
	}
	next := *o
	next.Dishes = slices.Clone(o.Dishes)
	next.Done = status == "ready" && (i < 0 || i == len(o.Dishes)-1)
	for j := range next.Dishes {
		if i < 0 || i == j {
			next.Dishes[j].Status = status
		}
	}
	if _, err := m.saveSnapshotLocked(next); err != nil {
		m.env.Log.Error("production mock: save dish status failed", "error", err)
		m.env.AfterD(m.ctx, productionRetry, func() { m.advance(o, i, status) })
		return
	}
	if o.Done {
		m.leadLocked(o.RestaurantID).Active--
		m.publishLeadLocked(o.RestaurantID)
	}
	m.scheduleLocked(o)
}

// mono возвращает следующее значение measuredAt для ресторана с точностью до микросекунды.
func (m *productionMock) mono(key string) time.Time {
	now := time.Now().UTC().Truncate(time.Microsecond)
	if last, ok := m.lastAt[key]; ok && !now.After(last) {
		now = last.Add(time.Microsecond)
	}
	m.lastAt[key] = now
	return now
}

func (m *productionMock) saveSnapshotLocked(next prodOrder) (*prodOrder, error) {
	at := time.Now().UTC().Truncate(time.Microsecond)
	if !at.After(next.UpdatedAt) {
		at = next.UpdatedAt.Add(time.Microsecond)
	}
	event, err := kafka.NewEvent(m.ctx, topicDishStatus, "orders.dish.status.v1", next.ID, map[string]any{
		"orderId": next.ID, "dishes": next.Dishes, "updatedAt": at})
	if err != nil {
		return nil, err
	}
	next.UpdatedAt, next.Pending = at, &event
	return m.saveOrderLocked(next)
}

func (m *productionMock) leadLocked(rid string) *prodLead {
	l := m.leads[rid]
	if l == nil {
		l = &prodLead{RestaurantID: rid}
		m.leads[rid] = l
	}
	return l
}

func (m *productionMock) leadMinutes(l *prodLead) int {
	if l.Override != nil {
		return *l.Override
	}
	return m.cfg.BaseLead + l.Active*m.cfg.PerOrder
}

// publishLeadLocked публикует текущее время приготовления ресторана и возвращает его.
func (m *productionMock) publishLeadLocked(rid string) int {
	l := m.leadLocked(rid)
	minutes := m.leadMinutes(l)
	load := 0.0
	if m.cfg.Capacity > 0 {
		load = float64(l.Active) / float64(m.cfg.Capacity)
		if load > 1 {
			load = 1
		}
	}
	event, err := kafka.NewEvent(m.ctx, topicLeadTime, "production.lead.time.v1", rid, map[string]any{
		"restaurantId": rid, "currentLoad": load, "leadTimeMinutes": minutes, "measuredAt": m.mono(rid)})
	if err == nil {
		m.publishEventLocked(event)
	}
	return minutes
}

func (m *productionMock) publishAllLeads() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for rid := range m.leads {
		m.publishLeadLocked(rid)
	}
}

func (m *productionMock) publishEventLocked(event kafka.Event) bool {
	if m.pub == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(m.ctx, 5*time.Second)
	defer cancel()
	err := m.pub.Publish(ctx, event)
	if err != nil && m.ctx.Err() == nil {
		m.env.Log.Error("production mock: publish failed", "topic", event.Topic, "key", event.Key, "error", err)
	}
	return err == nil
}

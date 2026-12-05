package service_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kfake"

	"github.com/pavelgr1408/food-platform/pkg/kafka"
	"github.com/pavelgr1408/food-platform/services/orders/internal/domain"
	"github.com/pavelgr1408/food-platform/services/orders/internal/service"
	"github.com/pavelgr1408/food-platform/services/orders/internal/testkit"
	"github.com/pavelgr1408/food-platform/tools/mock-externals/mock"
)

func TestProductionRecoveryThroughKafka(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	broker, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1,
		service.TopicState, service.TopicStatus, service.TopicPaymentStatus, service.TopicDishStatus,
		service.TopicLeadTime, service.TopicPaymentStatus+kafka.DLQSuffix,
		service.TopicDishStatus+kafka.DLQSuffix, service.TopicLeadTime+kafka.DLQSuffix))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(broker.Close)
	brokers := broker.ListenAddrs()
	producer, err := kafka.NewProducer(brokers, "production-recovery-test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(producer.Close)
	for _, consumer := range []struct {
		name    string
		topics  []string
		handler kafka.TxHandler
	}{
		{"orders-service", []string{service.TopicPaymentStatus}, e.svc.HandlePaymentStatus},
		{"orders-service-production", []string{service.TopicDishStatus, service.TopicLeadTime}, e.svc.HandleProduction},
	} {
		startTestOrderConsumer(t, ctx, brokers, e, consumer.name, consumer.topics, consumer.handler)
	}
	relay := kafka.Relay{Pool: e.pool, Pub: producer, Log: testkit.Log()}
	flush := func() {
		t.Helper()
		if _, err := relay.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}
	publish := func(topic, typ, id string, payload any) {
		t.Helper()
		event, err := kafka.NewEvent(ctx, topic, typ, id, payload)
		if err != nil {
			t.Fatal(err)
		}
		if err := producer.Publish(ctx, event); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("MOCK_PRODUCTION_STATE_FILE", filepath.Join(t.TempDir(), "production.json"))
	t.Setenv("MOCK_PRODUCTION_QUEUE_DELAY", "6s")
	t.Setenv("MOCK_PRODUCTION_COOK_TIME", "150ms")
	t.Setenv("MOCK_PRODUCTION_STAGGER", "0s")
	kitchen, stopKitchen := startTestKitchen(t, ctx, brokers)

	online := e.order(t, "", domain.PayOnlineCard)
	flush()
	waitProductionCondition(t, ctx, "unpaid snapshot received by the kitchen", func() bool {
		return inspectTestKitchen(t, kitchen).Ignored > 0
	})
	if got := e.status(t, online.ID); got.Status != domain.StatusPendingPayment || got.ProductionUpdatedAt != nil {
		t.Fatalf("unpaid order reached production: %+v", got)
	}

	setTestKitchenQueue(t, kitchen, "off")
	paymentID := uuid.NewString()
	for i, payment := range []domain.PaymentStatus{domain.PaymentUnknown, domain.PaymentPaid} {
		publish(service.TopicPaymentStatus, "orders.payments.status.v1", online.ID, map[string]any{
			"orderId": online.ID, "paymentId": paymentID, "attempt": 1, "status": payment,
			"method": "online", "updatedAt": e.clock.Now().Add(time.Duration(i) * time.Second),
		})
		waitProductionCondition(t, ctx, "payment "+string(payment), func() bool {
			return e.status(t, online.ID).PaymentStatus == payment
		})
	}
	paid := e.status(t, online.ID)
	if paid.Status != domain.StatusAccepted || paid.Revision != 2 {
		t.Fatalf("after confirmed payment, status=%s revision=%d", paid.Status, paid.Revision)
	}
	flush()
	if got := inspectTestKitchen(t, kitchen); len(got.Orders) != 0 {
		t.Fatal("queue paused but a production order was created")
	}
	setTestKitchenQueue(t, kitchen, "on")
	waitProductionCondition(t, ctx, "queued snapshot recorded in orders", func() bool {
		return e.status(t, online.ID).ProductionUpdatedAt != nil
	})
	beforeRestart := inspectTestKitchen(t, kitchen)
	if len(beforeRestart.Orders) != 1 || beforeRestart.Orders[0].ID != online.ID {
		t.Fatalf("expected one kitchen order, got %+v", beforeRestart.Orders)
	}
	stopKitchen()
	if got := e.status(t, online.ID).Status; got != domain.StatusAccepted {
		t.Fatalf("expected a queued order before restart, got %s", got)
	}

	// Новые тайминги позволяют отличить восстановление исходной постановки от повторной.
	t.Setenv("MOCK_PRODUCTION_QUEUE_DELAY", "1h")
	restarted, _ := startTestKitchen(t, ctx, brokers)
	publish(service.TopicState, service.TypeState, online.ID, service.StateEvent(paid))
	waitProductionCondition(t, ctx, "restored order ready", func() bool {
		return e.status(t, online.ID).Status == domain.StatusReady
	})
	afterRestart := inspectTestKitchen(t, restarted)
	if len(afterRestart.Orders) != 1 || !afterRestart.Orders[0].StartedAt.Equal(beforeRestart.Orders[0].StartedAt) {
		t.Fatalf("restart created a new kitchen order: %+v", afterRestart.Orders)
	}
	if got := statuses(e.statusEvents(t, online.ID)); !reflect.DeepEqual(got, []string{"pending_payment", "accepted", "cooking", "ready"}) {
		t.Fatalf("online order history: %v", got)
	}

	pos := e.order(t, "", domain.PayPOS)
	flush()
	waitProductionCondition(t, ctx, "POS order queued before payment", func() bool {
		return e.status(t, pos.ID).ProductionUpdatedAt != nil
	})
	if _, changed, err := e.svc.Transition(ctx, pos.ID, domain.StatusCancelled, "test_cancel", "system"); err != nil || !changed {
		t.Fatalf("cancel queued order: changed=%t err=%v", changed, err)
	}
	flush()
	waitProductionCondition(t, ctx, "cancellation observed by the kitchen", func() bool {
		for _, order := range inspectTestKitchen(t, restarted).Orders {
			if order.ID == pos.ID {
				return order.Cancelled
			}
		}
		return false
	})
	publish(service.TopicDishStatus, "orders.dish.status.v1", pos.ID, map[string]any{
		"orderId": pos.ID, "updatedAt": time.Now().UTC().Add(time.Second),
		"dishes": []map[string]string{{"dishId": testkit.Burger, "status": "cooking"}, {"dishId": testkit.Cola, "status": "cooking"}},
	})
	waitProductionCondition(t, ctx, "late dish snapshot ignored", func() bool {
		return counterVec(t, e.m.ProductionEvents, "dish_status", "ignored_status") == 1
	})
	if got := statuses(e.statusEvents(t, pos.ID)); !reflect.DeepEqual(got, []string{"accepted", "cancelled"}) {
		t.Fatalf("cancelled order history: %v", got)
	}
}

func startTestOrderConsumer(t *testing.T, ctx context.Context, brokers []string, e *env, name string, topics []string, handler kafka.TxHandler) {
	t.Helper()
	consumer, err := kafka.NewConsumer(kafka.ConsumerConfig{
		Brokers: brokers, Group: name, Topics: topics, Pool: e.pool, Handler: handler, Log: testkit.Log(),
	})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- consumer.Run(runCtx) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil && err != context.Canceled {
			t.Errorf("consumer %s: %v", name, err)
		}
		consumer.Close()
	})
}

func startTestKitchen(t *testing.T, ctx context.Context, brokers []string) (*http.ServeMux, func()) {
	t.Helper()
	modules, err := mock.Build([]string{"production"})
	if err != nil {
		t.Fatal(err)
	}
	env := mock.NewEnv(testkit.Log(), brokers, time.Millisecond)
	mux := http.NewServeMux()
	modules[0].Register(mux, env)
	runCtx, cancel := context.WithCancel(ctx)
	stop := func() { cancel(); env.Wait() }
	t.Cleanup(stop)
	if err := modules[0].Start(runCtx, env); err != nil {
		t.Fatal(err)
	}
	return mux, stop
}

type testKitchenStatus struct {
	Ignored int `json:"ignoredStates"`
	Orders  []struct {
		ID        string    `json:"orderId"`
		StartedAt time.Time `json:"startedAt"`
		Cancelled bool      `json:"cancelled"`
	} `json:"orders"`
}

func inspectTestKitchen(t *testing.T, h http.Handler) testKitchenStatus {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_inspect/production", nil))
	var status testKitchenStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("inspect kitchen: status=%d err=%v", rec.Code, err)
	}
	return status
}

func setTestKitchenQueue(t *testing.T, h http.Handler, mode string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/_admin/production/mode?queue="+mode, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("queue %s: status=%d", mode, rec.Code)
	}
}

func waitProductionCondition(t *testing.T, ctx context.Context, what string, condition func() bool) {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for !condition() {
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", what, ctx.Err())
		case <-tick.C:
		}
	}
}

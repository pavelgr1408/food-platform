package service_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/pavelgr1408/food-platform/services/payment/internal/domain"
	"github.com/pavelgr1408/food-platform/services/payment/internal/gateway"
	"github.com/pavelgr1408/food-platform/services/payment/internal/service"
	"github.com/pavelgr1408/food-platform/services/payment/internal/testkit"
)

func (e *env) deliveryStatus(t *testing.T, orderID, status, reason string, at time.Time) {
	t.Helper()
	e.consume(t, service.TopicStatus, map[string]any{"orderId": orderID, "status": status, "reason": reason, "updatedAt": at})
}

func TestUndeliveredReconcilesUnpaidPayment(t *testing.T) {
	e := newEnv(t)
	o := e.courierOrder(t)
	if _, err := e.svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	paymentID := e.events(t, o)[0].PaymentID
	e.deliveryStatus(t, o, "not_received", "undelivered", e.clock.Now())
	if n, err := e.svc.Reconcile(ctx); err != nil || n != 1 {
		t.Fatalf("reconcile due=%d err=%v", n, err)
	}
	p, err := e.svc.Get(ctx, "", o, paymentID)
	if err != nil || p.Status != domain.StatusDeclined || e.gw.Calls.Cancel != 1 {
		t.Fatalf("payment=%+v cancels=%d err=%v", p, e.gw.Calls.Cancel, err)
	}
	if n, err := e.svc.ProcessRefunds(ctx); err != nil || n != 0 || e.gw.Calls.Refund != 0 {
		t.Fatalf("unpaid operation must have no refund: processed=%d err=%v", n, err)
	}
}

func TestUndeliveredRefundsPaymentInEitherEventOrder(t *testing.T) {
	for _, late := range []bool{false, true} {
		name := "online paid before delivery failed"
		if late {
			name = "courier paid after delivery failed"
		}
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			var o string
			var p domain.Payment
			if late {
				o = e.courierOrder(t)
				if _, err := e.svc.Reconcile(ctx); err != nil {
					t.Fatal(err)
				}
				var err error
				p, err = e.svc.Get(ctx, "", o, e.events(t, o)[0].PaymentID)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				o = uuid.NewString()
				e.state(t, o, 1, "online", "", 2000, "delivery")
				p = e.initiate(t, "", o)
			}
			now := e.clock.Now()
			if late {
				e.deliveryStatus(t, o, "not_received", "undelivered", now)
			}
			e.gw.Finish(p.ID, gateway.StatePaid, "")
			cb := e.callback(o, p, "paid", p.Amount)
			if late {
				wantCode(t, e.svc.HandleCallback(ctx, domain.MethodPOS, cb), "PAYMENT_NOT_FOUND")
			}
			for i := 0; i < 2; i++ {
				if err := e.svc.HandleCallback(ctx, domain.MethodOnlineCard, cb); err != nil {
					t.Fatal(err)
				}
			}
			e.deliveryStatus(t, o, "not_received", "undelivered", now)
			e.deliveryStatus(t, o, "on_delivery", "courier_picked_up", now.Add(-time.Second))
			e.gw.RefundErr = errors.New("temporary gateway failure")
			if n, err := e.svc.ProcessRefunds(ctx); err != nil || n != 1 {
				t.Fatalf("refund processed=%d err=%v", n, err)
			}
			e.gw.RefundErr = nil
			e.clock.Advance(time.Minute)
			if n, err := e.svc.ProcessRefunds(ctx); err != nil || n != 1 {
				t.Fatalf("retry processed=%d err=%v", n, err)
			}
			e.deliveryStatus(t, o, "not_received", "undelivered", now)
			if n, err := e.svc.ProcessRefunds(ctx); err != nil || n != 0 || e.gw.Calls.Refund != 2 || e.gw.Operations() != 1 {
				t.Fatalf("replay processed=%d refund calls=%d operations=%d err=%v", n, e.gw.Calls.Refund, e.gw.Operations(), err)
			}
			if got := refundStatuses(e.events(t, o)); !eq(got, []string{"pending/", "paid/", "paid/pending", "paid/refunded"}) {
				t.Fatalf("events: %v", got)
			}
		})
	}
}

func TestUndeliveredRecoversOperationAfterLostCreateResponse(t *testing.T) {
	e := newEnv(t)
	o := e.courierOrder(t)
	e.gw.LostReply = testkit.ErrTimeout
	if _, err := e.svc.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	paymentID := e.events(t, o)[0].PaymentID
	if e.gw.Calls.Create != 1 || e.gw.Ref(paymentID) == "" {
		t.Fatal("the gateway must have recorded the original operation")
	}
	e.deliveryStatus(t, o, "not_received", "undelivered", e.clock.Now())
	e.gw.LostReply = nil
	e.gw.Finish(paymentID, gateway.StatePaid, "")
	for i := 0; i < 2; i++ {
		if _, err := e.svc.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
		e.clock.Advance(time.Minute)
	}
	if _, err := e.svc.ProcessRefunds(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.Get(ctx, "", o, paymentID)
	if err != nil || got.Status != domain.StatusPaid || got.RefundStatus != domain.RefundRefunded ||
		e.gw.Operations() != 1 || e.gw.Calls.Refund != 1 || len(e.outbox(t, service.TopicPaymentLink, o)) != 0 {
		t.Fatalf("payment=%+v operations=%d refunds=%d err=%v", got, e.gw.Operations(), e.gw.Calls.Refund, err)
	}
}

func TestUndeliveredDoesNotCreateNewPaymentOnLateOrderState(t *testing.T) {
	e := newEnv(t)
	o := uuid.NewString()
	e.deliveryStatus(t, o, "not_received", "undelivered", e.clock.Now())
	e.state(t, o, 1, "courier", "", 1000, "delivery")
	if n, err := e.svc.Reconcile(ctx); err != nil || n != 0 || len(e.events(t, o)) != 0 {
		t.Fatalf("late order state must not start a courier payment: due=%d err=%v", n, err)
	}
}

func TestPickupTimeoutDoesNotTriggerRefund(t *testing.T) {
	e := newEnv(t)
	o := e.order(t, "online", "", 1000)
	p := e.initiate(t, "", o)
	e.gw.Finish(p.ID, gateway.StatePaid, "")
	if err := e.svc.HandleCallback(ctx, p.Method, e.callback(o, p, "paid", p.Amount)); err != nil {
		t.Fatal(err)
	}
	now := e.clock.Now()
	e.deliveryStatus(t, o, "not_received", "pickup_timeout", now)
	e.deliveryStatus(t, o, "not_received", "undelivered", now.Add(-time.Second))
	if n, err := e.svc.ProcessRefunds(ctx); err != nil || n != 0 || e.gw.Calls.Refund != 0 {
		t.Fatalf("pickup timeout must not be compensated: processed=%d err=%v", n, err)
	}
}

package service

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/pavelgr1408/food-platform/pkg/pgxutil"
	"github.com/pavelgr1408/food-platform/services/payment/internal/domain"
	"github.com/pavelgr1408/food-platform/services/payment/internal/gateway"
	"github.com/pavelgr1408/food-platform/services/payment/internal/store"
)

// Reconcile сверяет со шлюзом платежи, которым пора (pending без вебхука, unknown). Возвращает число обработанных.
//
// Платёж «арендуется» (next_poll_at сдвигается), поэтому вызовы шлюза идут без блокировок БД и несколько
// экземпляров сервиса не опрашивают одно и то же. Результат применяется тем же автоматом, что и вебхук,
// поэтому гонка «вебхук ↔ опрос» безопасна: проигравший получает no-op.
func (s *Service) Reconcile(ctx context.Context) (int, error) {
	due, err := s.st.ClaimDue(ctx, s.pool, s.now(), s.cfg.PollLease, s.cfg.ReconcileBatch)
	if err != nil {
		return 0, err
	}
	for _, p := range due {
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		s.reconcileOne(ctx, p)
	}
	return len(due), nil
}

func (s *Service) reconcileOne(ctx context.Context, p domain.Payment) {
	res := s.reconcile(ctx, p)
	s.m.Reconciled.WithLabelValues(res).Inc()
	if res == "paid" || res == "declined" {
		return
	}
	// остался pending/unknown: следующий опрос с нарастающей паузой
	next := s.now().Add(s.backoff(p.PollAttempts))
	if err := s.st.ScheduleNextPoll(ctx, s.pool, p.ID, next); err != nil {
		s.log.ErrorContext(ctx, "cannot schedule next poll", "payment_id", p.ID, "error", err)
	}
}

// reconcile возвращает результат: paid | declined | pending | unknown | error.
func (s *Service) reconcile(ctx context.Context, p domain.Payment) string {
	if p.GatewayRef == "" {
		return s.reconcileInit(ctx, p)
	}
	gw := s.gwFor(p.Method)
	if gw == nil {
		s.log.ErrorContext(ctx, "reconcile: gateway is not configured", "payment_id", p.ID, "method", p.Method)
		return "error"
	}
	start := time.Now()
	st, err := gw.Status(ctx, p.GatewayRef)
	s.observeGateway("status", start, err)
	if err != nil {
		s.log.WarnContext(ctx, "gateway status failed", "payment_id", p.ID, "gateway_ref", p.GatewayRef, "error", err)
		if errors.Is(err, gateway.ErrNotFound) {
			return "error"
		}
		if p.Status == domain.StatusPending {
			return s.settle(ctx, p, domain.StatusUnknown, "", "")
		}
		return "unknown"
	}
	switch st.Status {
	case gateway.StatePaid:
		return s.settleCaptured(ctx, p, st)
	case gateway.StateDeclined:
		return s.settle(ctx, p, domain.StatusDeclined, nonEmpty(st.Reason, "declined"), st.Ref)
	}
	// У шлюза всё ещё pending. Сначала проверяем основания для отмены исходной операции.
	reason, err := s.orderPaymentClosure(ctx, p)
	if err != nil {
		return "error"
	}
	if reason != "" {
		return s.expire(ctx, p, reason)
	}
	if p.Method == domain.MethodCourierCard {
		o, err := s.st.GetOrder(ctx, s.pool, p.OrderID, false)
		if err != nil {
			s.log.ErrorContext(ctx, "reconcile: cannot load payment method", "payment_id", p.ID, "error", err)
			return "error"
		}
		if o.Method != p.Method {
			return s.expire(ctx, p, "fulfillment_changed")
		}
	}
	if p.Status == domain.StatusUnknown {
		return s.settle(ctx, p, domain.StatusPending, "", "")
	}
	if s.now().Sub(p.CreatedAt) > s.expiry(p) {
		return s.expire(ctx, p, "expired")
	}
	return "pending"
}

// reconcileInit: вызов шлюза не завершился (процесс упал или таймаут) — повторяем Create с тем же ключом;
// шлюз вернёт уже созданную операцию, а не заведёт вторую.
func (s *Service) reconcileInit(ctx context.Context, p domain.Payment) string {
	o, err := s.st.GetOrder(ctx, s.pool, p.OrderID, false)
	if err != nil {
		s.log.ErrorContext(ctx, "reconcile: order replica is missing", "payment_id", p.ID, "error", err)
		return "error"
	}
	if p.Method == domain.MethodCourierCard && !p.MenuChecked {
		reason, err := s.orderPaymentClosure(ctx, p)
		if err != nil {
			return "error"
		}
		if reason != "" || o.Method != p.Method {
			return s.settle(ctx, p, domain.StatusDeclined, nonEmpty(reason, "fulfillment_changed"), "")
		}
		if _, err := s.reserveMenu(ctx, o); err != nil {
			var unavailable *ItemsUnavailableError
			if errors.As(err, &unavailable) {
				return s.settle(ctx, p, domain.StatusDeclined, "items_unavailable", "")
			}
			return "error"
		}
		if err := s.st.MarkMenuChecked(ctx, s.pool, p.ID); err != nil {
			return "error"
		}
	}

	res, err := s.gwCreate(ctx, p, o.Number)
	switch {
	case err == nil:
		if err := s.storeOperation(ctx, p, res); err != nil {
			s.log.ErrorContext(ctx, "cannot store gateway operation", "payment_id", p.ID, "error", err)
			return "error"
		}
		p.GatewayRef = res.Ref
		reason, err := s.orderPaymentClosure(ctx, p)
		if err != nil {
			return "error"
		}
		if reason != "" {
			return s.reconcile(ctx, p)
		}
		if p.Method == domain.MethodCourierCard && o.Method != p.Method {
			return s.expire(ctx, p, "fulfillment_changed")
		}
		if p.Status == domain.StatusUnknown {
			return s.settle(ctx, p, domain.StatusPending, "", res.Ref)
		}
		return "pending"
	case gateway.IsRejected(err):
		return s.settle(ctx, p, domain.StatusDeclined, "gateway_rejected", "")
	default:
		s.log.WarnContext(ctx, "gateway create failed again", "payment_id", p.ID, "error", err)
		if p.Status == domain.StatusPending {
			return s.settle(ctx, p, domain.StatusUnknown, "", "")
		}
		return "unknown"
	}
}

// expiry — срок жизни неоплаченной попытки: оплата курьеру живёт дольше онлайн-оплаты (доставка длится).
func (s *Service) expiry(p domain.Payment) time.Duration {
	if p.Method == domain.MethodCourierCard {
		return s.cfg.CourierExpiry
	}
	return s.cfg.PendingExpiry
}

// storeOperation записывает операцию шлюза; для оплаты курьеру в той же транзакции публикует
// orders.payments.link — ссылку, которую delivery-service передаст курьерской системе (UC-PAY-03).
func (s *Service) storeOperation(ctx context.Context, p domain.Payment, res gateway.Created) error {
	err := pgxutil.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		publishLink := false
		if p.Method == domain.MethodCourierCard {
			// Публикация ссылки согласована с изменением способа оплаты и завершением заказа.
			if err := s.st.LockOrderPayments(ctx, tx, p.OrderID); err != nil {
				return err
			}
			o, err := s.st.GetOrder(ctx, tx, p.OrderID, true)
			if err != nil {
				return err
			}
			status, err := s.st.OrderStatus(ctx, tx, p.OrderID)
			if err != nil {
				return err
			}
			publishLink = o.Method == p.Method && status != domain.OrderCancelled && status != domain.OrderNotReceived
		}
		if err := s.st.SetGatewayOperation(ctx, tx, p.ID, res.Ref, res.URL, s.now()); err != nil {
			return err
		}
		if !publishLink {
			return nil
		}
		p.PaymentURL = res.URL
		return enqueueLink(ctx, tx, p, p.CreatedAt.Add(s.cfg.CourierExpiry))
	})
	if err == nil && p.Method == domain.MethodCourierCard {
		s.wake()
	}
	return err
}

// expire отменяет у шлюза неоплаченную попытку (пользователь ушёл со страницы оплаты). Если за это время
// платёж успели провести, шлюз вернёт paid — применяем его: деньги важнее.
func (s *Service) expire(ctx context.Context, p domain.Payment, reason string) string {
	gw := s.gwFor(p.Method)
	if gw == nil {
		return "error"
	}
	start := time.Now()
	st, err := gw.Cancel(ctx, p.GatewayRef)
	s.observeGateway("cancel", start, err)
	if err != nil {
		s.log.WarnContext(ctx, "gateway cancel failed", "payment_id", p.ID, "error", err)
		return "pending"
	}
	switch st.Status {
	case gateway.StatePaid:
		return s.settleCaptured(ctx, p, st)
	case gateway.StateDeclined:
		return s.settle(ctx, p, domain.StatusDeclined, reason, st.Ref)
	}
	return "pending"
}

func (s *Service) settleCaptured(ctx context.Context, p domain.Payment, st gateway.State) string {
	if st.Amount != p.Amount || (st.Currency != "" && st.Currency != p.Currency) {
		s.m.AmountMismatch.Inc()
		s.log.ErrorContext(ctx, "gateway reports a different amount: not applied", "payment_id", p.ID,
			"expected", p.Amount, "got", st.Amount)
		return "error"
	}
	return s.settleFiscal(ctx, p, domain.StatusPaid, "", st.Ref, st.Fiscal)
}

func (s *Service) orderPaymentClosure(ctx context.Context, p domain.Payment) (string, error) {
	st, refundNeeded, err := s.st.PaymentOrderStatus(ctx, s.pool, p.ID)
	if err != nil {
		s.log.ErrorContext(ctx, "reconcile: cannot load order status", "order_id", p.OrderID, "error", err)
		return "", err
	}
	switch {
	case st == domain.OrderCancelled:
		return "order_cancelled", nil
	case st == domain.OrderNotReceived && refundNeeded:
		return "order_undelivered", nil
	default:
		return "", nil
	}
}

// settle применяет статус и возвращает метку результата.
func (s *Service) settle(ctx context.Context, p domain.Payment, to domain.Status, reason, ref string) string {
	return s.settleFiscal(ctx, p, to, reason, ref, nil)
}

func (s *Service) settleFiscal(ctx context.Context, p domain.Payment, to domain.Status, reason, ref string, fiscal []byte) string {
	cur, _, err := s.applyByIDFiscal(ctx, p.ID, to, reason, ref, fiscal)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			s.log.ErrorContext(ctx, "reconcile: cannot apply status", "payment_id", p.ID, "to", to, "error", err)
		}
		return "error"
	}
	return string(cur.Status)
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// RunReconciler периодически сверяется со шлюзом, пока ctx не отменён.
func (s *Service) RunReconciler(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for {
				n, err := s.Reconcile(ctx)
				if err != nil {
					if ctx.Err() == nil {
						s.log.ErrorContext(ctx, "reconcile failed", "error", err)
					}
					break
				}
				if n < s.cfg.ReconcileBatch {
					break
				}
			}
		}
	}
}

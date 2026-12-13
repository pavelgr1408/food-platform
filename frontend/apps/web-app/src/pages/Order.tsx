import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isApiError, type ApiError, type Order as OrderT } from "@fp/api";
import { formatMoney } from "@fp/shared";
import { useApi } from "../app/api-context";
import { Button, Empty, Notice, Price, Skeleton, Spinner, StatusPill, Surface } from "../components/ui";
import { Thumb, imageOf } from "../components/art";
import { GuestOrderRecovery } from "../components/GuestOrderRecovery";
import { errorText } from "../lib/errors";
import { fmtDateTime, fmtTime } from "../lib/format";
import { PAYMENT_MODE } from "../lib/env";
import { useCart } from "../lib/cart";
import { localPayments } from "../lib/local";
import { isOrderSettled, isRefundEligible, isTerminal, reasonText, stepsFor, STATUS_LABEL } from "../lib/status";

/** Опрос карточки до завершения заказа, оплаты и возврата. */
const POLL_ORDER = 4000;

export function Order() {
  const { orderId = "" } = useParams();
  const api = useApi();
  const qc = useQueryClient();
  const q = useQuery({
    queryKey: ["order", orderId],
    queryFn: ({ signal }) => api.orders.get(orderId, signal),
    retry: (n, e) => !(isApiError(e) && e.status === 404) && n < 2,
    refetchInterval: (query) => (query.state.data && isOrderSettled(query.state.data) ? false : POLL_ORDER),
  });
  const rest = useQuery({ queryKey: ["restaurant", q.data?.restaurantId], queryFn: () => api.restaurants.get(q.data!.restaurantId), enabled: !!q.data, retry: false, staleTime: 5 * 60_000 });
  const tz = rest.data?.timezone;
  const menu = useQuery({ queryKey: ["menu", q.data?.restaurantId], queryFn: () => api.restaurants.menu(q.data!.restaurantId), enabled: !!q.data, retry: false, staleTime: 5 * 60_000 });
  const names = useMemo(() => {
    const mods = new Map<string, string>(), cats = new Map<string, string>(), imgs = new Map<string, string>();
    for (const c of menu.data?.categories ?? []) for (const it of c.items) { cats.set(it.id, c.name); const u = imageOf(it); if (u) imgs.set(it.id, u); for (const m of it.modifiers) mods.set(m.id, m.name); }
    return { mods, cats, imgs };
  }, [menu.data]);

  if (q.isLoading) return <div role="status" aria-label="Загружаем заказ" className="grid gap-4"><Skeleton className="h-32 rounded-card" /><Skeleton className="h-24 rounded-card" /><Skeleton className="h-40 rounded-card" /></div>;
  if (q.isError) {
    const inaccessible = isApiError(q.error) && q.error.status === 404;
    return (
      <Empty page title={inaccessible ? "Заказ не найден" : "Не удалось загрузить заказ"}>
        <p>{errorText(q.error)}</p>
        {inaccessible ? <GuestOrderRecovery key={orderId} orderId={orderId} onRecovered={(order) => qc.setQueryData(["order", orderId], order)} /> : null}
        <Link to="/orders" className="mt-3 inline-block font-semibold underline">Мои заказы</Link>
      </Empty>
    );
  }
  const o = q.data!;
  const delivery = o.fulfillment.type === "delivery";
  const pickedUp = o.status === "handed_over" || (o.status === "closed" && o.statusReason === "issued");
  const pickupFallback = o.delivery?.status === "failed" && o.delivery.failReason === "no_courier" && o.paymentStatus === "paid";
  const steps = stepsFor(delivery && !pickedUp && !pickupFallback ? "delivery" : "pickup", o.paymentMethod === "online_card");
  const idx = steps.indexOf(o.status === "closed" ? (steps[steps.length - 1] as typeof o.status) : o.status);
  const dead = o.status === "cancelled" || o.status === "not_received";

  return (
    <div className="mx-auto grid max-w-6xl gap-5 lg:grid-cols-[minmax(0,1fr)_320px] xl:gap-8">
      <div className="grid min-w-0 content-start gap-5">
        <StatusHero o={o} dead={dead} />

        {dead ? <DeadNotice o={o} /> : <Stepper steps={steps} current={idx} />}
        {!dead && o.delivery?.status !== "failed" ? <EtaBlock o={o} tz={tz} /> : null}

        {!dead && o.paymentMethod === "online_card" ? <OnlinePayment key={o.id} o={o} /> : null}
        {!dead && o.paymentMethod === "pos" ? (
          <Surface>
            <h2 className="text-[length:var(--lt-fs-price)]">{o.paymentStatus === "paid" ? "Заказ оплачен" : "Оплата на кассе"}</h2>
            {o.paymentConfirmationPending || o.paymentStatus === "unknown" ? (
              <Notice tone="info" className="mt-2">Проверяем платёж. Дождитесь результата перед оплатой на кассе.</Notice>
            ) : null}
            <p className="mt-2 text-muted">Назовите сотруднику номер заказа:</p>
            <p className="mt-1 font-display text-3xl font-semibold" data-testid="pos-number">{o.number}</p>
          </Surface>
        ) : null}
        {!dead && o.fulfillment.type === "pickup" && (o.status === "pending_payment" || o.status === "accepted") ? <PickupSlot o={o} tz={tz} /> : null}
        {delivery && !pickedUp && !dead ? <DeliveryBlock o={o} /> : null}
      </div>

      <aside className="grid content-start gap-5 lg:sticky lg:top-20 lg:self-start">
        <Surface>
          <h2 className="mb-3 text-[length:var(--lt-fs-price)]">Состав</h2>
          <ul className="grid gap-3">
            {o.items.map((i) => (
              <li key={`${i.menuItemId}|${i.modifierIds.join(",")}`} className="flex flex-wrap items-center gap-3">
                <Thumb name={i.name} category={names.cats.get(i.menuItemId)} imageUrl={names.imgs.get(i.menuItemId)} className="size-14 shrink-0 rounded-input" />
                <div className="min-w-0 flex-1">
                  <p className="leading-snug">{i.name} × {i.quantity}</p>
                  {i.modifierIds.length ? <p className="text-sm text-muted">{i.modifierIds.map((id) => names.mods.get(id)).filter(Boolean).join(", ") || `Добавок: ${i.modifierIds.length}`}</p> : null}
                </div>
                <span className="font-medium">{formatMoney(i.lineTotal.amount, i.lineTotal.currency)}</span>
              </li>
            ))}
          </ul>
          <dl className="mt-3 grid gap-1 border-t border-dashed border-line pt-3 text-sm">
            <div className="flex justify-between"><dt>Подытог</dt><dd>{formatMoney(o.subtotal.amount, o.subtotal.currency)}</dd></div>
            {(o.appliedPromotions ?? []).map((p) => <div key={p.promotionId ?? p.title} className="flex justify-between"><dt>Акция: {p.title}</dt><dd>−{formatMoney(p.discount?.amount ?? 0, p.discount?.currency)}</dd></div>)}
          </dl>
          <p className="mt-3 flex items-center justify-between"><span className="font-semibold">Итого</span><Price money={o.total} big /></p>
          <p className="mt-3 text-xs text-muted">
            {o.fulfillment.type === "pickup" ? "Самовывоз" : o.fulfillment.address?.raw ? `Доставка: ${o.fulfillment.address.raw}` : "Доставка"} · {fmtDateTime(o.createdAt, tz)}
          </p>
          {rest.data ? <p className="mt-1 text-xs text-muted"><Link to={`/r/${rest.data.id}`} className="underline">{rest.data.name}</Link>, {rest.data.address}</p> : null}
        </Surface>
      </aside>
    </div>
  );
}

function Stepper({ steps, current }: { steps: string[]; current: number }) {
  return (
    <ol aria-label="Этапы заказа" className="grid rounded-card bg-white p-4 border border-line" style={{ gridTemplateColumns: `repeat(${steps.length}, minmax(0, 1fr))` }}>
      {steps.map((s, i) => {
        const done = i < current, now = i === current;
        return (
          <li key={s} aria-current={now ? "step" : undefined} className="relative flex flex-col items-center gap-1.5 text-center">
            {i > 0 ? <span aria-hidden className={`absolute right-1/2 top-3.5 h-0.5 w-full -translate-y-1/2 ${i <= current ? "bg-ink" : "bg-ink/15"}`} /> : null}
            <span aria-hidden className={`relative z-10 grid size-7 place-items-center rounded-full border-2 text-sm font-bold ${done ? "border-ink bg-ink text-white" : now ? "border-success-strong bg-success-soft text-success-strong" : "border-line bg-white text-faint"}`}>{done ? "✓" : i + 1}</span>
            <span className={`text-[11px] leading-tight sm:text-sm ${now ? "font-semibold" : done ? "" : "text-faint"}`}>{STATUS_LABEL[s as keyof typeof STATUS_LABEL]}</span>
          </li>
        );
      })}
    </ol>
  );
}

const HERO: Partial<Record<OrderT["status"], { bg: string; text: string }>> = {
  pending_payment: { bg: "bg-secondary", text: "Обычно на оплату дают 15 минут с момента заказа. Если банк ещё проверяет платёж, ожидание может продлиться." },
  accepted: { bg: "bg-white", text: "Ресторан получил заказ." },
  cooking: { bg: "bg-white", text: "Повара уже готовят." },
  ready: { bg: "bg-success-soft", text: "Можно забирать." },
  on_delivery: { bg: "bg-action text-white", text: "Курьер уже едет к вам." },
  delivered: { bg: "bg-ink text-white", text: "Приятного аппетита!" },
  handed_over: { bg: "bg-ink text-white", text: "Приятного аппетита!" },
  closed: { bg: "bg-ink text-white", text: "Заказ завершён." },
};

function StatusHero({ o, dead }: { o: OrderT; dead: boolean }) {
  const [copied, setCopied] = useState(false);
  const h = dead ? { bg: "bg-error-soft", text: "" } : HERO[o.status] ?? { bg: "bg-white", text: "" };
  const text = o.status === "ready" && (o.fulfillment.type === "delivery" || o.paymentConfirmationPending) ? "Заказ приготовлен." : h.text;
  const copy = async () => {
    try { await navigator.clipboard.writeText(o.number); setCopied(true); setTimeout(() => setCopied(false), 2000); } catch { /* буфер недоступен */ }
  };
  return (
    <header className={`rounded-card p-5 border border-line ${h.bg}`}>
      <p className="text-sm font-semibold opacity-80">Заказ</p>
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="font-display text-[length:var(--lt-fs-h2)] font-semibold md:text-[length:var(--lt-fs-h1)]" aria-label={`Номер заказа ${o.number}`}>{o.number}</h1>
        <button type="button" onClick={copy} className="min-h-11 rounded-full border-2 border-current px-4 text-sm font-semibold">{copied ? "Скопировано" : "Копировать"}</button>
      </div>
      <div className="mt-3 flex flex-wrap items-center gap-2">
        <StatusPill status={o.status} />
        {reasonText(o.statusReason) ? <span className="font-medium">{reasonText(o.statusReason)}</span> : null}
      </div>
      {text ? <p className="mt-2 font-medium">{text}</p> : null}
    </header>
  );
}

function DeadNotice({ o }: { o: OrderT }) {
  const awaitingPayment = isRefundEligible(o) && !o.refundStatus && o.paymentStatus !== "paid" && !isOrderSettled(o);
  const paymentUnconfirmed = o.status === "cancelled" && o.paymentStatus === "pending" && !o.paymentConfirmationPending;
  return (
    <Surface className="bg-error-soft">
      <h2 className="text-[length:var(--lt-fs-price)]">{o.status === "cancelled" ? "Заказ отменён" : "Заказ не получен"}</h2>
      {reasonText(o.statusReason) ? <p className="mt-1">{reasonText(o.statusReason)}</p> : null}
      {isRefundEligible(o) && !o.refundStatus && o.paymentStatus === "paid" ? <p className="mt-2 font-medium">Оплата подтверждена. Ожидаем статус возврата.</p> : null}
      {awaitingPayment ? (
        <p className="mt-2">{paymentUnconfirmed ? "Оплата пока не подтверждена." : "Ожидаем результат сверки оплаты."}</p>
      ) : null}
      {o.refundStatus === "pending" ? <p className="mt-2 font-medium">Оплата подтверждена. Возврат денег выполняется.</p> : null}
      {o.refundStatus === "refunded" ? <p className="mt-2 font-medium">Деньги возвращены.</p> : null}
      {o.refundStatus === "failed" ? <p className="mt-2 font-semibold">Возврат не прошёл автоматически. Обратитесь в поддержку ресторана.</p> : null}
    </Surface>
  );
}

function EtaBlock({ o, tz }: { o: OrderT; tz?: string }) {
  const confirmingPayment = o.paymentConfirmationPending || o.paymentStatus === "unknown";
  const api = useApi();
  const eta = useQuery({
    queryKey: ["eta", o.id, o.status], queryFn: () => api.orders.eta(o.id), retry: false,
    refetchInterval: isTerminal(o.status) ? false : 15_000,
  });
  const e = eta.data;
  if (!e || o.status === "pending_payment") return null;
  const mins = e.estimateMinutes;
  const delivery = o.fulfillment.type === "delivery";
  const at = delivery ? e.deliveryAt ?? e.readyAt : e.readyAt;
  const enRoute = delivery && (o.status === "on_delivery" || o.status === "delivered");
  const pickupReady = o.status === "ready" && !delivery;
  const title = pickupReady ? (confirmingPayment ? "Заказ готов" : "Готов — можно забирать") : enRoute ? "Прибудет" : delivery ? "Когда привезём" : "Когда будет готово";
  return (
    <Surface>
      <h2 className="text-[length:var(--lt-fs-price)]">{title}</h2>
      {!pickupReady && mins !== undefined ? <p className="mt-1 text-lg font-semibold">{e.approximate ? "около " : ""}{mins} мин{at ? ` · к ${fmtTime(at, tz)}` : ""}</p> : null}
    </Surface>
  );
}

/* ---------------- Онлайн-оплата: UC-PAY-01…05 ---------------- */
const RESERVATION_REFRESH = 30_000;
const RESERVATION_IDLE = 120_000;

function useReservationActivity(enabled: boolean) {
  const [active, setActive] = useState(false);
  useEffect(() => {
    if (!enabled) return;
    let idle: ReturnType<typeof setTimeout>;
    const activity = () => {
      clearTimeout(idle);
      if (document.visibilityState === "hidden") {
        setActive(false);
        return;
      }
      setActive(true);
      idle = setTimeout(() => setActive(false), RESERVATION_IDLE);
    };
    const pause = () => { clearTimeout(idle); setActive(false); };
    const events = ["focus", "pointerdown", "pointermove", "keydown", "scroll"] as const;
    for (const event of events) window.addEventListener(event, activity, { passive: true });
    window.addEventListener("blur", pause);
    document.addEventListener("visibilitychange", activity);
    activity();
    return () => {
      clearTimeout(idle);
      for (const event of events) window.removeEventListener(event, activity);
      window.removeEventListener("blur", pause);
      document.removeEventListener("visibilitychange", activity);
    };
  }, [enabled]);
  return enabled && active;
}

type UnavailableLine = { lineIndex: number; menuItemId: string; reason?: string };

function unavailableLines(error: unknown): UnavailableLine[] {
  if (!isApiError(error) || error.code !== "ITEMS_UNAVAILABLE" || !Array.isArray(error.extra.unavailableItems)) return [];
  return error.extra.unavailableItems.filter((item): item is UnavailableLine =>
    item != null && Number.isInteger(item.lineIndex) && typeof item.menuItemId === "string");
}

function ReviseOrder({ order, unavailable }: { order: OrderT; unavailable: UnavailableLine[] }) {
  const cart = useCart();
  const navigate = useNavigate();
  const available = order.items.filter((item, index) => !unavailable.some((line) => line.lineIndex === index && line.menuItemId === item.menuItemId));
  const revise = useMutation({
    mutationFn: async () => {
      cart.startNew();
      if (available.length === 0) return;
      const cartId = await cart.ensure(order.restaurantId);
      try {
        await cart.setLines(cartId, available.map(({ menuItemId, quantity, modifierIds }) => ({ menuItemId, quantity, modifierIds })));
      } catch (error) {
        if (!isApiError(error) || error.code !== "ITEMS_UNAVAILABLE") throw error;
      }
    },
    onSuccess: () => navigate(available.length ? "/cart" : `/r/${order.restaurantId}`),
  });

  return (
    <Notice className="mt-3">
      <p>Часть заказа сейчас недоступна.</p>
      <ul className="my-2 list-disc pl-5">
        {unavailable.map((line) => (
          <li key={line.lineIndex}>{order.items[line.lineIndex]?.name ?? line.menuItemId}{line.reason ? `: ${line.reason}` : ""}</li>
        ))}
      </ul>
      <Button variant="secondary" disabled={revise.isPending} onClick={() => revise.mutate()}>Пересмотреть состав</Button>
      {revise.error ? <p>{errorText(revise.error)}</p> : null}
    </Notice>
  );
}

function OnlinePayment({ o }: { o: OrderT }) {
  const api = useApi();
  const qc = useQueryClient();
  const payable = o.status === "pending_payment";
  const methods = useQuery({
    queryKey: ["pay-methods", o.id], enabled: payable,
    queryFn: () => api.payments.methods(o.id),
    // заказ ещё не дошёл до payment по Kafka: 404 + Retry-After → повторяем (UC-PAY-01)
    retry: (n, e) => isApiError(e) && e.status === 404 && n < 5, retryDelay: (_n, e) => ((e as ApiError).retryAfter ?? 1) * 1000,
  });
  const online = methods.data?.find((m) => m.type === "online_card");
  const paymentId = localPayments.get(o.id);
  const pay = useQuery({ queryKey: ["payment", o.id, paymentId], enabled: !!paymentId && o.paymentStatus === "declined", queryFn: () => api.payments.get(o.id, paymentId!), retry: false });

  const keyRef = useRef<string | null>(null);
  /* Защита от серии быстрых кликов: isPending у мутации обновляется на следующем тике. */
  const payBusy = useRef(false);
  const start = useMutation({
    mutationFn: () => { keyRef.current ??= api.newIdempotencyKey(); return api.payments.initiate(o.id, `${window.location.origin}/orders/${o.id}`, keyRef.current); },
    onSettled: () => { payBusy.current = false; },
    onSuccess: ({ payment }) => {
      keyRef.current = null;
      localPayments.set(o.id, payment.id);
      qc.invalidateQueries({ queryKey: ["order", o.id] });
      if (PAYMENT_MODE === "redirect" && payment.status === "pending" && payment.paymentUrl) window.location.assign(payment.paymentUrl);
    },
    onError: (e) => {
      if (isApiError(e) && e.status >= 400 && e.status < 500) keyRef.current = null;
      if (isApiError(e) && e.code === "PAYMENT_IN_PROGRESS" && typeof e.extra.paymentId === "string") localPayments.set(o.id, e.extra.paymentId);
      qc.invalidateQueries({ queryKey: ["order", o.id] });
    },
  });
  const err = start.error as ApiError | null;
  const canRenew = payable && online?.enabled === true && !start.isPending
    && (o.paymentStatus === "declined" || (o.paymentStatus === "pending" && !paymentId));
  const active = useReservationActivity(canRenew);
  const reservation = useQuery({
    queryKey: ["payment-reservation", o.id],
    enabled: active,
    queryFn: ({ signal }) => api.payments.renewReservation(o.id, signal),
    refetchInterval: RESERVATION_REFRESH,
    retry: false,
  });
  const blocked = unavailableLines(err);
  const unavailable = blocked.length ? blocked : unavailableLines(reservation.error);

  // нет «Оплатить» после перезахода: paymentUrl в Order недоступен (пробел №9)
  const [waited, setWaited] = useState(0);
  useEffect(() => { if (o.paymentStatus !== "pending") return; const t = setInterval(() => setWaited((w) => w + 1), 1000); return () => clearInterval(t); }, [o.paymentStatus]);

  if (o.paymentStatus === "paid") return <Surface><h2 className="text-[length:var(--lt-fs-price)]">Оплачено</h2><p className="mt-1 text-muted">Спасибо! Заказ передан на кухню.</p></Surface>;
  if (!payable && o.paymentStatus !== "unknown") return null;

  return (
    <Surface>
      <h2 className="text-[length:var(--lt-fs-price)]">Оплата картой онлайн</h2>
      {o.paymentStatus === "unknown" ? <Notice tone="info" className="mt-3">Проверяем платёж. Не платите повторно — статус обновится сам.</Notice> : null}
      {o.paymentStatus === "pending" && paymentId ? (
        <Notice tone="info" className="mt-3">
          Проверяем оплату{waited > 20 ? " — банк отвечает дольше обычного, оплата обрабатывается" : "…"}
        </Notice>
      ) : null}
      {o.paymentStatus === "declined" ? (
        <Notice className="mt-3">Банк отказал в оплате{pay.data?.declineReason ? `: ${pay.data.declineReason}` : ""}{pay.data ? ` (попытка ${pay.data.attempt})` : ""}. Попробуйте ещё раз или другую карту.</Notice>
      ) : null}
      {methods.isLoading ? <Spinner label="Готовим оплату…" /> : null}
      {methods.isError ? <Notice className="mt-3">{errorText(methods.error)}</Notice> : null}
      {unavailable.length ? <ReviseOrder order={o} unavailable={unavailable} /> : null}
      {err && !blocked.length ? <Notice className="mt-3">{err.code === "PAYMENT_IN_PROGRESS" ? "Платёж уже обрабатывается. Подождите результата." : errorText(err)}</Notice> : null}
      <div className="mt-4">
        <Button variant="primary" cta className="w-full sm:w-auto" disabled={!online?.enabled || start.isPending || o.paymentStatus === "unknown" || (o.paymentStatus === "pending" && !!paymentId)} onClick={() => { if (payBusy.current) return; payBusy.current = true; start.mutate(); }}>
          {start.isPending ? "Переходим к оплате…" : `Оплатить ${formatMoney(o.total.amount, o.total.currency)}`}
        </Button>
        {online && !online.enabled ? <p className="mt-2 text-sm text-muted">Сейчас оплата недоступна.</p> : null}
        <p className="mt-2 text-xs text-muted">Данные карты вводятся на странице банка, к нам они не попадают.</p>
      </div>
    </Surface>
  );
}

/* ---------------- Слот самовывоза: UC-TRK-03 ---------------- */
function PickupSlot({ o, tz }: { o: OrderT; tz?: string }) {
  const api = useApi();
  const qc = useQueryClient();
  // по умолчанию — через полчаса, округлено до 5 минут, в локальном формате datetime-local
  const [from, setFrom] = useState(() => {
    const d = new Date(Date.now() + 30 * 60_000);
    d.setMinutes(Math.ceil(d.getMinutes() / 5) * 5, 0, 0);
    d.setMinutes(d.getMinutes() - d.getTimezoneOffset());
    return d.toISOString().slice(0, 16);
  });
  const [mins, setMins] = useState(30);
  const save = useMutation({
    mutationFn: () => {
      const f = new Date(from);
      return api.orders.setPickupSlot(o.id, { from: f.toISOString(), to: new Date(f.getTime() + mins * 60_000).toISOString() });
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ["order", o.id] }); qc.invalidateQueries({ queryKey: ["eta", o.id] }); },
  });
  return (
    <Surface>
      <h2 className="text-[length:var(--lt-fs-price)]">Время самовывоза</h2>
      {o.pickupSlot ? <p className="mt-1 font-semibold">Заберёте с {fmtTime(o.pickupSlot.from, tz)} до {fmtTime(o.pickupSlot.to, tz)}</p> : <p className="mt-1 text-muted">По умолчанию — как только будет готово. Можно выбрать удобный интервал.</p>}
      <form className="mt-3 grid gap-3 sm:grid-cols-[1fr_auto_auto]" onSubmit={(e) => { e.preventDefault(); if (from) save.mutate(); }}>
        <div>
          <label htmlFor="slot-from" className="mb-1 block text-sm font-semibold">С какого времени (по вашим часам)</label>
          <input id="slot-from" type="datetime-local" required value={from} onChange={(e) => setFrom(e.target.value)} className="fp-control" />
        </div>
        <div>
          <label htmlFor="slot-len" className="mb-1 block text-sm font-semibold">Длительность</label>
          <select id="slot-len" value={mins} onChange={(e) => setMins(+e.target.value)} className="fp-control">
            {[15, 30, 60, 120, 240].map((m) => <option key={m} value={m}>{m < 60 ? `${m} мин` : `${m / 60} ч`}</option>)}
          </select>
        </div>
        <Button type="submit" variant="primary" className="self-end" disabled={save.isPending || !from}>Сохранить</Button>
      </form>
      {tz && tz !== Intl.DateTimeFormat().resolvedOptions().timeZone ? <p className="mt-2 text-sm text-muted">Ресторан работает по времени {tz}: после сохранения покажем интервал в его часах.</p> : null}
      {save.error ? <Notice className="mt-3">{isApiError(save.error) && save.error.code === "INVALID_SLOT"
        ? "Выберите будущий интервал до 4 часов в пределах графика ресторана на ближайшие 7 дней."
        : errorText(save.error)}</Notice> : null}
    </Surface>
  );
}

/* ---------------- Доставка: UC-TRK-04…06 ---------------- */
function DeliveryBlock({ o }: { o: OrderT }) {
  const api = useApi();
  const d = useQuery({
    queryKey: ["delivery", o.id], queryFn: () => api.delivery.get(o.id),
    retry: (n, e) => isApiError(e) && e.status === 404 && n < 5, retryDelay: (_n, e) => ((e as ApiError).retryAfter ?? 1) * 1000,
    refetchInterval: (qq) => (qq.state.data && ["delivered", "failed"].includes(qq.state.data.status) ? false : 5000),
  });
  const snapshot = o.delivery;
  const noCourier = (snapshot?.status === "failed" && snapshot.failReason === "no_courier")
    || (d.data?.status === "failed" && d.data.failReason === "no_courier");
  const fallback = noCourier && !isTerminal(o.status) ? <PickupOffer o={o} /> : null;
  const del = d.data;
  const loading = d.isLoading || (d.isError && isApiError(d.error) && d.error.status === 404);
  if (!del && !fallback && !loading) return null;
  const label: Record<string, string> = { searching: "Ищем курьера", assigned: "Курьер назначен", picked_up: "Курьер забрал заказ", en_route: "Курьер в пути", delivered: "Доставлен", failed: "Не доставлен" };
  return (
    <Surface>
      <h2 className="text-[length:var(--lt-fs-price)]">Доставка</h2>
      {del ? <p className="mt-1 text-lg font-semibold">{label[del.status]}</p> : null}
      {fallback}
      {!del && !fallback ? <p className="mt-1 text-muted">{o.status === "pending_payment" ? "Начнём искать курьера после оплаты." : "Ищем курьера…"}</p> : null}
      {del && !noCourier ? <>
        {del.etaAt && !["delivered", "failed"].includes(del.status) ? <p className="text-muted">Ожидаем к {fmtTime(del.etaAt)}</p> : null}
        {del.courier?.name && ["assigned", "picked_up", "en_route"].includes(del.status) ? (
          <p className="mt-2">Курьер: <strong>{del.courier.name}</strong>{del.courier.phone ? <> · <a className="font-semibold underline" href={`tel:${del.courier.phone}`}>Позвонить</a></> : null}</p>
        ) : null}
        {del.payOnDelivery && del.status !== "failed" && del.status !== "delivered" && o.paymentStatus !== "paid" && !isTerminal(o.status) ? (
          <p className="mt-2 text-sm text-muted">Оплатите картой при получении. Ссылку на оплату получит курьер.</p>
        ) : null}
      </> : null}
    </Surface>
  );
}

function PickupOffer({ o }: { o: OrderT }) {
  const api = useApi();
  const qc = useQueryClient();
  const orderKey = ["order", o.id];
  const choose = useMutation({
    mutationFn: () => api.orders.choosePickup(o.id),
    onSuccess: async (order) => {
      await qc.cancelQueries({ queryKey: orderKey });
      qc.setQueryData<OrderT>(orderKey, order);
      void qc.invalidateQueries({ queryKey: ["eta", o.id] });
    },
    onError: () => { void qc.invalidateQueries({ queryKey: orderKey }); },
  });

  if (o.paymentStatus === "paid") {
    return <Notice tone="info" className="mt-3">{o.status === "ready" ? "Курьер не найден. Заказ оплачен и готов к самовывозу в ресторане." : "Курьер не найден. Заказ оплачен, забрать его в ресторане можно будет после приготовления."}</Notice>;
  }
  const canChoosePickup = o.paymentMethod === "courier_card" && ["accepted", "cooking", "ready"].includes(o.status);
  const confirmedNoCourier = o.delivery?.status === "failed" && o.delivery.failReason === "no_courier";
  const verifying = o.paymentStatus === "unknown" || o.paymentStatus === "authorized";
  return (
    <div className="mt-3 grid justify-items-start gap-3">
      <Notice tone="info">
        Курьер не найден. Оплата пока не подтверждена.
        {canChoosePickup ? " Вы можете забрать заказ в ресторане. После сверки платежа касса примет оплату, если деньги ещё не списаны." : ""}
        {verifying ? " Проверяем платёж. Дождитесь обновления статуса перед поездкой в ресторан." : ""}
      </Notice>
      {canChoosePickup ? <Button variant="primary" disabled={choose.isPending || !confirmedNoCourier} onClick={() => choose.mutate()}>{choose.isPending ? "Меняем способ получения…" : "Выбрать самовывоз"}</Button> : null}
      {choose.error ? <Notice>{errorText(choose.error, undefined, { ORDER_STATE_CONFLICT: "Способ получения сейчас изменить нельзя. Проверьте обновлённый статус заказа." })}</Notice> : null}
    </div>
  );
}

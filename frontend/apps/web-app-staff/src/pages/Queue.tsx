import { useState } from "react";
import { Link, useNavigate } from "react-router";
import { useInfiniteQuery, useQueries, useQueryClient } from "@tanstack/react-query";
import type { FulfillmentType, OrderStatus, StaffOrder } from "@fp/api";
import { Badge, Button, DataTable, Empty, Field, Icon, Notice, PageTitle, Price, Skeleton, StatusPill, Surface, Tabs, errorText, fmtTime, useApi } from "@fp/ui";
import { useWorkplace } from "../app/workplace";
import { ago, ToneBadge, useNow } from "../components/bits";
import { CHANNEL_LABEL, ORDER_NUMBER, itemsSummary, payBadge } from "../lib/order";

/** Вкладки очереди — статусы заказа (UC-STF-10). Сервер сам исключает завершённые, если `status` не задан, поэтому у «Истории» он явный. */
const TABS: { id: string; label: string; status: OrderStatus[]; sort: "oldest" | "newest"; empty: string }[] = [
  { id: "new", label: "Входящие", status: ["pending_payment", "accepted"], sort: "oldest", empty: "Новых заказов нет." },
  { id: "cooking", label: "Готовятся", status: ["cooking"], sort: "oldest", empty: "Сейчас ничего не готовится." },
  { id: "ready", label: "Готовы", status: ["ready"], sort: "oldest", empty: "Готовых заказов нет." },
  { id: "route", label: "В пути", status: ["on_delivery"], sort: "oldest", empty: "Нет заказов в пути." },
  { id: "history", label: "История", status: ["handed_over", "delivered", "closed", "not_received", "cancelled"], sort: "newest", empty: "Завершённых заказов пока нет." },
];
const PAGE = 50;
const POLL_MS = 5_000;

/** Главный экран кассы: поиск по номеру и очередь заказов ресторана (UC-STF-01, UC-STF-10). */
export function Queue() {
  const api = useApi();
  const qc = useQueryClient();
  const nav = useNavigate();
  const wp = useWorkplace();
  const rid = wp.current!.id;
  const tz = wp.current!.timezone;
  const now = useNow();

  const [tab, setTab] = useState(TABS[0]!.id);
  const [fulfillment, setFulfillment] = useState<FulfillmentType | "">("");
  const active = TABS.find((t) => t.id === tab)!;
  const fl = fulfillment || undefined;

  /* ---- поиск по номеру ---- */
  const [number, setNumber] = useState("");
  const [searchErr, setSearchErr] = useState<string | null>(null);
  const [searching, setSearching] = useState(false);
  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    const n = number.trim().toUpperCase();
    if (!ORDER_NUMBER.test(n)) { setSearchErr("Номер не по формату. Пример: R1-261108-0007."); return; }
    setSearchErr(null); setSearching(true);
    try {
      const o = await qc.fetchQuery({ queryKey: ["staff-order", n], queryFn: () => api.orders.search(n), staleTime: 0 });
      nav(`/o/${encodeURIComponent(o.number)}`);
    } catch (err) {
      setSearchErr(errorText(err, undefined, { ORDER_NOT_FOUND: "Заказ не найден. Проверьте номер: возможно, он из другого ресторана." }));
    } finally { setSearching(false); }
  };

  /* ---- очередь активной вкладки ---- */
  const list = useInfiniteQuery({
    queryKey: ["queue", rid, tab, fl],
    queryFn: ({ pageParam, signal }) => api.orders.queue({ restaurantId: rid, status: active.status, fulfillment: fl, sort: active.sort, limit: PAGE, offset: pageParam }, signal),
    initialPageParam: 0,
    getNextPageParam: (last) => (last.offset + last.items.length < last.total ? last.offset + last.items.length : undefined),
    refetchInterval: POLL_MS,
    // держим прежний список только при смене фильтра внутри вкладки; при переходе на другую вкладку — скелет, а не чужое пустое состояние
    placeholderData: (prev, prevQuery) => (prevQuery?.queryKey[2] === tab ? prev : undefined),
  });
  const items: StaffOrder[] = list.data?.pages.flatMap((p) => p.items) ?? [];
  const total = list.data?.pages[0]?.total ?? 0;

  /* ---- счётчики остальных вкладок: легкий запрос на одну запись, берём только total ---- */
  const counts = useQueries({
    queries: TABS.map((t) => ({
      queryKey: ["queue-count", rid, t.id, fl],
      queryFn: ({ signal }: { signal: AbortSignal }) => api.orders.queue({ restaurantId: rid, status: t.status, fulfillment: fl, limit: 1 }, signal),
      refetchInterval: POLL_MS * 2,
      // «История» растёт бесконечно — счётчик на ней только путает
      enabled: t.id !== "history",
    })),
  });

  return (
    <div className="grid grid-cols-1 gap-5">
      <PageTitle sub={wp.current!.name}>Касса</PageTitle>

      <Surface>
        <form onSubmit={submit} className="grid gap-3 sm:grid-cols-[minmax(0,320px)_auto] sm:items-end sm:justify-start" role="search" aria-label="Поиск заказа по номеру">
          <Field label="Номер заказа" value={number} autoComplete="off" autoCapitalize="characters" spellCheck={false} icon="search"
            placeholder="R1-261108-0007" onChange={(e) => { setNumber(e.target.value); setSearchErr(null); }} />
          <Button type="submit" disabled={!number.trim()} loading={searching}>{searching ? "Ищем…" : "Найти заказ"}</Button>
          {searchErr ? <Notice className="sm:col-span-2">{searchErr}</Notice> : null}
        </form>
      </Surface>

      <div className="flex min-w-0 flex-wrap items-center justify-between gap-3">
        <Tabs label="Статус заказов" panelId="queue-results" selected={tab} onChange={setTab} className="max-w-full"
          items={TABS.map((t, i) => {
            const n = counts[i]?.data?.total;
            return { id: t.id, label: <>{t.label}{n !== undefined && t.id !== "history" ? <span className="min-w-5 rounded-full bg-white px-1 text-center text-xs text-ink" aria-label={`заказов: ${n}`}>{n}</span> : null}</> };
          })} />
        <label className="flex items-center gap-2 text-sm font-semibold">
          Получение
          <select value={fulfillment} onChange={(e) => setFulfillment(e.target.value as FulfillmentType | "")} className="fp-control !w-auto font-normal">
            <option value="">Любое</option>
            <option value="pickup">Самовывоз</option>
            <option value="delivery">Доставка</option>
          </select>
        </label>
      </div>

      <section id="queue-results" role="tabpanel" aria-labelledby={`queue-results-${tab}`} aria-busy={list.isFetching} className="min-w-0">
        {list.isLoading ? (
          <div role="status" aria-label="Загружаем очередь" className="grid gap-2"><Skeleton className="h-12" /><Skeleton className="h-16" /><Skeleton className="h-16" /></div>
        ) : list.isError ? (
          <Notice>{errorText(list.error, "Не удалось загрузить очередь.")} <button className="font-bold underline" onClick={() => void list.refetch()}>Повторить</button></Notice>
        ) : items.length === 0 ? (
          <Empty title={active.empty} />
        ) : (
          <>
            <DataTable label="Заказы ресторана" headings={["Заказ", "Получение и состав", "Статус", "Оплата", <span className="block text-right">Сумма</span>]}>
              {items.map((o) => <Row key={o.id} o={o} tz={tz} now={now} />)}
            </DataTable>
            <div className="mt-4 flex flex-wrap items-center justify-between gap-3 text-sm text-muted">
              <span>Показано {items.length} из {total}</span>
              {list.hasNextPage ? <Button variant="outline" disabled={list.isFetchingNextPage} onClick={() => void list.fetchNextPage()}>{list.isFetchingNextPage ? "Загружаем…" : "Показать ещё"}</Button> : null}
            </div>
          </>
        )}
      </section>
    </div>
  );
}

function Row({ o, tz, now }: { o: StaffOrder; tz: string; now: number }) {
  const pay = payBadge(o);
  const who = [o.contact?.name, o.contact?.phone].filter(Boolean).join(" · ");
  return (
    <tr>
      <td className="min-w-32 align-top">
        <Link to={`/o/${encodeURIComponent(o.number)}`} className="lt-num inline-flex min-h-9 items-center gap-1 whitespace-nowrap rounded-sm font-bold text-ink underline underline-offset-2">
          {o.number}<Icon name="arrowRight" size={16} />
        </Link>
        <p className="whitespace-nowrap text-xs text-muted">{fmtTime(o.createdAt, tz)} · {ago(o.createdAt, now)}</p>
      </td>
      <td className="min-w-40 align-top">
        <p className="font-medium">{o.fulfillment.type === "pickup" ? "Самовывоз" : "Доставка"}</p>
        <p className="text-muted">{itemsSummary(o)}</p>
        {who ? <p className="text-xs text-muted">{who}</p> : null}
      </td>
      <td className="min-w-28 align-top">
        <StatusPill status={o.status} />
        {o.channel === "staff_fax" ? <div className="mt-1"><Badge>{CHANNEL_LABEL.staff_fax}</Badge></div> : null}
      </td>
      <td className="min-w-28 align-top"><ToneBadge tone={pay.tone}>{pay.text}</ToneBadge></td>
      <td className="text-right align-top"><Price money={o.total} /></td>
    </tr>
  );
}

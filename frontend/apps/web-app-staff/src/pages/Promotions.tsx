import { useState } from "react";
import { Link } from "react-router";
import { useInfiniteQuery } from "@tanstack/react-query";
import type { Promotion, PromotionScope, PromotionStatus } from "@fp/api";
import { Button, DataTable, Empty, Icon, Notice, PageTitle, Skeleton, Tabs, buttonStyle, errorText, useApi } from "@fp/ui";
import { useStaffAuth } from "../app/auth";
import { useWorkplace } from "../app/workplace";
import { ToneBadge, useNow } from "../components/bits";
import { PHASE_LABEL, PHASE_TONE, conditionsText, discountText, fmtPeriod, phaseOf } from "../lib/promo";

const FILTERS: { id: string; label: string; status?: PromotionStatus[] }[] = [
  { id: "all", label: "Все" },
  { id: "draft", label: "Черновики", status: ["draft"] },
  { id: "active", label: "Действующие", status: ["active"] },
  { id: "completed", label: "Завершённые", status: ["completed"] },
];
const PAGE = 20;

/** Управление акциями: список (UC-PRM-08) со всеми статусами — черновики и завершённые тоже. Владелец видит свои local, HQ — все. */
export function Promotions() {
  const api = useApi();
  const auth = useStaffAuth();
  const wp = useWorkplace();
  const now = useNow();
  const [filter, setFilter] = useState("all");
  const [scope, setScope] = useState<PromotionScope | "">("");
  const [restaurantId, setRestaurantId] = useState("");
  const f = FILTERS.find((x) => x.id === filter)!;

  const list = useInfiniteQuery({
    queryKey: ["promotions", filter, scope, restaurantId],
    queryFn: ({ pageParam }) => api.promotions.manage({ status: f.status, scope: scope || undefined, restaurantId: restaurantId || undefined, limit: PAGE, offset: pageParam }),
    initialPageParam: 0,
    getNextPageParam: (last) => (last.offset + last.items.length < last.total ? last.offset + last.items.length : undefined),
    retry: false,
  });
  const items = list.data?.pages.flatMap((p) => p.items) ?? [];
  const total = list.data?.pages[0]?.total ?? 0;
  const byId = new Map(wp.restaurants.map((r) => [r.id, r]));

  return (
    <div className="grid gap-5">
      <PageTitle sub={auth.isHq ? "Национальные и локальные акции сети" : "Акции ваших ресторанов"}
        actions={<Link to="/promotions/new" className={buttonStyle()}><Icon name="plus" size={16} />Новая акция</Link>}>Акции</PageTitle>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <Tabs label="Статус акции" panelId="promotion-results" items={FILTERS} selected={filter} onChange={setFilter} className="max-w-full" />
        <div className="flex flex-wrap items-center gap-3">
          {auth.isHq ? (
            <label className="flex items-center gap-2 text-sm font-semibold">Охват
              <select value={scope} onChange={(e) => setScope(e.target.value as PromotionScope | "")} className="fp-control !w-auto max-w-full font-normal">
                <option value="">Любой</option><option value="national">Национальные</option><option value="local">Локальные</option>
              </select>
            </label>
          ) : null}
          {wp.restaurants.length > 1 ? (
            <label className="flex items-center gap-2 text-sm font-semibold">Ресторан
              <select value={restaurantId} onChange={(e) => setRestaurantId(e.target.value)} className="fp-control !w-auto max-w-48 font-normal">
                <option value="">Все</option>{wp.restaurants.map((r) => <option key={r.id} value={r.id}>{r.name}</option>)}
              </select>
            </label>
          ) : null}
        </div>
      </div>

      <section id="promotion-results" role="tabpanel" aria-labelledby={`promotion-results-${filter}`} aria-busy={list.isFetching}>
        {list.isLoading ? <div role="status" aria-label="Загружаем акции" className="grid gap-3"><Skeleton className="h-24 rounded-card" /><Skeleton className="h-24 rounded-card" /></div>
          : list.isError ? <Notice>{errorText(list.error, "Не удалось загрузить акции.")} <button className="font-bold underline" onClick={() => void list.refetch()}>Повторить</button></Notice>
          : items.length === 0 ? <Empty title="Акций нет">Создайте первую: черновик можно проверить и активировать, когда будете готовы.</Empty>
          : (
            <>
              <DataTable label="Управление акциями" headings={["Акция", "Статус", "Период", <span className="block text-right">Скидка</span>]}>
                {items.map((p) => <Row key={p.id} p={p} restaurant={p.restaurantId ? byId.get(p.restaurantId)?.name : undefined}
                  tz={(p.restaurantId ? byId.get(p.restaurantId) : wp.current)?.timezone} now={now} />)}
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

function Row({ p, restaurant, tz, now }: { p: Promotion; restaurant?: string; tz?: string; now: number }) {
  const ph = phaseOf(p, now);
  return (
    <tr>
      <td className="min-w-44 align-top">
        <Link to={`/promotions/${p.id}`} className="inline-flex min-h-9 items-center gap-1 rounded-sm font-semibold underline underline-offset-2">
          {p.title}<Icon name="arrowRight" size={16} className="shrink-0" />
        </Link>
        <p className="text-xs text-muted">{p.scope === "national" ? "Вся сеть" : restaurant ?? "Ресторан"}</p>
        <p className="text-xs text-muted">{conditionsText(p)} · приоритет {p.priority}</p>
      </td>
      <td className="min-w-32 align-top"><ToneBadge tone={PHASE_TONE[ph]}>{PHASE_LABEL[ph]}</ToneBadge></td>
      <td className="min-w-32 align-top text-muted">{fmtPeriod(p.startsAt, p.endsAt, tz)}</td>
      <td className="fp-financial whitespace-nowrap text-right align-top font-bold">{discountText(p.discount, p.currency)}</td>
    </tr>
  );
}

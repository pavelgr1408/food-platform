import { useQuery } from "@tanstack/react-query";
import type { PromotionPublic } from "@fp/api";
import { formatBasisPoints, formatMoney } from "@fp/shared";
import { useApi } from "../app/api-context";
import { Empty, Notice, Spinner } from "./ui";

export function PromotionCatalog({ restaurantId }: { restaurantId?: string }) {
  const api = useApi();
  const national = restaurantId === undefined;
  const promotions = useQuery({
    queryKey: ["promotions", restaurantId],
    queryFn: () => api.promotions.list(restaurantId),
    retry: false,
  });

  if (promotions.isError) {
    return (
      <Notice className="mb-5">
        Не удалось загрузить акции.{" "}
        <button type="button" className="inline-flex min-h-11 items-center font-semibold underline"
          onClick={() => void promotions.refetch()} disabled={promotions.isFetching}>
          {promotions.isFetching ? "Загружаем акции…" : "Повторить загрузку акций"}
        </button>
      </Notice>
    );
  }
  if (promotions.isPending) return national ? <Spinner label="Загружаем акции…" /> : null;
  if (!promotions.data.length) return national ? <Empty title="Национальных акций пока нет" /> : null;

  return <PromotionCards list={promotions.data} />;
}

function PromotionCards({ list }: { list: PromotionPublic[] }) {
  const fmt = (d: string) => new Date(d).toLocaleDateString("ru-RU", { day: "numeric", month: "long" });
  return (
    <section aria-label="Акции" className="mb-6 grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
      {list.map((p) => (
        <article key={p.id} className="rounded-card border border-line bg-highlight p-4">
          <p className="fp-financial text-xl font-bold text-success-strong">
            {p.discount.type === "percent" ? `−${formatBasisPoints(p.discount.value)}` : `−${formatMoney(p.discount.value, p.currency ?? "RUB")}`}
          </p>
          <h2 className="mt-1 break-words font-semibold">{p.title}</h2>
          {p.description ? <p className="mt-1 break-words text-sm text-muted">{p.description}</p> : null}
          <p className="mt-2 text-sm text-muted">
            {p.conditions?.minSubtotal ? `от ${formatMoney(p.conditions.minSubtotal, p.currency ?? "RUB")} · ` : ""}
            {p.conditions?.fulfillment === "pickup" ? "самовывоз · " : p.conditions?.fulfillment === "delivery" ? "доставка · " : ""}
            {p.conditions?.menuItemIds?.length ? "на отдельные блюда · " : ""}
            {fmt(p.startsAt)} – {fmt(p.endsAt)}
          </p>
        </article>
      ))}
    </section>
  );
}

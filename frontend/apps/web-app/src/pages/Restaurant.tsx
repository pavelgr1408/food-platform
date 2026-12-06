import { useEffect, useMemo, useRef, useState } from "react";
import { Link, useParams } from "react-router";
import { useMutation, useQuery } from "@tanstack/react-query";
import { isApiError, type MenuItem, type PromotionPublic, type RestaurantDetails } from "@fp/api";
import { formatBasisPoints, formatMoney } from "@fp/shared";
import { fullAddress } from "../lib/format";
import { useApi } from "../app/api-context";
import { Badge, Button, Chip, ContentGrid, Empty, Icon, IconButton, Notice, Price, QtyStepper, SearchInput, Skeleton, Surface, buttonStyle } from "../components/ui";
import { Cover, Thumb, imageOf } from "../components/art";
import { Modal } from "../components/Modal";
import { lineKey, useCart } from "../lib/cart";
import { errorText } from "../lib/errors";
import { scheduleRows, upcomingExceptions } from "../lib/schedule";

type Pending = { item: MenuItem; mods: string[]; qty: number };

export function Restaurant() {
  const { restaurantId = "" } = useParams();
  const api = useApi();
  const cart = useCart();

  const rest = useQuery({ queryKey: ["restaurant", restaurantId], queryFn: () => api.restaurants.get(restaurantId), retry: false });
  const menu = useQuery({ queryKey: ["menu", restaurantId], queryFn: () => api.restaurants.menu(restaurantId), retry: false });
  const promos = useQuery({ queryKey: ["promotions", restaurantId], queryFn: () => api.promotions.list(restaurantId), retry: false });

  const [picked, setPicked] = useState<{ item: MenuItem; category: string } | null>(null);
  const [switchTo, setSwitchTo] = useState<Pending | null>(null);
  const [flash, setFlash] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [active, setActive] = useState<string | null>(null);
  const flashTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(flashTimer.current), []);
  const say = (text: string) => { setFlash(text); clearTimeout(flashTimer.current); flashTimer.current = setTimeout(() => setFlash(null), 3000); };

  const add = useMutation({
    mutationFn: (v: Pending) => cart.addItem(restaurantId, { menuItemId: v.item.id, quantity: v.qty, modifierIds: v.mods }),
    onSuccess: (_c, v) => { setPicked(null); setSwitchTo(null); say(`«${v.item.name}» в корзине`); },
  });
  const bump = useMutation({
    mutationFn: (v: { item: MenuItem; delta: number }) => cart.bump(restaurantId, v.item.id, v.delta),
    onSuccess: (_c, v) => { if (v.delta > 0) say(`«${v.item.name}» в корзине`); },
    onError: (e) => say(errorText(e)),
  });

  const otherRestaurant = !!cart.cartId && cart.restaurantId !== restaurantId;
  /** UC-CRT-01: смена ресторана = новая корзина, сначала спросить. */
  const request = (p: Pending) => {
    if (otherRestaurant && cart.count > 0) { setPicked(null); setSwitchTo(p); return; }
    if (otherRestaurant) cart.startNew();
    add.mutate(p);
  };
  const quick = (item: MenuItem, delta: number) => {
    if (otherRestaurant && cart.count > 0) { setSwitchTo({ item, mods: [], qty: 1 }); return; }
    if (otherRestaurant) cart.startNew();
    bump.mutate({ item, delta });
  };

  const inCart = (id: string) => (cart.restaurantId === restaurantId ? (cart.cart?.items ?? []).filter((i) => i.menuItemId === id).reduce((n, i) => n + i.quantity, 0) : 0);
  const mineCount = cart.restaurantId === restaurantId ? cart.count : 0;

  const q = search.trim().toLowerCase();
  const categories = useMemo(() => {
    const cats = menu.data?.categories ?? [];
    if (!q) return cats;
    return cats.map((c) => ({ ...c, items: c.items.filter((i) => `${i.name} ${i.description ?? ""}`.toLowerCase().includes(q)) })).filter((c) => c.items.length > 0);
  }, [menu.data, q]);

  // подсветка текущей категории при прокрутке
  useEffect(() => {
    if (typeof IntersectionObserver === "undefined" || categories.length === 0) return;
    const els = categories.map((c) => document.getElementById(`cat-${c.id}`)).filter((e): e is HTMLElement => !!e);
    const io = new IntersectionObserver((entries) => {
      const top = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)[0];
      if (top) setActive(top.target.id.replace("cat-", ""));
    }, { rootMargin: "-130px 0px -65% 0px" });
    els.forEach((e) => io.observe(e));
    return () => io.disconnect();
  }, [categories]);
  const tabsRef = useRef<HTMLElement>(null);
  useEffect(() => {
    tabsRef.current?.querySelector<HTMLElement>('[aria-current="true"]')?.scrollIntoView?.({ block: "nearest", inline: "center" });
  }, [active]);
  const jump = (id: string) => {
    setActive(id);
    const reducedMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    document.getElementById(`cat-${id}`)?.scrollIntoView({ behavior: reducedMotion ? "auto" : "smooth", block: "start" });
  };

  if (rest.isLoading) return <RestaurantSkeleton />;
  if (rest.isError) {
    return (
      <Empty page title={isApiError(rest.error) && rest.error.status === 404 ? "Ресторан недоступен" : "Не удалось загрузить ресторан"}>
        <p>{errorText(rest.error)}</p>
        <Link to="/" className="mt-3 inline-block font-semibold underline">К списку ресторанов</Link>
      </Empty>
    );
  }
  const r = rest.data!;
  const menuCart = mineCount > 0 ? cart.cart : null;

  return (
    <div className={mineCount > 0 ? "pb-16 xl:pb-0" : undefined}>
      <Link to="/" className={buttonStyle("ghost", "md", "mb-3 !px-2")}>
        <Icon name="arrowLeft" size={16} />К списку ресторанов
      </Link>
      <section className="mb-6 overflow-hidden rounded-3xl border border-line bg-white md:grid md:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)]">
        <Cover imageUrl={imageOf(r)} eager className="h-36 w-full md:h-full md:min-h-48" />
        <div className="min-w-0 p-4 md:p-6">
          <div className="flex flex-wrap items-start gap-2">
            <h1 className="mr-auto text-[length:var(--lt-fs-h2)] font-bold md:text-[length:var(--lt-fs-h1)]">{r.name}</h1>
            <Badge tone={r.openNow ? "ok" : "neutral"}>{r.openNow ? "Открыто" : "Закрыто"}</Badge>
          </div>
          <p className="mt-2 flex items-start gap-1.5 text-muted"><Icon name="pin" size={16} className="mt-1 shrink-0" />{fullAddress(r)}</p>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <Badge>{r.deliveryEnabled ? `Доставка до ${(r.deliveryRadiusMeters ?? 0) / 1000} км` : "Только самовывоз"}</Badge>
            <a className={buttonStyle("secondary")} target="_blank" rel="noreferrer"
              href={`https://www.openstreetmap.org/directions?to=${r.location.lat}%2C${r.location.lon}`}>Построить маршрут</a>
          </div>
          {!r.openNow ? <Notice tone="info" className="mt-3">Сейчас ресторан закрыт. Меню можно посмотреть, а оформить заказ получится в рабочее время.</Notice> : null}
          <Hours r={r} />
        </div>
      </section>

      {promos.isError ? (
        <Notice className="mb-5">
          Не удалось загрузить акции.{" "}
          <button type="button" className="inline-flex min-h-11 items-center font-semibold underline" onClick={() => void promos.refetch()} disabled={promos.isFetching}>
            {promos.isFetching ? "Загружаем акции…" : "Повторить загрузку акций"}
          </button>
        </Notice>
      ) : promos.data && promos.data.length > 0 ? <Promos list={promos.data} /> : null}

      <div className="restaurant-menu grid min-w-0 gap-x-6" data-categories={categories.length > 1 || undefined} role="region" aria-labelledby="menu-title">
        <div className="restaurant-menu-heading mb-4 flex min-w-0 flex-wrap items-center justify-between gap-3">
          <h2 id="menu-title" className="text-[length:var(--lt-fs-h2)]">Меню</h2>
          {menu.data ? (
            <SearchInput label="Поиск по меню" hideLabel value={search} onChange={(e) => setSearch(e.target.value)}
              placeholder="Найти блюдо" className="w-full sm:w-64" />
          ) : null}
        </div>

        {categories.length > 1 ? (
          <nav ref={tabsRef} aria-label="Категории" className="restaurant-categories">
            {categories.map((c) => (
              <Chip key={c.id} onClick={() => jump(c.id)} aria-current={active === c.id ? "true" : undefined}
                className="lg:justify-start lg:rounded-input">{c.name}</Chip>
            ))}
          </nav>
        ) : null}

        <div className="restaurant-products min-w-0">
          {menu.isLoading ? <MenuSkeleton /> : null}
          {menu.isError ? <Notice>{isApiError(menu.error) && menu.error.code === "MENU_NOT_FOUND" ? "Меню временно недоступно." : errorText(menu.error)}{" "}<button className="underline" onClick={() => void menu.refetch()}>Повторить</button></Notice> : null}
          {menu.data && categories.length === 0 ? (
            q ? <Empty title="Такого блюда нет">Попробуйте другое слово или <button className="font-semibold underline" onClick={() => setSearch("")}>покажите всё меню</button>.</Empty> : <Empty title="В меню пока нет блюд" />
          ) : null}
          {categories.map((c) => (
            <section key={c.id} id={`cat-${c.id}`} className="restaurant-category mb-8">
              <h3 className="mb-3 text-xl">{c.name}</h3>
              <ContentGrid className="product-grid">
                {c.items.map((it) => (
                  <ProductCard key={it.id} item={it} category={c.name} quantity={inCart(it.id)} busy={bump.isPending}
                    onOpen={() => setPicked({ item: it, category: c.name })} onChange={(delta) => quick(it, delta)} />
                ))}
              </ContentGrid>
            </section>
          ))}
        </div>

        <aside className="restaurant-cart hidden min-w-0 xl:block" aria-label="Корзина ресторана">
          <Surface>
            <h3 className="text-xl">Корзина</h3>
            {menuCart ? (
              <>
                <ul className="mt-3 divide-y divide-separator text-sm">
                  {menuCart.items.map((item) => (
                    <li key={lineKey(item)} className="flex gap-2 py-2">
                      <span className="min-w-0 flex-1 break-words">{item.name}</span>
                      <span className="fp-financial shrink-0 text-muted">× {item.quantity}</span>
                    </li>
                  ))}
                </ul>
                <p className="my-3 flex flex-wrap items-center justify-between gap-2 border-t border-separator pt-3 font-semibold">Итого <Price money={menuCart.total} /></p>
                <Link to="/cart" className={buttonStyle("primary", "md", "w-full")}>К оформлению</Link>
              </>
            ) : <p className="mt-2 text-sm text-muted">Добавьте блюда из меню.</p>}
          </Surface>
        </aside>
      </div>

      <p role="status" className={flash ? "sr-only xl:not-sr-only xl:fixed xl:bottom-6 xl:right-6 xl:z-40 xl:rounded-input xl:bg-action xl:px-4 xl:py-3 xl:text-white xl:shadow-md" : "sr-only"}>
        {flash}
      </p>
      {mineCount > 0 || flash ? (
        <div className="fixed inset-x-4 bottom-[calc(var(--lt-mobile-nav)+0.75rem)] z-40 mx-auto flex max-w-md items-center justify-between gap-2 rounded-tile border border-line bg-white py-2 pl-4 pr-2 shadow-md md:bottom-6 xl:hidden">
          <span className="min-w-0 truncate text-sm font-medium">{flash ?? `${mineCount} в корзине`}</span>
          <Link to="/cart" aria-label="Корзина" className={buttonStyle("primary", "md", "fp-financial")}><Icon name="bag" size={16} />{menuCart ? formatMoney(menuCart.total.amount, menuCart.total.currency) : "Корзина"}</Link>
        </div>
      ) : null}

      {picked ? (
        <ItemDialog item={picked.item} category={picked.category} busy={add.isPending} error={add.error} onClose={() => setPicked(null)} onAdd={(mods, qty) => request({ item: picked.item, mods, qty })} />
      ) : null}

      {switchTo ? (
        <Modal title="Начать новую корзину?" onClose={() => setSwitchTo(null)}>
          <p className="text-muted">В корзине блюда из другого ресторана. Чтобы заказать здесь, корзину придётся начать заново.</p>
          {add.error || bump.error ? <Notice className="mt-3">{errorText(add.error ?? bump.error)}</Notice> : null}
          <div className="mt-5 flex flex-wrap gap-2">
            <Button variant="primary" disabled={add.isPending || bump.isPending} onClick={() => { cart.startNew(); const p = switchTo; setSwitchTo(null); add.mutate(p); }}>Начать новую</Button>
            <Button variant="outline" onClick={() => setSwitchTo(null)}>Оставить прежнюю</Button>
          </div>
        </Modal>
      ) : null}
    </div>
  );
}

function ProductCard({ item, category, quantity, busy, onOpen, onChange }: {
  item: MenuItem; category: string; quantity: number; busy: boolean; onOpen: () => void; onChange: (delta: number) => void;
}) {
  const hasModifiers = item.modifiers.length > 0;
  return (
    <li className="flex min-w-0 flex-col overflow-hidden rounded-card border border-line bg-white">
      <button type="button" className="group min-w-0 text-left focus-visible:outline-offset-[-3px]" onClick={onOpen} aria-label={`О блюде «${item.name}»`}>
        <Thumb name={item.name} category={category} imageUrl={imageOf(item)} className={`aspect-square w-full ${item.available ? "" : "grayscale"}`} />
        <span className="block p-3 pb-0">
          <span className="block font-semibold leading-snug group-hover:underline">{item.name}</span>
          {item.description ? <span className="mt-1 line-clamp-2 text-sm text-muted">{item.description}</span> : null}
        </span>
      </button>
      <div className="mt-auto flex min-h-16 flex-wrap items-center justify-between gap-1 p-3 pt-2">
        {item.available ? <Price money={item.price} /> : <Badge>Нет в наличии</Badge>}
        {item.available && !hasModifiers && quantity > 0 ? (
          <QtyStepper label={item.name} value={quantity} busy={busy} onDec={() => onChange(-1)} onInc={() => onChange(1)} />
        ) : item.available ? (
          <div className="relative">
            <IconButton variant="secondary" icon="plus" label={hasModifiers ? `Выбрать «${item.name}»` : `Добавить «${item.name}»`}
              disabled={!hasModifiers && busy} onClick={hasModifiers ? onOpen : () => onChange(1)} />
            {hasModifiers && quantity > 0 ? <span className="absolute -end-1 -top-1 min-w-5 rounded-full bg-action px-1 text-center text-xs text-white">{quantity}</span> : null}
          </div>
        ) : null}
      </div>
    </li>
  );
}

function ItemDialog({ item, category, onClose, onAdd, busy, error }: { item: MenuItem; category: string; onClose: () => void; onAdd: (mods: string[], qty: number) => void; busy: boolean; error: unknown }) {
  const [mods, setMods] = useState<Set<string>>(new Set());
  const [qty, setQty] = useState(1);
  // UC-MNU-02: предпросмотр на клиенте, истина — ответ сервера
  const unit = useMemo(() => item.price.amount + item.modifiers.filter((m) => mods.has(m.id)).reduce((s, m) => s + m.price.amount, 0), [item, mods]);
  const toggle = (id: string) => setMods((s) => { const n = new Set(s); if (n.has(id)) n.delete(id); else if (n.size < 20) n.add(id); return n; });
  return (
    <Modal title={item.name} onClose={onClose}
      hero={<Thumb name={item.name} category={category} imageUrl={imageOf(item)} className={`h-44 w-full [@media(max-height:700px)]:h-28 ${item.available ? "" : "grayscale"}`} />}
      footer={item.available ? (
        <>
          <div className="mb-3 flex items-center justify-between">
            <span className="font-semibold">Количество</span>
            <QtyStepper label={item.name} value={qty} onDec={() => setQty((q) => Math.max(1, q - 1))} onInc={() => setQty((q) => Math.min(99, q + 1))} />
          </div>
          {error ? <Notice className="mb-3">{errorText(error)}</Notice> : null}
          <Button variant="primary" cta className="w-full" disabled={busy} onClick={() => onAdd([...mods], qty)}>
            {busy ? "Добавляем…" : `В корзину · ${formatMoney(unit * qty, item.price.currency)}`}
          </Button>
        </>
      ) : <Button variant="outline" className="w-full" onClick={onClose}>Закрыть</Button>}>
      {item.description ? <p className="mb-3 text-muted">{item.description}</p> : null}
      {!item.available ? <Notice className="mb-3" tone="info">Сейчас этого блюда нет в наличии.</Notice> : null}
      {item.available && item.modifiers.length > 0 ? (
        <fieldset className="mb-4">
          <legend className="mb-2 font-semibold">Добавки</legend>
          <ul className="grid gap-2">
            {item.modifiers.map((m) => (
              <li key={m.id}>
                <label className={`flex min-h-[var(--lt-tap)] items-center gap-3 rounded-input border-2 px-4 ${mods.has(m.id) ? "border-ink bg-highlight" : "border-control"} ${m.available ? "cursor-pointer" : "opacity-50"}`}>
                  <input type="checkbox" className="size-5 shrink-0" disabled={!m.available} checked={mods.has(m.id)} onChange={() => toggle(m.id)} />
                  <span className="flex-1">{m.name}{m.available ? "" : " — нет в наличии"}</span>
                  <span className="font-semibold">+{formatMoney(m.price.amount, m.price.currency)}</span>
                </label>
              </li>
            ))}
          </ul>
        </fieldset>
      ) : null}
    </Modal>
  );
}

function Hours({ r }: { r: Pick<RestaurantDetails, "workingHours" | "scheduleExceptions" | "timezone"> }) {
  const rows = scheduleRows(r);
  const ex = upcomingExceptions(r);
  const local = typeof Intl !== "undefined" ? Intl.DateTimeFormat().resolvedOptions().timeZone : r.timezone;
  return (
    <details className="mt-3">
      <summary className="inline-flex min-h-[var(--lt-tap)] cursor-pointer items-center font-semibold underline">График работы</summary>
      {local !== r.timezone ? <p className="text-sm text-muted">Время в часовом поясе ресторана: {r.timezone}</p> : null}
      <table className="mt-2 w-full max-w-sm text-sm">
        <tbody>
          {rows.map((d) => (
            <tr key={d.day} className="border-b border-line"><th scope="row" className="py-1 pr-4 text-left font-medium">{d.name}</th><td>{d.intervals.length ? d.intervals.join(", ") : "выходной"}</td></tr>
          ))}
        </tbody>
      </table>
      {ex.length ? (
        <div className="mt-3 text-sm">
          <p className="font-semibold">Особые дни</p>
          <ul>{ex.map((e) => <li key={e.date}>{e.date}: {e.text}{e.note ? ` — ${e.note}` : ""}</li>)}</ul>
        </div>
      ) : null}
    </details>
  );
}

function Promos({ list }: { list: PromotionPublic[] }) {
  const fmt = (d: string) => new Date(d).toLocaleDateString("ru-RU", { day: "numeric", month: "long" });
  return (
    <section aria-label="Акции" className="mb-6 grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
      {list.map((p) => (
        <article key={p.id} className="rounded-card border border-line bg-highlight p-4">
          <p className="fp-financial text-xl font-bold text-success-strong">
            {p.discount.type === "percent" ? `−${formatBasisPoints(p.discount.value)}` : `−${formatMoney(p.discount.value, p.currency ?? "RUB")}`}
          </p>
          <h3 className="mt-1 font-semibold">{p.title}</h3>
          {p.description ? <p className="mt-1 text-sm text-muted">{p.description}</p> : null}
          <p className="mt-2 text-sm text-muted">
            {p.conditions?.minSubtotal ? `от ${formatMoney(p.conditions.minSubtotal, p.currency ?? "RUB")} · ` : ""}
            {p.conditions?.fulfillment === "pickup" ? "самовывоз · " : p.conditions?.fulfillment === "delivery" ? "доставка · " : ""}
            {fmt(p.startsAt)} – {fmt(p.endsAt)}
          </p>
        </article>
      ))}
    </section>
  );
}

function RestaurantSkeleton() {
  return <div aria-busy="true" role="status" aria-label="Загружаем ресторан" className="grid gap-4"><Skeleton className="h-40 rounded-card" /><Skeleton className="h-40 rounded-card" /><Skeleton className="h-32 rounded-card" /></div>;
}
function MenuSkeleton() {
  return <ul aria-busy="true" role="status" aria-label="Загружаем меню" className="product-grid grid gap-4">{[0, 1, 2, 3].map((i) => <li key={i}><Skeleton className="aspect-square" /><Skeleton className="mt-3 h-12 w-4/5" /></li>)}</ul>;
}

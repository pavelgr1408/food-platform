import { useLayoutEffect, useMemo, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useInfiniteQuery } from "@tanstack/react-query";
import { isApiError, type RestaurantPage, type RestaurantSearchParams, type RestaurantSummary } from "@fp/api";
import { useApi } from "../app/api-context";
import { Badge, Button, Chip, ContentGrid, Empty, Field, Icon, Notice, Skeleton, Surface } from "../components/ui";
import { Cover, imageOf } from "../components/art";
import { MapPicker, type LatLon } from "../components/LazyMap";
import { errorText } from "../lib/errors";
import { fullAddress } from "../lib/format";

const PAGE = 20;
const CATALOG_GRID = "sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4";
const CITIES = ["Москва", "Санкт-Петербург", "Казань", "Екатеринбург"];
const km = (m: number) => (m >= 1000 ? `${(m / 1000).toFixed(1).replace(".0", "")} км` : `${m} м`);
const inRange = (v: string, lo: number, hi: number) => v.trim() !== "" && Number.isFinite(+v.replace(",", ".")) && +v.replace(",", ".") >= lo && +v.replace(",", ".") <= hi;
const geoErrors: Record<number, string> = {
  1: "Доступ к геолокации заблокирован. Разрешите его для сайта в браузере и проверьте настройки геолокации устройства.",
  2: "Устройство не смогло определить местоположение. Проверьте службы геолокации и подключение к сети.",
  3: "Определение местоположения заняло слишком много времени. Попробуйте ещё раз.",
};

/** UC-CAT-01…07: центр поиска (геолокация/пин/город), фильтры, радиус, список и пустая выдача по hint. */
export function Home() {
  const api = useApi();
  const [sp, setSp] = useSearchParams();
  const lat = sp.get("lat"), lon = sp.get("lon");
  const center: LatLon | null = lat && lon ? { lat: +lat, lon: +lon } : null;
  const address = sp.get("address") ?? "";
  const deliveryOnly = sp.get("deliveryOnly") === "1";
  const openNow = sp.get("openNow") === "1";
  const radius = Number(sp.get("radius") ?? 5000);

  const [addrDraft, setAddrDraft] = useState(address);
  const [radiusDraft, setRadiusDraft] = useState(radius);
  const [latDraft, setLatDraft] = useState(lat ?? "");
  const [lonDraft, setLonDraft] = useState(lon ?? "");
  const [geoErr, setGeoErr] = useState<string | null>(null);
  const [locating, setLocating] = useState(false);
  const [locationVersion, setLocationVersion] = useState(0);
  const [showMap, setShowMap] = useState(true);
  const addrRef = useRef<HTMLInputElement>(null);
  const latRef = useRef<HTMLInputElement>(null);
  const locationRequest = useRef<symbol | null>(null);
  const latestSearch = useRef(sp);
  useLayoutEffect(() => { latestSearch.current = sp; }, [sp]);
  useLayoutEffect(() => () => { locationRequest.current = null; }, []);

  const cancelLocation = () => {
    locationRequest.current = null;
    setLocating(false);
    setGeoErr(null);
  };

  const patch = (changes: Record<string, string | null>) => {
    const next = new URLSearchParams(latestSearch.current);
    for (const [k, v] of Object.entries(changes)) {
      if (v === null || v === "") next.delete(k); else next.set(k, v);
    }
    setSp(next, { replace: true });
  };
  const setCenter = (p: LatLon) => {
    cancelLocation();
    setAddrDraft("");
    setLatDraft(String(p.lat)); setLonDraft(String(p.lon));
    patch({ lat: String(p.lat), lon: String(p.lon), address: null });
  };
  // Координаты применяются целиком и только когда оба значения верны: пока человек печатает «5», запрос не уходит.
  const applyCoords = () => {
    if (inRange(latDraft, -90, 90) && inRange(lonDraft, -180, 180)) setCenter({ lat: +latDraft.replace(",", "."), lon: +lonDraft.replace(",", ".") });
  };
  const coordErr = (v: string, lo: number, hi: number, other: string) =>
    v && !inRange(v, lo, hi) ? `От ${lo} до ${hi}` : !v && other ? "Укажите и это значение" : null;

  const params: RestaurantSearchParams = useMemo(() => ({
    lat: center?.lat, lon: center?.lon,
    address: center ? undefined : address || undefined,
    deliveryOnly: deliveryOnly || undefined, openNow: openNow || undefined,
    radiusMeters: center || address ? radius : undefined, limit: PAGE,
  }), [center?.lat, center?.lon, address, deliveryOnly, openNow, radius]); // eslint-disable-line react-hooks/exhaustive-deps

  const q = useInfiniteQuery({
    queryKey: ["restaurants", params],
    queryFn: ({ pageParam, signal }) => api.restaurants.search({ ...params, offset: pageParam }, signal),
    initialPageParam: 0,
    getNextPageParam: (last: RestaurantPage) => (last.offset + last.items.length < last.total ? last.offset + last.limit : undefined),
  });
  const items = useMemo(() => q.data?.pages.flatMap((p) => p.items) ?? [], [q.data]);
  const markers = useMemo(() => items.map((r) => ({ id: r.id, name: r.name, at: r.location })), [items]);
  const page = q.data?.pages[0];
  const total = page?.total;
  const hint = page?.hint;
  const searchCenter = center ?? page?.center ?? null;
  const approximate = !center && !!address && !!page?.center;

  const locate = () => {
    setGeoErr(null);
    if (!window.isSecureContext) return setGeoErr("Для геолокации откройте сайт по HTTPS или через localhost.");
    if (!navigator.geolocation) return setGeoErr("Браузер не поддерживает геолокацию.");
    const request = Symbol();
    locationRequest.current = request;
    setLocating(true);
    navigator.geolocation.getCurrentPosition(
      (p) => {
        if (locationRequest.current !== request) return;
        setShowMap(true);
        setLocationVersion((version) => version + 1);
        setCenter({ lat: +p.coords.latitude.toFixed(6), lon: +p.coords.longitude.toFixed(6) });
      },
      ({ code }) => {
        if (locationRequest.current !== request) return;
        locationRequest.current = null;
        setLocating(false);
        setGeoErr(geoErrors[code] ?? "Не удалось определить местоположение.");
      },
      { timeout: 8000 },
    );
  };
  const searchAddress = (v: string) => { cancelLocation(); setAddrDraft(v); patch({ address: v.trim() || null, lat: null, lon: null }); setLatDraft(""); setLonDraft(""); };
  const reset = () => { cancelLocation(); setAddrDraft(""); setLatDraft(""); setLonDraft(""); setSp(new URLSearchParams(), { replace: true }); };
  const filtered = !!(center || address || deliveryOnly || openNow);

  return (
    <div>
      <section className="mb-8 grid overflow-hidden rounded-3xl bg-feature-surface md:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]" aria-labelledby="marketplace-title">
        <div className="min-w-0 px-4 py-6 sm:px-6 lg:p-8 xl:p-10">
          <h1 id="marketplace-title" className="text-[length:var(--lt-fs-h1)] font-bold leading-tight md:text-[length:var(--lt-fs-hero)]">Рестораны рядом</h1>
          <p className="mt-2 text-muted">Закажите с доставкой или заберите сами.</p>
          <form className="mt-5 grid gap-2 xl:grid-cols-[minmax(0,1fr)_auto]" role="search" onSubmit={(e) => { e.preventDefault(); searchAddress(addrDraft); }}>
            <Field icon="search" ref={addrRef} label="Город или адрес" value={addrDraft} onChange={(e) => setAddrDraft(e.target.value)} placeholder="Например, Москва" />
            <div className="flex gap-2 xl:self-end">
              <Button type="submit" className="flex-1 xl:flex-none">Найти</Button>
              <Button variant="outline" className="flex-1 xl:flex-none" onClick={locate} loading={locating}>
                <Icon name="locate" size={16} />{locating ? "Определяем…" : "Где я"}
              </Button>
            </div>
          </form>
          <div className="-mx-1 mt-2 flex gap-2 overflow-x-auto px-1 py-1" role="group" aria-label="Быстрый выбор города">
            {CITIES.map((c) => <Chip key={c} className="!min-h-11" pressed={address === c} onClick={() => searchAddress(c)}>{c}</Chip>)}
          </div>
          {geoErr ? (
            <Notice tone="info" className="mt-3">
              {geoErr} Выберите город или укажите точку вручную.{" "}
              <button type="button" className="min-h-11 font-semibold underline" onClick={() => {
                setShowMap(true);
                requestAnimationFrame(() => latRef.current?.focus());
              }}>Ввести координаты</button>
            </Notice>
          ) : null}
        </div>
        <div className="relative h-28 bg-feature-surface sm:h-36 md:h-auto md:min-h-56">
          <img src="/marketplace-table.webp" alt="" fetchPriority="high" className="absolute inset-0 size-full object-cover" />
        </div>
      </section>

      <section aria-labelledby="catalog-title">
        <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
          <h2 id="catalog-title" className="text-[length:var(--lt-fs-h2)]">Все рестораны</h2>
          {total !== undefined && q.isSuccess ? <span className="text-sm text-muted" aria-live="polite">Найдено: {total}</span> : null}
        </div>
        <div className="-mx-1 mb-4 flex items-center gap-2 overflow-x-auto px-1 py-1" role="group" aria-label="Фильтры">
          <Chip className="!min-h-11" pressed={deliveryOnly} onClick={() => patch({ deliveryOnly: deliveryOnly ? null : "1" })}>С доставкой</Chip>
          <Chip className="!min-h-11" pressed={openNow} onClick={() => patch({ openNow: openNow ? null : "1" })}>Открыто сейчас</Chip>
          <Chip className="!min-h-11" pressed={showMap} onClick={() => setShowMap((v) => !v)}><Icon name="map" size={16} />На карте</Chip>
          {filtered ? <Button variant="ghost" onClick={reset}>Сбросить</Button> : null}
        </div>

        {approximate ? (
          <Notice tone="info" className="mb-4">
            Поиск ведётся от центра города. Расстояния и доступность доставки предварительные. Для точного поиска разрешите геолокацию или{" "}
            <button type="button" className="inline-flex min-h-11 items-center font-semibold underline" onClick={() => setShowMap(true)}>укажите точку на карте</button>.
          </Notice>
        ) : null}

        {showMap ? (
          <Surface className="mb-5 grid gap-3">
            <MapPicker label="Карта поиска. Нажмите, чтобы поставить точку" value={searchCenter} radiusMeters={searchCenter ? radius : undefined}
              markers={markers} onChange={setCenter} recenterVersion={locationVersion} />
            <div className="grid grid-cols-2 gap-3">
              <Field ref={latRef} label="Широта" inputMode="decimal" value={latDraft} onChange={(e) => setLatDraft(e.target.value)} onBlur={applyCoords} onKeyDown={(e) => e.key === "Enter" && applyCoords()} error={coordErr(latDraft, -90, 90, lonDraft)} />
              <Field label="Долгота" inputMode="decimal" value={lonDraft} onChange={(e) => setLonDraft(e.target.value)} onBlur={applyCoords} onKeyDown={(e) => e.key === "Enter" && applyCoords()} error={coordErr(lonDraft, -180, 180, latDraft)} />
            </div>
            <div>
              <label htmlFor="radius" className="mb-1 block text-sm font-semibold">Радиус поиска: {km(radiusDraft)}</label>
              <input id="radius" type="range" min={100} max={50000} step={100} value={radiusDraft} disabled={!searchCenter} className="h-12 w-full disabled:opacity-40"
                onChange={(e) => setRadiusDraft(+e.target.value)} onPointerUp={() => patch({ radius: String(radiusDraft) })} onKeyUp={() => patch({ radius: String(radiusDraft) })} />
              {!searchCenter ? <p className="text-sm text-muted">Поставьте точку на карте, чтобы задать радиус.</p> : null}
            </div>
          </Surface>
        ) : null}

        {q.isLoading ? (
          <ContentGrid className={CATALOG_GRID} aria-label="Загружаем рестораны" aria-busy="true">
            {[0, 1, 2, 3].map((i) => <li key={i}><Skeleton className="aspect-video" /><Skeleton className="mt-3 h-12 w-4/5" /></li>)}
          </ContentGrid>
        ) : null}
        {q.isError ? (
          <Notice>{errorText(q.error)} <button className="font-semibold underline" onClick={() => q.refetch()}>Повторить</button></Notice>
        ) : null}
        {q.isError && isApiError(q.error) && q.error.code === "COORDINATES_INCOMPLETE" ? <p className="mt-2 text-sm text-muted">Заполните и широту, и долготу.</p> : null}

        {q.isSuccess && items.length === 0 ? (
          <Empty title="Ничего не нашли">
            {hint === "pickup" ? <p>{approximate ? "Для центра города не найдено ресторанов с доставкой. Уточните точку или посмотрите варианты самовывоза." : "Доставка сюда не доходит, но рядом есть рестораны для самовывоза."}</p> : null}
            {hint === "expand_radius" ? <p>Увеличьте радиус поиска.</p> : null}
            {hint === "change_address" || !hint ? <p>Уточните адрес или поставьте точку на карте.</p> : null}
            <div className="mt-4 flex flex-wrap justify-center gap-2">
              {hint === "pickup" ? <Button variant="primary" onClick={() => patch({ deliveryOnly: null })}>Снять фильтр доставки</Button> : null}
              {hint === "expand_radius" ? <Button variant="primary" onClick={() => { const r = Math.min(50000, radius * 2); setRadiusDraft(r); patch({ radius: String(r) }); }}>Увеличить радиус</Button> : null}
              {hint === "change_address" ? <Button variant="outline" onClick={() => { addrRef.current?.focus(); addrRef.current?.scrollIntoView({ block: "center", behavior: window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" }); }}>Изменить адрес</Button> : null}
            </div>
          </Empty>
        ) : null}

        <ContentGrid className={CATALOG_GRID} aria-label="Рестораны">
          {items.map((r) => <RestaurantCard key={r.id} r={r} approximate={approximate} />)}
        </ContentGrid>
        {q.hasNextPage ? (
          <div className="mt-6 text-center">
            <Button variant="outline" onClick={() => q.fetchNextPage()} disabled={q.isFetchingNextPage}>{q.isFetchingNextPage ? "Загружаем…" : "Показать ещё"}</Button>
          </div>
        ) : null}
      </section>
    </div>
  );
}

function RestaurantCard({ r, approximate }: { r: RestaurantSummary; approximate: boolean }) {
  const delivery = approximate
    ? (r.deliveryAvailable ? "Предварительно есть доставка" : "Доставка не подтверждена")
    : (r.deliveryAvailable ? "Есть доставка" : "Только самовывоз");
  return (
    <li>
      <Link to={`/r/${r.id}`} className="group flex h-full flex-col overflow-hidden rounded-card border border-line bg-white transition-colors hover:border-control">
        <div className="relative aspect-video overflow-hidden bg-feature-surface">
          <Cover imageUrl={imageOf(r)} className="size-full" />
          <Badge className="absolute left-3 top-3" tone={r.openNow ? "ok" : "neutral"}>{r.openNow ? "Открыто" : "Закрыто"}</Badge>
        </div>
        <div className="flex flex-1 flex-col items-start p-4">
          <h3 className="text-lg font-semibold group-hover:underline">{r.name}</h3>
          <p className="mt-1 flex items-start gap-1.5 text-sm text-muted"><Icon name="pin" size={16} className="mt-0.5 shrink-0" />{fullAddress(r)}</p>
          <div className="mt-auto flex flex-wrap items-center gap-x-3 gap-y-1 pt-3 text-xs text-muted">
            <Badge>{delivery}</Badge>
            {r.distanceMeters !== undefined ? <span>{approximate ? "Около " : ""}{km(r.distanceMeters)}</span> : null}
          </div>
        </div>
      </Link>
    </li>
  );
}

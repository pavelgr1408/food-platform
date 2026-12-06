import { useEffect, useEffectEvent, useRef, useState } from "react";
import L from "leaflet";
import iconUrl from "leaflet/dist/images/marker-icon.png";
import iconRetinaUrl from "leaflet/dist/images/marker-icon-2x.png";
import shadowUrl from "leaflet/dist/images/marker-shadow.png";
import "leaflet/dist/leaflet.css";

export interface LatLon { lat: number; lon: number }

const tilesApiKey = import.meta.env.VITE_API_MODE === "mock"
  ? undefined : import.meta.env.VITE_YANDEX_TILES_API_KEY?.trim();
const defaultCenter: L.LatLngTuple = [55.7558, 37.6173];
const pinIcon = L.icon({ iconUrl, iconRetinaUrl, shadowUrl, iconSize: [25, 41], iconAnchor: [12, 41], shadowSize: [41, 41] });
const yandexLogo = "https://yastatic.net/s3/front-maps-static/maps-front-maps/static/v30/icons/core/logo-web-ru-80x40.svg";

function coordinates(lat?: number, lon?: number): L.LatLngTuple | undefined {
  if (lat === undefined || lon === undefined || !(lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180)) return;
  return [lat, lon];
}

function mapColor(token: "--color-accent" | "--color-surface") {
  return getComputedStyle(document.documentElement).getPropertyValue(token).trim();
}

export function MapPicker({ value, onChange, radiusMeters, markers, label, recenterVersion }: {
  value: LatLon | null; onChange?: (p: LatLon) => void; radiusMeters?: number;
  markers?: { id: string; name: string; at: LatLon }[]; label: string; recenterVersion?: number;
}) {
  const container = useRef<HTMLDivElement>(null);
  const map = useRef<L.Map>(undefined);
  const tileLayer = useRef<L.TileLayer>(undefined);
  const fittedRestaurants = useRef(false);
  const [tileStatus, setTileStatus] = useState<"loading" | "ready" | "failed">("loading");
  const lat = value?.lat;
  const lon = value?.lon;
  const canEdit = !!onChange;

  const initialView = useEffectEvent(() => {
    const center = coordinates(lat, lon);
    return { center: center ?? defaultCenter, zoom: center ? 13 : 10 };
  });
  const emitPoint = useEffectEvent((point: L.LatLng) => {
    const { lat: latitude, lng: longitude } = point.wrap();
    onChange?.({ lat: +latitude.toFixed(6), lon: +longitude.toFixed(6) });
  });

  useEffect(() => {
    if (!tilesApiKey || !container.current) return;
    fittedRestaurants.current = false;
    const instance = L.map(container.current, initialView());
    const tiles = L.tileLayer(
      `https://tiles.api-maps.yandex.ru/v1/tiles/?x={x}&y={y}&z={z}&l=map&lang=ru_RU&projection=web_mercator&apikey=${encodeURIComponent(tilesApiKey)}`,
      { maxZoom: 20, updateWhenIdle: true, keepBuffer: 1, referrerPolicy: "strict-origin-when-cross-origin" },
    );
    let tileFailed = false;
    tiles.on("loading", () => { tileFailed = false; });
    tiles.on("tileerror", () => { tileFailed = true; });
    tiles.on("load", () => setTileStatus(tileFailed ? "failed" : "ready"));
    tiles.addTo(instance);
    instance.on("click", (event: L.LeafletMouseEvent) => emitPoint(event.latlng));
    map.current = instance;
    tileLayer.current = tiles;
    return () => {
      instance.remove();
      map.current = undefined;
      tileLayer.current = undefined;
    };
  }, []);

  useEffect(() => {
    const instance = map.current;
    const point = coordinates(lat, lon);
    if (!instance || !point) return;
    fittedRestaurants.current = false;
    const pin = L.marker(point, { icon: pinIcon, draggable: canEdit, title: "Точка" }).addTo(instance);
    pin.on("dragend", () => emitPoint(pin.getLatLng()));
    instance.panTo(point, { animate: false });
    return () => { pin.remove(); };
  }, [lat, lon, canEdit, recenterVersion]);

  useEffect(() => {
    const instance = map.current;
    const point = coordinates(lat, lon);
    if (!instance || !point || radiusMeters === undefined || !Number.isFinite(radiusMeters) || radiusMeters <= 0) return;
    const circle = L.circle(point, { radius: radiusMeters, color: mapColor("--color-accent"), weight: 2, fillOpacity: 0.08, interactive: false }).addTo(instance);
    return () => { circle.remove(); };
  }, [lat, lon, radiusMeters]);

  useEffect(() => {
    const instance = map.current;
    if (!instance || !markers?.length) return;
    const restaurants = L.layerGroup().addTo(instance);
    const bounds = L.latLngBounds([]);
    const color = mapColor("--color-accent");
    const fillColor = mapColor("--color-surface");
    for (const { at, name } of markers) {
      const point = coordinates(at.lat, at.lon);
      if (!point) continue;
      bounds.extend(point);
      const hint = document.createElement("span");
      hint.textContent = name;
      L.circleMarker(point, { radius: 8, color, fillColor, fillOpacity: 1, weight: 2 }).bindTooltip(hint).addTo(restaurants);
    }
    if (!coordinates(lat, lon) && !fittedRestaurants.current && bounds.isValid()) {
      instance.fitBounds(bounds, { padding: [24, 24], maxZoom: 12, animate: false });
      fittedRestaurants.current = true;
    }
    return () => { restaurants.remove(); };
  }, [lat, lon, markers]);

  const mapLink = coordinates(lat, lon) ? `https://yandex.ru/maps/?ll=${lon}%2C${lat}&z=14` : "https://yandex.ru/maps/";
  return (
    <div role="application" aria-label={label} className="relative isolate h-64 w-full overflow-hidden rounded-tile border border-control bg-surface">
      <div ref={container} className="size-full" />
      {!tilesApiKey || tileStatus !== "ready" ? (
        <div role="status" className="pointer-events-none absolute inset-0 z-[1000] grid place-content-center px-4 text-center text-sm text-muted">
          <div className="rounded-tile bg-surface p-3">
            {tilesApiKey && tileStatus === "loading" ? "Загружаем карту…" : `Подложка карты недоступна.${canEdit ? " Укажите координаты вручную." : ""}`}
            {tileStatus === "failed" ? (
              <button type="button" className="pointer-events-auto ml-2 min-h-11 font-semibold underline" onClick={() => { setTileStatus("loading"); tileLayer.current?.redraw(); }}>
                Загрузить снова
              </button>
            ) : null}
          </div>
        </div>
      ) : null}
      {tilesApiKey ? (
        <>
          <a className="absolute bottom-1 left-1 z-[1001]" href="https://yandex.ru/maps/" target="_blank" rel="noreferrer">
            <img src={yandexLogo} alt="Яндекс Карты" width={80} height={40} />
          </a>
          <a className="absolute bottom-5 right-1 z-[1001] rounded bg-surface px-2 py-1 text-xs font-semibold" href={mapLink} target="_blank" rel="noreferrer">
            Открыть в Картах
          </a>
        </>
      ) : null}
    </div>
  );
}

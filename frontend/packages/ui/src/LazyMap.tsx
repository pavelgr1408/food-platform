import { lazy, Suspense } from "react";
import type { ComponentProps } from "react";

const Impl = lazy(() => import("./MapPicker").then((m) => ({ default: m.MapPicker })));
export type { LatLon } from "./MapPicker";

/** Подключаем Leaflet при первом открытии карты. */
export function MapPicker(props: ComponentProps<typeof Impl>) {
  return (
    <Suspense fallback={<div role="status" className="grid h-64 place-items-center rounded-tile border border-control text-muted">Загружаем карту…</div>}>
      <Impl {...props} />
    </Suspense>
  );
}

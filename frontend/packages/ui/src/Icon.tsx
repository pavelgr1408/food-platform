const paths = {
  arrowLeft: "m12 19-7-7 7-7M5 12h14",
  arrowRight: "m12 5 7 7-7 7M5 12h14",
  bag: "M5 8h14l-1 12H6zM9 8V6a3 3 0 0 1 6 0v2",
  close: "m6 6 12 12M18 6 6 18",
  clock: "M12 7v5l3 2M21 12a9 9 0 1 1-18 0 9 9 0 0 1 18 0Z",
  fax: "M6 9V3h9l3 3v3M5 18H3V9h18v9h-2M6 14h12v7H6zM17 12h1",
  locate: "M12 2v3m0 14v3M2 12h3m14 0h3m-3 0a7 7 0 1 1-14 0 7 7 0 0 1 14 0Zm-5 0a2 2 0 1 1-4 0 2 2 0 0 1 4 0Z",
  map: "m3 6 6-3 6 3 6-3v15l-6 3-6-3-6 3zM9 3v15m6-12v15",
  menu: "M5 6h14M5 12h14M5 18h14",
  minus: "M5 12h14",
  orders: "M6 3h12v18l-3-2-3 2-3-2-3 2zM9 8h6M9 12h6",
  pin: "M20 10c0 5-8 11-8 11S4 15 4 10a8 8 0 1 1 16 0Zm-5 0a3 3 0 1 1-6 0 3 3 0 0 1 6 0Z",
  plus: "M12 5v14M5 12h14",
  search: "M21 21l-5-5m2-5a7 7 0 1 1-14 0 7 7 0 0 1 14 0Z",
  store: "M3 9 5 4h14l2 5v2a2 2 0 0 1-4 0 2.5 2.5 0 0 1-5 0 2.5 2.5 0 0 1-5 0 2 2 0 0 1-4 0zM5 13v7h14v-7m-9 7v-4h4v4",
  tag: "M3 4h8l10 10-7 7L3 10zm4 4h.01",
  tray: "M3 10h18l-3 8H6zM8 6c0-1 .5-2 1-3m3 3c0-1 .5-2 1-3m3 3c0-1 .5-2 1-3",
  utensils: "M4 3v6a3 3 0 0 0 6 0V3M7 3v18m13 0V3c-3 2-5 6-5 10h5",
  user: "M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8Zm-8 8c0-3 3.5-5 8-5s8 2 8 5",
};

export type IconName = keyof typeof paths;

export function Icon({ name, size = 20, className }: { name: IconName; size?: 16 | 20 | 24; className?: string }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill="none" stroke="currentColor"
      strokeWidth="1.75" strokeLinecap="round" strokeLinejoin="round" className={className} aria-hidden="true">
      <path d={paths[name]} />
    </svg>
  );
}

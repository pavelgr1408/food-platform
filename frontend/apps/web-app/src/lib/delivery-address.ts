import type { LatLon } from "../components/LazyMap";

interface GeocoderResponse {
  response?: {
    GeoObjectCollection?: {
      featureMember?: {
        GeoObject?: {
          metaDataProperty?: {
            GeocoderMetaData?: {
              kind?: string;
              Address?: { formatted?: string; Components?: { kind: string; name: string }[] };
            };
          };
        };
      }[];
    };
  };
}

export async function findDeliveryAddress(point: LatLon, signal: AbortSignal): Promise<string | null> {
  const key = import.meta.env.VITE_YANDEX_GEOCODER_API_KEY?.trim();
  if (!key) return null;

  const url = new URL("https://geocode-maps.yandex.ru/v1/");
  url.search = new URLSearchParams({
    apikey: key,
    geocode: `${point.lon},${point.lat}`,
    kind: "house",
    results: "1",
    lang: "ru_RU",
    format: "json",
  }).toString();

  try {
    const response = await fetch(url, { signal, credentials: "omit" });
    if (!response.ok) return null;
    const data: GeocoderResponse = await response.json();
    const meta = data.response?.GeoObjectCollection?.featureMember?.[0]?.GeoObject?.metaDataProperty?.GeocoderMetaData;
    const address = meta?.Address;
    if (meta?.kind !== "house" || !address?.Components?.some(({ kind, name }) => kind === "house" && name.trim())) return null;
    const formatted = address.formatted?.trim();
    return formatted && formatted.length <= 300 ? formatted : null;
  } catch {
    return null;
  }
}

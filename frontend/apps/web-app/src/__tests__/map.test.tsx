import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { MapPicker } from "@fp/ui/map";

afterEach(() => vi.unstubAllEnvs());

it("загружает тайлы Яндекс Карт и передаёт координаты клика", async () => {
  vi.stubEnv("VITE_API_MODE", "real");
  vi.stubEnv("VITE_YANDEX_TILES_API_KEY", "test-key");
  const onChange = vi.fn();
  const point = { lat: 55.7558, lon: 37.6173 };
  const { rerender } = render(<MapPicker label="Карта доставки" value={point} onChange={onChange} />);

  const tile = await waitFor(() => {
    const image = screen.getByRole("application").querySelector<HTMLImageElement>("img.leaflet-tile");
    if (!image) throw new Error("Тайл ещё не добавлен");
    return image;
  });
  const url = new URL(tile.src);
  expect(url.origin + url.pathname).toBe("https://tiles.api-maps.yandex.ru/v1/tiles/");
  expect(url.searchParams.get("apikey")).toBe("test-key");
  expect(url.searchParams.get("projection")).toBe("web_mercator");
  expect(url.searchParams.get("z")).toBe("13");
  expect(screen.getByRole("link", { name: "Яндекс Карты" })).toHaveAttribute("href", "https://yandex.ru/maps/");
  expect(screen.getByRole("link", { name: "Открыть в Картах" })).toHaveAttribute("href", expect.stringContaining("ll=37.6173%2C55.7558"));

  const tiles = () => screen.getByRole("application").querySelectorAll<HTMLImageElement>("img.leaflet-tile");
  fireEvent.error(tile);
  for (const other of tiles()) {
    if (other !== tile) fireEvent.load(other);
  }
  expect(screen.getByRole("status")).toHaveTextContent("Подложка карты недоступна");
  fireEvent.click(screen.getByRole("button", { name: "Загрузить снова" }));
  expect(screen.getByRole("status")).toHaveTextContent("Загружаем карту");
  expect(tiles().length).toBeGreaterThan(0);
  for (const image of tiles()) fireEvent.load(image);
  expect(screen.queryByRole("status")).not.toBeInTheDocument();
  const map = screen.getByRole("application").querySelector(".leaflet-container")!;
  expect(map.querySelector(".leaflet-marker-icon")).toBeInTheDocument();
  fireEvent.click(map, { clientX: 0, clientY: 0 });
  expect(onChange).toHaveBeenCalledWith({ lat: expect.closeTo(point.lat, 3), lon: expect.closeTo(point.lon, 3) });

  rerender(<MapPicker label="Карта доставки" value={null} onChange={onChange} />);
  expect(map.querySelector(".leaflet-marker-icon")).not.toBeInTheDocument();
});

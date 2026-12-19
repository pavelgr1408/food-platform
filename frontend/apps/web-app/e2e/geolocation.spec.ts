import { expect, test, type Page } from "@playwright/test";

const point = { latitude: 55.7577, longitude: 37.6137 };
const map = (page: Page) => page.getByRole("application", { name: /Карта поиска/ });

function searchAt(page: Page) {
  return page.waitForResponse((response) => {
    const url = new URL(response.url());
    return url.pathname === "/api/restaurants"
      && url.searchParams.get("lat") === String(point.latitude)
      && url.searchParams.get("lon") === String(point.longitude)
      && url.searchParams.get("radiusMeters") === "5000"
      && !url.searchParams.has("address")
      && response.ok();
  });
}

test("карта доступна при первом входе, геолокация запускает поиск по координатам", async ({ page, context }) => {
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation(point);
  const initialSearch = page.waitForResponse((response) => new URL(response.url()).pathname === "/api/restaurants" && response.ok());
  await page.goto("/");
  await expect(map(page)).toBeVisible();
  const initialQuery = new URL((await initialSearch).url()).searchParams;
  for (const param of ["lat", "lon", "radiusMeters"]) expect(initialQuery.has(param)).toBe(false);

  await page.getByRole("button", { name: "Москва", exact: true }).click();
  await expect(page.getByText(/Поиск ведётся от центра города/)).toBeVisible();
  await page.getByRole("button", { name: "На карте", exact: true }).click();
  await expect(map(page)).toHaveCount(0);

  const search = searchAt(page);
  await page.getByRole("button", { name: "Где я" }).click();
  await search;
  await expect(map(page)).toBeVisible();
  await expect(page.getByLabel("Широта")).toHaveValue(String(point.latitude));
  await expect(page.getByLabel("Долгота")).toHaveValue(String(point.longitude));
  await expect(page.getByRole("link", { name: /Робот и точка на Тверской/ }).getByText("0 м", { exact: true })).toBeVisible();
});

test("поздняя геолокация не сбрасывает выбранный город", async ({ page }) => {
  await page.addInitScript(({ latitude, longitude }) => {
    navigator.geolocation.getCurrentPosition = (success) => {
      document.addEventListener("test-position-ready", () => {
        success({ coords: { latitude, longitude }, timestamp: Date.now() } as GeolocationPosition);
      }, { once: true });
    };
  }, point);
  await page.goto("/");
  await page.getByRole("button", { name: "Где я" }).click();
  await expect(page.getByRole("button", { name: "Определяем…" })).toBeDisabled();
  await page.getByRole("button", { name: "Москва", exact: true }).click();
  await page.evaluate(() => document.dispatchEvent(new Event("test-position-ready")));
  await expect(page.getByText(/Поиск ведётся от центра города/)).toBeVisible();
  await expect(page.getByLabel("Широта")).toHaveValue("");
});

for (const [code, message] of [
  [1, "Доступ к геолокации заблокирован"],
  [2, "Устройство не смогло определить местоположение"],
  [3, "Определение местоположения заняло слишком много времени"],
] as const) {
  test(`ошибка геолокации ${code} сохраняет поиск по городу и ручной ввод`, async ({ page }) => {
    await page.addInitScript((errorCode) => {
      navigator.geolocation.getCurrentPosition = (_success, error) => {
        setTimeout(() => error?.({ code: errorCode } as GeolocationPositionError), 0);
      };
    }, code);
    await page.goto("/?address=Москва");
    const cityHint = page.getByText(/Поиск ведётся от центра города/);
    await expect(cityHint).toBeVisible();
    await page.getByRole("button", { name: "На карте", exact: true }).click();
    await page.getByRole("button", { name: "Где я" }).click();
    await expect(page.getByRole("status").filter({ hasText: message })).toBeVisible();
    await expect(cityHint).toBeVisible();
    await expect(page.getByRole("button", { name: "Где я" })).toBeEnabled();
    await page.getByRole("button", { name: "Ввести координаты" }).click();
    await expect(page.getByLabel("Широта")).toBeFocused();
    await expect(map(page).getByText(/Подложка карты недоступна/)).toBeVisible();
    await page.getByLabel("Широта").fill(String(point.latitude));
    await page.getByLabel("Долгота").fill(String(point.longitude));
    const search = searchAt(page);
    await page.getByLabel("Долгота").press("Enter");
    await search;
    await expect(cityHint).toHaveCount(0);
  });
}

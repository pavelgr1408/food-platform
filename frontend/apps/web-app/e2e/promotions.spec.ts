import { expect, test } from "@playwright/test";
import type { MockDb } from "@fp/mocks";

declare global {
  interface Window {
    __mock: { db: MockDb };
  }
}

const national = "−100 ₽ на самовывоз";
const local = "−10% от 500 ₽";

test.beforeEach(async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-12-10T12:00:00Z"));
  await page.goto("/");
  await expect(page.getByRole("link", { name: /Робот и точка на Тверской/ })).toBeVisible();
});

test("гость видит действующие национальные акции до выбора ресторана", async ({ page }) => {
  await page.evaluate(() => {
    const { promotions } = window.__mock.db;
    const active = promotions.get("p-fx")!;
    promotions.set("draft", { ...active, id: "draft", title: "Черновик", status: "draft" });
    promotions.set("expired", { ...active, id: "expired", title: "Истёкшая акция", endsAt: "2026-12-09T12:00:00Z" });
    promotions.set("future", { ...active, id: "future", title: "Будущая акция", startsAt: "2026-12-11T12:00:00Z" });
  });

  const response = page.waitForResponse((res) => new URL(res.url()).pathname === "/api/promotions");
  await page.getByRole("link", { name: "Акции", exact: true }).click();
  expect(new URL((await response).url()).search).toBe("");
  await expect(page.getByRole("heading", { name: "Акции", level: 1 })).toBeVisible();

  const catalog = page.getByRole("region", { name: "Акции", exact: true });
  await expect(catalog.getByRole("heading")).toHaveText([national]);
  await expect(catalog.getByText("Заберите заказ сами")).toBeVisible();
  await expect(catalog.getByText(/от 800.*самовывоз.*1 января.*31 декабря/)).toBeVisible();

  await page.getByRole("link", { name: "Выбрать ресторан" }).click();
  await page.getByRole("link", { name: /Робот и точка на Тверской/ }).click();
  await expect(catalog.getByRole("heading")).toHaveText([local, national]);
});

test("витрина показывает пустое состояние, когда остались только локальные акции", async ({ page }) => {
  await page.evaluate(() => { window.__mock.db.promotions.delete("p-fx"); });
  await page.getByRole("link", { name: "Акции", exact: true }).click();

  await expect(page.getByText("Национальных акций пока нет")).toBeVisible();
  await expect(page.getByText(local, { exact: true })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Выбрать ресторан" })).toBeVisible();
});

test("после 503 гость может повторить загрузку витрины", async ({ page }) => {
  await page.evaluate(() => { window.__mock.db.promotionsUnavailable = true; });
  const response = page.waitForResponse((res) => new URL(res.url()).pathname === "/api/promotions");
  await page.getByRole("link", { name: "Акции", exact: true }).click();
  expect((await response).status()).toBe(503);
  await expect(page.getByRole("alert")).toContainText("Не удалось загрузить акции.");
  await expect(page.getByRole("link", { name: "Выбрать ресторан" })).toBeVisible();

  await page.evaluate(() => { window.__mock.db.promotionsUnavailable = false; });
  await page.getByRole("button", { name: "Повторить загрузку акций" }).click();
  await expect(page.getByRole("heading", { name: national })).toBeVisible();
  await expect(page.getByRole("alert")).toHaveCount(0);
});

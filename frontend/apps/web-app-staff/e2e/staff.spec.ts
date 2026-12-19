import { expect, test, type Page } from "@playwright/test";
import type { Order } from "@fp/api";

async function login(page: Page, phone: string) {
  await page.goto("/");
  await expect(page).toHaveTitle("Робот и точка · Касса");
  await expect(page.getByText("Робот и точка", { exact: true })).toBeVisible();
  await expect(page.locator('link[rel="icon"]')).toHaveAttribute("type", "image/svg+xml");
  await page.getByLabel("Телефон").fill(phone);
  await page.getByLabel("Пароль").fill("secret1");
  await page.getByRole("button", { name: "Войти" }).click();
}

test("кассир: выдача после no_courier только после подтверждения оплаты", async ({ page }) => {
  const total = { amount: 24900, currency: "RUB" };
  const at = new Date().toISOString();
  const order: Order = {
    id: "00000000-0000-4000-8000-0000000000cc", number: "R1-261130-0001",
    restaurantId: "11111111-1111-4111-8111-111111111111", createdAt: at,
    status: "ready", paymentStatus: "pending", paymentMethod: "courier_card",
    fulfillment: { type: "delivery" }, delivery: { status: "failed", failReason: "no_courier", updatedAt: at },
    items: [], subtotal: total, total, discountTotal: { ...total, amount: 0 },
  };
  await page.addInitScript((initialOrder) => {
    localStorage.setItem("fp.mockdb", JSON.stringify({ orders: [[initialOrder.id, { order: initialOrder, owner: null, attempt: 0, polls: 0 }]] }));
  }, order);
  await login(page, "+79990000010");
  await page.getByLabel("Номер заказа").fill(order.number);
  await page.getByRole("button", { name: "Найти заказ" }).click();

  const issue = page.getByRole("button", { name: "Выдать заказ" });
  const offer = page.getByText(/Предложите клиенту забрать оплаченный заказ/);
  await expect(issue).toBeDisabled();
  await expect(page.getByRole("button", { name: /Принять оплату/ })).toHaveCount(0);
  await expect(page.getByText(/Касса не принимает оплату за этот заказ/)).toBeVisible();
  await expect(offer).toHaveCount(0);

  const paymentStatus = (status: Order["paymentStatus"]) => page.evaluate(({ id, status }) => {
    const { db } = (window as unknown as { __mock: { db: { orders: Map<string, { order: Order }> } } }).__mock;
    db.orders.get(id)!.order.paymentStatus = status;
  }, { id: order.id, status });
  await paymentStatus("unknown");
  await expect(page.getByText(/Дождитесь сверки платежа перед выдачей/)).toBeVisible({ timeout: 10_000 });
  await expect(issue).toBeDisabled();
  await paymentStatus("paid");
  await expect(offer).toBeVisible({ timeout: 10_000 });
  await expect(issue).toBeEnabled();
  await issue.click();
  await page.getByRole("dialog").getByRole("button", { name: "Выдать и закрыть" }).click();
  await expect(page.getByText(`Заказ ${order.number} выдан и закрыт.`)).toBeVisible();
});

// Сквозной сценарий кассира на мок-бэкенде: вход → заказ по факсу → оплата на кассе → готов → выдача.
test("кассир: факс → оплата на кассе → выдача", async ({ page }) => {
  await login(page, "+79990000010");
  await expect(page.getByRole("heading", { name: "Касса" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Акции" })).toHaveCount(0);

  await page.getByRole("link", { name: "Заказ по факсу" }).click();
  await page.getByRole("button", { name: "Добавить «Чикен-ролл»" }).click();
  await page.getByRole("radio", { name: /Самовывоз/ }).check({ force: true });
  await expect(page.getByText(/Выбрано: самовывоз/)).toBeVisible();
  await page.getByLabel("Телефон (обязательно)").fill("8 999 555 01 01");
  await page.getByRole("button", { name: /Оформить заказ/ }).click();
  await expect(page.getByText("Заказ принят")).toBeVisible();
  const number = (await page.getByLabel(/Номер заказа R1-/).textContent())!.trim();

  await page.getByRole("link", { name: "Открыть заказ" }).click();
  await page.getByRole("button", { name: /Принять оплату/ }).click();
  const dlg = page.getByRole("dialog", { name: "Принять оплату" });
  await dlg.getByRole("radio", { name: /Наличными/ }).check({ force: true });
  await dlg.getByRole("button", { name: /^Принять/ }).click();
  await expect(page.getByText("Оплачен", { exact: true }).first()).toBeVisible({ timeout: 10_000 });

  // кухня (мок-production) довела заказ до «готов»
  await page.evaluate((n) => {
    const m = (window as unknown as { __mock: { db: { orders: Map<string, { order: { number: string; status: string } }> } } }).__mock;
    for (const o of m.db.orders.values()) if (o.order.number === n) o.order.status = "ready";
  }, number);
  const issue = page.getByRole("button", { name: "Выдать заказ" });
  await expect(issue).toBeEnabled({ timeout: 10_000 });
  await issue.click();
  await page.getByRole("dialog").getByRole("button", { name: "Выдать и закрыть" }).click();
  await expect(page.getByText(`Заказ ${number} выдан и закрыт.`)).toBeVisible();

  // поиск по номеру из очереди
  await page.getByRole("link", { name: "← Очередь" }).click();
  await page.getByLabel("Номер заказа").fill(number.toLowerCase());
  await page.getByRole("button", { name: "Найти заказ" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toContainText(number);
});

test("владелец: акция — черновик → активация → завершение", async ({ page }) => {
  await login(page, "+79990000011");
  await page.getByRole("link", { name: "Акции" }).click();
  await page.getByRole("link", { name: "Новая акция" }).click();
  await page.getByLabel("Название").fill("E2E-акция");
  await page.getByLabel("Начало").fill("2026-11-01T09:00");
  await page.getByLabel("Окончание").fill("2027-02-01T09:00");
  await page.getByLabel("Размер, %").fill("15");
  await page.getByRole("button", { name: "Создать черновик" }).click();
  await expect(page.getByRole("heading", { name: "E2E-акция" })).toBeVisible();
  await page.getByRole("button", { name: "Активировать" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Активировать" }).click();
  await expect(page.getByText(/Акция активна/)).toBeVisible();
  await page.getByRole("button", { name: "Завершить досрочно" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Завершить" }).click();
  await expect(page.getByText("Акция завершена и больше не меняется.")).toBeVisible();
});

test("касса и редактор акций помещаются при ширине от 360 до 1920 px", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "desktop", "Размер окна меняется в рамках теста.");
  const widths = [360, 390, 430, 768, 1024, 1280, 1440, 1920];
  const expectViewportFit = (screen: string, width: number) => expect.poll(
    () => page.evaluate(() => Math.max(0, document.documentElement.scrollWidth - window.innerWidth)),
    { message: `${screen}, ширина ${width} px: горизонтальное переполнение в пикселях` },
  ).toBe(0);
  await login(page, "+79990000011");
  await expect(page.getByRole("heading", { name: "Касса" })).toBeVisible();

  const firstTab = page.getByRole("tab", { name: /Входящие/ });
  await firstTab.focus();
  await page.keyboard.press("ArrowRight");
  await expect(page.getByRole("tab", { name: /Готовятся/ })).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("ArrowLeft");
  await expect(firstTab).toBeFocused();

  for (const width of widths) {
    await page.setViewportSize({ width, height: 900 });
    await expectViewportFit("Касса", width);
    if (width === 390 || width === 1440) await page.screenshot({ path: testInfo.outputPath(`queue-${width}.png`) });
  }

  await page.getByRole("link", { name: "Акции" }).click();
  await page.getByRole("link", { name: "Новая акция" }).click();
  await expect(page.getByRole("heading", { name: "Новая акция" })).toBeVisible();
  for (const width of widths) {
    await page.setViewportSize({ width, height: 900 });
    await expectViewportFit("Редактор акций", width);
    if (width === 390 || width === 1440) await page.screenshot({ path: testInfo.outputPath(`promotion-editor-${width}.png`) });
  }
});

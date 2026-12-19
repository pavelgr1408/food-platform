import { expect, test, type Page } from "@playwright/test";
import type { Order } from "@fp/api";

async function seedUnpaidDelivery(page: Page) {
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
    if (!localStorage.getItem("fp.mockdb")) {
      localStorage.setItem("fp.mockdb", JSON.stringify({ orders: [[initialOrder.id, { order: initialOrder, owner: null, attempt: 0, polls: 0 }]] }));
    }
  }, order);
  await page.goto(`/orders/${order.id}`);
  return order;
}

test("оплаченный заказ после no_courier можно забрать в ресторане", async ({ page }) => {
  const order = await seedUnpaidDelivery(page);
  const pickup = page.getByText(/готов к самовывозу/);
  await expect(page.getByRole("button", { name: "Выбрать самовывоз" })).toBeVisible();
  await expect(page.getByText("Можно забирать.")).toHaveCount(0);
  await expect(pickup).toHaveCount(0);
  await expect(page.getByText(/ссылку на оплату получит курьер/i)).toHaveCount(0);

  const paymentStatus = (status: Order["paymentStatus"]) => page.evaluate(({ id, status }) => {
    const { db } = (window as unknown as { __mock: { db: { orders: Map<string, { order: Order }> } } }).__mock;
    db.orders.get(id)!.order.paymentStatus = status;
  }, { id: order.id, status });
  await paymentStatus("unknown");
  await expect(page.getByText(/Дождитесь обновления статуса перед поездкой/)).toBeVisible({ timeout: 10_000 });
  await expect(pickup).toHaveCount(0);
  await paymentStatus("paid");
  await expect(pickup).toBeVisible({ timeout: 10_000 });
  await page.evaluate((id) => {
    const { db } = (window as unknown as { __mock: { db: { orders: Map<string, { order: Order }> } } }).__mock;
    const issued = db.orders.get(id)!.order;
    issued.status = "closed";
    issued.statusReason = "issued";
  }, order.id);
  await expect(page.locator('[aria-current="step"]')).toHaveText(/Выдан/, { timeout: 10_000 });
  await expect(page.getByRole("heading", { name: "Доставка", exact: true })).toHaveCount(0);
});

test("гость выбирает самовывоз для неоплаченного заказа после no_courier", async ({ page }) => {
  const order = await seedUnpaidDelivery(page);
  await expect(page.getByText(/Курьер не найден/)).toBeVisible();
  await page.getByRole("button", { name: "Выбрать самовывоз" }).click();
  await expect(page.getByRole("heading", { name: "Оплата на кассе" })).toBeVisible();
  await expect(page.getByTestId("pos-number")).toHaveText(order.number);
  await expect(page.getByRole("heading", { name: "Доставка", exact: true })).toHaveCount(0);
  await page.reload();
  await expect(page.getByTestId("pos-number")).toHaveText(order.number);
});

// Сквозной сценарий гостя на мок-бэкенде: поиск → меню → корзина → самовывоз → онлайн-оплата → мок-шлюз → заказ принят.
test("гость: от поиска до оплаченного заказа", async ({ page }) => {
  await page.clock.install({ time: new Date("2026-11-30T12:00:00Z") });
  await page.goto("/");
  const restaurant = page.getByRole("link", { name: /Робот и точка на Тверской/ });
  const cover = 'img[src="/demo-catalog/tverskaya.webp"]';
  const burger = 'img[src="/demo-catalog/mock-burger.webp"]';
  await restaurant.scrollIntoViewIfNeeded();
  await expect(restaurant.locator(cover)).toHaveJSProperty("naturalWidth", 896);
  await restaurant.click();
  await expect(page.locator(cover)).toHaveJSProperty("naturalWidth", 896);

  const dish = page.getByRole("button", { name: "О блюде «Бургер «Классика»»" });
  await dish.scrollIntoViewIfNeeded();
  await expect(dish.locator(burger)).toHaveJSProperty("naturalWidth", 480);

  await page.getByRole("button", { name: "Выбрать «Бургер «Классика»»" }).click();
  await expect(page.getByRole("dialog").locator(burger)).toHaveJSProperty("naturalWidth", 480);
  await page.getByRole("dialog").getByLabel(/Двойной сыр/).check();
  await page.getByRole("dialog").getByRole("button", { name: /В корзину · 299/ }).click();
  await page.getByRole("main").getByRole("link", { name: "К оформлению" }).click();

  await expect(page.getByRole("heading", { name: "Корзина" })).toBeVisible();
  await expect(page.locator(burger)).toHaveJSProperty("naturalWidth", 480);
  await page.getByRole("radio", { name: "Самовывоз" }).check({ force: true });
  await expect(page.getByText(/Выбрано: самовывоз/)).toBeVisible();
  await expect(page.getByRole("status").filter({ hasText: "Около 20 мин после принятия заказа (типовое время)." })).toBeVisible();
  await page.getByRole("radio", { name: "Картой онлайн" }).check({ force: true });
  const phone = page.getByLabel("Телефон (обязательно)");
  const place = page.getByRole("button", { name: /Оформить заказ/ });
  await expect(phone).toHaveAccessibleDescription("+7");
  await expect(place).toBeDisabled();
  await phone.pressSequentially("8999123456");
  await expect(phone).toHaveValue("999123456");
  await expect(phone).toHaveAttribute("aria-invalid", "true");
  await expect(place).toBeDisabled();
  await phone.pressSequentially("7");
  await expect(phone).toHaveValue("9991234567");
  const orderRequest = page.waitForRequest((request) =>
    request.method() === "POST" && new URL(request.url()).pathname === "/api/orders",
  );
  const firstReservation = page.waitForResponse((response) =>
    new URL(response.url()).pathname.endsWith("/payment-reservation") && response.ok(),
  );
  await place.click();
  expect((await orderRequest).postDataJSON().contact.phone).toBe("+79991234567");

  await expect(page.getByRole("heading", { level: 1 })).toContainText(/R1-\d{6}-\d{4}/);
  const initialExpiry = (await (await firstReservation).json()).expiresAt;
  const renewal = page.waitForResponse((response) =>
    new URL(response.url()).pathname.endsWith("/payment-reservation") && response.ok(),
  );
  await page.clock.runFor(31_000);
  expect(Date.parse((await (await renewal).json()).expiresAt)).toBeGreaterThan(Date.parse(initialExpiry));
  await page.getByRole("button", { name: /Оплатить 299/ }).click();

  // мок-шлюз банка → успех → возврат на страницу заказа
  await expect(page.getByRole("heading", { name: "Мок-шлюз оплаты" })).toBeVisible();
  await page.getByRole("button", { name: "Оплатить успешно" }).click();
  await expect(page.getByText("Оплачено")).toBeVisible({ timeout: 15_000 });

  await page.locator(burger).scrollIntoViewIfNeeded();
  await expect(page.locator(burger)).toHaveJSProperty("naturalWidth", 480);

  // заказ попал в локальную историю
  await page.getByRole("link", { name: /заказы/i }).click();
  await expect(page.getByText(/R1-\d{6}-0001/)).toBeVisible();
});

test("отказ банка: можно оплатить снова", async ({ page }) => {
  await page.goto("/r/11111111-1111-4111-8111-111111111111");
  await page.getByRole("button", { name: "Выбрать «Картофель фри»" }).click();
  await page.getByRole("dialog").getByRole("button", { name: /В корзину/ }).click();
  await page.getByRole("main").getByRole("link", { name: "К оформлению" }).click();
  await page.getByRole("radio", { name: "Самовывоз" }).check({ force: true });
  await expect(page.getByText(/Выбрано: самовывоз/)).toBeVisible();
  await page.getByRole("radio", { name: "Картой онлайн" }).check({ force: true });
  await page.getByLabel(/Телефон \(обязательно\)/).fill("+79991234567");
  await page.getByRole("button", { name: /Оформить заказ/ }).click();
  await page.getByRole("button", { name: /Оплатить/ }).click();
  await page.getByRole("button", { name: "Отказ банка" }).click();
  await expect(page.getByText(/Банк отказал в оплате/)).toBeVisible({ timeout: 15_000 });
  await expect(page.getByRole("button", { name: /Оплатить/ })).toBeEnabled();
});

test("мобильная вёрстка: нет горизонтального скролла, цели нажатия ≥ 44 px на ключевых экранах", async ({ page }) => {
  const check = async (label: string) => {
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow, `${label}: горизонтальный скролл`).toBeLessThanOrEqual(1);
    const small = await page.evaluate(() =>
      [...document.querySelectorAll("button, a, input:not([type=range]):not(.sr-only), select")].filter((e) => {
        const el = e as HTMLElement;
        const r = el.getBoundingClientRect();
        return r.width > 0 && r.height > 0 && Math.round(r.height) < 44 && !el.closest("[hidden], .sr-only") && !el.classList.contains("sr-only") && getComputedStyle(el).display !== "inline";
      }).map((e) => (e as HTMLElement).outerHTML.slice(0, 90)));
    expect(small, `${label}: мелкие цели`).toEqual([]);
  };
  await page.goto("/");
  await expect(page.getByRole("link", { name: /Робот и точка на Тверской/ })).toBeVisible();
  await check("главная");
  await page.getByRole("link", { name: /Робот и точка на Тверской/ }).click();
  await expect(page.getByRole("button", { name: "Выбрать «Бургер «Классика»»" })).toBeVisible();
  await check("ресторан");
  await page.getByRole("button", { name: "Добавить «Картофель фри»" }).or(page.getByRole("button", { name: "Выбрать «Картофель фри»" })).click();
  await page.getByRole("dialog").getByRole("button", { name: /В корзину/ }).click();
  await expect(page.getByRole("status").filter({ hasText: "в корзине" })).toBeVisible();
  await page.getByRole("main").getByRole("link", { name: "К оформлению" }).click();
  await expect(page.getByRole("heading", { name: "Корзина" })).toBeVisible();
  await check("корзина");
});

test("поздно перед закрытием ETA недоступен, но гость может оформить самовывоз", async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-11-30T18:50:00Z"));
  await page.goto("/r/11111111-1111-4111-8111-111111111111");
  await page.getByRole("button", { name: "Добавить «Чикен-ролл»" }).click();
  await page.getByRole("main").getByRole("link", { name: "К оформлению" }).click();
  await expect(page.getByText("Оценка времени готовности недоступна.")).toHaveCount(0);

  await page.getByRole("radio", { name: "Самовывоз" }).check({ force: true });
  await expect(page.getByRole("status").filter({ hasText: "Оценка времени готовности недоступна." })).toBeVisible();
  await page.getByRole("radio", { name: "На кассе" }).check({ force: true });
  await page.getByLabel("Телефон (обязательно)").fill("8 999 123 45 67");
  await page.getByRole("button", { name: /Оформить заказ/ }).click();
  await expect(page.getByRole("heading", { name: "Оплата на кассе" })).toBeVisible();
});

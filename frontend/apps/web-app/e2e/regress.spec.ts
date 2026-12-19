import { expect, test, type Page } from "@playwright/test";

const R1 = "/r/11111111-1111-4111-8111-111111111111";

test("адрес даёт предварительный результат, точка даёт точное расстояние", async ({ page }) => {
  await page.goto("/");
  await expect(page).toHaveTitle("Робот и точка — заказ еды");
  const brand = page.getByRole("link", { name: "Робот и точка — на главную" });
  await expect(brand).toContainText("Робот и точка");
  await expect(brand.locator("img")).toHaveJSProperty("naturalWidth", 48);
  await expect(page.locator('link[rel="icon"]')).toHaveAttribute("type", "image/svg+xml");
  await page.getByLabel("Город или адрес").fill("Москва, МКАД, 65-й километр");
  await page.getByRole("button", { name: "Найти", exact: true }).click();
  const approximate = page.getByText(/Поиск ведётся от центра города/);
  const restaurant = page.getByRole("link", { name: /Робот и точка на Тверской/ });
  await expect(approximate).toBeVisible();
  await expect(restaurant).toContainText(/Около \d/);
  await expect(restaurant).toContainText("Предварительно есть доставка");

  await page.getByRole("button", { name: "укажите точку на карте" }).click();
  await page.getByLabel("Широта").fill("55.7577");
  await page.getByLabel("Долгота").fill("37.6137");
  await page.getByLabel("Долгота").press("Enter");
  await expect(restaurant.getByText("0 м", { exact: true })).toBeVisible();
  await expect(restaurant.getByText("Есть доставка", { exact: true })).toBeVisible();
  await expect(approximate).toHaveCount(0);
});

test("при сбое акций меню работает, повтор возвращает предложения", async ({ page }) => {
  await page.clock.setFixedTime(new Date("2026-11-30T12:00:00Z"));
  await page.goto("/");
  const restaurant = page.getByRole("link", { name: /Робот и точка на Тверской/ });
  await expect(restaurant).toBeVisible();
  const setPromotionsUnavailable = (unavailable: boolean) => page.evaluate((value) => {
    (window as unknown as { __mock: { db: { promotionsUnavailable: boolean } } }).__mock.db.promotionsUnavailable = value;
  }, unavailable);
  await setPromotionsUnavailable(true);
  await restaurant.click();
  const error = page.getByText("Не удалось загрузить акции.");
  await expect(error).toBeVisible();
  await page.getByRole("button", { name: "Добавить «Чикен-ролл»" }).click();
  await expect(page.getByRole("status").filter({ hasText: "в корзине" })).toBeVisible();

  await setPromotionsUnavailable(false);
  await page.getByRole("button", { name: "Повторить загрузку акций" }).click();
  await expect(page.getByText("−100 ₽ на самовывоз", { exact: true })).toBeVisible();
  await expect(error).toHaveCount(0);
});

test("пустой список акций не показывает ошибку", async ({ page }) => {
  await page.goto("/");
  const restaurant = page.getByRole("link", { name: /Робот и точка на Тверской/ });
  await expect(restaurant).toBeVisible();
  await page.evaluate(() => {
    (window as unknown as { __mock: { db: { promotions: Map<string, unknown> } } }).__mock.db.promotions.clear();
  });
  const promotions = page.waitForResponse((response) => new URL(response.url()).pathname === "/api/promotions" && response.ok());
  await restaurant.click();
  expect(await (await promotions).json()).toEqual([]);
  await expect(page.getByRole("heading", { name: "Меню" })).toBeVisible();
  await expect(page.getByText("Не удалось загрузить акции.")).toHaveCount(0);
  await expect(page.getByRole("region", { name: "Акции", exact: true })).toHaveCount(0);
});

async function inViewport(page: Page, selector: string) {
  await page.waitForTimeout(400); // конец анимации появления
  const box = await page.locator(selector).first().boundingBox();
  const vp = page.viewportSize()!;
  expect(box).not.toBeNull();
  expect(box!.y).toBeGreaterThanOrEqual(-1);
  expect(box!.y + box!.height).toBeLessThanOrEqual(vp.height + 1);
  return box!;
}

test("диалог блюда после прокрутки страницы целиком в окне и не липнет к верху", async ({ page }) => {
  await page.goto(R1);
  const buttons = page.getByRole("button", { name: /^(Выбрать|Добавить) «/ });
  await expect(buttons.first()).toBeVisible();
  const n = await buttons.count();
  expect(n).toBeGreaterThan(2);
  // открываем диалог у блюда, прокрученного вниз
  await buttons.nth(n - 1).scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, 200));
  const y = await page.evaluate(() => window.scrollY);
  expect(y).toBeGreaterThan(100);
  const sel = buttons.nth(n - 2);
  await sel.click();
  const dlg = page.getByRole("dialog");
  if (await dlg.count()) {
    await expect(dlg).toBeVisible();
    await inViewport(page, '[role="dialog"]');
    const vp = page.viewportSize()!;
    const box = (await dlg.boundingBox())!;
    // на телефоне шторка прижата к низу, на десктопе по центру
    if (vp.width < 768) expect(Math.abs(box.y + box.height - vp.height)).toBeLessThan(2);
    else expect(box.y).toBeGreaterThan(5);
    await page.keyboard.press("Escape");
    await expect(dlg).toHaveCount(0);
    expect(await page.evaluate(() => window.scrollY)).toBeGreaterThan(100);
  }
  // блюдо с добавками — гарантированно диалог
  await page.getByRole("button", { name: "Выбрать «Бургер «Классика»»" }).scrollIntoViewIfNeeded();
  await page.getByRole("button", { name: "Выбрать «Бургер «Классика»»" }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await inViewport(page, '[role="dialog"]');
  // кнопка «В корзину» закреплена и видна без прокрутки внутри диалога
  const cta = (await page.getByRole("dialog").getByRole("button", { name: /В корзину/ }).boundingBox())!;
  expect(cta.y + cta.height).toBeLessThanOrEqual(page.viewportSize()!.height + 1);
  const top = await page.getByRole("dialog").locator("svg, img").first().boundingBox();
  expect(top).not.toBeNull();
  expect(top!.y).toBeGreaterThanOrEqual(0);
});

test("устаревшая запись истории (нет на сервере) убирается", async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem("fp.mock.orders", JSON.stringify([{ id: "00000000-0000-4000-8000-0000000000aa", number: "R1-261107-0001", restaurantId: "11111111-1111-4111-8111-111111111111", createdAt: new Date().toISOString(), totalAmount: 29900, currency: "RUB" }]));
  });
  await page.goto("/orders");
  await expect(page.getByText(/Убрано из истории/)).toBeVisible();
  await expect(page.getByText("Не найден")).toHaveCount(0);
  await page.reload();
  await expect(page.getByText("Заказов пока нет")).toBeVisible();
});

test("корзина: количество, удаление, сохранение после перезагрузки", async ({ page }) => {
  await page.goto(R1);
  await page.getByRole("button", { name: "Выбрать «Картофель фри»" }).click();
  await page.getByRole("dialog").getByRole("button", { name: /В корзину/ }).click();
  await expect(page.getByText(/в корзине/i).first()).toBeVisible();
  await page.reload();
  await expect(page.getByText(/в корзине/i).first()).toBeVisible();
  await page.goto("/cart");
  await expect(page.getByText("Картофель фри").first()).toBeVisible();
  await page.getByRole("button", { name: /Больше: Картофель фри/ }).click();
  await expect(page.getByRole("group", { name: /Картофель фри/ })).toContainText("2");
  await page.getByRole("button", { name: /Меньше: Картофель фри/ }).click();
  await page.getByRole("button", { name: /Меньше: Картофель фри/ }).click();
  await expect(page.getByText(/Корзина пуста|пуст/i).first()).toBeVisible();
});

test("навигация: все пункты открываются, 404, назад", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  page.on("console", (m) => { if (m.type() === "error") errors.push(m.text()); });
  await page.goto("/");
  for (const [name, h] of [[/заказы/i, /заказы/i], [/профиль|войти/i, /.+/], [/корзина/i, /Корзина|пуста|оформлена/i]] as const) {
    await page.getByRole("link", { name }).first().click();
    await expect(page.getByRole("heading", { level: 1 }).first()).toContainText(h);
  }
  await page.goto("/nope/xyz");
  await expect(page.getByRole("heading").first()).toBeVisible();
  await page.goto("/orders/not-a-uuid");
  await expect(page.getByText(/не найден/i).first()).toBeVisible();
  await page.goto("/r/00000000-0000-4000-8000-000000000000");
  await expect(page.getByText(/недоступен|не найден/i).first()).toBeVisible();
  expect(errors.filter((e) => !/Failed to load resource|fonts/i.test(e))).toEqual([]);
});

test("витрина и меню помещаются при ширине от 360 до 1920 px", async ({ page }, testInfo) => {
  test.skip(testInfo.project.name !== "desktop", "Размер окна меняется в рамках теста.");
  const widths = [360, 390, 430, 768, 1023, 1024, 1280, 1440, 1920];
  const expectViewportFit = (width: number) => expect.poll(
    () => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth),
    { message: `Горизонтальный скролл при ширине ${width} px` },
  ).toBeLessThanOrEqual(0);
  await page.goto("/");
  await expect(page.getByRole("link", { name: /Робот и точка на Тверской/ })).toBeVisible();

  for (const width of widths) {
    await page.setViewportSize({ width, height: 900 });
    await expectViewportFit(width);
    const nav = page.getByRole("navigation", { name: width < 1024 ? "Разделы" : "Основная", exact: true });
    await expect(nav.getByRole("link", { name: "Акции", exact: true })).toBeVisible();
    if (width === 390 || width === 1440) await page.screenshot({ path: testInfo.outputPath(`catalog-${width}.png`) });
  }

  await page.goto(R1);
  const product = page.getByRole("button", { name: /О блюде «Бургер/ }).first();
  const categories = page.getByRole("navigation", { name: "Категории" });
  await expect(product).toBeVisible();
  await expect(categories.getByRole("button", { name: "Закуски и напитки" })).toBeVisible();
  for (const width of widths) {
    await page.setViewportSize({ width, height: 900 });
    await expectViewportFit(width);
    for (const category of await categories.getByRole("button").all()) {
      await expect(category).toHaveCSS("text-align", "left");
    }
    if (width === 390 || width === 1440) await page.screenshot({ path: testInfo.outputPath(`menu-${width}.png`) });
  }

  await page.setViewportSize({ width: 390, height: 800 });
  await product.focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog")).toBeVisible();
  await page.keyboard.press("Tab");
  await expect(page.locator('[role="dialog"] :focus')).toHaveCount(1);
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(product).toBeFocused();
});

import { expect, test, type Page } from "@playwright/test";

const buyerUrl = process.env.K8S_BUYER_URL ?? "http://food.localhost";
const staffUrl = process.env.K8S_STAFF_URL ?? "http://staff.food.localhost";
const restaurant = "a1000000-0000-4000-8000-000000000004";

async function login(page: Page, phone: string, password: string) {
  await page.getByLabel("Телефон", { exact: true }).fill(phone);
  await page.getByLabel("Пароль", { exact: true }).fill(password);
  const loggedIn = page.waitForResponse((response) =>
    new URL(response.url()).pathname === "/api/auth/login" && response.request().method() === "POST");
  await page.getByRole("button", { name: "Войти", exact: true }).click();
  expect((await loggedIn).status()).toBe(200);
}

// Публичные dev-учётки: customer и сотрудник ресторана №4 (services/auth/README.md).
test("покупатель оформляет самовывоз, сотрудник находит тот же заказ", async ({ browser, page }) => {
  await page.goto(new URL(`/login?next=/r/${restaurant}`, buyerUrl).href);
  expect(await page.evaluate(() => window.isSecureContext), "Для оформления нужен localhost или HTTPS").toBe(true);
  await login(page, "+79990000000", "123456");
  await expect(page.getByRole("link", { name: "Профиль", exact: true })).toBeVisible();

  await page.getByRole("button", { name: "Добавить «Веджи бургер»" }).click();
  await page.getByRole("main").getByRole("link", { name: "К оформлению" }).click();
  await page.getByRole("radio", { name: "Самовывоз" }).check({ force: true });
  await page.getByRole("radio", { name: "На кассе" }).check({ force: true });
  const created = page.waitForResponse((response) =>
    new URL(response.url()).pathname === "/api/orders" && response.request().method() === "POST");
  await page.getByRole("button", { name: /Оформить заказ/ }).click();
  expect((await created).status()).toBe(201);
  await expect(page.getByRole("heading", { name: "Оплата на кассе" })).toBeVisible();
  const numberLabel = page.getByTestId("pos-number");
  await expect(numberLabel).toHaveText(/\S+/);
  const number = await numberLabel.innerText();

  const staff = await browser.newPage();
  try {
    await staff.goto(new URL("/login", staffUrl).href);
    await login(staff, "+79993333333", "staff123");
    await staff.getByLabel("Номер заказа").fill(number);
    await staff.getByRole("button", { name: "Найти заказ" }).click();
    await expect(staff.getByRole("heading", { level: 1 })).toContainText(number);
    await staff.reload();
    await expect(staff.getByRole("heading", { level: 1 })).toContainText(number);
  } finally {
    await staff.close();
  }
});

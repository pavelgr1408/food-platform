import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import type { LatLon } from "@fp/ui/map";
import { db, R1, R2, R3, renderApp, resetWorld, server } from "./helpers";
import { imageOf } from "../components/art";
import { settleMockPayment } from "../mocks/handlers";
import { localContact } from "../lib/local";

const geocoder = "https://geocode-maps.yandex.ru/v1/";
const mapPoints = [
  { lat: 55.7577, lon: 37.6137 },
  { lat: 55.7588, lon: 37.6148 },
  { lat: 55.7599, lon: 37.6159 },
] as const;
const firstAddress = "Москва, Тверская улица, 12к2";
const secondAddress = "Москва, Тверская улица, 15с1";

function geocoderResponse(formatted: string, kind: "house" | "street", name: string) {
  return HttpResponse.json({ response: { GeoObjectCollection: { featureMember: [{
    GeoObject: { metaDataProperty: { GeocoderMetaData: { kind, Address: { formatted, Components: [{ kind, name }] } } } },
  }] } } });
}

function deferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => { resolve = done; });
  return { promise, resolve };
}

// Имитируем события выбора точки Leaflet, оставляя HTTP-запросы и сохранение корзины в MSW.
vi.mock("../components/LazyMap", () => ({
  MapPicker: ({ label, onChange }: { label: string; onChange?: (point: LatLon) => void }) => (
    <div role="application" aria-label={label}>
      {label.startsWith("Карта доставки") ? mapPoints.map((point, index) => (
        <button key={point.lat} onClick={() => onChange?.(point)}>Точка {index + 1}</button>
      )) : null}
    </div>
  ),
}));

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterEach(() => {
  server.resetHandlers();
  vi.unstubAllEnvs();
});
afterAll(() => server.close());
beforeEach(() => resetWorld());

describe("каталог (UC-CAT)", () => {
  it("показывает рестораны без центра: по названию, без расстояний", async () => {
    renderApp("/");
    expect(await screen.findByRole("link", { name: /Робот и точка на Тверской/ })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Робот и точка у вокзала/ })).toHaveTextContent("Закрыто");
  });

  it("город из справочника ищет, неизвестный адрес даёт подсказку «Уточните адрес» (не ошибку)", async () => {
    const u = userEvent.setup();
    renderApp("/");
    await screen.findByRole("link", { name: /Невском/ });
    await u.type(screen.getByLabelText("Город или адрес"), "Нижний Новгород");
    await u.click(screen.getByRole("button", { name: "Найти" }));
    expect(await screen.findByText("Ничего не нашли")).toBeInTheDocument();
    expect(screen.getByText(/Уточните адрес/)).toBeInTheDocument();
  });

  it("deliveryOnly вне зоны доставки → подсказка pickup и кнопка снятия фильтра", async () => {
    renderApp(`/?lat=55.9&lon=37.6&radius=50000&deliveryOnly=1`);
    expect(await screen.findByText(/Доставка сюда не доходит/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Снять фильтр доставки" })).toBeInTheDocument();
  });

  it("меню: недоступная позиция без кнопки «+», с пометкой", async () => {
    renderApp(`/r/${R1}`);
    expect(await screen.findByText("Веган-бургер")).toBeInTheDocument();
    expect(screen.getAllByText("Нет в наличии").length).toBeGreaterThan(0);
    expect(screen.queryByRole("button", { name: "Выбрать «Веган-бургер»" })).toBeNull();
    expect(screen.getByRole("button", { name: "Выбрать «Бургер «Классика»»" })).toBeInTheDocument();
  });

  it("фото из сборки приоритетнее HTTPS, при ошибке меню остаётся доступным", async () => {
    const external = "https://cdn.example.com/burger.webp";
    expect(imageOf({ id: "i-burger", imageUrl: external })).toBe("/demo-catalog/mock-burger.webp");
    expect(imageOf({ id: "another-item", imageUrl: external })).toBe(external);
    expect(imageOf({ id: "another-item", imageUrl: "/demo-catalog/mock-burger.webp" })).toBeUndefined();

    renderApp(`/r/${R1}`);
    const dish = await screen.findByRole("button", { name: "О блюде «Бургер «Классика»»" });
    const photo = dish.querySelector("img")!;
    expect(photo).toHaveAttribute("src", "/demo-catalog/mock-burger.webp");
    fireEvent.error(photo);
    expect(dish.querySelector("img")).toBeNull();
    expect(dish.querySelector('[aria-hidden="true"] > svg')).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Выбрать «Бургер «Классика»»" })).toBeEnabled();
  });

  it("MENU_NOT_FOUND → «Меню временно недоступно»", async () => {
    renderApp(`/r/${R3}`);
    expect(await screen.findByText("Меню временно недоступно.")).toBeInTheDocument();
  });
});

async function addBurger(u: ReturnType<typeof userEvent.setup>) {
  await u.click(await screen.findByRole("button", { name: "Выбрать «Бургер «Классика»»" }));
  const dlg = await screen.findByRole("dialog");
  await u.click(within(dlg).getByLabelText(/Двойной сыр/));
  // предпросмотр: 249 + 50 = 299 ₽
  expect(within(dlg).getByRole("button", { name: /В корзину · 299/ })).toBeInTheDocument();
  await u.click(within(dlg).getByRole("button", { name: /В корзину/ }));
  await screen.findByText(/в корзине/);
}

describe("сквозной сценарий гостя: меню → корзина → заказ → оплата", () => {
  it("самовывоз + оплата картой онлайн", async () => {
    const u = userEvent.setup();
    const { router } = renderApp(`/r/${R1}`);
    await addBurger(u);
    await u.click(screen.getByRole("link", { name: "К оформлению" }));
    await waitFor(() => expect(router.state.location.pathname).toBe("/cart"));

    expect(await screen.findByText("Бургер «Классика»")).toBeInTheDocument();
    // оформить нельзя, пока нет способа получения / оплаты / телефона гостя
    const place = screen.getByRole("button", { name: /Оформить заказ/ });
    expect(place).toBeDisabled();

    await u.click(screen.getByRole("radio", { name: "Самовывоз" }));
    await screen.findByText(/Выбрано: самовывоз/);
    await u.click(screen.getByRole("radio", { name: "Картой онлайн" }));
    expect(place).toBeDisabled();
    const phone = screen.getByLabelText("Телефон (обязательно)");
    expect(phone).toHaveAccessibleDescription("+7");
    await u.type(phone, "78");
    expect(phone).toHaveValue("");
    await u.type(phone, "999 123 45 6");
    expect(phone).toHaveAccessibleDescription("+7 Введите 10 цифр после +7");
    expect(place).toBeDisabled();
    await u.type(phone, "78");
    expect(phone).toHaveValue("9991234567");
    await u.keyboard("{Backspace}");
    expect(place).toBeDisabled();
    await u.keyboard("0");
    expect(phone).toHaveValue("9991234560");
    await waitFor(() => expect(place).toBeEnabled());
    expect(place).toHaveTextContent(/299/);

    await u.click(place);
    await waitFor(() => expect(router.state.location.pathname).toMatch(/^\/orders\/.+/));
    expect(await screen.findByRole("heading", { level: 1, name: /Номер заказа R1-/ })).toBeInTheDocument();
    expect(screen.getAllByText("Ждёт оплаты").length).toBeGreaterThan(0);

    // кнопка оплаты появляется после payment-methods
    const pay = await screen.findByRole("button", { name: /Оплатить 299/ });
    await waitFor(() => expect(pay).toBeEnabled());
    const orderId = router.state.location.pathname.split("/").pop()!;
    const assign = vi.fn();
    Object.defineProperty(window, "location", { value: { ...window.location, origin: "http://localhost:3000", assign }, writable: true });
    await u.click(pay);
    await waitFor(() => expect(assign).toHaveBeenCalled());
    expect(String(assign.mock.calls[0]![0])).toContain("/mock-gateway?orderId=" + orderId);

    // банк подтвердил → заказ принят
    settleMockPayment(db, orderId, true);
    // опрос заказа раз в 4 с подхватывает оплату
    expect(await screen.findByText("Оплачено", {}, { timeout: 8000 })).toBeInTheDocument();
    expect(db.orders.get(orderId)!.order.status).toBe("accepted");
    expect(db.orders.get(orderId)!.contact?.phone).toBe("+79991234560");
  }, 20000);
});

describe("оформление: коды ошибок → поведение экрана", () => {
  async function toCheckout(u: ReturnType<typeof userEvent.setup>, restaurant = R1) {
    renderApp(`/r/${restaurant}`);
    await addBurger(u);
    await u.click(screen.getByRole("link", { name: "К оформлению" }));
    await screen.findByText("Бургер «Классика»");
  }

  it("предзаполняет сохранённый номер и нормализует вставку с разными префиксами", async () => {
    localContact.set({ phone: "+79991234567" });
    const u = userEvent.setup();
    await toCheckout(u);
    const phone = screen.getByLabelText<HTMLInputElement>("Телефон (обязательно)");
    expect(phone).toHaveValue("9991234567");
    await u.click(phone);
    for (const value of ["+7 (900) 000-00-01", "7 900 000 00 01", "8-900-000-00-01", "8000000001"]) {
      phone.select();
      await u.paste(value);
      expect(phone).toHaveValue(value === "8000000001" ? value : "9000000001");
    }
    phone.setSelectionRange(3, 5);
    await u.paste("23");
    expect(phone).toHaveValue("8002300001");
    expect(phone.selectionStart).toBe(5);
    phone.setSelectionRange(0, 1);
    await u.keyboard("7");
    expect(phone).toHaveValue("7002300001");
    await u.clear(phone);
    expect(phone).toHaveValue("");
    expect(phone).toHaveAccessibleDescription("+7");
  });

  it("подставляет номер профиля и разрешает авторизованному покупателю очистить поле", async () => {
    const u = userEvent.setup();
    renderApp("/login");
    await u.type(screen.getByLabelText("Телефон"), "+79990000001");
    await u.type(screen.getByLabelText("Пароль"), "secret1");
    await u.click(screen.getByRole("button", { name: "Войти" }));
    await u.click(await screen.findByRole("link", { name: /Робот и точка на Тверской/ }));
    await addBurger(u);
    await u.click(screen.getByRole("link", { name: "К оформлению" }));
    const phone = await screen.findByLabelText("Телефон");
    expect(phone).toHaveValue("9990000001");
    await u.click(screen.getByRole("radio", { name: "Самовывоз" }));
    await screen.findByText(/Выбрано: самовывоз/);
    await u.click(screen.getByRole("radio", { name: "На кассе" }));
    const place = screen.getByRole("button", { name: /Оформить заказ/ });
    await u.clear(phone);
    expect(place).toBeEnabled();
    await u.type(phone, "9");
    expect(place).toBeDisabled();
  });

  it("выбор дома заполняет адрес с корпусом, смена дома сохраняет новый адрес и координаты", async () => {
    vi.stubEnv("VITE_YANDEX_GEOCODER_API_KEY", "test-key");
    server.use(http.get(geocoder, ({ request }) => {
      const params = new URL(request.url).searchParams;
      const coords = params.get("geocode");
      if (params.get("kind") !== "house") return new HttpResponse(null, { status: 400 });
      if (coords === "37.6137,55.7577") return geocoderResponse(firstAddress, "house", "12к2");
      if (coords === "37.6148,55.7588") return geocoderResponse(secondAddress, "house", "15с1");
      return new HttpResponse(null, { status: 400 });
    }));
    const u = userEvent.setup();
    await toCheckout(u);
    await u.click(screen.getByRole("radio", { name: "Доставка" }));
    const address = screen.getByLabelText("Адрес");
    const save = screen.getByRole("button", { name: "Доставить сюда" });

    await u.click(screen.getByRole("button", { name: "Точка 1" }));
    await waitFor(() => expect(address).toHaveValue(firstAddress));
    await u.click(save);
    expect(await screen.findByText(`Выбрано: доставка — ${firstAddress}`)).toBeInTheDocument();

    await u.click(screen.getByRole("button", { name: "Точка 2" }));
    await waitFor(() => expect(address).toHaveValue(secondAddress));
    expect(screen.getByLabelText("Широта")).toHaveValue("55.7588");
    expect(screen.getByLabelText("Долгота")).toHaveValue("37.6148");
    await u.type(address, ", кв. 8");
    await u.click(save);
    expect(await screen.findByText(`Выбрано: доставка — ${secondAddress}, кв. 8`)).toBeInTheDocument();
    expect([...db.carts.values()][0]?.cart.fulfillment?.address).toEqual({ raw: `${secondAddress}, кв. 8`, location: mapPoints[1] });
  });

  it("запоздалый ответ геокодера не затирает новый выбор или ручное уточнение", async () => {
    vi.stubEnv("VITE_YANDEX_GEOCODER_API_KEY", "test-key");
    const first = deferred<Request>();
    const releaseFirst = deferred<void>();
    const third = deferred<Request>();
    const releaseThird = deferred<void>();
    server.use(http.get(geocoder, async ({ request }) => {
      const coords = new URL(request.url).searchParams.get("geocode");
      if (coords === "37.6137,55.7577") {
        first.resolve(request);
        await releaseFirst.promise;
        return geocoderResponse(firstAddress, "house", "12к2");
      }
      if (coords === "37.6159,55.7599") {
        third.resolve(request);
        await releaseThird.promise;
        return geocoderResponse("Москва, Тверская улица, 17", "house", "17");
      }
      return geocoderResponse(secondAddress, "house", "15с1");
    }));
    const u = userEvent.setup();
    await toCheckout(u);
    await u.click(screen.getByRole("radio", { name: "Доставка" }));
    const address = screen.getByLabelText("Адрес");
    const save = screen.getByRole("button", { name: "Доставить сюда" });

    await u.click(screen.getByRole("button", { name: "Точка 1" }));
    const firstRequest = await first.promise;
    expect(save).toBeDisabled();
    await u.click(screen.getByRole("button", { name: "Точка 2" }));
    await waitFor(() => expect(address).toHaveValue(secondAddress));
    expect(firstRequest.signal.aborted).toBe(true);
    await act(async () => releaseFirst.resolve());
    expect(address).toHaveValue(secondAddress);

    await u.click(screen.getByRole("button", { name: "Точка 3" }));
    const thirdRequest = await third.promise;
    await u.type(address, "Москва, Тверская улица, 19");
    expect(thirdRequest.signal.aborted).toBe(true);
    await act(async () => releaseThird.resolve());
    expect(address).toHaveValue("Москва, Тверская улица, 19");
    expect(save).toBeEnabled();
  });

  it.each([
    ["геокодер вернул только улицу", () => geocoderResponse("Москва, Тверская улица", "street", "Тверская улица")],
    ["геокодер недоступен", () => HttpResponse.error()],
  ])("%s: адрес можно ввести и сохранить вручную", async (_scenario, response) => {
    vi.stubEnv("VITE_YANDEX_GEOCODER_API_KEY", "test-key");
    server.use(http.get(geocoder, response));
    const u = userEvent.setup();
    await toCheckout(u);
    await u.click(screen.getByRole("radio", { name: "Доставка" }));
    await u.click(screen.getByRole("button", { name: "Точка 3" }));
    expect(await screen.findByText(/Не удалось определить адрес до дома/)).toBeInTheDocument();
    const address = screen.getByLabelText("Адрес");
    expect(address).toHaveValue("");
    await u.type(address, "Москва, Тверская улица, 17");
    await u.click(screen.getByRole("button", { name: "Доставить сюда" }));
    expect(await screen.findByText("Выбрано: доставка — Москва, Тверская улица, 17")).toBeInTheDocument();
    expect([...db.carts.values()][0]?.cart.fulfillment?.address?.location).toEqual(mapPoints[2]);
  });

  it("ADDRESS_OUT_OF_ZONE: расстояние и радиус, «Заберу сам» переключает на самовывоз", async () => {
    const u = userEvent.setup();
    await toCheckout(u);
    await u.click(screen.getByRole("radio", { name: "Доставка" }));
    await u.type(screen.getByLabelText("Адрес"), "Дубна, ул. Дальняя 1");
    await u.clear(screen.getByLabelText("Широта"));
    await u.type(screen.getByLabelText("Широта"), "56.7");
    await u.clear(screen.getByLabelText("Долгота"));
    await u.type(screen.getByLabelText("Долгота"), "37.1");
    await u.click(screen.getByRole("button", { name: "Доставить сюда" }));
    expect(await screen.findByText(/зона доставки — 5000 м/)).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Заберу сам" }));
    expect(await screen.findByText(/Выбрано: самовывоз/)).toBeInTheDocument();
  });

  it("ресторан без доставки: пункт «Доставка» отключён с пояснением (B-06)", async () => {
    const u = userEvent.setup();
    renderApp(`/r/${R2}`);
    await u.click(await screen.findByRole("button", { name: "Добавить «Сэндвич»" }));
    await screen.findByText(/в корзине/);
    await u.click(screen.getByRole("link", { name: "К оформлению" }));
    const delivery = await screen.findByRole("radio", { name: "Доставка" });
    await waitFor(() => expect(delivery).toBeDisabled());
    expect(screen.getByText(/не доставляет — только самовывоз/)).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Самовывоз" })).toBeEnabled();
  });

  it("PRICE_CHANGED: диалог «Цены обновились», подтверждение создаёт заказ с новым ключом", async () => {
    const u = userEvent.setup();
    await toCheckout(u);
    await u.click(screen.getByRole("radio", { name: "Самовывоз" }));
    await screen.findByText(/Выбрано: самовывоз/);
    await u.click(screen.getByRole("radio", { name: "На кассе" }));
    await u.type(screen.getByLabelText(/Телефон \(обязательно\)/), "+79991234567");
    db.priceChangeOnNextOrder = true;
    await u.click(screen.getByRole("button", { name: /Оформить заказ/ }));
    const dlg = await screen.findByRole("dialog", { name: "Цены обновились" });
    expect(db.orders.size).toBe(0);
    await u.click(within(dlg).getByRole("button", { name: "Подтвердить" }));
    await waitFor(() => expect(db.orders.size).toBe(1));
    expect(db.idem.size).toBe(2); // 4xx сохранён под первым ключом, второй заказ — под новым
  });

  it("RESTAURANT_CLOSED (409): заказ не создан, корзина цела", async () => {
    const u = userEvent.setup();
    renderApp(`/r/${R2}`);
    await u.click(await screen.findByRole("button", { name: "Добавить «Сэндвич»" }));
    await screen.findByText(/в корзине/);
    await u.click(screen.getByRole("link", { name: "К оформлению" }));
    await u.click(await screen.findByRole("radio", { name: "Самовывоз" }));
    await screen.findByText(/Выбрано: самовывоз/);
    await u.click(screen.getByRole("radio", { name: "На кассе" }));
    await u.type(screen.getByLabelText(/Телефон \(обязательно\)/), "+79991234567");
    await u.click(screen.getByRole("button", { name: /Оформить заказ/ }));
    expect(await screen.findByText(/Ресторан сейчас закрыт/)).toBeInTheDocument();
    expect(db.orders.size).toBe(0);
    expect(screen.getByText("Сэндвич")).toBeInTheDocument();
  });
});

describe("сессия (UC-ACC)", () => {
  it("неверный пароль → «Неверный телефон или пароль»", async () => {
    const u = userEvent.setup();
    renderApp("/login");
    await u.type(screen.getByLabelText("Телефон"), "+79990000001");
    await u.type(screen.getByLabelText("Пароль"), "wrongpass");
    await u.click(screen.getByRole("button", { name: "Войти" }));
    expect(await screen.findByText("Неверный телефон или пароль.")).toBeInTheDocument();
  });

  it("регистрация: занятый номер → ссылка «Войти»", async () => {
    const u = userEvent.setup();
    renderApp("/register");
    await u.type(screen.getByLabelText("Телефон"), "+79990000001");
    await u.type(screen.getByLabelText("Пароль"), "abcdef");
    await u.click(screen.getByRole("button", { name: "Зарегистрироваться" }));
    expect(await screen.findByText(/уже зарегистрирован/)).toBeInTheDocument();
  });

  it("вход → профиль; выход очищает сессию", async () => {
    const u = userEvent.setup();
    const { router, api } = renderApp("/login");
    await u.type(screen.getByLabelText("Телефон"), "+79990000001");
    await u.type(screen.getByLabelText("Пароль"), "secret1");
    await u.click(screen.getByRole("button", { name: "Войти" }));
    await waitFor(() => expect(router.state.location.pathname).toBe("/"));
    await u.click(await screen.findByRole("link", { name: "Профиль" }));
    expect(await screen.findByText("+79990000001")).toBeInTheDocument();
    await u.click(screen.getByRole("button", { name: "Выйти" }));
    await waitFor(() => expect(api.session.hasSession).toBe(false));
    expect(await screen.findByRole("link", { name: "Войти" })).toBeInTheDocument();
  });

  it("регистрация сразу выполняет вход (UC-ACC-03)", async () => {
    const u = userEvent.setup();
    const { api } = renderApp("/register");
    await u.type(screen.getByLabelText("Телефон"), "+79995550000");
    await u.type(screen.getByLabelText("Пароль"), "abcdef");
    await u.click(screen.getByRole("button", { name: "Зарегистрироваться" }));
    await waitFor(() => expect(api.session.hasSession).toBe(true));
    expect(db.users.has("+79995550000")).toBe(true);
  });
});

describe("заказ: терминальные и особые состояния", () => {
  it("неизвестный заказ → «Заказ не найден»", async () => {
    renderApp("/orders/00000000-0000-4000-8000-000000000000");
    expect(await screen.findByText("Заказ не найден")).toBeInTheDocument();
  });
});

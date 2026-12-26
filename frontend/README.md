# frontend/ — клиенты (S10, ADR-5/12/14/15)

Монорепо npm workspaces. Источник требований — `claude/FRONTEND-CONTRACT.md` (юзкейсы `UC-*`), визуальный язык — [Дизайн-система](DESIGN_SYSTEM.md), правда по форматам — `contracts/openapi/`.

| Путь | Что |
|---|---|
| `apps/web-app` | SPA гостя и покупателя (React 19 + TS + Vite + Tailwind v4 + TanStack Query + React Router) |
| `apps/web-app-staff` | клиент персонала (:3001): касса (очередь, поиск по номеру, оплата на кассе, выдача, отмена), заказ по факсу, управление акциями |
| `packages/ui` | общие компоненты, форматирование, тексты ошибок, карта (`@fp/ui`, `@fp/ui/map`) |
| `packages/mocks` | мок-бэкенд MSW на `contracts/openapi`: гость/покупатель и персонал (`@fp/mocks`, `@fp/mocks/browser`) |
| `packages/api` | типы из OpenAPI (`src/generated`, **не править**), клиент: `problem+json`, single-flight refresh, `Idempotency-Key` |
| `packages/shared` | деньги (int64 копейки → «549,90 ₽», одна функция), телефон E.164, пароль по байтам |
| `packages/design-tokens` | `tokens.css` и общая тема Tailwind `theme.css` |

Вход в `web-app-staff`. Режим mock: `+79990000010` STAFF (касса, факс) · `+79990000011` FRANCHISE_OWNER (+ акции своего ресторана) · `+79990000012` HQ_STAFF (вся сеть), пароль `secret1`. Режим real (seed auth, `SEED_ON_START`): `+79993333333` / `staff123` (STAFF, Невский), `+79994444444` / `staff2123` (STAFF, Тверская), `+79995555555` / `owner123` (FRANCHISE_OWNER, Невский), `+79991111111` / `admin123` (HQ_STAFF).
Запуск: `make web-staff-dev-mock` (моки) или `make web-staff-dev` (gateway :8080); e2e — `make web-staff-e2e`; срез — `make up SLICE="… gateway web-app-staff"` (порт 3001).

## Быстрый старт

```
cd frontend
npm ci
npm run dev:mock --workspace web-app
```

Открыть http://localhost:3000. Это режим `mock`: MSW в браузере отвечает по семантике OpenAPI, бэкенд не нужен. Оплата — на мок-странице шлюза; из консоли браузера доступны `__mock.db.priceChangeOnNextOrder = true` (следующий заказ получит 409 `PRICE_CHANGED`) и `__mock.reset()`.

## Название проекта

По умолчанию в шапке и заголовке вкладки отображаются «Заказ еды» и «Касса». Чтобы добавить общее название, задайте публичную переменную `VITE_BRAND_NAME` в корневом `.env` для Compose и пересоберите оба клиента через `make observe-up`. Для Vite задайте её в `.env.local` каждого приложения и перезапустите сервер. Пустое значение и пробелы включают нейтральное оформление.

Например, при `VITE_BRAND_NAME=Мой проект` вкладки называются «Мой проект · Заказ еды» и «Мой проект · Касса». Названия ресторанов приходят из каталога, заголовки Grafana заданы в JSON дашбордов.

## Режимы

| `VITE_API_MODE` | Что | Когда |
|---|---|---|
| `mock` | MSW по OpenAPI, состояние в localStorage | разработка экранов, демо, e2e |
| `real` (по умолчанию) | запросы на `VITE_API_BASE_URL` (`/api` → dev-proxy Vite → `GATEWAY_URL`, по умолчанию `http://localhost:8080`) | работа со стендом |

Браузер ходит на `/api/*` того же origin. В Docker этот путь
обрабатывает NGINX периметра, а в режиме разработки его проксирует Vite.
URL разработки `http://localhost:3000` и `http://localhost:3001`
входят в список разрешённых origin для прямых запросов к API.

`VITE_PAYMENT_MODE`: `redirect` (по умолчанию) — уход на `paymentUrl` и возврат по `returnUrl`; `poll` — остаться на странице заказа. На локальном стенде нужен `poll`: страница `/pay/{id}` у `mock-externals` отдаёт JSON без возврата, итог приходит вебхуком за ~2 с. Исход мока задаётся суммой: заказ с копейками `…13` — отказ банка, `…99` — «тишина» (итог только сверкой).

## Подключение к бэкенду

Вариант 1 — Vite на хосте, бэкенд в Docker (удобно для разработки):

```
cd ~/food-platform
AUTH_MODE=jwks make up SLICE="auth restaurant menu orders payment delivery loyalty notification mock-externals gateway"
cd frontend && npm ci
cp apps/web-app/.env.example apps/web-app/.env.local
npm run dev
```

Вариант 2 — всё в Docker. NGINX периметра направляет `/api/` в прикладные сервисы, а страницы — в контейнер SPA.

```
AUTH_MODE=jwks make up SLICE="auth restaurant menu orders payment delivery loyalty notification mock-externals gateway web-app"
```

Открыть http://localhost:3000. Чтобы пройти путь покупателя нужны рестораны с меню: `restaurant` и `menu` засеваются при старте (`SEED_ON_START`).

Проверка связки: `curl -s localhost:3000/api/restaurants | head -c 300` — должен вернуться JSON со списком ресторанов.

## Яндекс Карты

Общий компонент `@fp/ui/map` загружает растровые тайлы Яндекс Карт через Leaflet. Он показывает рестораны и радиус поиска и принимает точку доставки в корзине и на кассе. Поиск по городу использует локальный справочник сервиса `restaurant`, карточка заказа показывает статус доставки и ожидаемое время. Ссылка из карточки ресторана открывает маршрут в Яндекс Картах.

Для запуска через Vite укажите `VITE_YANDEX_TILES_API_KEY` в `apps/web-app/.env.local` и `apps/web-app-staff/.env.local`. При сборке контейнера для каждого клиента передайте эту переменную как `--build-arg`. Ключ виден браузеру. Для локального запуска через `localhost` укажите `localhost` в ограничении по HTTP Referer без номера порта. Бесплатный тариф Tiles API поддерживает закрытые системы и до 30 запросов тайлов в секунду. [Тариф Tiles API](https://yandex.ru/maps-api/products/tiles-api) · [Настройка ключа](https://yandex.ru/maps-api/docs/tiles-api/limit.html).

Шаблон nginx разрешает загрузку изображений тайлов и логотипа Яндекс Карт. В режиме `mock` и при пустом ключе внешняя подложка отключена. Ручной ввод координат доступен в формах поиска и доставки.

Tiles API возвращает растровую схему. Точки рисует Leaflet, координаты отдаёт браузер. Пробки, геокодинг, подсказки адресов и построение маршрутов требуют отдельных сервисов. Для бесплатного использования соблюдайте лимит 30 запросов в секунду и сохраняйте кликабельный логотип в углу карты. [Условия использования](https://yandex.ru/legal/maps_api/ru) · [Документация Tiles API](https://yandex.ru/maps-api/docs/tiles-api/index.html).

В корзине покупателя выбор точки на карте запрашивает адрес до дома через HTTP Геокодер Яндекса. Для Vite задайте `VITE_YANDEX_GEOCODER_API_KEY` в `apps/web-app/.env.local`. Для Docker Compose задайте его в корневом `.env` перед сборкой, при прямой сборке передайте через `--build-arg`. Это отдельный браузерный ключ. Ограничьте его по HTTP Referer и используйте тариф, разрешающий сохранять полученный адрес. При пустом ключе, недоступности сервиса или отсутствии номера дома адрес можно ввести вручную. Браузер отправляет геокодеру координаты выбранной точки. [HTTP Геокодер](https://yandex.ru/maps-api/docs/geocoder-api/index.html) · [Тарифы и лицензии](https://yandex.ru/dev/tariffs/doc/ru/geocoder/prices/).

### Проверка геолокации на стенде

1. Откройте витрину FP-01 на [localhost](http://localhost:3180/) и [127.0.0.1](http://127.0.0.1:3180/) отдельно. В консоли проверьте `window.isSecureContext`. Для обычного HTTP по LAN-адресу используйте HTTPS для доступа к геолокации.
2. Нажмите «Где я» в обычном режиме браузера. Проверьте разрешение на геолокацию для текущего origin, затем на macOS откройте «Системные настройки → Конфиденциальность и безопасность → Службы геолокации» и проверьте доступ браузера. Если кнопка возвращает ошибку, сопоставьте её с кодом браузера. Код 1 означает запрет доступа, в том числе политикой фрейма. Код 2 означает недоступность координат. Код 3 означает таймаут. [MDN](https://developer.mozilla.org/en-US/docs/Web/API/Geolocation/getCurrentPosition) · [Настройки Mac](https://support.apple.com/en-afri/guide/mac-help/mh35873/mac).
3. В Chrome DevTools на вкладке Sensors задайте контрольные координаты `55.7577, 37.6137` и проверьте перенос точки и запрос `GET /api/restaurants` с `lat`, `lon` и `radiusMeters`. Эмуляция проверяет интеграцию приложения с браузером. Для проверки системного источника повторите проверку с отключённой эмуляцией и запишите только результат или код ошибки.
4. В Network проверьте PNG-ответы Tiles API и наличие логотипа и меток при первом входе. Имя хоста из фактического `Referer` должно быть разрешено для ключа в кабинете Яндекса. Записывайте код ответа без URL запроса, который содержит ключ. При ошибке тайлов проверьте повтор загрузки, поиск по городу и ручной ввод координат. [Ограничения ключа](https://yandex.ru/maps-api/docs/tiles-api/limit.html).

## Проверки

Из корня репозитория запустите оба набора Playwright в Docker Desktop.

```bash
docker context show
make web-e2e-docker web-staff-e2e-docker
```

Команды запускают существующие тесты в режиме mock. Покупательские сценарии выполняются для мобильного и настольного браузера, сценарии персонала — для планшета и настольного браузера. Chromium и Vite работают в одноразовом Linux-контейнере. Сервисы бэкенда и свободные порты на хосте для прогона не требуются. При первой сборке Docker может скачать базовый образ, а npm получает зависимости из npm Registry. Если версия `@playwright/test` в lock-файле изменилась, обновите `PLAYWRIGHT_VERSION` в [Dockerfile.playwright](Dockerfile.playwright) в том же PR.

Каждый прогон печатает путь к собственному каталогу в `.dev/playwright/`. Playwright сохраняет туда артефакты, включая trace при падении теста. Для просмотра trace используйте `npx playwright show-trace <путь-к-trace.zip>` из `frontend/`.

Для запуска на хосте выполните `npm ci` и `npx playwright install chromium` из `frontend/`, затем из корня запустите `make web-e2e web-staff-e2e`. Эти команды используют порты 3000 и 3001. Для проверки типов, линтинга, unit-тестов и сборки используйте `make web-check`. После изменения OpenAPI обновите типы через `make web-gen`.

## Файл go.mod здесь не случайный

`frontend/go.mod` — заглушка: отделяет каталог от Go-модуля репозитория, иначе `go vet ./...` заходит в `node_modules` (там есть `.go`-файлы сторонних пакетов).

### Локальный Kubernetes

Оба клиента разворачиваются командой `make k8s-smoke-perimeter` из корня репозитория. Клиент покупателя доступен на `http://food.localhost`, клиент персонала — на `http://staff.food.localhost`. Сквозной браузерный тест запускается через `make k8s-smoke-web`. [Адреса, маршрутизация и проверка](../docs/dev.md#веб-клиенты-через-kubernetes)

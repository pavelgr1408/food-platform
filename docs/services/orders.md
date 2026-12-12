# orders-service — аналитическая документация

| | |
|---|---|
| Сервис | `services/orders`, порт `8084`, БД `orders` (Postgres) |
| Контракты | `contracts/openapi/orders.yaml` v1.14.0; события — `contracts/asyncapi/kafka-events.yaml` v1.7.0 |
| Kafka | публикует `orders.state`, `orders.status` (transactional outbox); потребляет 6 топиков в 5 группах |
| Идемпотентность | `POST /orders` — обязательный `Idempotency-Key` |
| Зависимости (синхронно) | `menu` (validateMenuItems) |
| Деньги | `bigint` копейки (ADR-13) |
| Связанные решения | [Владение и зависимости](../architecture.md), [гостевой доступ](../guest-order-access.md), [восстановление](../recovery-runbook.md) |

---

## 1. Суть

**Назначение.** Ядро заказа. Сервис владеет корзиной и заказом, **единственный** изменяет статус заказа и публикует его жизненный цикл остальным сервисам. Он реализует ADR-10: заказ создаётся до оплаты, а дальнейшие сервисы (payment, производство, delivery, notification) реагируют на события `orders.state` и `orders.status`.

**Ответственность**

- корзина: наполнение (цены только с сервера через `menu`), способ получения, контакты;
- оформление заказа: проверки (ресторан открыт, зона доставки, способ оплаты, актуальность цен и стоп-листа), расчёт скидки, нумерация, атомарная запись заказа + событий + ответа под `Idempotency-Key`;
- автомат статусов заказа и журнал переходов;
- реакции на внешние события: оплата (`orders.payments.status`), производство (`orders.dish.status`, `production.lead.time`), доставка (`orders.delivery.status`), акции (`promotions.discount`);
- операции персонала: поиск заказа по номеру, выдача, отмена, заказ «по факсу»;
- ETA (оценка времени готовности и вручения);
- таймеры: автоотмена неоплаченных, `not_received`, очистка корзин.

**Вне зоны ответственности**

- проведение платежей и возвратов (`payment`; orders лишь отражает `paymentStatus` и `refundStatus`);
- производство блюд (внешняя система; в dev — mock), назначение курьера (`delivery` + внешняя курьерская система);
- хранение меню/цен (`menu`), расписание/зона ресторана (`restaurant`), определение акций (`loyalty`);
- история заказов клиента (списка заказов нет — только чтение по id; отдельный `GET /orders` не реализован), отзывы, повтор заказа.

```mermaid
flowchart LR
  C[web-app] --> GW[gateway]
  S[web-app-staff] --> GW
  GW --> ORD[orders :8084]
  ORD -->|validateMenuItems| MENU[menu]
  REST[restaurant] -- restaurants.availability --> K
  ORD -- orders.state / orders.status --> K{{Kafka}}
  K -- orders.state, orders.status --> PAY[payment]
  K -- orders.state --> PROD[производство / mock]
  K -- orders.state, orders.status --> DEL[delivery]
  K -- orders.status --> NOT[notification]
  PAY -- orders.payments.status --> K
  PROD -- orders.dish.status, production.lead.time --> K
  DEL -- orders.delivery.status --> K
  LOY[loyalty] -- promotions.discount --> K
  K --> ORD
  ORD --> PG[(Postgres orders)]
```

---

## 2. Методы

| # | Метод и путь | operationId | Доступ | Успех | Назначение |
|---|---|---|---|---|---|
| 1 | `POST /carts` | createCart | гость (`guest=true`) или пользователь | 201 | Создать корзину ресторана |
| 2 | `GET /carts/{cartId}` | getCart | владелец / гость по UUID | 200 | Корзина с суммами и скидками |
| 2а | `GET /carts/{cartId}/eta` | getCartEta | владелец / гость по UUID | 200 | Предварительная оценка готовности самовывоза (FP-20) |
| 3 | `PUT /carts/{cartId}/items` | updateCartItems | то же | 200 | Заменить состав корзины |
| 4 | `PUT /carts/{cartId}/fulfillment` | setCartFulfillment | то же | 200 | Выбрать доставку/самовывоз |
| 5 | `POST /orders` | createOrder | то же (+ `staff_fax` — персонал) | 201 | Оформить заказ. **`Idempotency-Key` обязателен** |
| 6 | `GET /orders/{orderId}` | getOrder | владелец / гость с cookie / персонал своего ресторана для гостевого заказа | 200 | Заказ |
| 7 | `GET /orders/{orderId}/eta` | getOrderEta | то же | 200 | Оценка готовности/вручения |
| 8 | `PUT /orders/{orderId}/pickup-slot` | setPickupSlot | то же | 200 | Желаемый интервал самовывоза |
| 9 | `GET /orders/search?number=` | searchOrder | STAFF, FRANCHISE_OWNER, HQ_STAFF | 200 | Найти заказ по номеру (контакты клиента видны) |
| 10 | `POST /orders/{orderId}/issuance` | markOrderIssued | персонал | 200 | Выдать заказ |
| 11 | `POST /orders/{orderId}/cancellation` | cancelOrder | персонал | 200 | Отменить заказ |
| 12 | `GET /orders?status=&limit=&offset=` | listOrders | любой вошедший пользователь (гость → 401) | 200 | Мои заказы: от новых к старым, фильтр `status`, страница |
| 12а | `GET /orders/queue?restaurantId=&status=&fulfillment=&sort=&limit=&offset=` | listRestaurantOrders | STAFF, FRANCHISE_OWNER, HQ_STAFF | 200 | Очередь заказов ресторанов сотрудника (долг №89): старые первыми, контакты клиента видны |
| 13 | `GET /health/`, `GET /actuator/health` (db, kafka), `GET /metrics` | — | служебные | | |

Режим `--migrate-only` — применить миграции (сервиса, `kafka`, `idempotency`) и выйти.

### 2.1. Модель доступа

- **Гость** владеет ресурсом по знанию UUID (`cartId`/`orderId`). `createCart` без токена требует `guest=true`, иначе `401 UNAUTHENTICATED`.
- **Пользователь** видит только свои корзины/заказы; чужой ресурс → **404** (не 403, чтобы не раскрывать существование).
- **Персонал**: роль проверяется в HTTP-слое (`RequireRole`: гость → 401, `CUSTOMER` → 403), привязка к ресторану — в сервисе (`Actor.Can`: HQ — любой; STAFF/FRANCHISE_OWNER — из claim `restaurants[]`); чужой ресторан → 404.
- Заказ «по факсу» (`channel=staff_fax`) создаёт сотрудник от имени клиента: владельца нет (заказ гостевой), в `created_by` — id сотрудника.

### 2.2. Ошибки

| `code` | HTTP | Условие |
|---|---|---|
| `INVALID_JSON`, `INVALID_PARAMETER` | 400 | формат запроса, UUID, границы (корзина ≤ 50 строк, quantity 1…99, ≤ 20 модификаторов, дубликаты строк/модификаторов) |
| `INVALID_ORDER_NUMBER` | 400 | номер не соответствует `R<код>-<YYMMDD>-<NNNN>` |
| `IDEMPOTENCY_KEY_REQUIRED` | 400 | нет `Idempotency-Key` |
| `IDEMPOTENCY_KEY_INVALID` | 400 | недопустимый ключ |
| `UNAUTHENTICATED` / `UNAUTHORIZED` | 401 | нужна аутентификация (корзина без guest / операции персонала) |
| `FORBIDDEN` | 403 | не персонал либо нет доступа к ресторану (при `staff_fax`) |
| `CART_NOT_FOUND`, `ORDER_NOT_FOUND`, `RESTAURANT_NOT_FOUND` | 404 | в т.ч. чужой ресурс |
| `ITEMS_UNAVAILABLE` | 409 | в ответе `unavailableItems[]` (`menuItemId`, `reasonCode`, `reason`); при `updateCartItems` корзина сохраняется без недоступных позиций, при `createOrder` корзина не меняется |
| `PRICE_CHANGED` | 409 | цены изменились; корзина обновлена, нужен новый ключ идемпотентности |
| `TOTAL_CHANGED` | 409 | итог с учётом акций не совпал с `expectedTotal` |
| `RESTAURANT_CLOSED` | 409 | ресторан закрыт сейчас (E2) |
| `CART_CLOSED` | 409 | корзина уже оформлена |
| `CART_CHANGED` | 409 | корзина изменена параллельно |
| `ORDER_STATE_CONFLICT` | 409 | действие недопустимо в текущем статусе |
| `ORDER_NOT_PAID` | 409 | выдача неоплаченного заказа |
| `IDEMPOTENCY_IN_PROGRESS` | 409 | запрос с этим ключом ещё выполняется |
| `IDEMPOTENCY_KEY_REUSED` | 422 | тот же ключ с другим телом |
| `CART_EMPTY`, `FULFILLMENT_REQUIRED` | 422 | корзина пуста / не выбран способ получения |
| `PAYMENT_METHOD_NOT_ALLOWED` | 422 | способ оплаты не допустим для способа получения; онлайн-оплата для факса |
| `CONTACT_REQUIRED` | 422 | гостю и факсу нужен `contact.phone` |
| `ADDRESS_REQUIRED`, `ADDRESS_LOCATION_REQUIRED` | 422 | для доставки нужны адрес и координаты |
| `DELIVERY_NOT_AVAILABLE` | 422 | у ресторана нет доставки |
| `ADDRESS_OUT_OF_ZONE` | 422 | дальше радиуса; расширение `distanceMeters`, `radiusMeters`, `hint=pickup` |
| `INVALID_SLOT` | 422 | слот не проходит проверку или заказ не на самовывоз |
| `NOT_PICKUP_ORDER` | 422 | выдача в ресторане допустима только для самовывоза (и доставки без курьера) |
| `MENU_UNAVAILABLE`, `RESTAURANT_UNAVAILABLE` | 503 | зависимость недоступна (fail-closed) |

> **Расхождение документации.** `RESTAURANT_CLOSED` отдаётся с кодом **409** (так в коде и в `orders.yaml`); в PROJECT-STATE по ошибке записано 422.

---

## 3. Контракты

### 3.1. Корзина

`POST /carts` `{ "restaurantId": "uuid", "guest": true, "contact": {name, phone, email} }` → `201`, `Location: /carts/{id}`.

`PUT /carts/{id}/items`: `{ "items": [ { "menuItemId", "quantity", "modifierIds" } ] }` — **полная замена** состава (пустой массив очищает корзину; поле `items` обязательно). Каждая строка должна быть уникальна по паре «позиция + набор модификаторов» (порядок модификаторов не важен).

`PUT /carts/{id}/fulfillment`:

```json
{ "type": "delivery", "address": { "raw": "Невский пр., 28", "location": { "lat": 59.9358, "lon": 30.3257 } } }
```

Для `delivery`: `address.raw` обязателен (≤ 300 символов), координаты — обе или ни одной (но без координат тоже `422 ADDRESS_LOCATION_REQUIRED`), внутри диапазона; ресторан должен поддерживать доставку и адрес — лежать в радиусе доставки.

Ответ `Cart`:

```json
{
  "id": "uuid", "restaurantId": "uuid", "status": "open|ordered", "orderId": "uuid?",
  "items": [ { "menuItemId", "quantity", "modifierIds", "modifiers": [ { "id", "name", "price": Money } ]?, "name", "unitPrice": Money, "lineTotal": Money, "available": true } ],
  "appliedPromotions": [ { "promotionId", "title", "discount": Money } ],
  "fulfillment": { "type": "delivery", "address": { "raw", "location" } },
  "subtotal": Money, "discountTotal": Money, "total": Money
}
```

Суммы корзины пересчитываются **при каждом чтении** (скидки зависят от реплики акций и времени). `Money = { amount: int64 копейки, currency }`.

**Снимок модификаторов (долг №81).** `items[].modifiers[{id,name,price}]` — название и цена модификатора на момент расчёта, порядок и состав как у `modifierIds` (оно остаётся). Источник — `menu.validateMenuItems` (menu ≥ 1.5.0). В корзине снимок обновляется при `updateCartItems` и при пересчёте цен в `createOrder` (`PRICE_CHANGED`); в заказ попадает снимок **по свежему меню на момент `createOrder`** (не из корзины) и дальше не меняется — переименование или удаление модификатора в меню старые заказы не затрагивает. Поле необязательное: у строк, созданных до миграции `007`, а также при ответе menu без поля (старая версия), снимка нет (`modifiers` отсутствует, колонка `NULL`) — клиент берёт названия из меню; пустой выбор даёт `[]`. Восстановить названия задним числом невозможно.

**Оценка готовности самовывоза в корзине (FP-20).** `getCartEta` возвращает `estimateMinutes` после принятия будущего заказа и `approximate`. Применяется тот же `LEAD_TIME_TTL` и запасное `ETA_PREP_MINUTES`, что для ETA заказа. Ресторан должен оставаться открытым от момента запроса до конца приготовления. При перерыве, закрытии или недоступном расписании клиент сообщает, что оценки нет. Для чужой корзины возвращается 404, для оформленной — 409, для пустой или без самовывоза — 422. Оформление отдельно проверяет ресторан, меню и цены.

### 3.1а. Список моих заказов (`listOrders`, долг №80)

`GET /orders?status=…&limit=…&offset=…` — страница заказов **текущего пользователя** (`owner_user_id` = `userId` токена). Нужен вошедший пользователь: гость и запрос без токена → `401 UNAUTHORIZED` (роль не проверяется, поэтому доступно и персоналу — его личные заказы, а не очередь ресторана). Чужие заказы, гостевые (без владельца) и оформленные по факсу в выдачу не попадают.

- `status` можно повторять (`status=accepted&status=cooking`) — подходит любой из перечисленных; повторы схлопываются, максимум 10 значений; неизвестный статус → `400 INVALID_PARAMETER`.
- `limit` 1…50 (по умолчанию 20), `offset` ≥ 0; вне диапазона или не число → `400 INVALID_PARAMETER`.
- Порядок: `created_at DESC, id DESC` — детерминирован и при равных временах, поэтому страницы не перемешиваются. Служит индекс `orders_owner_idx (owner_user_id, created_at DESC)`.
- Ответ `OrderPage { items: Order[], total, limit, offset }`. Элемент — **тот же `Order`, что у `getOrder`** (со снимком модификаторов, суммами, доставкой), без ETA; `total` — число заказов пользователя с фильтром, не зависит от страницы. За страницей (`offset` больше `total`) — пустой `items` и настоящий `total`.
- Позиции всей страницы читаются **одним запросом** (`order_id = ANY`), а не по запросу на заказ; заказ из списка не читает внешних сервисов и Kafka.
- `total` и страница читаются двумя запросами без общей транзакции: между ними может появиться новый заказ, тогда `total` на единицу больше. Для списка истории это допустимо.

### 3.1б. Очередь заказов ресторана (`listRestaurantOrders`, долг №89)

`GET /orders/queue` — страница заказов ресторанов, к которым привязан сотрудник (claim `restaurants[]`; `HQ_STAFF` — всех). Отдельный маршрут, а не `listOrders` с параметром: у покупательского списка и у очереди разные права, сортировка и состав ответа (решение — PROJECT-STATE, часть 5).

- Доступ: роль персонала проверяет HTTP-слой (гость → `401`, `CUSTOMER` → `403`). Без `restaurantId` — все рестораны сотрудника (`HQ_STAFF` — все рестораны); с `restaurantId` — один, он должен быть доступен, иначе `403 FORBIDDEN`. Сотрудник без привязки и без `restaurantId` → `403`, а не пустой список. В отличие от `searchOrder`, чужой ресторан не маскируется под `404`: идентификатор ресторана публичен, а пустая выдача скрыла бы ошибку клиента.
- `status` можно повторять (максимум 10, повторы схлопываются); без параметра — все **незавершённые** (`pending_payment`, `accepted`, `cooking`, `ready`, `on_delivery`, `delivered`, `handed_over`, `not_received`), `closed` и `cancelled` — только по явному `status`. `pending_payment` входит в очередь по умолчанию: кассир принимает оплату на кассе. `fulfillment` — `pickup|delivery`. Неизвестные значения, `sort` вне `oldest|newest`, `limit` вне 1…50, `offset < 0`, `restaurantId` не UUID → `400 INVALID_PARAMETER`.
- Порядок: `sort=oldest` (по умолчанию) — `created_at ASC, id ASC` (очередь: старые сверху), `newest` — `DESC`; тайбрейк по `id` делает страницы стабильными. Служит индекс `orders_restaurant_idx (restaurant_id, created_at DESC)` (обратный проход для `ASC`); `EXPLAIN` на большой истории не проверялся.
- Ответ `StaffOrderPage { items: StaffOrder[], total, limit, offset }`: элемент — `Order` + `contact` (+ `createdBy` у заказа по факсу), как у `searchOrder`; позиции страницы читаются одним запросом. `total` и страница — два запроса без общей транзакции (как в `listOrders`).

### 3.2. Оформление заказа

```
POST /orders
Idempotency-Key: <uuid>
{ "cartId": "uuid", "paymentMethod": "online_card|courier_card|pos", "contact": {…},
  "channel": "online|staff_fax", "expectedTotal": { "amount": 74430, "currency": "RUB" } }
```

→ `201 Order`, `Location: /orders/{id}`. Повтор с тем же ключом и телом возвращает **тот же ответ байт-в-байт** с заголовком `Idempotent-Replay: true`.

Допустимые способы оплаты:

| Способ получения | online_card | courier_card | pos |
|---|---|---|---|
| pickup | да | нет | да |
| delivery | да | да | нет |

Ответ `Order`: `id, number, restaurantId, status, statusReason?, channel, paymentStatus, paymentConfirmationPending?, refundStatus?, paymentMethod, items[], fulfillment, pickupSlot?, subtotal, discountTotal, appliedPromotions[], total, delivery?, createdAt`. Для персонала (`searchOrder`) добавляются `contact` и `createdBy`. `delivery` (`status`, `failReason`, `hint=pickup` при `no_courier`, `etaAt` пока доставка не завершена) присутствует только у заказов с доставкой и только когда пришёл хотя бы один статус курьера. `paymentConfirmationPending` предупреждает о сверке оплаты после перехода на самовывоз.

### 3.3. ETA

`GET /orders/{id}/eta` → `{ readyAt, deliveryAt?, estimateMinutes, approximate }`. Алгоритм — в §4.5.

### 3.4. Слот самовывоза

`PUT /orders/{id}/pickup-slot` принимает `{ from, to }` (RFC 3339). Начало должно предшествовать концу и приходиться не раньше текущего времени с допуском в минуту. Длительность ограничена четырьмя часами, а начало — семью сутками вперёд. Весь интервал должен попадать в рабочие часы ресторана с учётом его часового пояса, перерывов, ночных смен и исключений. Некорректный интервал или способ получения даёт `422 INVALID_SLOT`, недоступность расписания — `503 RESTAURANT_UNAVAILABLE`. Изменение разрешено до начала приготовления в статусах `pending_payment` и `accepted`, остальные статусы дают `409 ORDER_STATE_CONFLICT`. Принятое изменение публикует `orders.state` с `revision+1`.

### 3.5. Персонал

- `GET /orders/search?number=R1-261021-0007` — регистр не важен; формат `^R\d{1,9}-\d{6}-\d{4,9}$`.
- `POST /orders/{id}/issuance` — тела нет. `ready → handed_over → closed` одной транзакцией.
- `POST /orders/{id}/cancellation` `{ "reason": "customer_request|out_of_stock|restaurant_closed|other" }`.

### 3.6. События

**Публикует (transactional outbox, ключ партиции = `orderId`)**

| Топик | Тип | Когда | Содержимое |
|---|---|---|---|
| `orders.state` | `orders.state.v1` | создание заказа (`revision=1`); смена слота (`revision+1`); оплата (`revision+1`, `paymentStatus=paid`) | `orderId, revision, orderNumber, restaurantId, source (online|fax), fulfillmentType, deliveryAddress?, deliveryLocation?, customer{userId?, guest, phone, name}, items[{dishId, name, quantity, modifiers[], price}], totalAmount, paymentMethod (online|courier|restaurant), paymentStatus (pending|paid), appliedPromotions[ids], requestedPickupInterval?, createdAt` |
| `orders.status` | `orders.status.v1` | **каждый** переход статуса | `orderId, orderNumber, status, reason?, etaReadyAt? (для accepted/cooking), userId? (владелец; пусто — гость/факс), updatedAt` |

Заголовки конверта: `event-id`, `event-type`, `occurred-at`, `traceparent`.

**Потребляет**

| Группа | Топик | Продюсер | Обработчик |
|---|---|---|---|
| `orders-service` | `orders.payments.status` | payment | `HandlePaymentStatus` |
| `orders-service-production` | `orders.dish.status`, `production.lead.time` | производство | `HandleDishStatus`, `HandleLeadTime` |
| `orders-service-delivery` | `orders.delivery.status` | delivery | `HandleDeliveryStatus` |
| `orders-service-promotions` | `promotions.discount` (читается с начала) | loyalty | `HandlePromotion` |
| `orders-service-restaurant-availability` | `restaurants.availability` | restaurant | `restaurant.Apply` |

Раздельные группы изолируют «ядовитые» и медленные события: проблема с производством не задерживает оплату. Все обработчики идут через inbox (`processed_events`), ретраи (5 попыток, backoff 200 мс…5 с), затем `<topic>.dlq`.

### 3.7. Конфигурация (env)

| Переменная | По умолчанию | Смысл |
|---|---|---|
| `DATABASE_URL` | обяз. | |
| `KAFKA_BROKERS` | пусто | пусто — relay и консьюмеры выключены, события копятся в outbox |
| `AUTH_MODE` и др. | `dev` | `dev|jwks` |
| `MENU_URL` | `http://localhost:8083` | HTTP API меню |
| `RESTAURANT_AVAILABILITY_MAX_AGE` | 2m | Верхняя граница возраста снимка по времени чтения исходной БД |
| `UPSTREAM_TIMEOUT` | 800ms | на одну попытку; 1 ретрай, circuit breaker |
| `PAYMENT_TIMEOUT` | 15m | автоотмена неоплаченного |
| `PAYMENT_UNKNOWN_GRACE` | 1h | добавка к таймауту при `paymentStatus=unknown` |
| `CART_TTL` | 168h | удаление заброшенных корзин |
| `JANITOR_INTERVAL` | 30s | период таймеров |
| `ETA_PREP_MINUTES` / `ETA_DELIVERY_MINUTES` | 20 / 30 | типовые времена |
| `LEAD_TIME_TTL` | 15m | срок годности оценки производства |
| `DELIVERY_ETA_TTL` | 30m | срок годности ETA курьера |
| `NOT_RECEIVED_AFTER` | 2h | порог «не забрали» |
| `PROMOTION_CACHE_TTL` | 2s | кэш реплики акций; `0s` — без кэша; отрицательное запрещено |

---

## 4. Логика

### 4.1. Жизненный цикл заказа (автомат)

```mermaid
stateDiagram-v2
  [*] --> pending_payment: online_card
  [*] --> accepted: pos / courier_card
  pending_payment --> accepted: оплата подтверждена (paid)
  pending_payment --> cancelled: таймаут / отмена персоналом
  accepted --> cooking: производство начало
  accepted --> cancelled: отмена персоналом
  cooking --> ready: все блюда готовы
  ready --> handed_over: выдача в ресторане
  ready --> on_delivery: курьер забрал
  ready --> not_received: не забрали за NOT_RECEIVED_AFTER
  on_delivery --> delivered: доставлено
  on_delivery --> not_received: undelivered
  delivered --> closed: оплачен
  handed_over --> closed
  not_received --> closed
  cancelled --> [*]
  closed --> [*]
```

Таблица переходов — единственный источник правды (`domain.transitions`); `Terminal()` — статус без исходящих (`closed`, `cancelled`). Из `cooking` отмена **запрещена**. Каждый переход пишет строку в `order_status_history` (`seq`, `from`, `to`, `reason`, `actor`, `at`) и событие `orders.status` — в той же транзакции.

Значения `actor`: `customer`, `system`, `production`, `delivery`, `staff:<userId>`. Значения `reason` (основание): `paid`, `payment_timeout`, `production`, `courier_picked_up`, `delivered`, `undelivered`, `issued`, `pickup_timeout`, а при отмене персоналом — причина из перечня.

`Transition` идемпотентен: переход в тот же статус — без эффекта (консьюмеры повторяют события).

### 4.2. Оформление заказа (`CreateOrder`)

Порядок строго фиксирован: **все внешние вызовы — до транзакции**, затем одна транзакция.

1. Валидация входа: `cartId` UUID; `channel ∈ {"", online, staff_fax}`; для `staff_fax` актор — персонал; контакты (телефон нормализуется к E.164, e-mail — формат).
2. Загрузка корзины с проверкой доступа; статус `open`; для факса — доступ к ресторану корзины.
3. Бизнес-правила: корзина не пуста; способ получения выбран; способ оплаты разрешён матрицей; для факса онлайн-оплата запрещена; гостю и факсу нужен `contact.phone` (контакт корзины сливается с контактом запроса, значения запроса приоритетнее).
4. Локальный снимок: отсутствует или просрочен → `503 RESTAURANT_UNAVAILABLE`; свежий и неактивный → `404 RESTAURANT_NOT_FOUND`; закрыт по расписанию → `409 RESTAURANT_CLOSED`; для доставки: доставка включена и **повторная проверка зоны** (`checkZone`, fail-closed).
5. `revalidate` через `menu.Validate` (в ответе — и свежий снимок модификаторов для заказа): недоступное → `409 ITEMS_UNAVAILABLE` (корзина не меняется); цена изменилась → корзина **обновляется** новыми ценами и `409 PRICE_CHANGED`; menu недоступен → `503 MENU_UNAVAILABLE`.
6. Расчёт скидки (`Discounter.Apply` → `domain.Net`); если задан `expectedTotal` и итог или валюта не совпали → `409 TOTAL_CHANGED`.
7. Определение статуса: `online_card → pending_payment`, остальные → `accepted`.
8. Код ресторана (`restaurant_codes`, вне транзакции под advisory-lock) → **транзакция**: блокировка корзины `FOR UPDATE`; проверки `status=open` и `revision` не изменилась (`CART_CHANGED`); номер заказа (`order_counters`); вставка `orders` + `order_items` + первая запись истории; закрытие корзины (`ordered`, `order_id`); `orders.state` (`revision=1`) и `orders.status` в outbox (для `accepted` — с `etaReadyAt`, `accepted_at` проставляется); **сохранение ответа под ключом идемпотентности** (`Claim.CompleteTx`). Коммит.
9. После коммита — `Wake()` relay. Нарушение `UNIQUE(cart_id)` → `409 CART_CLOSED` (страховка от гонки).

Номер: `R<код ресторана>-<YYMMDD>-<NNNN>`; код — identity в `restaurant_codes`, счётчик — на (ресторан, местный день по часовому поясу ресторана). Номера внутри дня идут без пропусков. Счётчик — «горячая строка» ресторана (допущение MVP, пересмотреть в S11).

### 4.3. Идемпотентность создания заказа

`pkg/idempotency` на Postgres. Scope ключа — `userId` (ключи гостей различаются телом, `cartId` неугадываем). Повтор → тот же 201 + `Idempotent-Replay: true`; другое тело → `422 IDEMPOTENCY_KEY_REUSED`; параллельный повтор в процессе → `409 IDEMPOTENCY_IN_PROGRESS`; 5xx не сохраняется; 4xx сохраняется (после исправления тела нужен новый ключ). Заказ и ответ фиксируются **атомарно**. Проверено: 24 параллельных запроса с одним ключом → один заказ.

### 4.4. Скидки (S8)

- Источник — реплика акций `promotions_replica` (событие `promotions.discount`). Синхронного вызова `loyalty` нет (корзина пересчитывается при каждом чтении).
- `ReplicaDiscounter` читает действующие акции (`status=active`, `valid_to` в будущем) и кэширует снимок на `PROMOTION_CACHE_TTL`. Ошибка чтения → последний снимок (stale-if-error); снимка не было вовсе → скидки нет (оформление не блокируется). Кэш локален экземпляру и сбрасывается при применении события на нём.
- `domain.Calculate` (чистая функция): кандидаты — акции, подходящие по статусу, окну, охвату (`national`/`local` ресторана корзины), валюте, способу получения, `minSubtotal`; порядок — приоритет по убыванию, затем id. База акции — остатки подходящих строк (`menuItemIds`; пусто — весь заказ). Нестекуемая акция пропускается, если одна из её строк уже затронута другой нестекуемой (выигрывает больший приоритет); стекуемые применяются к остатку. `percent` — сотые доли процента (1500 = 15 %), **банковское округление один раз на акцию**; `fixed` — копейки, не больше базы. Скидка акции распределяется по строкам методом наибольших остатков (сумма долей = скидке, 128-битная арифметика). Итоговая скидка не превышает подытог. Тип `gift` не рассчитывается.
- Скидка **фиксируется** в заказе (`orders.applied_promotions` JSONB) и не меняется при завершении акции.

### 4.5. ETA (`estimate`)

1. Заказ уже `ready` или дальше → `readyAt` = момент перехода в `ready` из журнала, `estimateMinutes=0`, `approximate=false`.
2. Иначе база: `accepted_at`, если есть; иначе `max(created_at, now)`. Время приготовления: свежая реплика лид-тайма ресторана (возраст ≤ `LEAD_TIME_TTL`) → её минуты, `approximate=false`; иначе `ETA_PREP_MINUTES`, `approximate=true`. `readyAt = база + приготовление`; для самовывоза со слотом — не раньше начала слота.
3. Доставка: `deliveryAt` — фактический момент `delivered` по журналу; `nil`, если доставка `failed` (клиенту предлагается самовывоз); свежий `etaAt` курьера (в будущем и обновлялся ≤ `DELIVERY_ETA_TTL`), но не раньше `readyAt`; иначе `readyAt + ETA_DELIVERY_MINUTES`, `approximate=true`.
4. `estimateMinutes` = округление вверх до минуты от `now` до целевого времени, не меньше 0.

### 4.6. Реакция на оплату (`HandlePaymentStatus`)

| Событие | Действие |
|---|---|
| `paid`, заказ `pending_payment` | `paymentStatus=paid`, `revision+1`, `pending_payment → accepted` (reason `paid`), `orders.state` (paid) и `orders.status`; если заказ уже `delivered` — закрыть (`closed`) |
| `paid`, заказ `cancelled` | статус не оживляется, `orders.state` не публикуется; `paymentStatus=paid`, `refund_status=pending`, метрика `orders_paid_after_cancel_total`, ошибка в лог; возврат делает payment |
| `declined` | `paymentStatus=declined`; заказ остаётся `pending_payment` (клиент может оплатить заново) |
| `unknown` | `paymentStatus=unknown`; автоотмена отсрочена на `PAYMENT_UNKNOWN_GRACE` |
| `pending` | `paymentStatus=pending` |
| любое с `refundStatus` | `refund_status` обновляется **независимо** от защит ниже |

Защиты: событие с `updatedAt` старше сохранённого `payment_updated_at` игнорируется; `paid` терминален (не перезаписывается); неизвестный заказ → ошибка (ретраи → DLQ).

### 4.7. Реакция на производство

`orders.state` — общий снимок заказа для оплаты, производства и доставки. `online_card` (`online` в событии) допускается на кухню после `paid`. `courier_card` (`courier`) и `pos` (`restaurant`) допускаются уже при `pending`. Статус `accepted` означает принятие заказа сервисом `orders`. Кухня подтверждает постановку полным снимком `orders.dish.status` со статусами `queued`. Полный снимок с `cooking` или `ready` тоже подтверждает, что заказ дошёл до кухни, если первый снимок потерялся.

`orders.dish.status` — **снимок всех блюд заказа** (не дельта). `AggregateDishes`: все блюда `ready` → `ready`; есть `cooking`/`ready` → `cooking`; иначе `accepted`. Блюдо заказа, которого нет в снимке, считается `queued`. Идентификатор блюда сопоставляется с `menuItemId` позиции заказа. Из `accepted` сразу в «все ready» заказ проходит `cooking → ready` **в одной транзакции** с двумя событиями `orders.status`. Защиты: снимок старше `production_updated_at` — `stale`; статус не откатывается; для `pending_payment`/`cancelled` — `ignored`, предупреждение; заказ не найден — ошибка (DLQ). После перехода в `ready` вызывается `advanceDelivery` (доставка могла опередить готовность).

`production.lead.time` — `{restaurantId, leadTimeMinutes (0…1440), currentLoad, measuredAt}`: upsert в `production_lead_time_replica` только если `measured_at` не старее.

#### Восстановление очереди производства

Мок фильтрует старые и повторные ревизии для каждого `orderId`. При заданном `MOCK_PRODUCTION_STATE_FILE` он сохраняет последнюю ревизию, постановку, прогресс и снимок перед подтверждением входного смещения Kafka. При запуске он восстанавливает работу с исходными таймингами. При сбое публикации мок повторяет снимок с тем же `event-id`. После перезапуска тот же идентификатор позволяет `orders` через inbox пропустить уже обработанный снимок. Файл рассчитан на один экземпляр мока. По умолчанию очередь хранится в памяти процесса.

`production_updated_at` хранит время последнего обработанного снимка, а `orders_stuck_in_accepted_seconds` измеряет возраст самого старого заказа в `accepted`, в том числе после получения `queued`.

При `orders.status=cancelled` мок сохраняет отмену по `orderId`, прекращает дальнейшие шаги и освобождает место в активной очереди. Если отмена пришла первой, последующий `orders.state` пропускается даже после перезапуска. Если `orders.state` пришёл первым, кухня могла успеть отправить снимок: порядка между топиками нет. `orders` игнорирует запоздалый снимок блюд, а поздний `paid` обрабатывается по правилу возврата из раздела 4.6. Момент фактической остановки и судьбу уже приготовленных блюд нужно согласовать с внешней кухней перед подключением.

Открытые проверки для сквозной приёмки на моке:

| Сценарий | Критерий |
|---|---|
| Онлайн-оплата и оплата при получении | Для `online/pending` очередь пуста. `online/paid`, `courier/pending` и `restaurant/pending` приводят к одной постановке и подтверждению от кухни. |
| Повтор и перестановка ревизий | Дубликат, более старая ревизия и смена слота или способа получения у уже поставленного заказа сохраняют одну постановку. |
| Перезапуск мока после постановки | Заказ продолжает с сохранённого прогресса. Повтор входного сообщения сохраняет одну постановку. Снимок после сбоя публикации доставляется повторно. |
| Задержка очереди | По мере ожидания растёт `orders_stuck_in_accepted_seconds`. Отсутствие снимка от кухни и ожидание начала готовки после `queued` проверяются отдельно. Порог и порядок эскалации определяются в п. 3.4 архитектурного ревью. |
| Отмена или тайм-аут оплаты | Отмена до постановки блокирует запоздалый снимок, после постановки прекращает дальнейшие шаги мока. Запоздалые `paid` и снимки кухни сохраняют `cancelled` в `orders`. |

### 4.8. Реакция на доставку

Снимок статуса доставки сохраняется, если `updatedAt` новее (`delivery_updated_at`). Затем `advanceDelivery`:

| Статус доставки | Действие над заказом |
|---|---|
| `picked_up`, `en_route` | `ready → on_delivery` (reason `courier_picked_up`) |
| `delivered` | `→ on_delivery → delivered`; если оплачен — `closed` |
| `failed` + `undelivered` | `→ on_delivery → not_received` |
| `failed` + `no_courier` | стадия заказа сохраняется. Оплаченный готовый заказ можно выдать в ресторане. Для неоплаченного `courier_card` клиент может выбрать самовывоз. |
| `failed` + `cancelled`, `searching`, `assigned` | заказ не меняется |

Если заказ ещё готовится — применение откладывается до `ready`.

### 4.9. Таймеры (janitor, период 30 с)

| Задача | Условие | Результат |
|---|---|---|
| `ExpireUnpaid` | `pending_payment` старше `PAYMENT_TIMEOUT` (для `unknown` — старше `PAYMENT_TIMEOUT + PAYMENT_UNKNOWN_GRACE`), до 100 за проход | `cancelled`, reason `payment_timeout`; статус перепроверяется под блокировкой (`cancelIfUnpaid`) |
| `ExpireNotReceived` | `ready`, самовывоз (или доставка с `failed/no_courier`), `ready_at` старше `NOT_RECEIVED_AFTER` | `not_received`, reason `pickup_timeout`; повторная проверка под блокировкой |
| `PurgeCarts` (раз в 10 мин) | `open` и `updated_at` старше `CART_TTL` | удаление |

### 4.10. Операции персонала

- **`IssueOrder`**: ресторан доступен; уже `closed`/`handed_over` и выдавался — повтор без эффекта; самовывоз (или `PickupFallback`), статус `ready`, оплата `paid` (иначе `409 ORDER_NOT_PAID`); `ready → handed_over → closed` одной транзакцией.
- **`CancelOrder`**: допустимо только в `pending_payment`/`accepted` (иначе `409 ORDER_STATE_CONFLICT`); повтор для `cancelled` — без эффекта; если заказ оплачен — `refund_status=pending` сразу, возврат инициирует payment по `orders.status=cancelled`.

---

## 5. События и порядок доставки

Принципы, на которых держится согласованность:

- **Transactional outbox**: событие пишется в `outbox` в той же транзакции, что и изменение; relay (`FOR UPDATE SKIP LOCKED`) публикует «минимум один раз», `Wake()` ускоряет публикацию после коммита.
- **Ревизии** (`orders.state.revision`) и `updatedAt` защищают потребителей от переупорядочивания.
- **Ключ партиции** `orderId` упорядочивает события одного заказа внутри топика, но не между топиками — поэтому каждый потребитель сам защищается от «опережающих» событий (см. §4.6–4.8).
- **Отказ брокера** не останавливает приём заказов: события копятся в outbox (метрики `OutboxCollectors`).

Последовательность «онлайн-заказ с доставкой»:

```mermaid
sequenceDiagram
  participant C as Клиент
  participant O as orders
  participant K as Kafka
  participant P as payment
  participant PR as производство
  participant D as delivery
  C->>O: POST /orders (online_card)
  O->>K: orders.state r1 (pending), orders.status pending_payment
  K->>P: orders.state
  P->>K: orders.payments.status paid
  K->>O: paid
  O->>K: orders.state r2 (paid), orders.status accepted
  K->>PR: orders.state (paid)
  K->>D: orders.state / status
  PR->>K: orders.dish.status (cooking → ready)
  K->>O: снимки блюд
  O->>K: orders.status cooking, ready
  D->>K: orders.delivery.status (assigned → picked_up → delivered)
  K->>O: снимки доставки
  O->>K: orders.status on_delivery, delivered, closed
```

---

## 6. Работа с БД

БД `orders`. Миграции модуля `orders` (001–007) + `kafka` (outbox/inbox) + `idempotency`.

### 6.1. ER-диаграмма

```mermaid
erDiagram
  carts ||--o{ cart_items : "содержит"
  carts ||--o| orders : "превращается в"
  orders ||--|{ order_items : "содержит"
  orders ||--o{ order_status_history : "журнал"
  restaurant_codes ||--o{ order_counters : "номер дня"
  orders }o--|| restaurant_codes : "код в номере"
  carts {
    uuid id PK
    uuid restaurant_id
    text owner_user_id
    text status "open|ordered"
    uuid order_id
    bigint revision
    char3 currency
    text fulfillment_type
    text address_raw
    double address_lat
    double address_lon
    text contact_name
    text contact_phone
    text contact_email
    timestamptz created_at
    timestamptz updated_at
  }
  cart_items {
    uuid cart_id PK,FK
    smallint position PK
    uuid menu_item_id
    text name
    int quantity
    uuid_arr modifier_ids
    jsonb modifiers
    bigint unit_price
    bigint line_total
  }
  orders {
    uuid id PK
    text number UK
    uuid cart_id UK
    uuid restaurant_id
    text owner_user_id
    text channel
    text status
    text status_reason
    text payment_method
    text payment_status
    text fulfillment_type
    bigint subtotal
    bigint discount_total
    bigint total
    int revision
    timestamptz payment_updated_at
    timestamptz accepted_at
    timestamptz production_updated_at
    timestamptz ready_at
    text created_by
    text refund_status
    text delivery_status
    text delivery_fail_reason
    timestamptz delivery_eta_at
    timestamptz delivery_updated_at
    jsonb applied_promotions
  }
  order_items {
    uuid order_id PK,FK
    smallint position PK
    uuid menu_item_id
    text name
    int quantity
    uuid_arr modifier_ids
    jsonb modifiers
    bigint unit_price
    bigint line_total
  }
  order_status_history {
    uuid order_id PK,FK
    int seq PK
    text from_status
    text to_status
    text reason
    text actor
    timestamptz at
  }
  restaurant_codes {
    uuid restaurant_id PK
    int code UK
  }
  order_counters {
    uuid restaurant_id PK
    date day PK
    int last_seq
  }
  production_lead_time_replica {
    uuid restaurant_id PK
    int lead_time_minutes
    double current_load
    timestamptz measured_at
    timestamptz received_at
  }
  promotions_replica {
    uuid promotion_id PK
    int version
    text scope
    uuid restaurant_id
    text discount_type
    bigint discount_value
    int priority
    timestamptz valid_from
    timestamptz valid_to
    text status
    uuid_arr menu_item_ids
    bigint min_subtotal
    text fulfillment
    boolean stackable
  }
```

Реплики `production_lead_time_replica`, `promotions_replica` и `restaurant_availability_replica` не связаны внешними ключами (данные чужих сервисов); `orders.restaurant_id` — без FK на `restaurant`.

### 6.2. Ключевые ограничения

| Таблица | Ограничение |
|---|---|
| `carts` | `status ∈ {open, ordered}`; CHECK `(status='ordered') = (order_id IS NOT NULL)`; `fulfillment_type ∈ {delivery, pickup}` |
| `cart_items` | PK `(cart_id, position)`; `quantity 1…99`; цены ≥ 0; FK CASCADE; `modifiers` — jsonb-массив или `NULL` (нет снимка, 007) |
| `orders` | `number` UNIQUE; **`cart_id` UNIQUE** (один заказ на корзину — защита на уровне БД); `status` из 10 значений; `payment_method ∈ {online_card, courier_card, pos}`; `payment_status ∈ {pending, authorized, paid, declined, unknown}`; CHECK `total = subtotal − discount_total`; CHECK `(pickup_from IS NULL) = (pickup_to IS NULL)`; `refund_status ∈ {pending, refunded, failed}`; `delivery_status ∈ {searching, assigned, picked_up, en_route, delivered, failed}`; `delivery_fail_reason ∈ {no_courier, undelivered, cancelled}`; `channel ∈ {online, staff_fax}` |
| `order_items` | PK `(order_id, position)`; FK CASCADE; `modifiers` — jsonb-массив `[{id,name,price}]` или `NULL` (нет снимка, 007) |
| `order_status_history` | PK `(order_id, seq)`; `seq` = max+1 внутри транзакции под блокировкой заказа |
| `promotions_replica` | `version ≥ 1`; `scope ∈ {national, local}`; CHECK `(scope='local') = (restaurant_id IS NOT NULL)`; процент хранится как сотые доли |

Значение `payment_status='authorized'` разрешено схемой, но в доменной модели orders не используется.

### 6.3. Индексы

| Индекс | Колонки / условие | Для чего |
|---|---|---|
| `carts_stale_idx` | `(updated_at) WHERE status='open'` | очистка заброшенных корзин |
| UNIQUE `orders.number`, `orders.cart_id` | | поиск по номеру (`searchOrder`); защита от двойного оформления |
| `orders_restaurant_idx` | `(restaurant_id, created_at DESC)` | списки по ресторану |
| `orders_owner_idx` | `(owner_user_id, created_at DESC) WHERE owner_user_id IS NOT NULL` | заказы пользователя |
| `orders_unpaid_idx` | `(created_at) WHERE status='pending_payment'` | таймер автоотмены |
| `orders_accepted_idx` | `(accepted_at) WHERE status='accepted'` | метрика зависших заказов |
| `orders_ready_idx` | `(ready_at) WHERE status='ready' AND fulfillment_type='pickup'` | таймер `not_received` |
| `orders_ready_pickup_fallback_idx` | `(ready_at) WHERE status='ready' AND fulfillment_type='delivery' AND delivery_status='failed'` | таймер для доставки без курьера |
| `promotions_replica_active_idx` | `(valid_to) WHERE status='active'` | выборка действующих акций |
| `outbox_unpublished_idx` | `(id) WHERE published_at IS NULL` | relay |
| `idempotency_keys_expires_idx` | `(expires_at)` | очистка ключей |

Не индексированы осознанно: `orders.status` целиком (выборки — по частичным индексам), `order_status_history` читается по PK.

### 6.4. Блокировки и транзакции

- Любое изменение заказа — `SELECT … FOR UPDATE` строки `orders`; консьюмеры работают в одной транзакции с записью inbox.
- Создание заказа блокирует корзину; повторное параллельное оформление ждёт и затем получает `CART_CLOSED`.
- Код ресторана создаётся **вне** транзакции оформления в короткой транзакции под advisory-lock (иначе `ON CONFLICT DO NOTHING` расходует identity и даёт дыры, S2.1).
- Хранимые данные заказа — **снапшот**: название и цена позиции фиксируются на момент оформления, скидка — как применённая акция.

### 6.5. Рост данных и ретенция

`orders`, `order_items`, `order_status_history` растут без ограничения (архивации нет); `outbox` — публикуемые строки не удаляются (очистка не реализована); `processed_events` — аналогично; корзины чистятся по TTL; ключи идемпотентности — по `expires_at`. Политика хранения (партиционирование по дате, архив) — вопрос S11.

---

## 7. Сценарии использования

### UC-ORD-01. Гость оформляет заказ с самовывозом и онлайн-оплатой

1. `POST /carts {restaurantId, guest:true, contact.phone}` → 201.
2. `PUT /carts/{id}/items` → цены и названия из menu, скидки по реплике акций.
3. `PUT /carts/{id}/fulfillment {type: pickup}`.
4. `POST /orders` (`online_card`, `Idempotency-Key`) → 201 `pending_payment`.
5. Оплата в payment (см. документ payment) → `orders.payments.status paid` → заказ `accepted` с `etaReadyAt`.
6. Производство: `cooking → ready`; клиент опрашивает `GET /orders/{id}` / `eta` и получает push (notification).
7. Сотрудник выдаёт заказ: `POST /orders/{id}/issuance` → `closed`.

**Альтернативы:** A1 позиция в стоп-листе → 409 `ITEMS_UNAVAILABLE`, корзина без этой позиции (при наполнении) / без изменений (при оформлении); A2 цена выросла → 409 `PRICE_CHANGED`, клиент подтверждает новой сумме с новым ключом; A3 ресторан закрыт → 409 `RESTAURANT_CLOSED`; A4 menu недоступен → 503, корзина сохранена; A5 банк отказал → `paymentStatus=declined`, заказ остаётся `pending_payment`, можно оплатить заново; A6 не оплатили за 15 минут → `cancelled (payment_timeout)`; A7 тот же запрос повторён → тот же 201 (`Idempotent-Replay`); A8 акция изменилась между просмотром и оформлением → 409 `TOTAL_CHANGED`.

### UC-ORD-02. Заказ с доставкой и оплатой курьеру

Доставка требует координаты и попадания в радиус (`422 ADDRESS_OUT_OF_ZONE` с `hint=pickup`). `courier_card` → заказ `accepted` сразу (`pending` по оплате); курьер ищется параллельно с готовкой; платёж создаёт система (payment), деньги подтверждает шлюз после вручения; `delivered` → `closed`, когда `paymentStatus=paid`.

**E2 «нет курьера».** При `failed/no_courier` карточка заказа сообщает, что доставка сорвалась. Оплаченный готовый заказ можно забрать в ресторане. Для неоплаченного `courier_card` клиент может выбрать самовывоз через `PUT /orders/{orderId}/fulfillment` с `type=pickup`. Номер, состав, сумма и стадия приготовления сохраняются, а `orders.state` публикует новый способ получения и оплаты с увеличенной ревизией. Payment сверяет курьерскую попытку. Если она закрылась без списания, сотрудник принимает оплату на кассе. Если оплата прошла, её засчитывают в тот же заказ. Выдача требует `ready` и `paid`. Срок ожидания выдачи отсчитывается от более позднего из двух моментов — готовности заказа и завершения поиска курьера.

### UC-ORD-03. ETA

`GET /orders/{id}/eta` — оценка по свежим данным производства (`approximate=false`) или типовая (`true`).

### UC-ORD-04. Сотрудник принимает заказ по факсу

Сотрудник создаёт корзину (`guest:true`) и заказ с `channel=staff_fax`, `pos` или `courier_card`, обязательным `contact.phone`; заказ без владельца, `source=fax` в событии, push не отправляется.

### UC-ORD-05. Отмена

Сотрудник: `POST /orders/{id}/cancellation` в `pending_payment`/`accepted`. Оплаченный заказ получает `refundStatus=pending`; payment выполняет возврат и сообщает `refunded|failed` в `orders.payments.status` (`refundStatus` отражается в заказе). Отмена после начала приготовления невозможна (`409 ORDER_STATE_CONFLICT`).

### UC-ORD-06. Поиск заказа на кассе

`GET /orders/search?number=…` → заказ с контактом клиента; чужого ресторана — 404.

### UC-ORD-07. Авария очереди производства (E3)

Пока очередь приостановлена, ожидающий заказ остаётся `accepted`, а метрика `orders_stuck_in_accepted_seconds` растёт. При возобновлении чтения в том же процессе мок продолжает обработку Kafka и дедуплицирует постановки по `orderId`. Восстановление после перезапуска описано в разделе 4.7.

---

## 8. Прочие важные моменты

### 8.1. Метрики

`orders_created_total{payment_method,fulfillment}`, `orders_status_transitions_total{to}`, `orders_upstream_failures_total{upstream}`, `orders_carts_purged_total`, `orders_paid_after_cancel_total`, `orders_promotion_events_total{result}`, `orders_promotion_replica_loads_total{result}`, `orders_production_events_total{event,result}`, `orders_refund_events_total{status}`, `orders_delivery_events_total{result}`, gauges `orders_accepted`, `orders_stuck_in_accepted_seconds` (collector по БД на каждый scrape), метрики outbox, RED. Реестр имеет константную метку `service="orders"`. Алертов и дашбордов нет (S11).

### 8.2. Безопасность и приватность

- Контакты клиента (телефон, e-mail, адрес) видны владельцу и персоналу ресторана; в журналы маскируются (`pkg/logging`).
- В событиях `orders.state` передаются телефон и имя клиента (нужны производству/курьеру); `orders.status` — только `userId`.
- Ограничение: гость идентифицируется знанием UUID — утечка `orderId` раскрывает заказ гостя.

### 8.3. Известные ограничения и долги

1. Нет списка заказов пользователя/ресторана и пагинации; нет повтора заказа.
2. `paymentMethod` фиксируется при оформлении, сменить нельзя.
3. Тип скидки `gift`, баллы, промокоды не поддержаны; кэш скидок — на экземпляр (корзины на разных репликах могут кратко различаться; `expectedTotal` ловит расхождение при оформлении).
4. Отмена клиентом самостоятельно невозможна (только персонал/таймер).
5. Горячая строка `order_counters` сериализует заказы одного ресторана (S11).
6. Нет очистки `outbox`/`processed_events`/истории; нет архивации заказов.
7. Нет отмены/возврата по сигналу производства; нет статуса блюд в API.
8. E1 ETA (устаревшая оценка) покрыта unit-тестами, но не Postman (долг №28).
9. Таймаут/ретраи к menu/restaurant — единые (800 мс, 1 повтор); circuit breaker локален экземпляру.
10. Время в ответах — UTC (`createdAt`); в delivery-API — со смещением сервера (долг №55).

### 8.4. Тестирование

- Unit/интеграционные (реальный Postgres, `kfake`): domain (автомат, скидки с property-тестом 5000 входов, агрегация блюд), service (≈25 сценариев корзины/заказа, `payments_test`, `production_test` — 13, `delivery_test`, `staff_test`, `promotions_test`, `status_owner_test`), httpapi (replay, `KEY_REUSED`, параллельные ключи, владение), clients, config, `outbox_test`.
- Postman: `postman/orders/` — 66 запросов / 130 проверок; `postman/staff/` — 168 / 175; `postman/e2e/` — сквозной M1 (+доставка, акции, push), через gateway с JWT.
- `make contract-check SCENARIO=orders|staff` (в CI), `make loyalty-e2e`, `make notification-e2e`.

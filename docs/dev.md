# Dev-стенд и работа срезами

Железо: MacBook Air M3 / 16 ГБ, Docker Desktop (лимит VM ≈ 10 ГБ / 6 CPU). Единственный локальный Compose-проект называется `food-platform`.

[Схемы локального развёртывания](local-deployment.md) показывают полный Compose-стенд и Kubernetes-срез для проверки периметра.

## Инфраструктура
| Компонент | Образ | Порт на хосте | Память |
|---|---|---|---|
| PostgreSQL 17 (БД и роль на сервис: `auth`, `restaurant`, `menu`, `orders`, `payment`, `loyalty`, `delivery`, `notification`; пароль = имя, **только dev**) | `postgres:17-alpine` | 5432 | ≈150 МБ |
| Kafka 3.9 KRaft, 1 брокер, автосоздание топиков выключено | `apache/kafka:3.9.0` | 29092 (с хоста), `kafka:9092` (внутри) | ≈700 МБ (heap 512m) |
| Redis (с S7) | `redis:7-alpine` | 6379 | ≈20 МБ — `COMPOSE_PROFILES=redis make up` |

`kafka-init` создаёт топики из `deploy/compose/kafka/topics.txt` — файл **генерируется** из AsyncAPI (`make topics`), CI проверяет актуальность.
Для каждого топика есть `<topic>.dlq`.

## Playwright в Docker

Из корня репозитория проверьте локальный Docker-контекст и выполните `make web-e2e-docker web-staff-e2e-docker`. Оба прогона используют MSW и собственный Vite-сервер внутри контейнера. Действующий Compose-стенд может продолжать работу. После завершения Docker удаляет тестовый контейнер, артефакты доступны в `.dev/playwright/`. [Инструкции для фронтенда](../frontend/README.md#проверки).

## Срезы
Срезы и полный стенд используют одни контейнеры, сеть и данные. Перед переключением профиля остановите текущий стенд через `make observe-stop`, поскольку срезы публикуют порты для инструментов на хосте, а полный профиль закрывает прямой доступ к внутренним сервисам. Для сквозной приёмки используйте полный профиль.

`make up SLICE="a b"` добавляет `deploy/compose/services/<a>.yml` и `<b>.yml`. Файл среза создаёт `make new-service`.
Срез сокращает расход ресурсов для узких проверок.

Быстрый цикл активного сервиса — `go run` на хосте при поднятой инфраструктуре:
```bash
make up
DATABASE_URL='postgres://orders:orders@localhost:5432/orders?sslmode=disable' KAFKA_BROKERS=localhost:29092 \
  go run ./services/orders/cmd/orders-service
```
`go run` с `--migrate-only` применяет миграции и выходит (в k8s это pre-upgrade Job).

## Локальный стенд с Grafana и Prometheus

На Mac с Apple Silicon запустите Docker Desktop с Compose 2.24.4 или новее и выполните из корня проекта:

```bash
make observe-up
```

Команда собирает оба веб-клиента и сервисы, ждёт готовности инфраструктуры и проверяет доступность gateway через оба клиента, а также загрузку дашборда. Для auth она создаёт локальные JWT-ключи через `make keys SERVICE=auth` или использует уже созданные. Перед сборкой укажите `VITE_YANDEX_TILES_API_KEY` в корневом `.env`. Если ключ ограничен по HTTP Referer, укажите хост выбранного origin `127.0.0.1` без порта. Ключ встраивается в сборку клиента и виден браузеру. [Карты в клиентах](../frontend/README.md#яндекс-карты) · [Настройка ограничений ключа](https://yandex.ru/maps-api/docs/tiles-api/limit.html).

PostgreSQL, Kafka, Prometheus и Grafana используют тома проекта `food-platform`. Мок кухни сохраняет очередь в `.dev/food-platform/production/state.json`. Для повторного запуска используйте `make observe-stop` и `make observe-up` с теми же портами. `make observe-check` сохраняет HTTP-статусы и состояние контейнеров в `.dev/food-platform/observe-check.log`. `make down` удаляет контейнеры и сеть с сохранением томов.

Для обычных FP-задач используйте существующий Compose-проект. Нагрузочные испытания и управляемые отказы проводите в отдельных проектах с собственными томами и портами. [FP-12](fp12-load-test.md) · [FP-13](fp13-recovery-test.md) Команды Make задают его имя явно, поэтому каталог worktree и `COMPOSE_PROJECT_NAME` его не меняют. Для другого checkout передайте абсолютные `FP_RUNTIME_DIR` и `FP_AUTH_KEYS_DIR` общего стенда. Используйте один checkout за раз, чтобы параллельные команды не пересоздавали контейнеры с разными образами или bind-монтированиями. При конфликте порта задайте `OBSERVE_*_PORT` и сохраните то же значение для повторных запусков и проверок.

| Интерфейс | Адрес |
|---|---|
| Клиент покупателя | [127.0.0.1:3080](http://127.0.0.1:3080/) |
| Клиент персонала | [127.0.0.1:3081](http://127.0.0.1:3081/) |
| Grafana — сервисы, HTTP и ресурсы | [127.0.0.1:3030](http://127.0.0.1:3030/d/food-platform-services) |
| Grafana — HTTP и ресурсы выбранного сервиса | [127.0.0.1:3030](http://127.0.0.1:3030/d/food-platform-service) |
| Grafana — заказы и производство | [127.0.0.1:3030](http://127.0.0.1:3030/d/food-platform-orders) |
| Grafana — оплата, события и интеграции | [127.0.0.1:3030](http://127.0.0.1:3030/d/food-platform-integrations) |
| Prometheus — цели сбора | [127.0.0.1:9190](http://127.0.0.1:9190/targets) |
| Prometheus — локальные предупреждения | [127.0.0.1:9190](http://127.0.0.1:9190/alerts) |
| Мок PSP — ссылка оплаты и тестовый просмотр операций | [127.0.0.1:9191](http://127.0.0.1:9191/_inspect/payments) |

Все опубликованные порты слушают только `127.0.0.1`. Оба фронтенда работают в режиме `real` через gateway. Клиент покупателя остаётся на карточке заказа и опрашивает статус оплаты. Ссылка `/pay/{id}` у серверного мока PSP возвращает JSON операции. Оплата подтверждается вебхуком. Для тестов PSP доступны `/_inspect/payments` и `/_admin/gateway/*` на том же loopback-порту. Управление кухней, POS, курьером и push доступно в сети `food-platform_default` по имени `mock-externals` на портах 9092–9095 соответственно. Из Newman на хосте направляйте запросы к публичному API через `http://127.0.0.1:${OBSERVE_WEB_PORT:-3080}/api`. Коллекции, которым нужны внутренние адреса моков, запускайте из того же тестового контура Compose.

Grafana открывает дашборды без входа с ролью `Viewer`. Prometheus опрашивает `/metrics` девяти сервисов каждые пять секунд. Ряды счётчиков с метками, включая переходы заказов и события производства, появляются после первого события с соответствующим набором меток. Накопительные счётчики сбрасываются при перезапуске процесса.

Порядок приёмки стенда

1. Выполните `make observe-ps`. Ожидается один контейнер на компонент, 17 работающих контейнеров и завершившийся с кодом 0 `kafka-init`. Проверьте запуск обоих клиентов, отчёт `make observe-check`, дашборды Grafana и девять целей `UP` на странице Prometheus. В PostgreSQL должны быть восемь баз сервисов, в Kafka — все 16 топиков из `deploy/compose/kafka/topics.txt`.
2. Оформите гостевой самовывоз с онлайн-оплатой на круглосуточной демоточке «Невский». Проверьте, что `paymentUrl` указывает на выбранный локальный порт PSP, `GET` по ссылке возвращает операцию, а заказ получает статусы `paid` и `ready`. В `/_inspect/payments` должна быть одна платёжная операция для этого заказа. Доступ к управлению кухней можно проверить командой из сети проекта.

   ```bash
   docker exec "food-platform-web-app-1" \
     curl -fsS -X POST 'http://mock-externals:9092/_admin/production/mode?queue=on'
   ```

3. Выполните `make observe-stop`, затем `make observe-up observe-check` с теми же переменными. В той же сессии покупателя откройте заказ и подтвердите сохранение статусов заказа и платежа. Проверьте, что `/_inspect/production` на порту 9092 внутри проекта по-прежнему возвращает готовое блюдо этого заказа.

Чтобы раскрыть технические показатели одного сервиса, нажмите на его имя в панели «Сбор метрик по сервисам» или используйте список «Сервис» в детализации. RPS, ошибки и время ответа учитывают HTTP-запросы к приложению за последние пять минут. Детализация показывает среднее время ответа, p50, p95 и p99, нагрузку на процесс, работу Go и состояние сбора метрик.

Prometheus показывает в `/alerts` предупреждения о недоступном scrape, неизвестном платеже, долгом `accepted` и задержке outbox. Состояния `pending` и `firing` видны локально. [Правила и повтор проверки FP-11](fp11-observability.md#предупреждения)

Пороги на графиках ожидания кухни, неизвестной оплаты и outbox соответствуют [регламенту восстановления учебного стенда](recovery-runbook.md). Время ожидания в outbox характеризует очередь публикации сервиса. Для лага потребителей Kafka и записей в DLQ нужен отдельный сбор метрик брокера.

### Перенос старого локального стенда

Перед первым пересозданием брокера из прежней конфигурации остановите записи в старый стенд. Проверьте фактический `log.dirs` Kafka. У прежних контейнеров данные могли остаться в `/tmp/kafka-logs` в слое контейнера, а том `kafkadata` мог быть пуст. Сделайте проверяемые архивы PostgreSQL, журнала Kafka вместе с метаданными KRaft, снимка кухни и томов мониторинга. Переносите журнал Kafka в том основного проекта только для того же кластера. Проверьте `meta.properties`, топики и сохранённые смещения до удаления контейнера-источника. Данные разных FP-прогонов архивируйте по проектам.

В рамках задачи №6 проекты `food-platform-fp01`, `food-platform-fp08` и `food-platform-observe` выведены из эксплуатации. Сохранены их именованные тома и архивы данных. Отдельно удалены оставшиеся контейнеры Playwright и Newman FP-08 без Compose-меток. При ревизии сверяйте и список Compose-проектов, и полный список контейнеров. Результаты одноразовых прогонов сохраняйте в bind-монтировании и запускайте контейнеры с `--rm`.

## Тесты
- `make test` — быстрые; интеграционные пропускаются без `TEST_DATABASE_URL`.
- `make test-int` — с Postgres из `make up` (временные БД `test_xxxxxxxx` создаются и удаляются автоматически).
- Kafka в тестах — in-memory брокер `kfake` (без Docker); с настоящим брокером — в Postman/e2e-срезах.

## Что нельзя
- Коммитить `.env`, `*.pem`, пароли и токены. Новые ключи — только через `make keys`. gitleaks в CI.
- Менять настройки Docker Desktop (кроме лимитов ресурсов).

## Каталог (S1): restaurant + menu
```bash
make up SLICE="restaurant menu"
make newman SERVICE=restaurant
make newman SERVICE=menu
make newman SERVICE=catalog
make contract-check
```
`SEED_ON_START=true` в срезе загружает демо-рестораны и меню (идемпотентно). `make contract-check` валидирует живые
ответы обоих сервисов против `contracts/openapi/*.yaml`.

Без Docker (так же работает CI-job `contract-check`): `make contract-check-ci` — сам собирает restaurant, menu и orders, создаёт БД в локальном Postgres (`DB_ADMIN_URL`, по умолчанию `postgres://postgres:postgres@localhost:5432/postgres`), запускает сервисы и прогоняет сценарии `catalog` и `orders`; нужен `psql` и `make py-deps`.

## Ядро заказа (S2): orders
```bash
make up SLICE="restaurant menu orders"
make newman SERVICE=orders
make contract-check SCENARIO=orders
```
`orders` вызывает `menu` (`validateMenuItems`) и `restaurant` по HTTP (`MENU_URL`, `RESTAURANT_URL`; в срезе — имена сервисов compose),
события `orders.state` / `orders.status` уходят в Kafka через outbox. Сценарий Postman идёт по ресторану №4 (Невский, 24/7), поэтому
не зависит от времени суток. Событие в Kafka (нужен срез с Kafka):
```bash
docker compose --project-directory . -p food-platform -f deploy/compose/infra.yml exec kafka /opt/kafka/bin/kafka-console-consumer.sh --bootstrap-server kafka:9092 --topic orders.state --from-beginning --property print.key=true --property print.headers=true --timeout-ms 5000
```

## Деньги (S3): payment
```bash
make up SLICE="restaurant menu orders payment mock-externals"
make newman SERVICE=payment
make contract-check SCENARIO=payment
```
`payment` получает заказы из Kafka (`orders.state`) и ходит в платёжный шлюз `GATEWAY_URL` — в срезе это `mock-externals` (:9091, модуль `payment`),
который по умолчанию подтверждает оплату вебхуком через `MOCK_DELAY` (2 с). Сценарии Postman «отказ», «таймаут → unknown», «потерянный вебхук» сами
переключают режимы мока через `/_admin/gateway/*` и возвращают их обратно. Коллекцию можно гонять повторно без пересоздания среза.
Ручная проверка двойного списания: `curl localhost:9091/_inspect/payments` — на заказ ровно одна операция шлюза.

## Производство и сквозной MVP (S4)
```bash
make up SLICE="restaurant menu orders payment mock-externals"
make newman SERVICE=e2e
```
`mock-externals` (по умолчанию `MOCKS=ping,payment,pos,production,courier`) содержит модуль `production` (:9092): читает `orders.state` (берёт заказ в работу, только если
`paymentStatus=paid` или оплата не предоплатная — ADR-10), публикует `orders.dish.status` (`queued → cooking → ready`) и `production.lead.time`.
Тайминги — `MOCK_PRODUCTION_QUEUE_DELAY` (2s), `MOCK_PRODUCTION_COOK_TIME` (3s) или на лету: `POST :9092/_admin/production/timing?queue=1s&cook=2s`.
Для проверки восстановления при локальном запуске `mock-externals` задайте `MOCK_PRODUCTION_STATE_FILE` как путь к файлу в существующем доступном для записи каталоге. При перезапуске используйте тот же файл с тем же Kafka-стендом. Файл принадлежит одному экземпляру мока. `POST /_admin/production/reset` очищает сохранённую очередь и оставляет текущую позицию группы Kafka. По умолчанию Compose запускает мок с очередью в памяти.
Управление сценариями: `POST /_admin/production/mode?queue=off|on` («авария очереди», E3: заказы остаются `accepted`, растёт метрика
`orders_stuck_in_accepted_seconds`), `POST /_admin/production/leadtime?restaurantId=<id>&minutes=<n>` (зафиксировать время приготовления ресторана),
`POST /_admin/production/reset`, `GET /_inspect/production`. Коллекция `postman/e2e/` сама задаёт тайминги и возвращает настройки в конце.
Заказы без `production` в срезе остаются в `accepted`: orders честно показывает типовой ETA (`approximate=true`).

## Доставка курьером и оплата курьеру (S7)
```bash
COMPOSE_PROFILES=redis REDIS_ADDR=redis:6379 make up SLICE="restaurant menu orders payment delivery mock-externals"
make newman SERVICE=delivery        # delivery напрямую: probes, 404, подпись вебхуков
make newman SERVICE=e2e             # разделы 8–10: онлайн-оплата → курьер → координаты → delivered; оплата курьеру; E2
make contract-check SCENARIO=delivery
```
- `delivery-service` берёт заказ с доставкой из `orders.state`, когда он оплачен или оплата не предоплатная (ADR-10); курьер ищется параллельно с приготовлением.
  Координаты курьера пишутся в Redis (`REDIS_ADDR`, TTL `LOCATION_TTL`=60 с); без `REDIS_ADDR` — в память процесса (только dev).
- `mock-externals` получает модуль `courier` (:9094): `assigned → picked_up → en_route → delivered` вебхуками с HMAC, координаты идут по прямой от ресторана к адресу.
  Сценарии: `POST :9094/_admin/courier/mode?couriers=off|on&create=ok|timeout|error|reject&status=ok|error&webhooks=on|off`,
  `POST :9094/_admin/courier/next?outcome=delivered|undelivered|refused_to_pay|nocourier`, `POST :9094/_admin/courier/advance?id=<id>&status=<status>`,
  `POST :9094/_admin/courier/redeliver?id=<id>`, `POST :9094/_admin/courier/reset`, `GET :9094/_inspect/courier`. Шаги растягиваются `MOCK_DELAY`.
- Оплата курьеру (`paymentMethod=courier_card`): платёж заводит payment-service по `orders.state`, ссылка уходит событием `orders.payments.link`,
  delivery передаёт её курьерской системе. Перед вручением мок курьера вызывает `POST :9091/_admin/gateway/pay?id=` и публикует
  `delivered` только после ответа `paid`. Для ссылки и временного сбоя PSP действует предел ожидания `MOCK_COURIER_PAYMENT_WAIT` (10 с).
  `refused_to_pay` фиксирует отказ клиента без вызова оплаты. При отказе PSP или истечении ожидания результат также `failed/undelivered`.
  Денежное событие приходит в payment от PSP. Срок жизни ссылки — `COURIER_PAYMENT_TTL` (4 ч).
- Зона доставки (долг 10): адрес без координат — `422 ADDRESS_LOCATION_REQUIRED`, вне радиуса ресторана — `422 ADDRESS_OUT_OF_ZONE` (`distanceMeters`, `radiusMeters`, `hint=pickup`).
  Проверка выполняется при `setCartFulfillment` и повторно при `createOrder`; если restaurant-service недоступен, заказ не оформляется (fail-closed).
- E2 «нет курьера»: за `SEARCH_TIMEOUT` (10 мин) доставка → `failed/no_courier`, `hint=pickup`; заказ остаётся `ready`, сотрудник выдаёт его `POST /orders/{id}/issuance`.
  Если его не забрали — janitor переводит в `not_received` (`pickup_timeout`) по `GREATEST(ready_at, delivery_updated_at)`.
- ETA: `etaAt` доставки от курьерской системы используется, пока свежий (`DELIVERY_ETA_TTL`=30 мин) и не раньше готовности; иначе — типичное время.

Сквозной сценарий через gateway с JWT (долг 40): стенд с `AUTH_MODE=jwks` и `auth gateway` в срезе, затем
```bash
AUTH_MODE=jwks make up SLICE="auth gateway restaurant menu orders payment delivery mock-externals"
make newman-e2e-gateway
```
Коллекция та же, окружение `postman/e2e/gateway.postman_environment.json` (клиентские вызовы идут на `:8080`; `/metrics` и probes — напрямую, gateway их не публикует),
токен сотрудника подставляет Makefile. Вебхуки курьерской системы идут мимо gateway (ingress, подпись `X-Signature`).

## Акции и скидки (S8)
```bash
make up SLICE="restaurant menu orders loyalty"
make newman SERVICE=loyalty         # loyalty напрямую: права, идемпотентность, конфликты E2, жизненный цикл, история
make newman SERVICE=e2e             # раздел 12: акция → promotions.discount → скидка в корзине и заказе (нужны Kafka и loyalty)
make loyalty-e2e                    # то же без Docker: реальные бинарники + in-memory Kafka (tools/kfake-broker)
```
- `make loyalty-e2e` сам проверяет, что порты 8082/8083/8084/8086/19092 свободны, и при конфликте завершается с кодом 2 и списком занятых портов (compose-срез сначала остановить: `make down SLICE=…`).
- Права на акции проверяет сам `loyalty-service` через `auth /auth/authorize` (`action=promotion.manage`, `AUTH_URL`); в `AUTH_MODE=dev` — локальные правила, зеркало политики auth
  (тест-таблица совпадает с auth). Владелец франшизы создаёт и ведёт только локальные акции своих ресторанов, HQ — любые; национальные акции — только HQ.
- Жизненный цикл: `draft → active → completed`; `scheduled` и `expired` выводятся из окна `startsAt/endsAt`. Две акции одного охвата и приоритета с пересечением по времени и позициям
  не могут быть активны вместе: `409 PROMOTION_CONFLICT` + `conflictingPromotionIds` (E2). Активации сериализуются advisory-lock'ом.
- Каждое изменение пишет полный снимок в `promotions.discount` (compact, ключ `promotionId`, `version`) через outbox; orders держит реплику (`promotions_replica`) и читает топик с начала,
  поэтому новая БД orders восстанавливает акции из компактного топика. Старая версия снимка игнорируется, битый снимок идёт в retry → `promotions.discount.dlq`.
- Расчёт в orders (`domain.Calculate`): проценты в сотых долях процента (1500 = 15 %), банковское округление один раз на акцию, фикс. скидка не больше суммы, итог не отрицательный,
  распределение по позициям без потери копеек. Кэш реплики — `PROMOTION_CACHE_TTL` (по умолчанию 2 с, `0s` — без кэша); при недоступной реплике берётся последний снимок.
- `createOrder` принимает необязательный `expectedTotal`: итог изменился (появилась/закончилась акция) → `409 TOTAL_CHANGED`, клиент перечитывает корзину. Скидка фиксируется в заказе
  (`appliedPromotions`) и не меняется при завершении акции.

## Push-уведомления (S9)
```bash
make up SLICE="restaurant menu orders notification mock-externals"
make newman SERVICE=notification    # токены устройств напрямую (AUTH_MODE=dev): изоляция пользователей, язык, валидация
make newman SERVICE=e2e             # раздел 13: заказ → orders.status → push на мок FCM, недействительный токен, отмена, гость без push
make notification-e2e               # то же без Docker: реальные бинарники + in-memory Kafka (tools/kfake-broker)
```
- `make notification-e2e` проверяет, что порты 8082/8083/8084/8088/9095/19092 свободны (код 2 и список занятых при конфликте).
- Провайдеры APNs/FCM/HMS — один мок на `:9095` (модуль `push` в mock-externals, `MOCKS=…,push`): принятые уведомления — `GET :9095/_inspect/pushes?orderId=…`, счётчики — `/_inspect/push`.
  Режимы: `POST /_admin/push/mode`, исход следующего запроса — `POST /_admin/push/next?outcome=ok|error|invalid`, сброс — `POST /_admin/push/reset`.
  Токен, содержащий `invalid`, получает «устройство не зарегистрировано», `reject` — постоянный отказ, `flaky` — первый запрос 503.
- Пауза повтора в compose-срезе сокращена до 1 с (`NOTIFICATION_SEND_BACKOFF`); в проде по умолчанию 2 с … 5 мин, 6 попыток.
- Через gateway для папки 13 нужны токены `customerToken`, `customer2Token`, `staffToken` (`--env-var`); push-токены регистрирует только зарегистрированный пользователь.

## Сценарии персонала (S6): касса, факс, выдача, отмена и возврат
```bash
make up SLICE="restaurant menu orders payment mock-externals"
make newman SERVICE=staff
make contract-check SCENARIO=staff
```
Роли персонала в dev-режиме задаются заголовками: `X-User-Id`, `X-User-Roles: STAFF|FRANCHISE_OWNER|HQ_STAFF`, `X-Restaurant-Ids` (HQ видит все рестораны). Матрица прав одинакова
везде: гость `401`, клиент `403`, сотрудник другого ресторана `404` (существование заказа не раскрывается).
`mock-externals` получает модуль `pos` (:9093): касса с фискальными данными (чек, ФН, ФД) в статусе и вебхуке, возвраты — как у шлюза.
Управление: `POST :9093/_admin/pos/mode?refund=error|reject|timeout|ok`, `GET :9093/_inspect/pos`; у шлюза то же: `POST :9091/_admin/gateway/mode?refund=…`.
Коллекция `staff` сама выключает очередь производства (отмена возможна только до приготовления), снимает задержку итога мока и возвращает всё в конце.
Автоматический `not_received` (готовый заказ на самовывоз не забрали) проверяется отдельно — таймер по умолчанию 2 часа:
```bash
NOT_RECEIVED_AFTER=10s JANITOR_INTERVAL=2s make up SLICE="restaurant menu orders payment mock-externals"
make newman-staff-timeout
```
Возврат вручную: `curl -XPOST localhost:9091/_admin/gateway/mode?refund=error`, отменить оплаченный заказ (`POST /orders/{id}/cancellation`) — возврат остаётся `pending` и
повторяется с нарастающей паузой; `…?refund=ok` — возврат проходит ровно один раз (ключ идемпотентности = `paymentId`).

## Периметр (S5): auth + gateway
```bash
make keys SERVICE=auth
AUTH_MODE=jwks make up SLICE="auth restaurant menu orders payment mock-externals gateway"
make newman SERVICE=gateway     # через http://localhost:8080
```
`AUTH_MODE=jwks` заставляет сервисы среза проверять JWT сами (локально по JWKS auth); без переменной они остаются в dev-режиме
(личность из заголовков `X-User-*`) — так работают остальные срезы и их Postman-коллекции. За gateway личность берётся **только** из токена.
Входы: клиент `+79990000000 / 123456`, персонал ресторана №4 `+79993333333 / staff123` (остальные — в `services/auth/README.md`).

Без Docker (CI и песочница): `make perimeter-check` (= `tools/perimeter/ci.sh`) собирает auth, restaurant, menu, orders, payment и gateway,
поднимает их на Postgres :5432 и прогоняет contract-check (`auth`, `gateway`), newman (`auth`, `gateway`) и сценарии, которые Postman не умеет:
блокировка пользователя после выдачи токена и отказ auth (fail-closed только на sensitive-маршрутах). `HOLD=1` оставляет стенд поднятым.
`make check-routes` сверяет таблицу маршрутов gateway с `x-routes` и контрактами сервисов.

В Kubernetes Ingress направляет `/` в `gateway`, префикс `/webhooks/payments` в `payment`, точный путь
`/webhooks/delivery/status` в `delivery`. Оба сервиса проверяют подпись вебхука. Ingress ограничивает частоту запросов и размер тела.
`/metrics` gateway — на отдельном порту `9100` (в чарте `metrics.port`), через ingress недоступен. `TRUSTED_PROXY_CIDRS` в `deploy/values/gateway.yaml`
нужно привести к CIDR вашего ingress-контроллера.

## Smoke периметра в k8s (долг 37)
```bash
make k8s-smoke-perimeter          # создать или обновить стенд, затем запустить Newman и smoke (~10 мин в первый раз)
make k8s-smoke-perimeter-checks   # повторить только проверки на поднятом стенде
make k8s-smoke-perimeter FRESH=1  # пересоздать namespace и удалить его тестовые данные
make k8s-clean                    # удалить namespace и его данные (ingress-nginx остаётся)
```
Нужны Docker Desktop с включённым Kubernetes (или kind: `KIND_CLUSTER=kind`), `kubectl`, `helm`, `python3`, `curl`, newman/npx. Скрипт отказывается
работать с нелокальным kube-context (обход: `SMOKE_ANY_CONTEXT=1`). В namespace `food` поднимаются PostgreSQL с отдельными БД и ролями для
`auth`, `restaurant`, `menu`, `orders`, `payment`, `loyalty`, `delivery` и `notification`, Kafka (KRaft) с топиками из `topics.txt`, Redis,
`gateway`, восемь прикладных сервисов и `mock-externals`. У каждого Deployment одна реплика. В `ingress-nginx` работает
контроллер `INGRESS_NGINX_VERSION` (по умолчанию `controller-v1.15.1`; проект ingress-nginx официально свёрнут, но манифест установим; для прода стоит заранее выбрать
замену: Gateway API или другой контроллер). Хост ingress — `INGRESS_HOST` (по умолчанию `localhost`, чтобы не править `/etc/hosts`).

### Веб-клиенты через Kubernetes

`make k8s-smoke-perimeter` собирает оба фронтенда в режиме `real`, разворачивает их рядом с gateway и ждёт готовности Deployment. Для оплаты через внутренний учебный PSP клиент покупателя остаётся на странице заказа и обновляет её после вебхука.

| Назначение | Kubernetes через ingress-nginx | Compose через `make observe-up` |
| --- | --- | --- |
| Клиент покупателя | `http://food.localhost:80` | `http://127.0.0.1:3080` |
| Клиент персонала | `http://staff.food.localhost:80` | `http://127.0.0.1:3081` |
| API и вебхуки для внешнего отправителя | `http://localhost:80` | см. [схему Compose](local-deployment.md#local-compose) |

Оба веб-адреса используют один порт Ingress. Запросы к `/api/<путь>` на каждом из них идут в `gateway:80` с удалённым префиксом `/api`. Остальные пути идут в Service соответствующего веб-клиента на порту 80, далее в nginx на 3000. Nginx отдаёт `index.html` при прямом открытии маршрута SPA. Проба `/readyz` проверяет наличие `index.html`, а `/healthz` отвечает при работающем nginx.

Хосты веб-клиентов можно задать через `BUYER_HOST` и `STAFF_HOST`. Они должны отличаться друг от друга и от `INGRESS_HOST`. Для установки и повторной проверки используйте одинаковые значения. Если Ingress доступен на другом порту или с другими именами, задайте полные браузерные адреса через `K8S_BUYER_URL` и `K8S_STAFF_URL` при запуске Playwright. Для браузерных операций с заказом используйте `*.localhost` по HTTP либо HTTPS для других имён. Браузер должен разрешать выбранные адреса.

После развёртывания запустите браузерный сценарий с Chromium. Если проверка периметра только что исчерпала лимит входа, дайте ему восстановиться перед запуском.

```bash
make web-install
(cd frontend && npx playwright install chromium)
make k8s-smoke-web
```

Сценарий использует публичные учётные записи учебного стенда и создаёт тестовый заказ на самовывоз с оплатой на кассе в ресторане №4. Сотрудник находит этот заказ по номеру и повторно открывает карточку после перезагрузки страницы. Регрессионные mock-наборы покупателя и персонала запускаются отдельно через `make web-e2e-docker web-staff-e2e-docker`.

### Сервисы и проверки периметра

По умолчанию namespace сохраняется. Обновление досоздаёт отсутствующие БД и роли в действующем PostgreSQL перед запуском Helm Jobs.
Данные PostgreSQL и Kafka хранятся на `emptyDir` и живут до замены соответствующего pod. Приложения получают строки подключения из dev Secrets
через `make k8s-dev-secrets`. PostgreSQL и Redis доступны внутри кластера. Delivery хранит координаты через `redis:6379`.

Курьерский и push-моки слушают внутренние Service-порты `mock-externals:9094` и `mock-externals:9095` по HTTP.
Курьерский мок отправляет подписанный POST на `http://delivery/webhooks/delivery/status`. PSP и POS отправляют подписанные POST
на `http://payment/webhooks/payments/gateway` и `http://payment/webhooks/payments/pos`. Внешний отправитель использует те же пути
на `INGRESS_URL` с заголовком `Host: INGRESS_HOST`. Порты и маршруты показаны на [локальной схеме](local-deployment.md#local-kubernetes).

Smoke создаёт онлайн-заказ с доставкой из круглосуточного ресторана №4 под демонстрационной учётной записью. Он проверяет,
что оба мока получили HTTP 200 на исходящие вебхуки, заказ оплачен и доставлен, а FCM-мок получил уведомление по этому заказу.
Затем smoke повторяет оба подписанных события через Ingress с теми же идентификаторами и удаляет зарегистрированный для проверки push-токен.
Более широкие сценарии акций и уведомлений доступны в [loyalty-e2e](../tools/loyalty-e2e/ci.sh)
и [notification-e2e](../tools/notification-e2e/ci.sh), которые используют отдельные тестовые БД.

Что проверяется (`tools/k8s-smoke/checks.py`):

| Проверка | Как |
|---|---|
| основной API и вебхуки: `/` → gateway, `/webhooks/payments` → payment, `/webhooks/delivery/status` → delivery; Service — ClusterIP; Ingress смотрит на порт `http` | kubectl |
| оба фронтенда: отдельные hosts и ClusterIP, глубокая ссылка SPA, `/api/restaurants` и закрытый через gateway внутренний маршрут auth | kubectl + HTTP |
| `loyalty`, `delivery`, `notification`, Redis и веб-клиенты имеют по одной готовой реплике, обе пробы и внутренние порты; pod не перезапускаются в ходе smoke | kubectl |
| `mock-externals` сопоставляет порты Service и pod `9090–9095`; курьер и push доступны по внутреннему DNS | kubectl + HTTP |
| `GET /promotions` доходит до loyalty; `delivery_redis_up` равен 1 | HTTP через ingress и внутренний Service delivery |
| `/metrics` (и `//metrics`, `/%6detrics`, `/webhooks/payments/metrics`) через ingress не отдаётся; `metrics` — отдельный порт Service | HTTP + kubectl |
| `/auth/introspect`, `/auth/authorize` через gateway — 404 | HTTP |
| вебхуки идут мимо gateway: без подписи — 401 `INVALID_SIGNATURE` от payment, с верной подписью и неизвестным платежом — 400, просроченная/чужая — 401 | HMAC-подписанные запросы |
| курьерский вебхук без подписи и с неверной подписью → 401 `INVALID_SIGNATURE`; соседний путь → 404 `ROUTE_NOT_FOUND` | HTTP |
| онлайн-оплата и доставка закрыты, PSP и курьер получили HTTP 200, подписанные повторы через Ingress приняты, push дошёл до FCM-мока | HTTP через Ingress + проверка моков по Service DNS |
| тело вебхука 100 КБ — 413 на ingress (`proxy-body-size: 64k`) | HTTP |
| `TRUSTED_PROXY_CIDRS` gateway покрывает IP pod'а controller | kubectl |
| лимит частоты вебхуков на ingress (503) срабатывает, но не отсекает всё | 600 параллельных запросов |
| лимит gateway по **реальному** IP: всплеск → 429 + `Retry-After`; подделка и ротация `X-Forwarded-For` его не обходят | 600/300/200 запросов |
| лимит логина (30/мин) → 429; **другой** реальный клиент (pod `curlimages/curl` в кластере) этим лимитом не затронут | 60 неверных логинов + pod |
| newman `gateway`, папки 0, 1, 2, 4 — через ingress | newman |

Папки 3 и 5 коллекции `gateway` в этот прогон не входят: они рассчитаны на прямой доступ к gateway (подделка `X-Forwarded-For`, вебхук «через gateway»),
за настоящим ingress ведут себя иначе — их роль выполняют проверки выше. Лимит логина на стенде поднят до 30/30 (newman входит с одного IP).

**`TRUSTED_PROXY_CIDRS`.** Smoke подставляет `/32` текущего pod'а controller (`--set-string env.TRUSTED_PROXY_CIDRS=<ip>/32`): IP pod'а меняется
при его перезапуске, поэтому в values лежит подсеть pod'ов (`10.0.0.0/8` — заглушка). В реальном окружении возьмите подсеть pod'ов, откуда ходит controller
(`kubectl get nodes -o jsonpath='{.items[*].spec.podCIDR}'`; в Docker Desktop поле пустое, pod'ы там из `10.1.0.0/16`) или, лучше, выделите controller'у отдельный namespace/подсеть и доверяйте только ей.

Отладка без кластера (эмулируется nginx перед `make perimeter-check` с `HOLD=1`): `checks.py --no-kubectl --source 127.0.0.2 --alt-source 127.0.0.3 --ingress-url http://127.0.0.1:<порт>`;
gateway при этом запускают с `TRUSTED_PROXY_CIDRS=127.0.0.1/32`.

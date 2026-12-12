# FP-14. Границы, взаимодействия и данные одного заказа

> Исторический отчёт по прежней реализации. Текущий периметр описан в [ADR #98](adr-098-http-perimeter.md).

Материал для защиты по исходникам, контрактам и конфигурации `d69392c8037e3149b34fa684e9dd7d3262b213bb`. Основной пример — самовывоз с предоплатой `online_card`. Варианты — факс с оплатой на кассе и доставка. FP-10 и FP-13 содержат наблюдения прежних прогонов с моками. Для результатов каждого прогона действуют условия и версии из его отчёта. [Критерии FP-14](defense-roadmap.md#fp-14), [приёмка FP-10](fp10-scenario-acceptance.md#прогон-10-декабря-2026-года), [восстановление FP-13](fp13-recovery-test.md#бизнес-восстановление).

## Один заказ от запроса до выдачи

Маршруты ниже указаны по OpenAPI, без префикса веб-клиента `/api`. Для защиты сопоставляйте записи по `orderId`. У оплаты свой `paymentId`, у каждого сообщения свой `event-id`. [OpenAPI orders](../contracts/openapi/orders.yaml), [OpenAPI payment](../contracts/openapi/payment.yaml), [AsyncAPI](../contracts/asyncapi/kafka-events.yaml).

```mermaid
sequenceDiagram
    participant C as Покупатель
    participant G as Gateway
    participant O as Orders
    participant M as Restaurant и Menu
    participant K as Kafka
    participant P as Payment
    participant X as PSP
    participant F as Кухня
    participant S as Сотрудник
    C->>G: POST /orders с Idempotency-Key
    G->>O: Оформить корзину
    O->>M: HTTP: расписание, зона, состав и цены
    M-->>O: Данные для проверки
    Note over O: Локальный commit: заказ, строки, корзина, outbox, ответ повтора
    O-->>G: 201 pending_payment
    G-->>C: 201 и orderId
    Note over C,O: Повтор с тем же ключом и телом возвращает исходный orderId
    O->>K: orders.state rev. 1 и orders.status отдельными событиями
    K->>P: Проекция заказа
    K->>F: Снимок ещё без допуска
    C->>G: POST /orders/{orderId}/payments
    G->>P: Создать попытку
    P->>X: Создать операцию с ключом paymentId
    X-->>P: Вебхук или результат сверки
    P->>K: orders.payments.status paid
    K->>O: Применить оплату
    O->>K: orders.status accepted + orders.state paid
    K->>F: Допуск по оплаченному снимку
    F->>K: orders.dish.status
    K->>O: Снимок блюд, cooking и ready
    S->>G: POST /orders/{orderId}/issuance
    G->>O: Выдать самовывоз
    O-->>G: closed после handed_over
    G-->>S: closed
```

1. **Оформление.** К моменту `POST /orders` корзина содержит позиции и способ получения. Orders по HTTP заново проверяет ресторан и меню, затем вычисляет скидку из локальной проекции акций. В транзакции блокирует корзину, сверяет её ревизию, присваивает номер, сохраняет снимок заказа и строк, закрывает корзину, записывает начальные `orders.state` и `orders.status` в outbox и завершает запись идемпотентности. При недоступности menu возвращает `503 MENU_UNAVAILABLE`, корзина остаётся открытой. Между чтением menu/restaurant и commit возможны изменения у владельцев этих данных. Ревизия защищает от параллельного изменения самой корзины. [CreateOrder](../services/orders/internal/service/order.go), [завершение HTTP-ключа](../services/orders/internal/httpapi/api.go), [история отказа menu в FP-13](fp13-recovery-test.md#бизнес-восстановление).
2. **Оплата.** Payment строит `payment_orders` из `orders.state` и хранит статусы отдельно в `order_statuses`. Если запрос пришёл раньше проекции, payment ограниченно ждёт её появления. Создание попытки и запись статуса в outbox идут в локальной транзакции. Вызов PSP происходит после commit, с ключом `paymentId`. Подписанный вебхук либо сверка меняет денежный статус и ставит `orders.payments.status` в outbox. Ответ о создании попытки ещё не подтверждает деньги. Orders после `paid` фиксирует проекцию оплаты, `accepted` и новые события в одной транзакции обработчика. [Инициация](../services/payment/internal/service/initiate.go), [приём событий](../services/payment/internal/service/consumer.go), [применение результата](../services/payment/internal/service/apply.go), [обработка в orders](../services/orders/internal/service/payments.go).
3. **Кухня.** Мок производства получает `orders.state`. Первый снимок онлайн-заказа сохраняет ревизию без запуска приготовления. Снимок с `paid` допускает заказ один раз по `orderId`. Кухня публикует снимки блюд в `orders.dish.status`. Orders выводит готовность из полного состава заказа. Если первый применимый снимок уже готов, обработчик проводит оба перехода `accepted → cooking → ready` в одной транзакции. При паузе кухни заказ остаётся `accepted`, хотя платёж уже подтверждён. Для зарегистрированного покупателя notification независимо читает `orders.status` и планирует push на зарегистрированные устройства. [Допуск в моке](../tools/mock-externals/mock/production.go), [агрегация блюд](../services/orders/internal/domain/dish.go), [переходы по снимку](../services/orders/internal/service/production.go), [уведомления](../services/notification/internal/service/consumer.go).
4. **Выдача.** Для `POST /orders/{orderId}/issuance` orders проверяет полномочия сотрудника и его ресторан, блокирует заказ и требует `ready` плюс `paid`. История и события `handed_over → closed` записываются в одной транзакции. Повтор возвращает `closed`, если в истории есть выдача. Готовый неоплаченный факс получает `409 ORDER_NOT_PAID`. У факса с POS отличие начинается при оформлении. Он сразу `accepted` и может готовиться до оплаты. Причина такого разделения зафиксирована в FP-03. [Выдача](../services/orders/internal/service/staff.go), [проверки сотрудника и выдачи](../services/orders/internal/service/staff_test.go), [решение FP-03](fp03-payment-research.md#решение).

У доставки сохраняется тот же владелец заказа. Delivery получает `orders.state`, создаёт заявку в курьерской системе после оплаты для предоплаты или сразу при разрешённой оплате при получении и возвращает `orders.delivery.status`. Payment может создать курьерский платёж и передать ссылку через `orders.payments.link`. Если вручение приходит раньше готовности, orders сохраняет снимок и догоняет доставку при переходе в `ready`. Закрытие доставленного заказа ждёт подтверждения оплаты. При `no_courier` готовый оплаченный заказ можно выдать в ресторане, а неоплаченный `courier_card` перевести на самовывоз с POS. Payment сверяет прежнюю попытку, поскольку она могла уже завершиться списанием. [Сервис delivery](services/delivery.md), [переходы и смена способа](../services/orders/internal/service/delivery.go), [проверка ранней доставки](../services/orders/internal/service/delivery_test.go), [обработка смены в payment](../services/payment/internal/service/consumer.go).

## Карта владельцев

| Владелец | Постоянные данные и связи |
| --- | --- |
| Gateway | У прикладного периметра нет своей PostgreSQL. Через HTTP он маршрутизирует запросы, проверяет JWT по JWKS и обращается к auth за introspection для чувствительных операций с токеном. [Периметр](https://github.com/pavelgr1408/food-platform/blob/b6029c4f22365d247922ad6b9153f5f8bf301da2/services/gateway/internal/gateway/gateway.go) |
| Auth | `users`, `user_roles`, `user_restaurants`, `refresh_tokens`, `user_devices`. Учётные данные, сессии и полномочия. [Миграции auth](../services/auth/migrations) |
| Restaurant | `restaurants`, `working_hours`, `schedule_exceptions`. Источник графика, координат точки и параметров доставки. [Схема restaurant](../services/restaurant/migrations/001_init.sql) |
| Menu | `menus`, `categories`, `items`, `modifiers`. Источник текущих цен, состава и доступности. [Схема menu](../services/menu/migrations/001_init.sql) |
| Orders | `carts`, `cart_items`, `orders`, `order_items`, `order_status_history`, счётчики номеров и гостевой доступ. В том же хранилище находятся денежная и курьерская проекции в заказе, `promotions_replica` и `production_lead_time_replica`. [Миграции orders](../services/orders/migrations) |
| Payment | `payments`, `webhook_events`. Попытки, сверка, возврат, связь с операцией PSP/POS. `payment_orders` и `order_statuses` — снимки данных orders. [Миграции payment](../services/payment/migrations) |
| Loyalty | `promotions`, `promotion_history`. Версия и жизненный цикл правил, публикация в `promotions.discount`. Расчёт суммы заказа принадлежит orders. [Схема loyalty](../services/loyalty/migrations/001_init.sql), [обработчик реплики](../services/orders/internal/service/discount.go) |
| Delivery | `deliveries`, `delivery_history`, `webhook_events`, `payment_links`, `cancelled_orders`. Владеет заявкой и её состоянием, получает ссылку из payment. Координаты хранятся отдельно с TTL. [Схема delivery](../services/delivery/migrations/001_init.sql), [хранилище координат](../services/delivery/internal/location/location.go) |
| Notification | `device_tokens`, `notifications`. Получатели и попытки отправки по состоянию заказа из Kafka. [Схема notification](../services/notification/migrations/001_init.sql) |
| Внешняя кухня | Очередь и статусы блюд. У учебного мока есть сохранение состояния в файл, на стороне orders остаётся итоговый переход заказа и реплика оценки загрузки. [Реализация мока](../tools/mock-externals/mock/production.go), [миграция проекции ETA](../services/orders/migrations/003_production.sql) |

**Основания, записанные в проекте.** Документ C4 связывает базы и роли с владением данными, HTTP с проверкой актуального меню, ресторана и полномочий, Kafka со снимками, для которых допустима задержка. FP-03 отдельно обосновывает допуск после предоплаты и немедленный допуск для оплаты при получении. [C4 и владение](architecture.md#c4-контейнеры), [FP-03](fp03-payment-research.md#решение).

**Вывод по реализации.** Граница orders/payment позволяет оставить денежные инварианты и взаимодействие с PSP в payment, а решение о выдаче — в автомате orders. Ответ HTTP нужен там, где исход текущей команды зависит от результата проверки. Kafka позволяет записать локальный результат и продолжить при восстановлении подписчика. Цена этого выбора — задержка реплик и необходимость обрабатывать поздние, повторные и переставленные между топиками события. При синхронной передаче всех последующих шагов пауза кухни стала бы частью времени ответа либо отказа операции оформления. Это инженерная интерпретация текущей схемы. [Создание заказа](../services/orders/internal/service/order.go), [платёжные ограничения](../services/payment/migrations/001_init.sql), [Relay и inbox](../pkg/kafka/outbox.go).

## Повторы, перестановка и компенсация

| Гарантия и механизм | Отказ для объяснения и основание |
| --- | --- |
| **HTTP-ключ и бизнес-инвариант.** Завершённый запрос оформления с тем же ключом и телом возвращает сохранённый результат. Параллельное оформление также ограничено блокировкой корзины и уникальностью заказа на корзину. | Ответ `201` потерялся после commit. Клиент повторяет запрос и получает тот же заказ. Повтор ключа с изменённым телом отклоняется. Проверки `TestIdempotentReplayReturnsSameOrder`, `TestParallelSameKeyMakesOneOrder` и `TestKeyReuseWithDifferentBodyAndValidation`. [HTTP-тесты orders](../services/orders/internal/httpapi/api_test.go), [тесты идемпотентности](../pkg/idempotency/idempotency_test.go) |
| **Transactional outbox.** Изменение доменных данных и запись события либо фиксируются вместе, либо откатываются вместе. | Процесс упал после SQL commit до публикации. Relay подберёт неопубликованную строку. Если Kafka уже приняла запись, а commit отметки `published_at` не состоялся, последует повтор с прежним `event-id`. Проверки `TestOrderEventsSurviveCrashBeforePublish` и `TestOutboxAtomicWithBusinessTx`. [Тест заказа](../services/orders/internal/service/outbox_test.go), [тесты Kafka](../pkg/kafka/kafka_test.go), [Relay.Flush](../pkg/kafka/outbox.go) |
| **Inbox и offset.** `ProcessOnce` коммитит `processed_events` и SQL-эффект обработчика вместе для пары `(consumer group, event-id)`. Offset фиксируется после успешной обработки или публикации в DLQ. | Процесс упал после SQL commit до commit offset. При повторном чтении запись inbox остановит повтор работы. Когда обработчик исчерпал попытки, событие переносится в DLQ. При недоступной DLQ потребитель продолжает попытки публикации до отмены контекста. Исправление причины и повтор из DLQ — отдельная операция. Проверки `TestProcessOnceIdempotent` и `TestProductionRecoveryThroughKafka`. [Consumer](../pkg/kafka/consumer.go), [тесты Kafka](../pkg/kafka/kafka_test.go), [тест восстановления кухни](../services/orders/internal/service/production_kafka_test.go), [регламент DLQ](recovery-runbook.md) |
| **Порядок одного ключа и проверки у получателя.** Kafka сохраняет порядок записей в журнале партиции. Заказные топики используют `orderId`, ETA — `restaurantId`, акции — `promotionId`. Порядок прихода между топиками и доменный порядок при нескольких Relay не гарантированы. | В Kafka `orders.delivery.status` с вручением может быть обработан раньше `orders.dish.status` с готовностью. Orders сохраняет вручение и догоняет его на готовности. Старый снимок заказа в payment отсекается по `revision`, старый снимок блюд или доставки — по времени и состоянию. Inbox сам по себе не отсечёт два разных `event-id`. Проверки `TestDeliveryAheadOfProductionIsDeferredUntilReady`, `TestStaleDeliveryEventIgnored` и `TestConsumerIgnoresStaleRevisionsAndStatuses`. [AsyncAPI](../contracts/asyncapi/kafka-events.yaml), [тесты orders](../services/orders/internal/service/delivery_test.go), [тесты payment](../services/payment/internal/service/service_test.go) |
| **Одна допустимая попытка и одно успешное списание на уровне БД payment.** Сервис блокирует изменения по заказу, а частичные уникальные индексы ограничивают активные и оплаченные записи. Сумма берётся из снимка заказа в минорных единицах. | PSP принял запрос, ответ потерялся. Попытка становится `unknown`, новая попытка блокируется, reconcile проверяет исход. Повтор обращения к провайдеру использует тот же `paymentId`. Один локальный `paid` сам по себе не доказывает ровно одно списание за пределами БД. Нужна поддержка идемпотентности PSP и сверка. Проверки `TestGatewayTimeoutMakesUnknownBlocksRetryAndReconcilerResolves` и `TestDatabaseForbidsTwoLiveOrTwoPaidPayments`. [Индексы](../services/payment/migrations/001_init.sql), [сверка](../services/payment/internal/service/reconcile.go), [тесты payment](../services/payment/internal/service/service_test.go) |
| **Компенсация после закрытия бизнес-пути.** Отмена в orders и возврат в payment выполняются отдельными транзакциями. | Вебхук потерян, сотрудник отменяет `pending_payment`, сверка позднее обнаруживает `paid`. Orders остаётся `cancelled`, обновляет денежную проекцию и ожидает возврат, не переиздавая событие допуска. Payment получает отмену из `orders.status` и запрашивает полный возврат со стабильным ключом `paymentId`. При потере ответа воркер повторяет тот же запрос, а окончательный отказ отражается как `failed` для ручной обработки. При недоставке аналогичную компенсацию запускает `not_received` с причиной `undelivered`. Обычное истечение срока самовывоза само по себе её не запускает. [Отмена](../services/orders/internal/service/staff.go), [поздняя оплата](../services/orders/internal/service/payments.go), [воркер возвратов](../services/payment/internal/service/refund.go), [тесты недоставки](../services/payment/internal/service/undelivered_test.go), [измерение FP-13](fp13-recovery-test.md#бизнес-восстановление) |
| **Однократная локальная выдача и отдельные внешние эффекты.** Повтор HTTP-выдачи проверяет историю, а notification дедуплицирует задания в своей БД. | Локальная транзакция не охватывает провайдера push. Если он принял отправку, а запись результата не сохранилась, возможна новая отправка при повторе. Аналогично защита кухни в моке опирается на сохранившийся файл и ревизии. Для внешней системы нужны её собственные гарантии. [Тест выдачи](../services/orders/internal/service/staff_test.go), [диспетчер push](../services/notification/internal/service/dispatcher.go), [тесты notification](../services/notification/internal/service/service_test.go), [проверка перезапуска кухни](../tools/mock-externals/mock/production_test.go) |

## Кеш, проекция и физическая топология

| Механизм | Что происходит при задержке или отказе |
| --- | --- |
| **ETag меню** | Версия меню даёт валидатор представления. Совпадающий `If-None-Match` позволяет ответить `304`, а при новой версии клиент получает новое тело. Оформление всё равно вызывает серверную перепроверку позиций и цен. `TestConditionalGet` проверяет HTTP-путь. [Обработчик меню](../services/menu/internal/httpapi/api.go), [тест](../services/menu/internal/httpapi/api_test.go), [перепроверка корзины](../services/orders/internal/service/order.go) |
| **JWKS, introspection и лимитер** | JWKS кеширует открытые ключи, introspection — ответы по токену в пределах TTL и его срока жизни. После истечения кеша отказ auth на чувствительном маршруте возвращает `503 AUTH_UNAVAILABLE`, а при известном ключе обычная локальная проверка может продолжаться. Лимитер в текущем gateway хранит token buckets в памяти процесса, поэтому перезапуск сбрасывает накопленное состояние. [JWKS](../pkg/authclient), [тесты introspection](https://github.com/pavelgr1408/food-platform/blob/b6029c4f22365d247922ad6b9153f5f8bf301da2/services/gateway/internal/introspect/introspect_test.go), [сборка лимитера](https://github.com/pavelgr1408/food-platform/blob/b6029c4f22365d247922ad6b9153f5f8bf301da2/services/gateway/internal/gateway/gateway.go), [реализация лимитера](https://github.com/pavelgr1408/food-platform/blob/b6029c4f22365d247922ad6b9153f5f8bf301da2/services/gateway/internal/limiter/limiter.go) |
| **Redis в delivery** | Последняя точка курьера по заказу живёт ограниченное время, по умолчанию минуту. В dev без Redis используется память процесса. Ошибка записи координат не откатывает сохранённый в PostgreSQL статус доставки, следующий опрос может восстановить точку. При чтении без актуальной точки координат нет, при отказе настроенного хранилища endpoint возвращает ошибку доступности. [Настройка](../services/delivery/internal/config/config.go), [побочный эффект](../services/delivery/internal/service/apply.go), [тесты координат](../services/delivery/internal/service/service_test.go) |
| **Событийные проекции** | Orders хранит в PostgreSQL версии акций и последние измерения кухни. Поверх проекции акций есть процессный кеш, при ошибке чтения применяется последний доступный снимок, если он есть. При устаревшей оценке кухни используется типовое время. Цена оформленного заказа — сохранённый снимок, последующая акция на него не действует. Payment читает собственную проекцию суммы заказа. [Кеш и приём версий](../services/orders/internal/service/discount.go), [тесты версий и кеша](../services/orders/internal/service/promotions_test.go), [расчёт ETA](../services/orders/internal/service/order.go), [приём суммы в payment](../services/payment/internal/service/consumer.go) |

**Общий PostgreSQL.** Compose поднимает один экземпляр с одним томом и отдельными базами и ролями по сервисам. Владение разделено по предметным областям. Таблица заказов остаётся в одной базе orders. Нет маршрутизации строк по шардам и нет резервного PostgreSQL, который мог бы принять трафик. Остановка общего экземпляра одновременно лишает сервисы их БД. Настройки `fsync=off`, `synchronous_commit=off` и `full_page_writes=off` дополнительно ограничивают выводы о сохранности при аварии хоста. Атомарность транзакции в SQL и долговечность при потере питания — разные свойства. [Compose](../deploy/compose/infra.yml), [создание баз и ролей](../deploy/compose/postgres/init/01-databases.sh).

**Один брокер Kafka.** В Compose один узел совмещает роли broker/controller в KRaft. Топики создаются с replication factor 1. Три партиции заказного топика распределяют ключи, все три находятся на том же брокере. При его остановке уже сохранённые в PostgreSQL события могут ждать в outbox, но обмен с подписчиками прерывается. FP-13 наблюдал восстановление после перезапуска с сохранённым томом. Сценарий потери тома и автоматическое переключение на второй узел этим замером не покрыты. [Compose](../deploy/compose/infra.yml), [создание топиков](../deploy/compose/kafka/create-topics.sh), [восстановление Kafka в FP-13](fp13-recovery-test.md#бизнес-восстановление).

**Почему для этой среды достаточно текущей схемы.** В конфигурации зафиксирован учебный стенд Docker Desktop с бюджетом памяти, а FP-17 выносит промышленную HA в отдельное исследование с требованиями к RTO/RPO и нагрузке. Инженерный вывод по текущим целям — отдельные базы и роли дают упражнение на границы владения, один экземпляр и один брокер позволяют проводить учебные проверки повторов и восстановления процессов. Шардинг потребовал бы ключа распределения, маршрутизации и работы с межшардовыми запросами. Физическая HA потребовала бы независимых узлов, реплик данных и проверки переключения. Разделение баз, копии бизнес-полей из Kafka и перезапуск контейнера сами по себе этих свойств не дают. [Бюджет Compose](../deploy/compose/infra.yml), [пределы нагрузки FP-12](fp12-load-test.md), [FP-17](defense-roadmap.md#fp-17).

## Вопросы для защиты

| Вопрос | Короткий ответ |
| --- | --- |
| Что доказал ответ `201` при оформлении? | Заказ и события зафиксированы у orders. Для онлайн-оплаты начальная стадия — `pending_payment`. Оплата, допуск кухни и готовность проверяются отдельно по состоянию того же заказа. |
| Зачем читать menu по HTTP, если есть Kafka? | Чтобы решение о checkout опиралось на проверку текущего состава и цены у владельца. Состояние после checkout можно передавать асинхронно, поскольку операция уже завершила локальную запись. |
| Один ключ Kafka означает exactly-once? | Ключ выбирает партицию внутри топика. Повтор после сбоя отсеивает inbox по `event-id`, а устаревшие снимки — проверка версии, времени или стадии. Внешний денежный эффект подтверждается сверкой с PSP. |
| Когда готовый самовывоз нельзя выдать? | Пока оплата не подтверждена или сотрудник не имеет доступа к ресторану. Для проверки показать факс с `ready` до POS, затем `paid`, выдачу и её повтор. |
| Что показать при потере PSP-вебхука? | Тот же `orderId` и `paymentId` до и после сверки. Для отменённого заказа показать `cancelled`, успешное списание у PSP и один полный возврат. Отдельно проверить, что нет нового допуска кухни. |
| Чем проекция акций отличается от PostgreSQL standby? | Проекция хранит прикладные поля и версии для расчёта скидки. Standby повторяет физические изменения экземпляра и может участвовать в переключении после отказа. В Compose есть первый механизм. |

## Проверки исследования

10 декабря 2026 года выполнены два прогона `go test -race -count=1` с временным PostgreSQL 17 в Docker Desktop и `TEST_DATABASE_URL`. Прошли все 395 тестов и подтестов в 14 пакетах без пропусков. Kafka-проверки из этого прогона используют тестовый брокер, а результаты живого Compose с Kafka и моком взяты из FP-10 и FP-13. Новых сквозных замеров в FP-14 не проводилось. [Тесты Kafka](../pkg/kafka/kafka_test.go), [сценарий кухни с тестовым брокером](../services/orders/internal/service/production_kafka_test.go), [живые сценарии FP-10](fp10-scenario-acceptance.md#прогон-10-декабря-2026-года), [живые отказы FP-13](fp13-recovery-test.md#бизнес-восстановление).

```sh
go test -race -count=1 \
  ./pkg/idempotency ./pkg/kafka ./pkg/authclient \
  ./services/orders/internal/{httpapi,service} \
  ./services/payment/internal/{gateway,service} \
  ./services/gateway/internal/{gateway,introspect,limiter} \
  ./services/menu/internal/httpapi ./services/delivery/internal/service \
  ./services/notification/internal/service ./tools/mock-externals/mock
```

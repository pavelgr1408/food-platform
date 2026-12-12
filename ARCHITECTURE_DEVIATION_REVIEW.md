# Независимый сравнительный аудит архитектуры Food Platform

Дата обследования — 12 декабря 2026 года. A — исходный проект. B — описание текущей системы. C — реализация и конфигурация обследуемого рабочего дерева. Состояние исполнения указывается отдельно.

Отчёт опубликован как исторический снимок ветки `fix/fp01-defense-compose`. Ссылки на строки относятся к обследованному рабочему дереву. Версию отслеживаемых исходников можно сверить по [коммиту аудита](https://github.com/pavelgr1408/food-platform/tree/17b6e2f4dfd6ac696d82393fde6f2223c605fbc0).

## 1. Executive summary

1. **Предметная декомпозиция сохранена.** Восемь доменных сервисов и отдельный gateway собираются как самостоятельные процессы. Источники истины разделены по БД. Локальный Compose размещает восемь БД на одном PostgreSQL, поэтому логическая автономия и физическая изоляция различаются. Checkout прямо зависит от HTTP-доступности menu и restaurant, а PSP, доставка, производство и уведомления связаны с заказом через Kafka. См. D-001, D-006, D-007, D-022.
2. **Все восемь проектных прикладных топиков прослеживаются до runtime wiring.** C разграничивает снимок заказа и переход статуса, добавляет подписки производства и доставки на отмену и использует outbox/inbox, локальные проекции и сверку. Это обеспечивает восстановление после ряда одиночных сбоев. Доставка сообщения и внешний эффект по-прежнему могут повторяться. Независимый порядок топиков виден в расчёте скидок, начале приготовления, отменах и выплатах. См. D-008–D-016, D-021.
3. **Два класса риска требуют внимания перед реальными транзакциями.** Восстановление исходного порядка при нескольких outbox relay гарантировано только ограниченно, а операционное восстановление из DLQ требует сверки проекций. При переходе с оплаты курьеру на POS возможен промежуток, в котором уже инициированный внешний платёж ещё не аннулирован. Код сверяет операции и ограничивает одну локальную оплаченную запись, поэтому здесь нужна проверка фактических внешних списаний и денежной компенсации. См. D-013, D-015, D-021.
4. **Демонстрационная полнота отличается от интеграционной готовности.** Web-воронки, политика доступа, HTTP-адаптеры и события реализованы. В Compose внешние PSP, POS, производство, курьеры и push представлены симулятором. В проверяемом дереве отсутствуют Swift/Kotlin-клиенты и подключение браузерных push. Умение отправить HTTP-запрос заданной формы не подтверждает регистрацию продавца, реальную фискализацию, доставку push или договорную идемпотентность поставщика. См. D-002, D-010, D-011, D-017, D-018.
5. **Целевой DR A и локальные среды C несопоставимы по назначению.** В A полезно явно выделено переключение при отказе площадки. Даже в A остаются не определены fencing, консистентная точка восстановления Kafka/БД, перенос offsets и failback. C даёт воспроизводимые Compose/Observe и ограниченный Helm smoke. Production-топология, SLO, RTO/RPO и результаты переключения не установлены. См. D-022–D-025, COMMON-003.
6. **B годится как карта локального Go-варианта.** Подтверждены отдельные браузерные runtimes, Nginx-раздача, Go gateway, синхронные проверки заказа, логическое разделение БД и Kafka-топики. Нужны уточнения по отдельному режиму Vite/MSW, доступности с хоста, гарантиям провайдеров, Kubernetes и связи версии workspace с ревизией. Локальная ссылка origin/master содержит отдельную миграцию периметра на Nginx за границей аудита. См. раздел 10.

## 2. Scope, источники и ограничения

- Репозиторий `pavelgr1408/food-platform`, ветка `fix/fp01-defense-compose`, HEAD `17b6e2f4dfd6ac696d82393fde6f2223c605fbc0`. Использовано рабочее дерево с 19 изменёнными отслеживаемыми файлами и 25 неотслеживаемыми путями по `git status --porcelain=v1 -uall` до отчёта. Изменения затрагивали инструкции, Makefile, документацию, Compose и конфигурацию запуска frontend. Среди неотслеживаемых материалов модели и предыдущий архитектурный анализ. Была зафиксирована локальная ссылка `origin/master` на `9e3e13e3ed1b97db642357ca269655f0c4b6173c`; история использована для контекста и установления границы снимка. Сетевого обновления ссылок не было.
- A — приложение A из `CODEX_ARCHITECTURE_AUDIT_TASK.md` из материалов аудита, включая все модели, отношения, deployment, представления и стили. В матрицах A номера строк отсчитываются от задания целиком. Требования из A ограничены обозначенными участниками, областями ответственности, связями и целевой топологией. Например, активный и пассивный ЦОД заданы, длительность простоя при переключении неизвестна.
- B — `docs/food-platform-as-is.dsl` как наиболее полный доступный локальный workspace, `docs/architecture.md`, `docs/architecture-containers-as-is.md`, `docs/c4-containers.html`, `docs/services/`, `docs/architecture-decisions.md`, `docs/s0-foundation.md`, `docs/defense-roadmap.md`, `docs/guest-order-access.md`, `docs/recovery-runbook.md`, Markdown/PlantUML из `architecture-review/`. Экспорты HTML и DOCX — представления документации. Каноничность по одному имени файла не предполагается. ADR от 7 декабря относится к процессу инженерных решений. Сведения S0 о franz-go, миграциях и HMAC подтверждают конкретную мотивацию. Предыдущий каталог требований и ссылки на внешний учебный репозиторий служат указателями, его выводы не переиспользованы как доказательство поведения.
- C — исходники обоих SPA и общих пакетов, входы всех сервисов, обработчики, доменные правила, SQL и миграции, транспорт, фоновые worker, внешние адаптеры и симулятор, контракты/OpenAPI/AsyncAPI, Postman, проверки в `tools/`, Makefile, CI, Docker/Compose и Helm/Kubernetes. Строки C привязаны к текущему дереву. «Подтверждено» означает результат чтения кода и wiring либо указанной проверки. «Обоснованная гипотеза» — причинная интерпретация или возможное расписание событий. «Не установлено» — нет доказательства в доступном снимке. Правила из контрактов и проверки сценариев раскрывают реализованные обязательства. Обязательность дополнительных функций, production SLO, объём трафика, бюджет и условия поставщиков требуют отдельных источников.
- **Выполнено локально:** `make test` с race detector, локальным Go toolchain и без `TEST_DATABASE_URL` и `TEST_REDIS_ADDR` (62 пакета с результатом ok, зависимые от PostgreSQL/Redis проверки пропущены); `check_routes.py` (45 маршрутов и 45 upstream-операций); `gen_topics.py --check`; `npm run typecheck --prefix frontend`; `make helm-lint` (схема values, lint и template для девяти сервисов); `make observe-config`; `docker compose config -q` для базовой инфраструктуры и каждого среза из deploy job CI; `git diff --check`. Сверены входы процессов и вызовы по исходникам, состав и границы матриц сверяются отдельно.
- **Ограничения:** AS-DEPLOYED подтверждён только для отдельного локального Compose на другом SHA, см. §10. Docker использован в режиме чтения, развёртывание не запускалось. Kubernetes, GitHub Actions, живые поставщики и платёжные данные не использовались. Изучены 13 Postman-коллекций, Playwright-сценарии обоих приложений, релевантные интеграционные тесты и процедуры восстановления. Postman, Playwright, тесты с внешними PostgreSQL/Redis/Kafka, нагрузку и DR в этом аудите не запускали. Structurizr-модели прочитаны и инвентаризированы текстово, семантика графов сверена вручную, рендер не запускался. Нефункциональные сравнительные выводы условны и без оценок в миллисекундах, TPS и процентах доступности.

## 3. Реконструкция A, B и C

### A. Проект

Гость отдельно не выделен, четыре актора обслуживают две mobile и две web-поверхности. Клиенты идут через API Gateway, карты доступны непосредственно с устройства. Восемь Java/Spring Boot сервисов обращаются каждый к своей БД PostgreSQL через JDBC, delivery отдельно использует Redis. Gateway раздаёт маршруты каталога, меню, акций, заказов, оплаты, auth, доставки и регистрации push. Производство за границей платформы подключено к Kafka. Payment обращается к эквайрингу и POS, delivery к курьерской системе, notification к APNs/FCM/Huawei, обратные статусы payment/POS/delivery идут webhook. A не связывает orders с источниками актуальных цен и доступности. Матрицы ниже раскрывают все обозначенные связи.

ProductionDeployment проектирует два Kubernetes-кластера с отдельной пограничной цепочкой GSLB → Anti-DDoS → WAF → LB → gateway, восемь пар PostgreSQL primary/replica на VM, пару Redis, по три Kafka broker на площадку и однонаправленный MirrorMaker 2. ACTIVE имеет 2–4 экземпляра сервисов, PASSIVE по одному. Внешние провайдеры в группе ACTIVE (карты CLIENT, push также CLIENT); связи failover агрегированы по площадкам. Это модель размещения и потоков, без алгоритма безопасной смены владельца записи. См. разделы 5 и 9.

### B. Документированная архитектура

Workspace «Food Platform · AS-IS» отключает implied relationships (строка 2), явно декларирует L1 (201–210), L2 (213–277), L3 (280–497), environments Compose и Observe (499–636), context/container/component/deployment views (638 и далее). В качестве границы платформы использует браузерные приложения, их хосты, API-сервисы, агенты наблюдаемости, PostgreSQL, Redis и Kafka. Все провайдеры стенда объединены во внешний `mock-externals`; реальные поставщики в этом scope не заявлены. Иерархия компонентов полезна в чтении схемы, но у логической БД внутри конкретного PostgreSQL либо у топика внутри брокера другая семантика, чем у программного компонента Go. Отдельная карта расхождений в §10. В `docs/architecture.md:3–82` схема Mermaid отображает контекст и контейнеры, детализация уступает DSL.

### C. Фактические границы

```mermaid
flowchart LR
  Browser["Браузер · SPA покупателя / SPA персонала"]
  Host["Nginx · два образа APP"]
  API["Go gateway"]
  Auth["auth · JWT / JWKS"]
  Cat["restaurant / menu"]
  Ord["orders · корзина и автомат"]
  Pay["payment · операции и сверка"]
  Loy["loyalty · правила"]
  Del["delivery · заявки и координаты"]
  Notify["notification · токены и задания"]
  PG[("PostgreSQL · восемь логических БД")]
  Redis[("Redis · координаты")]
  K[("Kafka · восемь топиков и DLQ")]
  Mock["mock-externals · производство, PSP, POS, курьер, push"]
  Browser --> Host --> API
  API --> Auth & Cat & Ord & Pay & Loy & Del & Notify
  Ord --> Cat
  Del --> Cat
  Pay & Del -->|"гостевой доступ"| Ord
  Loy -->|"решение по промо"| Auth
  Auth & Cat & Ord & Pay & Loy & Del & Notify --> PG
  Del --> Redis
  Ord & Pay & Loy & Del --> K
  K --> Ord & Pay & Del & Notify & Mock
  Mock --> K
  Pay & Del & Notify --> Mock
  Mock -->|"webhook"| Pay & Del
```

```mermaid
flowchart LR
  CL["Браузеры / инструменты"]
  subgraph L["Один локальный хост · Compose"]
    W["Nginx SPA × 2"]
    G["Go gateway"]
    SV["Восемь доменных процессов"]
    PG[("Один PostgreSQL")]
    K[("Один Kafka KRaft + init job")]
    R[("Redis · профиль redis")]
    M["Один процесс симуляторов"]
    O["Prometheus и Grafana · Observe"]
    W --> G --> SV
    SV --> PG & K & R & M
    O -->|"scrape"| G & SV
  end
  CL --> W
  subgraph DEV["Отдельная конфигурация Kubernetes dev"]
    I["Ingress nginx"]
    H["Helm workloads / services / migration jobs"]
    S["PostgreSQL / Kafka / mock dev"]
    I --> H --> S
  end
  CL --> I
```

- **Единицы сборки и запуска.** Корневой Go module (`go.mod:1–27`), отдельные `services/*/cmd/*/main.go`, аргументы `SRC`/`TARGET` в `deploy/docker/Dockerfile`, Compose-срезы и девять `deploy/values/` дают отдельные пакеты выпуска. Две React/TS SPA используют один `frontend/Dockerfile:1–38`, сборку по `APP`, общие `@fp/api`, `@fp/ui`, `shared`, `design-tokens`, `mocks`. CI тестирует модуль и контракты совместно. Независимый эксплуатационный выпуск не доказан, а совместимость версий при rolling upgrade требует проверки.
- **Источники истины.** Ресторан, расписание и география — restaurant. Номенклатура, стоп-лист, модели модификаторов и цена — menu. Состав корзины, итог заказа, журнал переходов, гостевые grants — orders. Снимки позиции, модификатора и суммы в orders историчны. Правила и аудит промо — loyalty, вычисление скидки над репликой — orders. Операции, сверка, фискальные данные и возвраты — payment. Заявка, проекция ссылки, статус и координаты — delivery. Учётка, роли, привязки и refresh — auth. Токены push и задания — notification. Приготовление и его очереди принадлежат внешнему производству; локально — состоянию mock. Общий PostgreSQL не даёт межсервисной ACID: локальные DSN/роли ведут в свои БД, обнаруженные JOIN ограничены ими. Доказательства в матрице.
- **Тип системы.** Это микросервисный runtime с централизованным автоматом заказа и распределённой реакцией доменов на факты. Orders принимает решения о переходах, payment/delivery владеют собственными автоматами. Команды внешним PSP/POS/курьеру уходят по HTTP, `orders.state` несёт снимок (фактически сигнал допуска для downstream), `orders.status` — переход. Общий broker, Postgres и синхронное плечо checkout создают зоны связанного отказа. Прямых зависимостей между доменными Go-модулями как общего исполняемого приложения, BFF с бизнес-агрегацией и общей бизнес-транзакции в точках входа не установлено.
- **Режимы.** Полный `make up` подставляет JWKS и Redis, отдельные срезы по умолчанию допускают dev identity и память delivery. Compose запускает real SPA против gateway, с оплатой в poll для демонстрации; Vite dev по конфигурации может использовать API, MSW перехватывает HTTP в mock. У Observe отдельное имя проекта, сокращённые host-публикации, сохранение JSON состояния кухни, Prometheus и Grafana; это дев-режим. Helm конфигурирует ingress gateway и ограниченные signed callback ingress отдельно. `tools/k8s-smoke/up.sh:69–131` поднимает только auth, restaurant, menu, orders, payment, gateway и симулятор для своего smoke. Наличие остальных values не подтверждает их установку. CI `.github/workflows/ci.yml:11–172` запускает Go, контракты, живые проверки на тестовых зависимостях, perimeter, deploy lint, сборку выборочных образов, фронтенд и secrets; это возможности пайплайна, результаты запусков не исследовались.


## 4. Матрица соответствия компонентов

| DSL ID A (строка) | Элемент B | Реализация C | Ответственность | Владелец данных / данные | Соответствие | Доказательства C | D / DOC |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `user_client` (221) | guest + buyer | Гость / обладатель JWT | Покупка и отслеживание | auth / orders | 1:N, расширено | `services/orders/internal/service/guest_access.go:17–98` | D-002, D-005 |
| `user_staff` (225) | staff | STAFF и доступ к ресторану | Очередь, выдача, касса и факс | auth → claims | 1:1, расширено | `services/orders/internal/service/staff.go:35–153` | D-004, D-020 |
| `user_staff2` (229) | manager | FRANCHISE_OWNER | Локальные акции закреплённых ресторанов | auth / loyalty | 1:1, в B N:1 | `services/auth/internal/domain/authorize.go:53–109` | D-004, D-009 |
| `user_staff3` (233) | manager | HQ_STAFF | Национальные акции, правила доступа HQ | auth / loyalty | 1:1, в B N:1 | `services/auth/internal/domain/authorize.go:53–109` | D-004, D-009 |
| `sys_paymentGateway` (237) | simulators.mockPsp | HTTP PSP-адаптер + PSP mock | Эквайринг, ссылки, callback | У внешней стороны; локально у симулятора | N:1 (mock), адаптер | `services/payment/internal/gateway/gateway.go:135–224` | D-011 |
| `sys_FCM` (241) | simulators.mockPush | FCM-ветка адаптера + mock | Push Android | У внешней стороны; локально у симулятора | N:1 (mock), адаптер | `services/notification/internal/push/push.go:203–217` | D-017 |
| `sys_apple` (245) | simulators.mockPush | APNs-ветка адаптера + mock | Push Apple | У внешней стороны; локально у симулятора | N:1 (mock), адаптер | `services/notification/internal/push/push.go:178–202` | D-017 |
| `sys_huawei` (249) | simulators.mockPush | HMS-ветка адаптера + mock | Push Huawei | У внешней стороны; локально у симулятора | N:1 (mock), адаптер | `services/notification/internal/push/push.go:218–233` | D-017 |
| `sys_posSystem` (253) | simulators.mockPos | Тот же HTTP-клиент, второй endpoint + POS mock | Касса и фискальные данные | У внешней стороны; локально у симулятора | N:1 (mock), адаптер | `services/payment/internal/service/staff.go:71–121` | D-012 |
| `sys_maps` (257) | maps | Яндекс Tiles API, Leaflet | Подложка, клиентская карта | Внешняя подложка, точка в браузере | 1:1, смена интерфейса | `frontend/packages/ui/src/MapPicker.tsx:35–66` | D-003 |
| `sys_deliverySystem` (261) | simulators.mockCourier | Курьерский HTTP-адаптер + mock | Заявка, polling, ссылка и callback | У внешней стороны; локально у симулятора | N:1 (mock), адаптер | `services/delivery/internal/service/reconcile.go:164–269` | D-014 |
| `sys_orderProductionSystem` (265) | simulators.mockProd | Kafka-симулятор (выделенный модуль процесса) | Приготовление, lead time | У внешней стороны; локально у симулятора | N:1 (mock), адаптер | `tools/mock-externals/mock/production.go:241–342` | D-010 |
| `sys_orderSystem` (269) | platform | Food Platform, отдельно внешние моки | Платформа заказа еды | По доменам | 1:1, переименовано | `README.md:1–14` | — |
| `cont_mobileAppleApp` (272) | — | Swift-клиент не обнаружен | Клиент iOS | — | Нет реализации C | `frontend/package.json:1–16` | D-002, D-018 |
| `cont_mobileAndroidApp` (292) | — | Kotlin-клиент не обнаружен | Клиент Android | — | Нет реализации C | `frontend/package.json:1–16` | D-002, D-018 |
| `cont_webApp` (318) | customer + customerHost | web-app SPA + Nginx-образ | Покупатель, гость, каталог, оплата | Browser Storage, серверные данные в доменах | 1:N, детализация runtime | `frontend/Dockerfile:8–38`; `frontend/apps/web-app/src/app/App.tsx:1–35` | D-002, D-019, D-020 |
| `cont_webAppStaff` (332) | staffApp + staffHost | web-app-staff SPA + Nginx-образ | Персонал, POS, очередь, акции | Browser Storage, серверные данные в доменах | 1:N, детализация runtime | `frontend/Dockerfile:8–38`; `frontend/apps/web-app-staff/src/app/App.tsx:1–35` | D-002, D-019, D-020 |
| `db_restaurantDb` (346) | postgres.pgRestaurant | restaurant DB, DSN к postgres | Рестораны, адреса, условия доставки, графики и исключения | restaurants, working_hours, schedule_exceptions | 1:1 логически; N:1 сервер | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/services/restaurant.yml:2–22`; `services/restaurant/migrations/001_init.sql` | D-022 |
| `cont_restaurantApi` (351) | restaurant | restaurant-service (Go) | Рестораны, адреса, условия доставки, графики и исключения | restaurant | 1:1, технология и уточнение | `services/restaurant/cmd/restaurant-service/main.go:26–81`; `services/restaurant/migrations/001_init.sql` | D-001, D-006 |
| `db_menuDb` (362) | postgres.pgMenu | menu DB, DSN к postgres | Меню, цены, доступность, модификаторы | menus, categories, items, modifiers | 1:1 логически; N:1 сервер | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/services/menu.yml:2–22`; `services/menu/migrations/001_init.sql` | D-022 |
| `cont_menuApi` (367) | menu | menu-service (Go) | Меню, цены, доступность, модификаторы | menu | 1:1, технология и уточнение | `services/menu/cmd/menu-service/main.go:26–80`; `services/menu/migrations/001_init.sql` | D-001, D-006 |
| `db_loyaltyDb` (378) | postgres.pgLoyalty | loyalty DB, DSN к postgres | CRUD и жизненный цикл правил, аудит, outbox | promotions, promotion_history | 1:1 логически; N:1 сервер | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/services/loyalty.yml:2–26`; `services/loyalty/migrations/001_init.sql` | D-022 |
| `cont_loyaltyApi` (383) | loyalty | loyalty-service (Go) | CRUD и жизненный цикл правил, аудит, outbox | loyalty | 1:1, технология и уточнение | `services/loyalty/cmd/loyalty-service/main.go:26–105`; `services/loyalty/migrations/001_init.sql` | D-001, D-009 |
| `db_ordersDb` (394) | postgres.pgOrders | orders DB, DSN к postgres | Корзины, заказы, переходы, реплики и отслеживание | carts, orders, order_items, order_status_history | 1:1 логически; N:1 сервер | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/services/orders.yml:2–27`; `services/orders/migrations/001_init.sql` | D-022 |
| `cont_ordersApi` (399) | orders | orders-service (Go) | Корзины, заказы, переходы, реплики и отслеживание | orders | 1:1, технология и уточнение | `services/orders/cmd/orders-service/main.go:26–105`; `services/orders/migrations/001_init.sql` | D-001, D-008 |
| `db_paymentsDb` (410) | postgres.pgPayment | payment DB, DSN к postgres | Платежи, сверка, компенсация | payments, payment_orders, order_statuses, webhook_events | 1:1 логически; N:1 сервер | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/services/payment.yml:2–27`; `services/payment/migrations/001_init.sql` | D-022 |
| `cont_paymentsApi` (415) | payment | payment-service (Go) | Платежи, сверка, компенсация | payment | 1:1, технология и уточнение | `services/payment/cmd/payment-service/main.go:26–105`; `services/payment/migrations/001_init.sql` | D-001, D-011 |
| `db_deliveryDb` (453) | postgres.pgDelivery | delivery DB, DSN к postgres | Заявки и статусы курьера, ссылки | deliveries, delivery_history, payment_links, cancelled_orders | 1:1 логически; N:1 сервер | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/services/delivery.yml:2–27`; `services/delivery/migrations/001_init.sql` | D-022 |
| `db_deliveryRedis` (458) | redis | Redis или память процесса | Координаты с TTL | delivery | 1:1 или fallback | `services/delivery/internal/location/location.go:31–108` | D-016 |
| `cont_deliveryApi` (463) | delivery | delivery-service (Go) | Заявки и статусы курьера, ссылки | delivery | 1:1, технология и уточнение | `services/delivery/cmd/delivery-service/main.go:26–105`; `services/delivery/migrations/001_init.sql` | D-001, D-014 |
| `db_authDb` (501) | postgres.pgAuth | auth DB, DSN к postgres | Сессии, JWT/JWKS, роли и привязки | users, refresh_tokens, user_restaurants | 1:1 логически; N:1 сервер | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/services/auth.yml:2–27`; `services/auth/migrations/001_create_auth_schema.sql` | D-022 |
| `cont_authApi` (506) | auth | auth-service (Go) | Сессии, JWT/JWKS, роли и привязки | auth | 1:1, технология и уточнение | `services/auth/cmd/auth-service/main.go:26–90`; `services/auth/migrations/001_create_auth_schema.sql` | D-001, D-004 |
| `db_notificationDb` (517) | postgres.pgNotification | notification DB, DSN к postgres | Токены устройств, задания на отправку | device_tokens, notifications | 1:1 логически; N:1 сервер | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/services/notification.yml:2–27`; `services/notification/migrations/001_init.sql` | D-022 |
| `cont_notificationApi` (522) | notification | notification-service (Go) | Токены устройств, задания на отправку | notification | 1:1, технология и уточнение | `services/notification/cmd/notification-service/main.go:26–105`; `services/notification/migrations/001_init.sql` | D-001, D-017 |
| `cont_apiGateway` (551) | gateway | Go gateway | Маршруты, access, лимиты, proxy | JWKS/introspection cache и token bucket в памяти | 1:1, расширено | `services/gateway/cmd/gateway-service/main.go:41–91` | D-004, D-019 |
| `cont_broker` (634) | kafka | Kafka KRaft | Журнал доменных событий, offsets, DLQ | Владельцы по топикам | 1:1, топология и надёжность | `deploy/compose/infra.yml:8–84`; `deploy/compose/kafka/topics.txt:1–18` | D-021, D-023 |
| ∅ | operator | Разработчик / оператор | Просмотр инцидентов и состояния | — | Добавлен | `deploy/compose/monitoring/compose.yml:64–99` | D-024 |
| ∅ | images, fonts | Внешние статические ресурсы | Фото и шрифты | Браузер и источники URL | Добавлены | `frontend/nginx.conf.template:13–41`; `frontend/apps/web-app/index.html:8–12` | D-003 |
| ∅ | mocks | Один процесс mock-externals | Объединение симуляторов, служебные listener | Память; JSON кухни при mount | N:1, dev | `tools/mock-externals/main.go:27–61`; `deploy/compose/services/mock-externals.yml:2–27` | D-010, D-018 |
| ∅ | kafkaInit | kafka-init | Создание топиков, DLQ и политик | Конфигурация топиков | Добавлен | `deploy/compose/infra.yml:8–84`; `deploy/compose/kafka/create-topics.sh:1–12` | D-021, D-023 |
| ∅ | prometheus, grafana | Prometheus, Grafana | Scrape, TSDB, панели | Два локальных тома | Добавлены | `deploy/compose/monitoring/compose.yml:64–101` | D-024 |
| ∅ | customerMock, staffMock | Vite / MSW и @fp/mocks | Изолированные клиентские сценарии | localStorage и staging fixtures | Добавлены, dev/test | `frontend/apps/web-app/src/main.tsx:1–17`; `frontend/apps/web-app-staff/src/main.tsx:1–24` | D-018, D-019 |
| ∅ | ordOutbox, payOutbox, loyOutbox, delOutbox; consumer components | DB outbox relay, consumer loops, inbox; pg migrator | Согласование событий и состояние обработки | БД сервиса | Добавлены, внутренние компоненты | `pkg/kafka/outbox.go:77–195`; `pkg/kafka/consumer.go:77–180` | D-021, D-025 |
| ∅ | ordJanitor, payWorkers, delWorker, notSender | Закрывающие фоновые задачи и очередь sender | Истечение, сверка, возврат, уведомление | БД соответствующего домена | Детализация | `services/orders/internal/service/janitor.go:16–79`; `services/payment/internal/service/reconcile.go:21–49`; `services/notification/internal/service/dispatcher.go:14–122` | D-008, D-013, D-014, D-017 |
| ∅ | — | auth migration Job и аналоги для 8 БД; ingress-nginx в dev smoke | Подготовка схемы; маршрутизация в dev K8s | Служебное состояние Helm и схемы | Добавлены, dev / tool | `deploy/charts/service/templates/migrate-job.yaml:1–49`; `tools/k8s-smoke/up.sh:68–131` | D-023, D-025 |
| ∅ | — | CI, kfake, contract-check, Postman и service template | Сборка, contract и тестовые endpoints | Тестовые фикстуры | Добавлены, вне runtime продукта | `.github/workflows/ci.yml:11–172` | D-018, D-025 |

В строках с несколькими элементами C самостоятельные runtime-границы названы явно. Kafka topic, SQL-таблица, UI-экран и worker в составе процесса самостоятельно не развёртываются. C-компоненты и связи L3, существенные для гарантий, разложены по карточкам; прочие вызовы внутри одного процесса относятся к детализации, см. §10.

## 5. Матрица соответствия связей

### 5.1. Логические связи A → C

`produser.` и `consumer.` в проекте помечают сторону обмена. Буквальные имена C сверены с `contracts/asyncapi/kafka-events.yaml`, кодом wiring и `deploy/compose/kafka/topics.txt`. Для C указано условие, если связь запускает эффект, а также показан фактический обработчик.

| ID A (строка) | Источник → получатель | Назначение / протокол A | C | Статус | Доказательства | D / DOC |
| --- | --- | --- | --- | --- | --- | --- |
| `rel_con_1` (276) | `user_client` → `cont_mobileAppleApp` | Использует / — | Мобильный runtime iOS не найден | Не обнаружено | `frontend/Dockerfile:8–38` | D-002 |
| `rel_con_2` (279) | `sys_apple` → `cont_mobileAppleApp` | Отправка push / — | Доставка push до iOS-клиента не проверяема | Не обнаружено | `frontend/Dockerfile:8–38` | D-017 |
| `rel_con_3` (282) | `cont_mobileAppleApp` → `sys_maps` | Mapkit карт / HTTP | Нативной SDK-связи iOS не найдено | Не обнаружено | `frontend/Dockerfile:8–38` | D-002, D-003 |
| `rel_con_4` (296) | `user_client` → `cont_mobileAndroidApp` | Использует / — | Мобильный runtime Android не найден | Не обнаружено | `frontend/Dockerfile:8–38` | D-002 |
| `rel_con_5` (299) | `sys_FCM` → `cont_mobileAndroidApp` | Отправка push / — | Доставка push до Android/Huawei-клиента не проверяема | Не обнаружено | `frontend/Dockerfile:8–38` | D-017 |
| `rel_con_6` (302) | `sys_huawei` → `cont_mobileAndroidApp` | Отправка push / — | Доставка push до Android/Huawei-клиента не проверяема | Не обнаружено | `frontend/Dockerfile:8–38` | D-017 |
| `rel_con_7` (305) | `cont_mobileAndroidApp` → `sys_maps` | Mapkit карт / HTTP | Нативной SDK-связи Android не найдено | Не обнаружено | `frontend/Dockerfile:8–38` | D-002, D-003 |
| `rel_con_8` (322) | `user_client` → `cont_webApp` | Использует / — | Гость и зарегистрированный покупатель используют SPA | Расширено | `frontend/apps/web-app/src/app/App.tsx:1–55` | D-002, D-005 |
| `rel_con_9` (325) | `cont_webApp` → `sys_maps` | Mapkit карт / HTTP | Leaflet, Яндекс Tiles API, client-side | Интерфейс изменён | `frontend/packages/ui/src/MapPicker.tsx:35–76` | D-003 |
| `rel_con_10` (336) | `user_staff` → `cont_webAppStaff` | Использует / — | Очередь, выдача, касса, факс → SPA персонала | Подтверждено | `frontend/apps/web-app-staff/src/app/App.tsx:1–70`; `services/auth/internal/domain/authorize.go:53–109` | D-004, D-009, D-020 |
| `rel_con_11` (339) | `user_staff2` → `cont_webAppStaff` | Управляет локальными акциями / — | Локальные акции владельца → SPA персонала | Подтверждено | `frontend/apps/web-app-staff/src/app/App.tsx:1–70`; `services/auth/internal/domain/authorize.go:53–109` | D-004, D-009, D-020 |
| `rel_con_12` (342) | `user_staff3` → `cont_webAppStaff` | Управления национальными акциями / — | Национальные акции HQ → SPA персонала | Подтверждено | `frontend/apps/web-app-staff/src/app/App.tsx:1–70`; `services/auth/internal/domain/authorize.go:53–109` | D-004, D-009, D-020 |
| `rel_con_13` (355) | `cont_restaurantApi` → `db_restaurantDb` | CRUD операции / JDBC | restaurant → собственная PostgreSQL DB через pgx | Сохранено логически, драйвер изменён | `deploy/compose/services/restaurant.yml:2–22`; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-001, D-022 |
| `rel_con_14` (371) | `cont_menuApi` → `db_menuDb` | CRUD операции / JDBC | menu → собственная PostgreSQL DB через pgx | Сохранено логически, драйвер изменён | `deploy/compose/services/menu.yml:2–22`; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-001, D-022 |
| `rel_con_15` (387) | `cont_loyaltyApi` → `db_loyaltyDb` | CRUD операции / JDBC | loyalty → собственная PostgreSQL DB через pgx | Сохранено логически, драйвер изменён | `deploy/compose/services/loyalty.yml:2–26`; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-001, D-022 |
| `rel_con_16` (403) | `cont_ordersApi` → `db_ordersDb` | CRUD операции / JDBC | orders → собственная PostgreSQL DB через pgx | Сохранено логически, драйвер изменён | `deploy/compose/services/orders.yml:2–27`; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-001, D-022 |
| `rel_con_17` (419) | `cont_paymentsApi` → `db_paymentsDb` | CRUD операции / JDBC | payment → собственная PostgreSQL DB через pgx | Сохранено логически, драйвер изменён | `deploy/compose/services/payment.yml:2–27`; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-001, D-022 |
| `rel_con_18` (422) | `cont_paymentsApi` → `sys_paymentGateway` | Инициализация оплаты/получение платежной ссылки / HTTP REST | payment HTTP Create; PSP mock в Compose | Адаптер + mock | `services/payment/internal/gateway/gateway.go:135–202` | D-011, D-018 |
| `rel_con_19` (425) | `cont_paymentsApi` → `sys_paymentGateway` | Запрос статуса оплаты / HTTP REST | payment reconciler вызывает Status | Расширено | `services/payment/internal/service/reconcile.go:49–97` | D-011, D-013 |
| `rel_con_20` (428) | `sys_paymentGateway` → `cont_paymentsApi` | Статус оплаты / Webhook | POST /webhooks/payments/gateway, HMAC, DB dedup | Адаптер + mock | `services/payment/internal/httpapi/api.go:218–245`; `services/payment/internal/service/apply.go:129–187` | D-011, D-013 |
| `rel_con_21` (431) | `cont_paymentsApi` → `sys_posSystem` | Инициализация оплаты на кассе/терминале / HTTP REST | POST /orders/{orderId}/payments/pos инициирует POS HTTP | Адаптер + mock | `services/payment/internal/service/staff.go:71–92` | D-012 |
| `rel_con_22` (434) | `sys_posSystem` → `cont_paymentsApi` | Подтверждение оплаты при получении / Webhook | POST /webhooks/payments/pos, проверка и фискальные данные | Адаптер + mock | `services/payment/internal/httpapi/api.go:102–107`; `services/payment/internal/service/apply.go:129–187` | D-012, D-013 |
| `rel_con_23` (467) | `cont_deliveryApi` → `db_deliveryDb` | CRUD операции / JDBC | delivery → собственная PostgreSQL DB через pgx | Сохранено логически, драйвер изменён | `deploy/compose/services/delivery.yml:2–27`; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-001, D-022 |
| `rel_con_24` (470) | `cont_deliveryApi` → `db_deliveryRedis` | Запись координат курьера / RESP | delivery Redis SET/GET/DEL с TTL; память при пустом адресе | Расширено | `services/delivery/internal/location/location.go:31–108` | D-016 |
| `rel_con_25` (473) | `cont_deliveryApi` → `sys_deliverySystem` | Поиск курьера / HTTP REST | Create с ключом delivery ID | Адаптер + mock | `services/delivery/internal/service/reconcile.go:164–214` | D-014, D-015 |
| `rel_con_26` (476) | `cont_deliveryApi` → `sys_deliverySystem` | Получить координаты курьера (пулинг) / HTTP REST | Координаты из статуса/наблюдения, отдельный location-метод клиента API | Адаптер + mock | `services/delivery/internal/service/reconcile.go:250–289` | D-014, D-016 |
| `rel_con_27` (479) | `sys_deliverySystem` → `cont_deliveryApi` | Статус доставки / Webhook | POST /webhooks/delivery/status и дедупликация eventId | Адаптер + mock | `services/delivery/internal/service/webhook.go:70–117` | D-014, D-015 |
| `rel_con_28` (482) | `cont_deliveryApi` → `sys_deliverySystem` | Передать линк на оплату / HTTP REST | Create со ссылкой или повторная передача через SetPayment | Адаптер + mock | `services/delivery/internal/service/reconcile.go:164–231` | D-014, D-015 |
| `rel_con_29` (485) | `cont_deliveryApi` → `sys_deliverySystem` | Запросить статус / HTTP REST | Reconciler вызывает Status | Адаптер + mock | `services/delivery/internal/service/reconcile.go:218–269` | D-014, D-015 |
| `rel_con_30` (510) | `cont_authApi` → `db_authDb` | CRUD операции / JDBC | auth → собственная PostgreSQL DB через pgx | Сохранено логически, драйвер изменён | `deploy/compose/services/auth.yml:2–27`; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-001, D-022 |
| `rel_con_31` (526) | `cont_notificationApi` → `db_notificationDb` | CRUD операции / JDBC | notification → собственная PostgreSQL DB через pgx | Сохранено логически, драйвер изменён | `deploy/compose/services/notification.yml:2–27`; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-001, D-022 |
| `rel_con_32` (529) | `cont_notificationApi` → `sys_apple` | Отправить уведомления на apple / HTTP | APNs HTTP-ветка и локальный endpoint mock | Адаптер + mock | `services/notification/internal/push/push.go:178–202` | D-017, D-018 |
| `rel_con_33` (532) | `cont_notificationApi` → `sys_FCM` | Отправить уведомления на android / HTTP | FCM HTTP-ветка и локальный endpoint mock | Адаптер + mock | `services/notification/internal/push/push.go:203–217` | D-017, D-018 |
| `rel_con_34` (535) | `cont_notificationApi` → `sys_huawei` | Отправить уведомления на android-huawei / HTTP | HMS HTTP-ветка и локальный endpoint mock | Адаптер + mock | `services/notification/internal/push/push.go:218–233` | D-017, D-018 |
| `rel_con_35` (555) | `cont_apiGateway` → `cont_restaurantApi` | Получение ресторанов / HTTP REST | GET /restaurants и карточка | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_36` (558) | `cont_apiGateway` → `cont_menuApi` | Получение меню / HTTP REST | GET меню и валидация | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_37` (561) | `cont_apiGateway` → `cont_loyaltyApi` | Получение/управление акциями / HTTP REST | Публичный список и управление | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_38` (564) | `cont_apiGateway` → `cont_ordersApi` | Создание заказа / HTTP REST | Корзина и заказ | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_39` (567) | `cont_apiGateway` → `cont_paymentsApi` | Оплата заказа / HTTP REST | Варианты/инициация/чтение/POS | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_40` (570) | `cont_apiGateway` → `cont_authApi` | Авторизация / HTTP REST | Публичная auth-группа; отдельно JWKS и introspect | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_41` (573) | `cont_apiGateway` → `cont_notificationApi` | Получить разрешения и push-токен / HTTP REST | Регистрация, список и удаление токенов; разрешение ОС вне API | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_42` (576) | `cont_apiGateway` → `cont_deliveryApi` | Получение информации о доставке/курьере / HTTP REST | GET доставки | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_43` (579) | `cont_apiGateway` → `cont_deliveryApi` | Получить координаты курьера (пулинг) / HTTP REST | GET courier-location; чтение локального кэша | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_44` (582) | `cont_apiGateway` → `cont_ordersApi` | Поиск заказа и отметка выдачи (персонал) / HTTP REST | Очередь, поиск, выдача, отмена, факс | Сохранено или расширено | `services/gateway/internal/routes/routes.json` + `contracts/openapi/gateway.yaml` (`x-routes`, 45 сопоставлений) | D-004, D-019 |
| `rel_con_45` (585) | `cont_mobileAppleApp` → `cont_apiGateway` | Выполнить запрос пользователя / HTTPS REST | Нативный клиент к HTTP-границе не найден | Не обнаружено | `frontend/Dockerfile:8–38` | D-002 |
| `rel_con_46` (588) | `cont_mobileAndroidApp` → `cont_apiGateway` | Выполнить запрос пользователя / HTTPS REST | Нативный клиент к HTTP-границе не найден | Не обнаружено | `frontend/Dockerfile:8–38` | D-002 |
| `rel_con_47` (591) | `cont_webApp` → `cont_apiGateway` | Выполнить запрос пользователя / HTTPS REST | Браузер → Nginx /api/* → Go gateway; dev Vite → gateway | Заменён локальный маршрут/протокол | `frontend/nginx.conf.template:13–41` | D-019 |
| `rel_con_48` (594) | `cont_webAppStaff` → `cont_apiGateway` | Выполнить запрос персонала / HTTPS REST | Браузер → Nginx /api/* → Go gateway; dev Vite → gateway | Заменён локальный маршрут/протокол | `frontend/nginx.conf.template:13–41` | D-019 |
| `rel_con_49` (637) | `cont_ordersApi` → `cont_broker` | produser.orders.state: Передача заказа / Kafka | orders.state.v1, orderId; checkout, оплата и смена fulfillment | Сохранено, семантика уточнена | `services/orders/internal/service/events.go:112–120`; `services/orders/cmd/orders-service/main.go:70–149` | D-008, D-021 |
| `rel_con_50` (640) | `cont_broker` → `cont_paymentsApi` | consumer.orders.state: Получение заказа / Kafka | Реплика по revision; courier payment автоматически | Сохранено, семантика уточнена | `services/payment/internal/service/consumer.go:47–70`; `services/payment/cmd/payment-service/main.go:73–137` | D-011, D-021 |
| `rel_con_51` (643) | `cont_paymentsApi` → `cont_broker` | produser.orders.payments.link: Передача платежной ссылки / Kafka | orders.payments.link.v1, orderId; после фиксации операции courier_card | Сохранено, семантика уточнена | `services/payment/internal/service/events.go:76–85`; `services/payment/cmd/payment-service/main.go:73–137` | D-015, D-021 |
| `rel_con_52` (646) | `cont_paymentsApi` → `cont_broker` | produser.orders.payments.status: Передать статус оплаты / Kafka | orders.payments.status.v1, orderId; статус и результат возврата | Сохранено, семантика уточнена | `services/payment/internal/service/events.go:42–74`; `services/payment/cmd/payment-service/main.go:73–137` | D-013, D-021 |
| `rel_con_53` (649) | `cont_loyaltyApi` → `cont_broker` | produser.promotions.discount: Передача промо и акций / Kafka | promotions.discount.v1, promotionId; публикуются применимые к проекции изменения | Сохранено, семантика уточнена | `services/loyalty/internal/service/events.go:45–65`; `services/loyalty/cmd/loyalty-service/main.go:75–102` | D-009, D-021 |
| `rel_con_54` (652) | `cont_broker` → `cont_ordersApi` | consumer.promotions.discount: Получение промо и акций / Kafka | Upsert versioned snapshot в promotions_replica, evict кэша | Сохранено, семантика уточнена | `services/orders/internal/service/discount.go:108–155`; `services/orders/cmd/orders-service/main.go:70–149` | D-009, D-021 |
| `rel_con_55` (655) | `cont_broker` → `sys_orderProductionSystem` | consumer.orders.state: Получение заказа на приготовление / Kafka | mock-production читает orders.state, допускает paid или допустимую оплату при получении | Подтверждено для mock | `tools/mock-externals/mock/production.go:241–342`; `tools/mock-externals/mock/production.go:394–451` | D-010, D-018 |
| `rel_con_56` (658) | `sys_orderProductionSystem` → `cont_broker` | produser.orders.dish.status: Передача статусов блюд / Kafka | mock публикует orders.dish.status.v1, orderId; снимок с pending event | Подтверждено для mock | `tools/mock-externals/mock/production.go:554–565` | D-010, D-018 |
| `rel_con_57` (661) | `cont_broker` → `cont_ordersApi` | consumer.orders.dish.status: Получение статусов блюд / Kafka | Снимок блюд, агрегация и защита от устаревания | Сохранено, семантика уточнена | `services/orders/internal/service/production.go:49–125`; `services/orders/cmd/orders-service/main.go:70–149` | D-010, D-021 |
| `rel_con_58` (664) | `cont_broker` → `cont_ordersApi` | consumer.orders.payments.status: Получение статусов оплаты / Kafka | lock заказа; paid разрешает pending_payment → accepted | Сохранено, семантика уточнена | `services/orders/internal/service/payments.go:41–118`; `services/orders/cmd/orders-service/main.go:70–149` | D-008, D-021 |
| `rel_con_59` (667) | `cont_broker` → `cont_deliveryApi` | consumer.orders.payments.link: Получение платежной ссылки / Kafka | Сохранение ссылки, работает и до заявки | Сохранено, семантика уточнена | `services/delivery/internal/service/consumer.go:177–194`; `services/delivery/cmd/delivery-service/main.go:78–139` | D-015, D-021 |
| `rel_con_60` (670) | `cont_broker` → `cont_deliveryApi` | consumer.orders.state: Получение заказа для доставки / Kafka | Ревизия, fulfillment и критерий оплаты перед dispatch | Сохранено, семантика уточнена | `services/delivery/internal/service/consumer.go:71–143`; `services/delivery/cmd/delivery-service/main.go:78–139` | D-014, D-021 |
| `rel_con_61` (673) | `cont_deliveryApi` → `cont_broker` | produser.orders.delivery.status: Передача статуса доставки / Kafka | orders.delivery.status.v1, orderId; transactional outbox при изменении | Сохранено, семантика уточнена | `services/delivery/internal/service/events.go:22–39`; `services/delivery/cmd/delivery-service/main.go:78–139` | D-014, D-021 |
| `rel_con_62` (676) | `cont_broker` → `cont_ordersApi` | consumer.orders.delivery.status: Получение статусов доставки / Kafka | Проекция доставки и согласование этапов с ready/paid | Сохранено, семантика уточнена | `services/orders/internal/service/delivery.go:51–140`; `services/orders/cmd/orders-service/main.go:70–149` | D-014, D-021 |
| `rel_con_63` (679) | `cont_ordersApi` → `cont_broker` | produser.orders.status: Передача статуса заказа / Kafka | orders.status.v1, orderId; переходы, история и результат оформления | Сохранено, семантика уточнена | `services/orders/internal/service/events.go:121–130`; `services/orders/cmd/orders-service/main.go:70–149` | D-008, D-021 |
| `rel_con_64` (682) | `cont_broker` → `cont_notificationApi` | consumer.orders.status: Получение статуса заказа / Kafka | Только выбранные статусы и userId; очередь по токенам | Сохранено, семантика уточнена | `services/notification/internal/service/consumer.go:29–80`; `services/notification/cmd/notification-service/main.go:74–100` | D-017, D-021 |
| `rel_con_65` (685) | `sys_orderProductionSystem` → `cont_broker` | produser.production.lead.time: Время загрузки производства блюд / Kafka | mock публикует production.lead.time.v1, restaurantId, периодически и при изменениях | Подтверждено для mock | `tools/mock-externals/mock/production.go:568–622` | D-010, D-018 |
| `rel_con_66` (688) | `cont_broker` → `cont_ordersApi` | consumer.production.lead.time: Время загрузки производства блюд / Kafka | Проекция lead time по ресторану; ETA по свежести | Сохранено, семантика уточнена | `services/orders/internal/service/production.go:133–154`; `services/orders/cmd/orders-service/main.go:70–149` | D-010, D-021 |
| `rel_con_67` (691) | `cont_broker` → `cont_paymentsApi` | consumer.orders.status: Получение статуса заказа / Kafka | Реплика order status по времени; при cancelled ускоряется сверка | Сохранено, семантика уточнена | `services/payment/internal/service/consumer.go:71–86`; `services/payment/cmd/payment-service/main.go:73–137` | D-013, D-021 |

### 5.2. Новые и уточняющие связи C → A

| C | Связь A или пробел | B | Доказательства | D / DOC |
| --- | --- | --- | --- | --- |
| Браузер → Nginx обоих SPA (статика) → Go gateway (API); Vite → gateway или Service Worker | 47–48 сокращают путь | 219–220, 225–226, 294–295, 311–316 | `frontend/nginx.conf.template:13–41`; `frontend/apps/web-app/vite.config.ts:1–30` | D-019 |
| Браузер → CDN фото / Google Fonts, переход → Яндекс маршрут | 9 только карты | 222–224, 286, 293 | `frontend/nginx.conf.template:13–41`; `frontend/apps/web-app/index.html:8–12`; `frontend/packages/ui/src/map.ts:1–3` | D-003 |
| Браузер → PSP URL или наблюдение через API в poll | 39, 18 без клиентской навигации | 470 и customerOrders | `frontend/apps/web-app/src/pages/Order.tsx:203–261` | D-011, D-019 |
| Go gateway → auth: JWKS и sensitive introspection, помимо proxy | 40 общая auth-связь | 227, 322–324 | `services/gateway/cmd/gateway-service/main.go:45–78` | D-004, D-019 |
| restaurant/menu/orders/payment/loyalty/delivery/notification → auth JWKS | ∅ | 235–241 | `pkg/authclient/authclient.go:150–187`; `deploy/values/*.yaml` AUTH_JWKS_URL | D-004 |
| loyalty → auth /auth/authorize (либо Claims в dev) | ∅ | 239 | `services/loyalty/internal/authz/authz.go:60–141`; `services/loyalty/cmd/loyalty-service/main.go:63–75` | D-004, D-009 |
| orders → menu: HTTP validation и снимок | ∅ | 242 | `services/orders/internal/service/order.go:218–279` | D-006, D-007 |
| orders → restaurant: открытие, расписание, зона, ETA | ∅ | 243 | `services/orders/internal/service/order.go:93–112`; `services/orders/internal/service/order.go:314–474` | D-006, D-007 |
| delivery → restaurant: адрес и координаты точки забора | ∅ | 244 | `services/delivery/internal/service/reconcile.go:164–187` | D-014, D-016 |
| payment → orders и delivery → orders: проверка гостевого grant | ∅ | 245–246 | `pkg/guestaccess/access.go:84–120`; `services/payment/internal/service/initiate.go:19–54`; `services/delivery/internal/service/access.go:49–68` | D-005 |
| mock-production ← Kafka orders.status: cancelled | ∅, рядом с 55 | 262, 466 | `tools/mock-externals/mock/production.go:241–345` | D-010, D-021 |
| delivery ← Kafka orders.status: отмена/ускорение обработки | ∅, рядом с 60 | 260 | `services/delivery/internal/service/consumer.go:144–176` | D-014, D-021 |
| payment → PSP/POS: cancel и refund, повтор Create со стабильным ключом | 18–22 без compensation loop | 263, L3 payment | `services/payment/internal/service/reconcile.go:100–191`; `services/payment/internal/service/refund.go:27–131` | D-013 |
| delivery → курьер: отмена/повторное назначение, SetPayment | 25, 28–29 расширены | 264, L3 delivery | `services/delivery/internal/service/reconcile.go:134–268` | D-014, D-015 |
| Webhook ingress → payment/delivery; Compose mock → сервис напрямую | 20, 22, 27 уточнены | 266–267 (Compose) | `deploy/values/payment.yaml:27–38`; `deploy/values/delivery.yaml:27–35`; `deploy/compose/services/mock-externals.yml:2–27` | D-013, D-014, D-023 |
| DLQ writer → *.dlq, ручной replay в исходный топик | ∅ | 177 и L3 consumer | `pkg/kafka/consumer.go:107–179`, `docs/recovery-runbook.md` | D-021 |
| mockCourier → mockPsp: завершение симулированной оплаты при вручении | ∅ | пропуск в DSL; HTML 307 | `tools/mock-externals/mock/courier.go:419–455` | D-015, D-018; DOC-014 |
| kafka-init → Kafka Admin API, provisioning | ∅ | 256 | `deploy/compose/infra.yml:8–84`; `deploy/compose/kafka/create-topics.sh:1–12` | D-023, D-025 |
| Оператор → Grafana / Prometheus; Grafana → Prometheus; Prometheus → /metrics каждого из 9 сервисов | ∅ | 217–218, 268–277 | `deploy/compose/monitoring/prometheus.yml:1–27`; `deploy/compose/monitoring/compose.yml:64–101` | D-024 |
| mock-production → локальное состояние/снимок JSON и pending publish | ∅ | 469 | `tools/mock-externals/mock/production_store.go:1–88` | D-010 |
| Process → embedded migrations / DB; Helm hook → migrate-only; readiness → PG/Kafka/JWKS по сервису | ∅ | L3 runtime и хранилища; Helm вне B | `deploy/charts/service/templates/migrate-job.yaml:1–49`; `services/orders/cmd/orders-service/main.go:45–88`; `services/gateway/cmd/gateway-service/main.go:55–78` | D-023, D-025 |

### 5.3. Deployment-связи A

| ID (строка) | Источник → получатель | Назначение в A | Сопоставление / C | Статус и доказательства | D / DOC |
| --- | --- | --- | --- | --- | --- |
| `rel_depl_02` (288) | `cont_mobileAppleApp` → `sys_maps` | Взаимодействует / HTTP | Семантика rel_con_3 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_05` (314) | `cont_mobileAndroidApp` → `sys_maps` | Взаимодействует / HTTP | Семантика rel_con_7 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_06` (328) | `cont_webApp` → `sys_maps` | Взаимодействует / HTTP | Семантика rel_con_9 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_07` (358) | `cont_restaurantApi` → `db_restaurantDb` | Взаимодействует / JDBC | Семантика rel_con_13 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_08` (374) | `cont_menuApi` → `db_menuDb` | Взаимодействует / JDBC | Семантика rel_con_14 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_09` (390) | `cont_loyaltyApi` → `db_loyaltyDb` | Взаимодействует / JDBC | Семантика rel_con_15 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_10` (406) | `cont_ordersApi` → `db_ordersDb` | Взаимодействует / JDBC | Семантика rel_con_16 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_11` (437) | `cont_paymentsApi` → `db_paymentsDb` | Взаимодействует / JDBC | Семантика rel_con_17 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_12` (440) | `cont_paymentsApi` → `sys_paymentGateway` | Взаимодействует / HTTP REST | Семантика rel_con_18, rel_con_19 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_13` (443) | `sys_paymentGateway` → `cont_paymentsApi` | Взаимодействует / Webhook | Семантика rel_con_20 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_14` (446) | `cont_paymentsApi` → `sys_posSystem` | Взаимодействует / HTTP REST | Семантика rel_con_21 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_15` (449) | `sys_posSystem` → `cont_paymentsApi` | Взаимодействует / Webhook | Семантика rel_con_22 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_16` (488) | `cont_deliveryApi` → `db_deliveryDb` | Взаимодействует / JDBC | Семантика rel_con_23 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_17` (491) | `cont_deliveryApi` → `db_deliveryRedis` | Взаимодействует / RESP | Семантика rel_con_24 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_18` (494) | `cont_deliveryApi` → `sys_deliverySystem` | Взаимодействует / HTTP REST | Семантика rel_con_25, rel_con_26, rel_con_28, rel_con_29 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_19` (497) | `sys_deliverySystem` → `cont_deliveryApi` | Взаимодействует / Webhook | Семантика rel_con_27 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_20` (513) | `cont_authApi` → `db_authDb` | Взаимодействует / JDBC | Семантика rel_con_30 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_21` (538) | `cont_notificationApi` → `db_notificationDb` | Взаимодействует / JDBC | Семантика rel_con_31 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_22` (541) | `cont_notificationApi` → `sys_apple` | Взаимодействует / HTTP | Семантика rel_con_32 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_23` (544) | `cont_notificationApi` → `sys_FCM` | Взаимодействует / HTTP | Семантика rel_con_33 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_24` (547) | `cont_notificationApi` → `sys_huawei` | Взаимодействует / HTTP | Семантика rel_con_34 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_25` (597) | `cont_apiGateway` → `cont_restaurantApi` | Взаимодействует / HTTP REST | Семантика rel_con_35 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_26` (600) | `cont_apiGateway` → `cont_menuApi` | Взаимодействует / HTTP REST | Семантика rel_con_36 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_27` (603) | `cont_apiGateway` → `cont_loyaltyApi` | Взаимодействует / HTTP REST | Семантика rel_con_37 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_28` (606) | `cont_apiGateway` → `cont_ordersApi` | Взаимодействует / HTTP REST | Семантика rel_con_38, rel_con_44 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_29` (609) | `cont_apiGateway` → `cont_paymentsApi` | Взаимодействует / HTTP REST | Семантика rel_con_39 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_30` (612) | `cont_apiGateway` → `cont_authApi` | Взаимодействует / HTTP REST | Семантика rel_con_40 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_31` (615) | `cont_apiGateway` → `cont_notificationApi` | Взаимодействует / HTTP REST | Семантика rel_con_41 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_32` (618) | `cont_apiGateway` → `cont_deliveryApi` | Взаимодействует / HTTP REST | Семантика rel_con_42, rel_con_43 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_33` (621) | `cont_mobileAppleApp` → `cont_apiGateway` | Взаимодействует / HTTPS REST | Семантика rel_con_45 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_34` (624) | `cont_mobileAndroidApp` → `cont_apiGateway` | Взаимодействует / HTTPS REST | Семантика rel_con_46 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_35` (627) | `cont_webApp` → `cont_apiGateway` | Взаимодействует / HTTPS REST | Семантика rel_con_47 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_36` (630) | `cont_webAppStaff` → `cont_apiGateway` | Взаимодействует / HTTPS REST | Семантика rel_con_48 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_37` (694) | `cont_ordersApi` → `cont_broker` | Взаимодействует in/out / Kafka | Семантика rel_con_49, rel_con_54, rel_con_57, rel_con_58, rel_con_62, rel_con_63, rel_con_66 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_38` (697) | `cont_paymentsApi` → `cont_broker` | Взаимодействует in/out / Kafka | Семантика rel_con_50, rel_con_51, rel_con_52, rel_con_67 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_39` (700) | `cont_loyaltyApi` → `cont_broker` | Взаимодействует / Kafka | Семантика rel_con_53 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_40` (703) | `sys_orderProductionSystem` → `cont_broker` | Взаимодействует in/out / Kafka | Семантика rel_con_55, rel_con_56, rel_con_65 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_41` (706) | `cont_deliveryApi` → `cont_broker` | Взаимодействует in/out / Kafka | Семантика rel_con_59, rel_con_60, rel_con_61 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_42` (709) | `cont_notificationApi` → `cont_broker` | Взаимодействует / Kafka | Семантика rel_con_64 | Дубликат / агрегация; детали и доказательства в §5.1 | — |
| `rel_depl_43` (1426) | `dns_gslb` → `anti_ddos_active` | Основной маршрут в ЦОД-1 / HTTPS / 10.10.10.10:443 | Dev ingress → gateway; цепочка GSLB / Anti-DDoS / WAF и failover в C не установлена | Различие среды; `tools/k8s-smoke/up.sh:68–131` | D-023 |
| `rel_depl_44` (1429) | `dns_gslb` → `anti_ddos_passive` | Failover-маршрут в ЦОД-2 / HTTPS / 10.20.10.10:443 | Dev ingress → gateway; цепочка GSLB / Anti-DDoS / WAF и failover в C не установлена | Различие среды; `tools/k8s-smoke/up.sh:68–131` | D-023 |
| `rel_depl_45` (1432) | `anti_ddos_active` → `waf_active` | Передает очищенный трафик / HTTPS / 10.10.10.20:443 | Dev ingress → gateway; цепочка GSLB / Anti-DDoS / WAF и failover в C не установлена | Различие среды; `tools/k8s-smoke/up.sh:68–131` | D-023 |
| `rel_depl_46` (1435) | `waf_active` → `lb_active` | Передает разрешенный L7-трафик / HTTPS / 10.10.10.30:443 | Dev ingress → gateway; цепочка GSLB / Anti-DDoS / WAF и failover в C не установлена | Различие среды; `tools/k8s-smoke/up.sh:68–131` | D-023 |
| `rel_depl_47` (1438) | `lb_active` → `ci_active_gateway` | TLS-терминация и балансировка на api-gateway / HTTPS / 10.10.20.10:8443 | Dev ingress → gateway; цепочка GSLB / Anti-DDoS / WAF и failover в C не установлена | Различие среды; `tools/k8s-smoke/up.sh:68–131` | D-023 |
| `rel_depl_48` (1441) | `anti_ddos_passive` → `waf_passive` | Передает очищенный трафик при failover / HTTPS / 10.20.10.20:443 | Dev ingress → gateway; цепочка GSLB / Anti-DDoS / WAF и failover в C не установлена | Различие среды; `tools/k8s-smoke/up.sh:68–131` | D-023 |
| `rel_depl_49` (1444) | `waf_passive` → `lb_passive` | Передает разрешенный L7-трафик при failover / HTTPS / 10.20.10.30:443 | Dev ingress → gateway; цепочка GSLB / Anti-DDoS / WAF и failover в C не установлена | Различие среды; `tools/k8s-smoke/up.sh:68–131` | D-023 |
| `rel_depl_50` (1447) | `lb_passive` → `ci_passive_gateway` | TLS-терминация и балансировка на standby api-gateway / HTTPS / 10.20.20.10:8443 | Dev ingress → gateway; цепочка GSLB / Anti-DDoS / WAF и failover в C не установлена | Различие среды; `tools/k8s-smoke/up.sh:68–131` | D-023 |
| `rel_depl_51` (1451) | `vm_active_restaurant_db` → `vm_passive_restaurant_db` | Потоковая репликация restaurant-db / PostgreSQL streaming replication / 10.10.30.11:5432 -> 10.20.30.11:5432 | Отдельные DB в одном локальном PostgreSQL; межплощадочная streaming replication не установлена | Различие среды; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-022 |
| `rel_depl_52` (1454) | `vm_active_menu_db` → `vm_passive_menu_db` | Потоковая репликация menu-db / PostgreSQL streaming replication / 10.10.30.12:5432 -> 10.20.30.12:5432 | Отдельные DB в одном локальном PostgreSQL; межплощадочная streaming replication не установлена | Различие среды; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-022 |
| `rel_depl_53` (1457) | `vm_active_loyalty_db` → `vm_passive_loyalty_db` | Потоковая репликация loyalty-db / PostgreSQL streaming replication / 10.10.30.13:5432 -> 10.20.30.13:5432 | Отдельные DB в одном локальном PostgreSQL; межплощадочная streaming replication не установлена | Различие среды; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-022 |
| `rel_depl_54` (1460) | `vm_active_orders_db` → `vm_passive_orders_db` | Потоковая репликация orders-db / PostgreSQL streaming replication / 10.10.30.14:5432 -> 10.20.30.14:5432 | Отдельные DB в одном локальном PostgreSQL; межплощадочная streaming replication не установлена | Различие среды; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-022 |
| `rel_depl_55` (1463) | `vm_active_payments_db` → `vm_passive_payments_db` | Потоковая репликация payment-db / PostgreSQL streaming replication / 10.10.30.15:5432 -> 10.20.30.15:5432 | Отдельные DB в одном локальном PostgreSQL; межплощадочная streaming replication не установлена | Различие среды; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-022 |
| `rel_depl_56` (1466) | `vm_active_delivery_db` → `vm_passive_delivery_db` | Потоковая репликация delivery-db / PostgreSQL streaming replication / 10.10.30.16:5432 -> 10.20.30.16:5432 | Отдельные DB в одном локальном PostgreSQL; межплощадочная streaming replication не установлена | Различие среды; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-022 |
| `rel_depl_57` (1469) | `vm_active_auth_db` → `vm_passive_auth_db` | Потоковая репликация auth-db / PostgreSQL streaming replication / 10.10.30.17:5432 -> 10.20.30.17:5432 | Отдельные DB в одном локальном PostgreSQL; межплощадочная streaming replication не установлена | Различие среды; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-022 |
| `rel_depl_58` (1472) | `vm_active_notification_db` → `vm_passive_notification_db` | Потоковая репликация notification-db / PostgreSQL streaming replication / 10.10.30.18:5432 -> 10.20.30.18:5432 | Отдельные DB в одном локальном PostgreSQL; межплощадочная streaming replication не установлена | Различие среды; `deploy/compose/postgres/init/01-databases.sh:2–10` | D-022 |
| `rel_depl_59` (1475) | `vm_active_delivery_redis` → `vm_passive_delivery_redis` | Асинхронная репликация delivery-Redis / Redis asynchronous replication / 10.10.30.19:6379 -> 10.20.30.19:6379 | Один dev Redis или память; межплощадочная репликация не установлена | Различие среды; `deploy/compose/infra.yml:8–84` | D-016, D-022 |
| `rel_depl_60` (1479) | `kafka_active` → `mirrormaker2` | Репликация Kafka-топиков из active / Kafka / 10.10.40.10:9092 -> MirrorMaker 2 10.10.40.50:8083 | Один локальный Kafka; MirrorMaker 2 и перенос offsets не установлены | Различие среды; `deploy/compose/infra.yml:8–84` | D-023 |
| `rel_depl_61` (1482) | `mirrormaker2` → `kafka_passive` | Запись реплицированных Kafka-топиков в passive / Kafka / MirrorMaker 2 10.10.40.50:8083 -> 10.20.40.10:9092 | Один локальный Kafka; MirrorMaker 2 и перенос offsets не установлены | Различие среды; `deploy/compose/infra.yml:8–84` | D-023 |
| `rel_depl_62` (1486) | `ci_client_apple` → `dns_gslb` | Разрешает активный endpoint и инициирует API-трафик / DNS 10.10.1.10:53 / 10.20.1.10:53; HTTPS 10.10.10.10:443 / 10.20.10.10:443 | Нативные клиенты не найдены | Различие клиента / среды; `frontend/Dockerfile:8–38`; `tools/k8s-smoke/up.sh:68–131` | D-002, D-019, D-023 |
| `rel_depl_63` (1489) | `ci_client_android` → `dns_gslb` | Разрешает активный endpoint и инициирует API-трафик / DNS 10.10.1.10:53 / 10.20.1.10:53; HTTPS 10.10.10.10:443 / 10.20.10.10:443 | Нативные клиенты не найдены | Различие клиента / среды; `frontend/Dockerfile:8–38`; `tools/k8s-smoke/up.sh:68–131` | D-002, D-019, D-023 |
| `rel_depl_64` (1492) | `ci_client_web` → `dns_gslb` | Разрешает активный endpoint и инициирует API-трафик / DNS 10.10.1.10:53 / 10.20.1.10:53; HTTPS 10.10.10.10:443 / 10.20.10.10:443 | Локальные браузерные URL / dev ingress, без GSLB | Различие клиента / среды; `frontend/Dockerfile:8–38`; `tools/k8s-smoke/up.sh:68–131` | D-002, D-019, D-023 |
| `rel_depl_65` (1495) | `ci_client_web_staff` → `dns_gslb` | Разрешает активный endpoint и инициирует API-трафик / DNS 10.10.1.10:53 / 10.20.1.10:53; HTTPS 10.10.10.10:443 / 10.20.10.10:443 | Локальные браузерные URL / dev ingress, без GSLB | Различие клиента / среды; `frontend/Dockerfile:8–38`; `tools/k8s-smoke/up.sh:68–131` | D-002, D-019, D-023 |
| `rel_depl_66` (1499) | `dc_passive` → `external_systems` | Исходящие интеграции после переключения ЦОД-2 в ACTIVE / HTTPS -> 198.51.100.10:443, 198.51.100.20:443, 198.51.100.30:443, 198.51.100.40:443, 192.0.2.10:443, 192.0.2.20:443; Kafka -> 192.0.2.30:9092 | Локальный mock и отдельные ingress callback; реальная переадресация поставщиков между ЦОД не установлена | Недостаточно данных; `deploy/compose/services/mock-externals.yml:2–27`; `deploy/values/payment.yaml:27–38` | D-018, D-023 |
| `rel_depl_67` (1502) | `external_systems` → `dc_passive` | Callbacks/webhooks после переключения ЦОД-2 в ACTIVE / HTTPS/Webhook -> payment-service 10.20.20.15:8080, delivery-service 10.20.20.16:8080; Kafka -> 10.20.40.10:9092 | Локальный mock и отдельные ingress callback; реальная переадресация поставщиков между ЦОД не установлена | Недостаточно данных; `deploy/compose/services/mock-externals.yml:2–27`; `deploy/values/payment.yaml:27–38` | D-018, D-023 |

`rel_depl_01`, `rel_depl_03` и `rel_depl_04` существуют в комментариях (A 279–281, 302–307). Push для их клиентов учитывается как `rel_con_2/5/6`. Это три исключения из числа активных связей, а не незакрытые deployment-строки.

### 5.4. Инвентарь размещения A и соответствия

| ID A (строка) | Тип / имя или цель | C и среда | Доказательство / D |
| --- | --- | --- | --- |
| `production` (714) | deploymentEnvironment "Production" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `active_group` (715) | deploymentGroup "ACTIVE" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `passive_group` (716) | deploymentGroup "PASSIVE" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `client_group` (717) | deploymentGroup "CLIENT" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `client_zone` (719) | deploymentNode "Клиентская зона" | Браузеры в dev; инфраструктура устройств вне репозитория | `frontend/Dockerfile:8–38`; D-002, D-019 |
| `client_ios` (728) | deploymentNode "iOS device" | Нативный runtime не найден | `frontend/Dockerfile:8–38`; D-002, D-019 |
| `ci_client_apple` (735) | containerInstance cont_mobileAppleApp client_group | Нативный runtime не найден | `frontend/Dockerfile:8–38`; D-002, D-019 |
| `client_android` (738) | deploymentNode "Android device" | Нативный runtime не найден | `frontend/Dockerfile:8–38`; D-002, D-019 |
| `ci_client_android` (745) | containerInstance cont_mobileAndroidApp client_group | Нативный runtime не найден | `frontend/Dockerfile:8–38`; D-002, D-019 |
| `client_web` (748) | deploymentNode "Browser — клиент" | Браузеры в dev; инфраструктура устройств вне репозитория | `frontend/Dockerfile:8–38`; D-002, D-019 |
| `ci_client_web` (755) | containerInstance cont_webApp client_group | Браузеры в dev; инфраструктура устройств вне репозитория | `frontend/Dockerfile:8–38`; D-002, D-019 |
| `client_web_staff` (758) | deploymentNode "Browser — персонал" | Браузеры в dev; инфраструктура устройств вне репозитория | `frontend/Dockerfile:8–38`; D-002, D-019 |
| `ci_client_web_staff` (765) | containerInstance cont_webAppStaff client_group | Браузеры в dev; инфраструктура устройств вне репозитория | `frontend/Dockerfile:8–38`; D-002, D-019 |
| `global_edge` (769) | deploymentNode "Глобальная пограничная зона" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `dns_gslb` (778) | infrastructureNode "DNS/GSLB" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `dc_active` (789) | deploymentNode "ЦОД-1 — ACTIVE" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `edge_active` (798) | deploymentNode "Пограничная зона ЦОД-1" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `anti_ddos_active` (806) | infrastructureNode "Anti-DDoS L3/L4" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `waf_active` (815) | infrastructureNode "WAF L7" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `lb_active` (824) | infrastructureNode "Load Balancer" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `k8s_active` (835) | deploymentNode "Kubernetes — ACTIVE" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_active_gateway` (844) | deploymentNode "api-gateway workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_active_gateway` (852) | containerInstance cont_apiGateway active_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_active_restaurant` (855) | deploymentNode "restaurant-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_active_restaurant` (863) | containerInstance cont_restaurantApi active_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_active_menu` (866) | deploymentNode "menu-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_active_menu` (874) | containerInstance cont_menuApi active_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_active_loyalty` (877) | deploymentNode "loyalty-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_active_loyalty` (885) | containerInstance cont_loyaltyApi active_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_active_orders` (888) | deploymentNode "orders-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_active_orders` (896) | containerInstance cont_ordersApi active_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_active_payments` (899) | deploymentNode "payment-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_active_payments` (907) | containerInstance cont_paymentsApi active_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_active_delivery` (910) | deploymentNode "delivery-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_active_delivery` (918) | containerInstance cont_deliveryApi active_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_active_auth` (921) | deploymentNode "auth-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_active_auth` (929) | containerInstance cont_authApi active_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_active_notification` (932) | deploymentNode "notification-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_active_notification` (940) | containerInstance cont_notificationApi active_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `db_layer_active` (944) | deploymentNode "Базы данных — PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_active_restaurant_db` (952) | deploymentNode "VM restaurant-db PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_active_restaurant_db` (959) | containerInstance db_restaurantDb active_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_active_menu_db` (962) | deploymentNode "VM menu-db PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_active_menu_db` (969) | containerInstance db_menuDb active_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_active_loyalty_db` (972) | deploymentNode "VM loyalty-db PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_active_loyalty_db` (979) | containerInstance db_loyaltyDb active_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_active_orders_db` (982) | deploymentNode "VM orders-db PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_active_orders_db` (989) | containerInstance db_ordersDb active_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_active_payments_db` (992) | deploymentNode "VM payment-db PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_active_payments_db` (999) | containerInstance db_paymentsDb active_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_active_delivery_db` (1002) | deploymentNode "VM delivery-db PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_active_delivery_db` (1009) | containerInstance db_deliveryDb active_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_active_auth_db` (1012) | deploymentNode "VM auth-db PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_active_auth_db` (1019) | containerInstance db_authDb active_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_active_notification_db` (1022) | deploymentNode "VM notification-db PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_active_notification_db` (1029) | containerInstance db_notificationDb active_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_active_delivery_redis` (1032) | deploymentNode "VM delivery-Redis PRIMARY" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_active_delivery_redis` (1039) | containerInstance db_deliveryRedis active_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `kafka_active` (1043) | deploymentNode "Kafka Cluster — ACTIVE" | Один совмещённый Kafka KRaft в Compose и отдельно в K8s dev; MM2 не установлен | `deploy/compose/infra.yml:8–84`; `deploy/k8s-dev/kafka.yaml:1–67`; D-023 |
| `kafka_brokers_active` (1054) | deploymentNode "Kafka brokers" | Один совмещённый Kafka KRaft в Compose и отдельно в K8s dev; MM2 не установлен | `deploy/compose/infra.yml:8–84`; `deploy/k8s-dev/kafka.yaml:1–67`; D-023 |
| `ci_active_kafka` (1063) | containerInstance cont_broker active_group | Один совмещённый Kafka KRaft в Compose и отдельно в K8s dev; MM2 не установлен | `deploy/compose/infra.yml:8–84`; `deploy/k8s-dev/kafka.yaml:1–67`; D-023 |
| `dc_passive` (1070) | deploymentNode "ЦОД-2 — PASSIVE" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `edge_passive` (1079) | deploymentNode "Пограничная зона ЦОД-2" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `anti_ddos_passive` (1087) | infrastructureNode "Anti-DDoS L3/L4" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `waf_passive` (1096) | infrastructureNode "WAF L7" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `lb_passive` (1105) | infrastructureNode "Load Balancer" | Группы и переключение двух ЦОД не установлены; локальный ingress только в dev | `tools/k8s-smoke/up.sh:68–131`; D-023 |
| `k8s_passive` (1116) | deploymentNode "Kubernetes — PASSIVE" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_passive_gateway` (1125) | deploymentNode "api-gateway workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_passive_gateway` (1133) | containerInstance cont_apiGateway passive_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_passive_restaurant` (1136) | deploymentNode "restaurant-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_passive_restaurant` (1144) | containerInstance cont_restaurantApi passive_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_passive_menu` (1147) | deploymentNode "menu-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_passive_menu` (1155) | containerInstance cont_menuApi passive_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_passive_loyalty` (1158) | deploymentNode "loyalty-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_passive_loyalty` (1166) | containerInstance cont_loyaltyApi passive_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_passive_orders` (1169) | deploymentNode "orders-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_passive_orders` (1177) | containerInstance cont_ordersApi passive_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_passive_payments` (1180) | deploymentNode "payment-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_passive_payments` (1188) | containerInstance cont_paymentsApi passive_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_passive_delivery` (1191) | deploymentNode "delivery-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_passive_delivery` (1199) | containerInstance cont_deliveryApi passive_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_passive_auth` (1202) | deploymentNode "auth-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_passive_auth` (1210) | containerInstance cont_authApi passive_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `wl_passive_notification` (1213) | deploymentNode "notification-service workload" | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `ci_passive_notification` (1221) | containerInstance cont_notificationApi passive_group | Дев Kubernetes и Helm; отдельные values, production-реплики и площадки не установлены | `deploy/charts/service/values.yaml:8–75`; `tools/k8s-smoke/up.sh:68–131`; D-023, D-025 |
| `db_layer_passive` (1225) | deploymentNode "Базы данных — REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_passive_restaurant_db` (1233) | deploymentNode "VM restaurant-db REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_passive_restaurant_db` (1240) | containerInstance db_restaurantDb passive_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_passive_menu_db` (1243) | deploymentNode "VM menu-db REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_passive_menu_db` (1250) | containerInstance db_menuDb passive_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_passive_loyalty_db` (1253) | deploymentNode "VM loyalty-db REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_passive_loyalty_db` (1260) | containerInstance db_loyaltyDb passive_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_passive_orders_db` (1263) | deploymentNode "VM orders-db REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_passive_orders_db` (1270) | containerInstance db_ordersDb passive_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_passive_payments_db` (1273) | deploymentNode "VM payment-db REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_passive_payments_db` (1280) | containerInstance db_paymentsDb passive_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_passive_delivery_db` (1283) | deploymentNode "VM delivery-db REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_passive_delivery_db` (1290) | containerInstance db_deliveryDb passive_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_passive_auth_db` (1293) | deploymentNode "VM auth-db REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_passive_auth_db` (1300) | containerInstance db_authDb passive_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_passive_notification_db` (1303) | deploymentNode "VM notification-db REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_passive_notification_db` (1310) | containerInstance db_notificationDb passive_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `vm_passive_delivery_redis` (1313) | deploymentNode "VM delivery-Redis REPLICA" | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `ci_passive_delivery_redis` (1320) | containerInstance db_deliveryRedis passive_group | Восемь БД и Redis в Compose; отдельных VM / реплик не установлено | `deploy/compose/postgres/init/01-databases.sh:2–10`; `deploy/compose/infra.yml:8–84`; D-022 |
| `kafka_passive` (1324) | deploymentNode "Kafka Cluster — PASSIVE" | Один совмещённый Kafka KRaft в Compose и отдельно в K8s dev; MM2 не установлен | `deploy/compose/infra.yml:8–84`; `deploy/k8s-dev/kafka.yaml:1–67`; D-023 |
| `kafka_brokers_passive` (1335) | deploymentNode "Kafka brokers" | Один совмещённый Kafka KRaft в Compose и отдельно в K8s dev; MM2 не установлен | `deploy/compose/infra.yml:8–84`; `deploy/k8s-dev/kafka.yaml:1–67`; D-023 |
| `ci_passive_kafka` (1344) | containerInstance cont_broker passive_group | Один совмещённый Kafka KRaft в Compose и отдельно в K8s dev; MM2 не установлен | `deploy/compose/infra.yml:8–84`; `deploy/k8s-dev/kafka.yaml:1–67`; D-023 |
| `mirrormaker2` (1351) | deploymentNode "MirrorMaker 2" | Один совмещённый Kafka KRaft в Compose и отдельно в K8s dev; MM2 не установлен | `deploy/compose/infra.yml:8–84`; `deploy/k8s-dev/kafka.yaml:1–67`; D-023 |
| `external_systems` (1363) | deploymentNode "Внешние системы" | В Compose отдельные модули внешнего симулятора, реальные места размещения не установлены | `tools/mock-externals/main.go:27–61`; D-018 |
| `ext_payment_gateway` (1368) | softwareSystemInstance sys_paymentGateway active_group | В Compose отдельные модули внешнего симулятора, реальные места размещения не установлены | `tools/mock-externals/main.go:27–61`; D-018 |
| `ext_fcm` (1375) | softwareSystemInstance sys_FCM active_group,client_group | В Compose отдельные модули внешнего симулятора, реальные места размещения не установлены | `tools/mock-externals/main.go:27–61`; D-018 |
| `ext_apple` (1382) | softwareSystemInstance sys_apple active_group,client_group | В Compose отдельные модули внешнего симулятора, реальные места размещения не установлены | `tools/mock-externals/main.go:27–61`; D-018 |
| `ext_huawei` (1389) | softwareSystemInstance sys_huawei active_group,client_group | В Compose отдельные модули внешнего симулятора, реальные места размещения не установлены | `tools/mock-externals/main.go:27–61`; D-018 |
| `ext_pos` (1396) | softwareSystemInstance sys_posSystem active_group | В Compose отдельные модули внешнего симулятора, реальные места размещения не установлены | `tools/mock-externals/main.go:27–61`; D-018 |
| `ext_maps` (1403) | softwareSystemInstance sys_maps client_group | Клиентский Tiles API | `frontend/packages/ui/src/MapPicker.tsx:35–74`; D-003 |
| `ext_delivery` (1411) | softwareSystemInstance sys_deliverySystem active_group | В Compose отдельные модули внешнего симулятора, реальные места размещения не установлены | `tools/mock-externals/main.go:27–61`; D-018 |
| `ext_production` (1418) | softwareSystemInstance sys_orderProductionSystem active_group | В Compose отдельные модули внешнего симулятора, реальные места размещения не установлены | `tools/mock-externals/main.go:27–61`; D-018 |

**Дополнительные размещения C.** Локальный Compose bridge, два Nginx-хоста SPA, init job, один контейнер внешних симуляторов, тома PostgreSQL/Kafka, опциональный Redis, сохранение JSON кухни в Observe, Prometheus и Grafana с отдельными томами, ограниченный K8s smoke, API/metrics listeners. Соответствия и доказательства в §§3, 4 и 5.2. B показывает Compose и Observe, Kubernetes остаётся за границей его deployment views.

В A у `container sys_orderSystem` исключены в основном дубликаты rel_depl_02/05–21/25–42. Исключения 22–24 для HTTP push закомментированы, возможны визуальные дубли 32–34. Deployment view включает SoftwareSystemInstance и исключает все 67 подробных rel_con; группы ограничивают автоматически спроецированные связи. Расположение узлов, цвет, форма, штрих и ширина, условные адреса и неиспользованные теги оформления требований к C не создают. GSLB смешивает разрешение имени и условное направление HTTPS, а стрелки MM2 отображают поток данных и не определяют инициатора соединения.

<!-- Контроль инвентаря A: container=23, containerInstance=42, deploymentEnvironment=1, deploymentGroup=3, deploymentNode=56, infrastructureNode=7, person=4, softwareSystem=9, softwareSystemInstance=8; logical_edges=67; deployment_edges=64; C_reverse_rows=21; C_component_reverse_rows=10. -->

Статусы строк §5.1: Не обнаружено — 9, Расширено — 3, Интерфейс изменён — 1, Подтверждено — 3, Сохранено логически, драйвер изменён — 8, Адаптер + mock — 12, Сохранено или расширено — 10, Заменён локальный маршрут/протокол — 2, Сохранено, семантика уточнена — 16, Подтверждено для mock — 3.


## 6. Реестр отклонений

| ID | Решение | Классификация | Сценарии | Существенность | Вердикт | Уверенность | Рекомендация |
| --- | --- | --- | --- | --- | --- | --- | --- |
| [D-001](#d-001) | Go и самостоятельные бинарники | Замена технологии, границы сохранены | S01, S03–S13 | Средняя | Зависит от условий | Высокая | Сохранить текущие границы сборки |
| [D-002](#d-002) | Клиенты Swift/Kotlin и две SPA | Частичное покрытие проектных каналов | S01, S02, S11 | Высокая при mobile scope | Зависит от условий | Высокая для дерева | Подтвердить востребованность native |
| [D-003](#d-003) | Карты, геопоиск и внешние статические ресурсы | Замена интеграции и новые зависимости | S01, S03, S09 | Средняя | Зависит от условий | Высокая | Сохранить независимый поиск и проверить доступность карты |
| [D-004](#d-004) | Оркестрация прав, JWKS и отзыв сессии | Расширение auth и trust boundary | S02, S04, S06, S07, S11 | Высокая | Предпочтительнее C для конкретных правил | Высокая | Сохранить разделение, определить окно отзыва |
| [D-005](#d-005) | Доступ гостя и восстановление | Новый scope и новые синхронные связи | S02, S03, S05, S07, S09 | Высокая | Предпочтительнее C при гостевых продажах | Высокая | Оставить гранты, проверить жизненный цикл PII |
| [D-006](#d-006) | Синхронный checkout с menu и restaurant | Добавлены две доменные зависимости | S01, S03, S09 | Высокая | Зависит от условий свежести | Высокая | Сохранить перепроверку, измерить доступность плеча |
| [D-007](#d-007) | Фиксация цены, модификаторов и expectedTotal | Уточнены денежный контракт и snapshot | S03, S04, S05 | Высокая | Предпочтительнее C при подтверждении цены покупателем | Высокая | Определить обязательность expectedTotal |
| [D-008](#d-008) | Автомат и сигнал готовности downstream | Уточнён жизненный цикл и два семейства событий | S03, S05–S10, S12 | Высокая | Предпочтительнее C для явных инвариантов | Высокая | Сохранить автомат, формализовать порядок между топиками |
| [D-009](#d-009) | Правила акций и локальная проекция | Уточнена граница вычисления, частичная функциональность | S04, S03 | Высокая | Зависит от freshness и промокодов | Высокая | Зафиксировать лаг и подтвердить scope промокодов |
| [D-010](#d-010) | Производство, допуск и ETA | Уточнение контракта, новый подписчик, mock | S05, S08, S09, S12 | Высокая | Зависит от внешнего контракта | Высокая для mock | Сохранить инварианты, проверить внешний E2E |
| [D-011](#d-011) | Онлайн-оплата и проекция заказа | Расширены контракт и пользовательская воронка | S05, S06 | Высокая | Предпочтительнее C для демо; зависит для PSP | Высокая по repo | Сохранить явную воронку, проверить возобновление оплаты |
| [D-012](#d-012) | Касса и выдача | Расширены модель платежа/операции персонала | S06, S07 | Высокая | Предпочтительнее C для подтверждаемой выдачи | Высокая | Оставить guards, сертифицировать POS |
| [D-013](#d-013) | Неопределённый платёж и компенсация | Новые механизмы сверки/отмены/возврата | S05, S06, S10, S12 | Критичная при реальных деньгах | Предпочтительнее C при доказанном PSP contract | Высокая для алгоритма, средняя для границ | Проверить late capture и повтор внешнего эффекта |
| [D-014](#d-014) | Заявка на доставку и согласование выдачи | Расширены состояние, оркестрация и отмена | S08–S10, S12 | Высокая | Зависит от риска преждевременного забора | Высокая | Оставить разделение, согласовать момент забора |
| [D-015](#d-015) | Ссылка курьеру и переход на POS | Расширение, денежный риск межпроекционной гонки | S06, S09, S10, S12 | Критичная при реальных деньгах | Зависит от контракта прекращения оплаты | Средняя по внешнему эффекту | Проверить позднее списание до включения fallback |
| [D-016](#d-016) | Координаты курьера и TTL | Уточнены polling/cache и локальный fallback | S09, S13 | Средняя | Зависит от профиля нагрузки | Высокая | Оставить TTL, валидировать scale-out |
| [D-017](#d-017) | Push токены, durable sender и отсутствие клиента | Расширение backend, частичное end-to-end покрытие | S11, S12 | Высокая при уведомлениях как канале SLA | Зависит от реальных клиентов и провайдеров | Высокая по wiring | Проверить реальные device consent и отправку |
| [D-018](#d-018) | Модульные симуляторы и режим MSW | Добавлены уровни тестового замещения | S01–S13 | Средняя для тестов, высокая для production parity | Зависит от среды | Высокая | Сохранить оба режима и отделить доказательства |
| [D-019](#d-019) | Два Nginx-хоста и Go-периметр | Разложение web runtime и расширение gateway | S01–S07, S11, S13 | Высокая для доступа, средняя для latency | Предпочтительнее C для конкретного локального периметра | Высокая | Сохранить route contract и уточнить rate scope |
| [D-020](#d-020) | Очередь персонала, факс, история и таймеры | Новые явно реализованные сценарии | S03, S07, S08, S10 | Средняя/высокая | Предпочтительнее C при фактическом scope | Высокая | Сохранить разделение staff/customer DTO |
| [D-021](#d-021) | Конверт Kafka, outbox/inbox, ordering и DLQ | Уточнение гарантий и эксплуатационный компромисс | S03–S13 | Высокая | Предпочтительнее C для устойчивости к сбоям, нужен контроль replay | Высокая по коду | Формализовать порядок и recovery |
| [D-022](#d-022) | Database-per-service и физическое размещение | Сохранены владельцы, изменён локальный failure domain | S03–S13 | Высокая для доступности | Зависит от среды/SLO | Высокая для Compose | Сохранить логические DB и определить уровень физической изоляции |
| [D-023](#d-023) | Целевой active/passive и доступные dev-топологии | Различие среды и неопределённость production | S12, S13 | Критичная при DR-требовании | Недостаточно данных | Высокая по конфигурации, низкая по production | Проверить требования и провести DR tabletop |
| [D-024](#d-024) | Метрики, корреляция и Observe | Добавлен эксплуатационный контур | S10–S13 | Высокая для обнаружения деградации | Предпочтительнее C для конкретной диагностики | Высокая по конфигу | Оставить метрики, определить сигналы end-to-end |
| [D-025](#d-025) | Контракты, миграции и проверяемый выпуск | Добавлена инфраструктура эволюции, CI и dev tooling | S01–S13 | Средняя | Предпочтительнее C для сопровождения | Высокая по репозиторию | Сохранить проверяемые контракты, добавить mixed-version rehearsal |

Связи решений: D-002 ↔ D-017/D-018 (успешная доставка push требует клиента), D-004 ↔ D-005/D-019 (права и периметр), D-006 ↔ D-007/D-009 (момент фиксации цены), D-008 ↔ D-010/D-013/D-014/D-021 (автомат и внешний порядок), D-015 ↔ D-011/D-012/D-013/D-014 (денежное переключение), D-021 ↔ D-022/D-023/D-024/D-025 (восстановление, эволюция и диагностика).

### D-001

**Go и самостоятельные бинарники.** Замена технологии, границы сохранены.

- **AS-DESIGNED.** `cont_restaurantApi`–`cont_notificationApi` (восемь доменов), Java/Spring Boot, JDBC; отдельный gateway.
- **AS-IMPLEMENTED.** `go.mod:1–27`, `deploy/docker/Dockerfile:7–43` и `services/*/cmd/*/main.go` подтверждают Go, net/http, pgx, franz-go и сборку разных executable. Общие пакеты компилируются в каждый процесс. Средствами Java исходный проект runtime не представлен.
- **AS-DOCUMENTED.** DSL 61–153 соответствует текущему Go-снимку; версия языка в B относится к go.mod/образу, не к запущенной машине.
- **Изменение по существу.** Поменялся стек и способ композиции, владельцы данных и сетевые доменные границы сохранились. Monorepo связан общими исходниками и CI.
- **Историческая причина.** Историческая причина замены Java не установлена. Для выбора franz-go указаны чистый Go без cgo, кросс-сборка и kfake в `docs/s0-foundation.md:18–26`; внедрение — `863bba9`.
- **Инженерное обоснование.** Гипотеза — единый лёгкий стек уменьшил число сборочных механизмов и дал переиспользуемые middleware. Доказаны общий Dockerfile и модули; сравнительных профилей JVM и Go нет.
- **Сценарии.** S01, S03–S13, трассировки в §7.
- **Плюсы и минусы A.** Зрелые интеграционные библиотеки и организация команды вокруг Spring возможны. Цена — освоение/эксплуатация JVM-стека; сравнимые latency и память неизвестны.
- **Плюсы и минусы C.** Один инструмент сборки и явный wiring упрощают чтение и типовую поставку. Доменные сервисы всё равно требуют совместимых wire-контрактов и сопровождения общего runtime-кода.
- **Существенность и риски.** Изменение общих пакетов затрагивает много бинарников; жёсткость контрактов влияет на независимость выпуска сильнее языка.
- **Требования и предпосылки.** Опыт команды, production-профили CPU/RSS/GC, требования к SLA и доступность библиотек интеграций.
- **Условия значимости.** Средняя.
- **Контрфактическая проверка.** Перенос одного сервиса на Spring возможен с теми же JSON/AsyncAPI, схемой и обработкой повторов. Потребуется второй toolchain и проверка совместимости переходов и webhook.
- **Вердикт.** Зависит от условий.
- **Рекомендация.** Сохранить текущие границы сборки.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** Высокая по стеку. Для технико-экономического выбора нужны паритетный профиль нагрузки и стоимость сопровождения.

### D-002

**Клиенты Swift/Kotlin и две SPA.** Частичное покрытие проектных каналов.

- **AS-DESIGNED.** `cont_mobileAppleApp`, `cont_mobileAndroidApp`, `cont_webApp`, `cont_webAppStaff`; rel_con_1–12, 45–48.
- **AS-IMPLEMENTED.** React SPA по `frontend/package.json:1–16`, `frontend/apps/*/src/app/App.tsx` и `frontend/Dockerfile:8–38`. В обследованных путях нет Swift/Kotlin targets и приложения, принимающего мобильные push. Мобильный браузер возможен, это другой канал доставки возможностей.
- **AS-DOCUMENTED.** `customer`, `staffApp`, `customerHost`, `staffHost`; отсутствие native соответствует выбранному локальному scope (DOC-001).
- **Изменение по существу.** Убраны проектные мобильные поверхности из охвата фактического репозитория. Desktop/mobile web может покрывать просмотр и заказ, native push/разрешения — отдельный сценарий.
- **Историческая причина.** `b0bee53` и `826e0b8` фиксируют введение web-поверхностей. Историческая причина отсутствия native не установлена.
- **Инженерное обоснование.** Гипотеза — web даёт быстрый доступ без установки и повторное использование UI. Ни решение об исключении мобильного scope, ни отдельный мобильный репозиторий не найдены.
- **Сценарии.** S01, S02, S11, трассировки в §7.
- **Плюсы и минусы A.** Нативный SDK, push и управление приложением на устройстве; две платформы, сборки и обратная совместимость версий.
- **Плюсы и минусы C.** Одна web-сборка на аудиторию, мгновенное обновление, сценарии гостя; отсутствует доказанная native доставка и offline use case.
- **Существенность и риски.** При требовании мобильных уведомлений потеря канала затрагивает всех потенциальных клиентов этого канала; фактический охват неизвестен.
- **Требования и предпосылки.** Подтвердить потребность в native, offline и push, состав аудитории.
- **Условия значимости.** Высокая при mobile scope.
- **Контрфактическая проверка.** Можно добавить native поверх существующего API. Нужны SDK, release/signing, consent и регистрация токена, deep links, регрессии auth и оплаты.
- **Вердикт.** Зависит от условий.
- **Рекомендация.** Подтвердить востребованность native.
- **Уверенность.** Высокая для дерева.
- **Уверенность и проверка.** Высокая в снимке; проверить официальные репозитории и пользовательские сценарии за его границами.

### D-003

**Карты, геопоиск и внешние статические ресурсы.** Замена интеграции и новые зависимости.

- **AS-DESIGNED.** `sys_maps`, rel_con_3/7/9 — клиентский Mapkit, условия отказа не определены.
- **AS-IMPLEMENTED.** `frontend/packages/ui/src/MapPicker.tsx:9–76` — Leaflet и Tiles API с ключом, без ключа отдельная ветка; `frontend/apps/web-app/src/pages/Home.tsx:63–115` — геолокация/альтернативный выбор; `services/restaurant/internal/geocode/geocode.go:27–45` — локальный центроид. Фото берутся по imageUrl, Google Fonts и внешние хосты согласуются с `frontend/nginx.conf.template` CSP.
- **AS-DOCUMENTED.** `maps`, `images`, `fonts` и связи 206–208, 221–224; DOC-004 о различии загрузки статического ресурса и серверной интеграции.
- **Изменение по существу.** Подложка, ввод координат и переход за маршрутом распределены в браузере. Текстовый поиск за границей геокодера городов и маршрутизация доставки из SDK не установлены.
- **Историческая причина.** `016bad3` фиксирует переход на бесплатный Tiles API; дифф MapPicker и README подтверждает замену. Почему был выбран исходный Mapkit — не установлено.
- **Инженерное обоснование.** Tiles API нужен для отображения, а геометрический выбор и поиск могут работать отдельно от маршрутного SDK. В пользу решения независимые браузерные и серверные ветки; против — специфика ключа/доступности тайлов.
- **Сценарии.** S01, S03, S09, трассировки в §7.
- **Плюсы и минусы A.** SDK может дать поиск/маршруты в одном интерфейсе; стоимость лицензии, версия SDK и свойства API не описаны.
- **Плюсы и минусы C.** Простая подложка и локальная выдача списка; внешний tiles/font/image трафик, политика домена для браузерного ключа и поведение без геолокации.
- **Существенность и риски.** При отказе карты сценарий должен оставаться доступен с ручным вводом. Утечка точной геопозиции зависит от политики запроса тайлов и переходов.
- **Требования и предпосылки.** Поддерживаемые браузеры, HTTPS/разрешения, лимиты и условия лицензии, география и SLA.
- **Условия значимости.** Средняя.
- **Контрфактическая проверка.** Подключение нативного/веб SDK меняет UI, CSP, настройки ключей и E2E; хранение координат и проверку радиуса можно сохранить.
- **Вердикт.** Зависит от условий.
- **Рекомендация.** Сохранить независимый поиск и проверить доступность карты.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** Статическая высокая; `frontend/apps/web-app/src/__tests__/map.test.tsx` прочитан. Квоты, геолокация и fallback в живом браузере требуют проверки.

### D-004

**Оркестрация прав, JWKS и отзыв сессии.** Расширение auth и trust boundary.

- **AS-DESIGNED.** `cont_authApi`, `db_authDb`, rel_con_30/40 и роли user_staff2/3. Политика по ресурсу, отзыв и распространение ключей не заданы.
- **AS-IMPLEMENTED.** `services/auth/cmd/auth-service/main.go:55–89` — RSA JWT/JWKS и DB; `services/auth/internal/domain/authorize.go:53–109` — роли и привязки; `pkg/authclient/authclient.go:150–187` — режимы dev/jwks; `services/gateway/internal/gateway/gateway.go:139–255` — публичный/опциональный/защищённый режим и introspection sensitive; `services/loyalty/internal/authz/authz.go:60–138` — проверка правила через auth или claims в dev. Staff actions ограничены рестораном на уровне services.
- **AS-DOCUMENTED.** `authPolicy`, `gwJwt`, `gwIntrospect`, связи 227/235–241. Совпадает для полного Compose, срезы и TTL следует обозначать (DOC-003).
- **Изменение по существу.** Локальная криптопроверка в каждом сервисе, дополнительное решение для чувствительных операций, доверенная конфигурация для dev. Ротация refresh не означает мгновенную инвалидность каждого старого bearer на каждом маршруте.
- **Историческая причина.** Внедрение периметра есть в `3bdf288` и тестах `a8e7382`; историческая причина конкретных TTL не установлена.
- **Инженерное обоснование.** Гипотеза — split JWT/introspect снижает число HTTP-проверок без отказа от selective revoke. Кэш уменьшает нагрузку ценой окна свежести; auth становится зависимостью sensitive/loyalty.
- **Сценарии.** S02, S04, S06, S07, S11, трассировки в §7.
- **Плюсы и минусы A.** Модель изолирует auth как домен и допускает разные реализации проверки. Не определены scope токенов, отзыв или связность при отказе auth.
- **Плюсы и минусы C.** Понятные ACL, возможность пережить краткий отказ JWKS на загруженном ключе, аудит части мутаций. Положительные кэши и local claims допускают временно устаревшие сведения; dev-заголовки доверены в локальном режиме.
- **Существенность и риски.** При неверной настройке режима или сети прямой доступ к сервису меняет trust boundary; при отзыве требуется оценивать по каждой группе endpoint. Общий auth частично увеличивает blast radius.
- **Требования и предпосылки.** SLA отзыва, доверенные сети/proxy, ротация ключей, политика доступа HQ и независимый аудит данных.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** Буквальное A требует спроектировать политику. Замена локальной проверки центральной на каждом запросе упрощает связывание отзыва с запросом, но добавляет горячий сетевой переход.
- **Вердикт.** Предпочтительнее C для конкретных правил.
- **Рекомендация.** Сохранить разделение, определить окно отзыва.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** Высокая по коду. Проверить ротацию, отказ auth при горячем/холодном кэше и матрицу ролей/ресторанов; `gateway_test.go` и тесты auth прочитаны.

### D-005

**Доступ гостя и восстановление.** Новый scope и новые синхронные связи.

- **AS-DESIGNED.** `user_client`, `cont_ordersApi`, `cont_authApi`; анонимные grants, восстановление и их проверки в payment/delivery не определены.
- **AS-IMPLEMENTED.** `services/orders/internal/service/guest_access.go:17–98`, `services/orders/internal/store/guest_access.go:8–31`, `services/orders/migrations/008_guest_access.sql`, `pkg/guestaccess/access.go:26–120` — ключ по заказу, хеш в БД, cookie, одноразовое погашение кода, internal verification. Payment и delivery вызывают orders при гостевом доступе; корзина гостя остаётся доступной по непрозрачному ID (`services/orders/internal/service/cart.go:110–119`, `domain/order.go:273)).
- **AS-DOCUMENTED.** `ordGuest`, `customerGuest`, 245–246; описание близко к C, клиентский localStorage только для удобства (DOC-005).
- **Изменение по существу.** Отдельный capability на чтение заказа. У orders появляется синхронная роль при доступе гостя к оплате и доставке. Чужой заказ скрывается, отказ verifier даёт 503.
- **Историческая причина.** `16dda7c` фиксирует цель «защитить гостевые заказы отзывным ключом» и изменения SQL/HTTP; подробная эксплуатация в `docs/guest-order-access.md`.
- **Инженерное обоснование.** Серверный отзыв и узкая роль у второго сервиса полезны при обращении с адресом и оплатой. Цена — дополнительная сеть и универсальный backend заказа как точка принятия решений.
- **Сценарии.** S02, S03, S05, S07, S09, трассировки в §7.
- **Плюсы и минусы A.** В модели канал оформления прост; режим без учётки и восстановление остаются открытыми задачами.
- **Плюсы и минусы C.** Отдельный ключ, одноразовый код и объектная проверка; при недоступности orders часть чтения в других доменах недоступна, дополнительные refresh/recovery и риск загрязнения логов требуют контроля.
- **Существенность и риски.** Утеря ключа или невыдача кода ведут к потере самообслуживания. Для корзины область доступа отличается от заказа, хранение контакта и TTL заслуживают отдельной проверки.
- **Требования и предпосылки.** Сроки retention корзин, заказов, Kafka и логов, правила поддержки гостя, каналы выдачи кода.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** При обязательном логине удалить guest-capability можно только после маршрута миграции уже созданных гостевых заказов; альтернатива — короткоживущий signed grant с обоснованным окном отзыва.
- **Вердикт.** Предпочтительнее C при гостевых продажах.
- **Рекомендация.** Оставить гранты, проверить жизненный цикл PII.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** `services/orders/internal/httpapi/guest_access_test.go:21` и `frontend/apps/web-app/e2e/guest-order.spec.ts` описывают жизненный цикл; DB/E2E здесь не запускались.

### D-006

**Синхронный checkout с menu и restaurant.** Добавлены две доменные зависимости.

- **AS-DESIGNED.** `cont_ordersApi`, `cont_menuApi`, `cont_restaurantApi`, rel_con_13/14/16/35/36/38; откуда checkout получает актуальную доступность, не определено.
- **AS-IMPLEMENTED.** `services/orders/cmd/orders-service/main.go:93–123` связывает HTTP clients; `services/orders/internal/service/order.go:93–118,218–279` проверяет открытие, доставку и актуальные позиции до транзакции; `services/menu/internal/domain/validate.go:58–101` вычисляет позиции/модификаторы; изменения корзины требуют revision под lock в orders.
- **AS-DOCUMENTED.** `ordClients`, 242–243: ответственность и стрелки корректны.
- **Изменение по существу.** Checkout согласует актуальность чтением по сети. Разнесённые чтения не образуют атомарный snapshot меню и ресторана; наличие товара и резервирование производственной мощности не доказаны.
- **Историческая причина.** `8e8b50f`, `d67b0bd`, `453dc9b` фиксируют семантику и изменения площадки checkout; историческая причина выбора REST вместо локальной проекции не установлена.
- **Инженерное обоснование.** Гипотеза — сохранить владение каталогами и сильнее ограничить устаревшие заказы без третьей системы. Правила проверяются владельцами, возможен каскад при их отказе.
- **Сценарии.** S01, S03, S09, трассировки в §7.
- **Плюсы и минусы A.** Минимум явных зависимостей заказа, высокая свобода реализации. Проверка актуальности и поведение при отказе не прослеживаются.
- **Плюсы и минусы C.** Клиент получает предметные ошибки и пересчёт, HTTP не держится внутри основной записи заказа для ключевой проверки. Дополнительные переходы увеличивают хвост latency, между чтениями и коммитом сохраняется окно изменения.
- **Существенность и риски.** Отказ menu или restaurant останавливает checkout соответствующих запросов. Это явный компромисс, а гонка времени проверки требует бизнес-допусков.
- **Требования и предпосылки.** Допустимая давность цен и стоп-листа, наличие резерва, latency budget, режим при деградации.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** При удалении HTTP связи нужен материализованный каталог, версия котировки или перенос решения к владельцу; миграция/backfill, договор о stale, проверка конфликтов обязательны.
- **Вердикт.** Зависит от условий свежести.
- **Рекомендация.** Сохранить перепроверку, измерить доступность плеча.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** Высокая статически. `TestStopListAndPriceChangeAtOrderTime` и `TestCreateOrderRechecksZone` прочитаны, база не запускалась.

### D-007

**Фиксация цены, модификаторов и expectedTotal.** Уточнены денежный контракт и snapshot.

- **AS-DESIGNED.** `cont_menuApi`, `cont_ordersApi`, `cont_loyaltyApi`, rel_con_14–16/53–54. Единицы денег и перенос условий в заказ не заданы.
- **AS-IMPLEMENTED.** `services/orders/internal/service/order.go:120–141,218–279`, `services/orders/migrations/007_modifier_snapshot.sql`, `services/orders/internal/domain/order.go:124–158,261–273`; сумма в minor units, snapshots цены/модификаторов, скидок и итогов, опциональный expectedTotal и штатный 409. Payment берёт сумму из orders.state, а не из браузера (`services/payment/internal/service/consumer.go:47–70`).
- **AS-DOCUMENTED.** ordCart, ordStore, payStore корректно показывают владение; транзакционные условия опущены на L2.
- **Изменение по существу.** Исторический заказ не пересчитывается по текущему меню; клиент может обнаружить несовпадение суммы, если передал expectedTotal. Это не гарантия актуальной версии промо на момент записи.
- **Историческая причина.** `5390718` и `3e16b57` подтверждают мотивированный снимок модификаторов (долг №81). Представление денег заявлено как ADR-13 в `docs/s0-foundation.md:28–30`.
- **Инженерное обоснование.** Конечная цена и история сохраняются при переименовании каталога, сравнение integer детерминировано. Цена — схема снимков и обновление wire-клиентов.
- **Сценарии.** S03, S04, S05, трассировки в §7.
- **Плюсы и минусы A.** Простое разделение меню и заказа. Можно реализовать разные модели котировки, но невозможно вывести поведение при изменениях цены.
- **Плюсы и минусы C.** Прозрачная история и смена цены через подтверждение, устойчивость к изменению каталога после покупки. Протокол с optional total и без резервирования имеет разный уровень гарантии для разных клиентов.
- **Существенность и риски.** Неявная смена итогов для клиентов, не передавших expectedTotal; обновление корзины и повтор требуют согласования UX.
- **Требования и предпосылки.** Требование юридического/продуктового закрепления котировки, валюты, округление и лимиты суммы.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** Перенос к versioned quote и обязательной сумме меняет API, совместимость клиентов и хранение исторических условий; существующий snapshot стоит сохранить.
- **Вердикт.** Предпочтительнее C при подтверждении цены покупателем.
- **Рекомендация.** Определить обязательность expectedTotal.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** `services/orders/internal/service/promotions_test.go:221`, `services/orders/internal/service/modifiers_test.go:34–68` прочитаны. Нужны конкурентные изменения цены и повтор запроса через несколько экземпляров.

### D-008

**Автомат и сигнал готовности downstream.** Уточнён жизненный цикл и два семейства событий.

- **AS-DESIGNED.** rel_con_49–50/55/58/60/63–67; проект показывает два вида выходных потоков, условия принятия и начала действий не определены.
- **AS-IMPLEMENTED.** `services/orders/internal/domain/status.go:8–39`, `services/orders/internal/service/order.go:153–198,490–539`, `services/orders/internal/service/payments.go:56–118`, `services/orders/internal/service/janitor.go:16–78`. Pending для online, accepted для оплаты при выдаче; paid переводит заказ и обновляет state; status содержит переходы, письменно публикуется через outbox.
- **AS-DOCUMENTED.** `ordLife`, `ordConsumer`, `ordOutbox`, `kState` и `kStatus` совпадают на уровне ответственности; cross-topic гарантия отсутствует.
- **Изменение по существу.** Orders — источник пользовательского статуса. Часть подписчиков допускает эффекты по state, часть корректирует их реакцией на status. Атомарна запись в свою БД, публикации разных топиков могут наблюдаться в ином порядке.
- **Историческая причина.** `61169e4` (семантика производства и ЖЦ S4) и `d67b0bd` (ядро переходов), комментарий ADR-10 в `services/orders/internal/service/order.go:178` объясняет разделение снимка и статуса.
- **Инженерное обоснование.** Snapshot удобен для критерия допуска и восстановления, status — для истории/реакции, но требует согласования конкурирующих фактов.
- **Сценарии.** S03, S05–S10, S12, трассировки в §7.
- **Плюсы и минусы A.** Потоки и доменная модель независимы от реализации. Отсутствие автомата оставляет неопределённым, кто принимает решение и когда.
- **Плюсы и минусы C.** Под блокировкой защищены переходы и дедлайны, отдельные projection guards. Добавлены reconciliation и риск расхождения представлений при reordered событиях.
- **Существенность и риски.** Одни потребители видят paid state до cancelled status; проявление зависит от расписания, брокера и внешнего rollback. См. D-010/D-013/D-021.
- **Требования и предпосылки.** Допустимость работы до оплаты, cutoff отмены и допустимая задержка публикации.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** Один поток агрегата или явные versioned команды могут дать более простую причинность. Миграция требует dual-read/publish, пересчёта проекций и защиты от дублей.
- **Вердикт.** Предпочтительнее C для явных инвариантов.
- **Рекомендация.** Сохранить автомат, формализовать порядок между топиками.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** Таблица переходов проверяется тестами домена; DB-тесты `services/orders/internal/service/payments_test.go:119–190` и `services/orders/internal/service/outbox_test.go:33` прочитаны. Межтопиковые перестановки с crash нужны отдельно.

### D-009

**Правила акций и локальная проекция.** Уточнена граница вычисления, частичная функциональность.

- **AS-DESIGNED.** `cont_loyaltyApi` включает «промокоды», rel_con_11/12/37/53/54. Передача правил задана, где и когда применяются код/правила, не задано.
- **AS-IMPLEMENTED.** `services/loyalty/internal/service/service.go:169–184,270–393` фиксирует историю, версии, конфликты и outbox, `services/orders/internal/service/discount.go:43–81,108–155` — versioned replica, кэш и fallback последнего снимка, `services/orders/internal/domain/discount.go:90–232` — применимость, порядок, caps и округление. Полноценный ввод/погашение промокода не найден, gift ограничен OpenAPI (`contracts/openapi/loyalty.yaml:465`) и игнорируется расчётом.
- **AS-DOCUMENTED.** `loyalty`, ordStore, kPromo и связь 239; UI и DTO не показывают проектный coupon flow.
- **Изменение по существу.** Владелец правил — loyalty, вычисления и snapshot у orders. Национальная и локальная применимость и роли реализованы. Eventual consistency на пути обновления; локальная инвалидация кэша происходит до коммита inbox и не транслируется всем экземплярам.
- **Историческая причина.** `859db53` и `de73b46` фиксируют контракт S8 и авторизацию по auth. Историческая причина отказа от кода и выбора TTL не установлена.
- **Инженерное обоснование.** Расчёт у заказа снижает синхронность и использует точный snapshot корзины; по коду возможно окно с предыдущей версией. Требование строго применить текущую национальную акцию потребовало бы другого протокола.
- **Сценарии.** S04, S03, трассировки в §7.
- **Плюсы и минусы A.** Шина правил допускает такую же проекцию и другие способы; заявлен шире функциональный охват, условия погашения и конкуренция не определены.
- **Плюсы и минусы C.** Checkout работает при недоступном loyalty, есть аудит, версии и конфликт правил. Витрина и оформление могут показывать разные суммы; подарок и ввод кода не входят в наблюдаемое поведение.
- **Существенность и риски.** Публикация ACTIVE подтверждает запись в loyalty до применения во всех orders; благоприятный либо неблагоприятный клиенту результат при lag зависит от акции.
- **Требования и предпосылки.** Допустимый business lag, правила stacking, budget купона, разовое погашение и режим checkout при stale replica.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** Синхронная котировка или versioned quote сокращает окно, но вводит сеть и согласует сроки фиксации/обновления. Одноразовый купон требует отдельной модели погашения и компенсации.
- **Вердикт.** Зависит от freshness и промокодов.
- **Рекомендация.** Зафиксировать лаг и подтвердить scope промокодов.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** `services/orders/internal/service/promotions_test.go:58–240` прочитан. Проверить два orders-инстанса, отложенный коммит и replay compacted topic.

### D-010

**Производство, допуск и ETA.** Уточнение контракта, новый подписчик, mock.

- **AS-DESIGNED.** `sys_orderProductionSystem`, rel_con_55–57/65–66. Приём заказа, статусы и загрузка заданы, очередь, условия старта, отмена и восстановление не определены.
- **AS-IMPLEMENTED.** `tools/mock-externals/mock/production.go:241–345,394–452,518–628` — фильтр paid/без предоплаты, revision guard, отмена из orders.status, pending event и симуляция блюд/lead time. `tools/mock-externals/mock/production_store.go:20–88` — сохранение состояния с опциональным файлом. `services/orders/internal/service/production.go:49–154` агрегирует блюдо и сохраняет lead time, `services/orders/internal/service/order.go:330–418` вычисляет ETA с fallback. Отдельная реальная производственная реализация не обнаружена.
- **AS-DOCUMENTED.** Снимок и listener показаны в B 22–23, 262, 465–469. DOC-006 — отображать профиль стойкости и роль фактического провайдера.
- **Изменение по существу.** Проектные стрелки реализованы в mock. Дополнительно выбран фильтр приёма, журнал прогресса и погашение отмены по независимому топику.
- **Историческая причина.** `3c57de3`/ `3c21ff9` реализуют тестовый обмен; `37a4ea4` и `a2db9df` подтверждают добавление восстановления и тестирование replay/перезапуска.
- **Инженерное обоснование.** Симуляция позволяет тестировать порядок/повторы без доступа к кухне; локальный JSON воспроизводит рестарт одного процесса, не даёт HA и полной модели загрузки кухни.
- **Сценарии.** S05, S08, S09, S12, трассировки в §7.
- **Плюсы и минусы A.** Реальная внешняя ответственность и правдоподобный канал для долгих операций. Условия допуска, тайм-ауты и защита от доставки после отмены неизвестны.
- **Плюсы и минусы C.** Против повторов работают ревизии и состояние, заказ не переходит из pending по событию блюда. Приход отмены позже допуска может оставить физическое действие; mock lifecycle вообще не доказательство кухни.
- **Существенность и риски.** Задержка отмены, ложный ETA и общий mock blast radius. У mock собственный consumer с логированием bad payload и отдельным retry записи, а не стандартный inbox/DLQ.
- **Требования и предпосылки.** Договор об owner/order key, фазе commit и отмене, условиях pin/replay и наблюдаемости реального производства.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** Подключение поставщика сохраняет топики при совместимой схеме, потребует безопасного backfill, контрактной проверки и replay на ограниченном наборе заказов.
- **Вердикт.** Зависит от внешнего контракта.
- **Рекомендация.** Сохранить инварианты, проверить внешний E2E.
- **Уверенность.** Высокая для mock.
- **Уверенность и проверка.** Высокая по коду и unit `TestProductionRestoresProgressAndRetriesSameSnapshot`, `TestProductionCancellationBeforeAdmissionSurvivesRestart`. Реальная кухня и Kafka/PG-интеграция в этом запуске не проверены.

### D-011

**Онлайн-оплата и проекция заказа.** Расширены контракт и пользовательская воронка.

- **AS-DESIGNED.** rel_con_17–20/39/49–52/58/67; link назван, публикация в Kafka семантически ведёт к delivery, а ссылка браузера не описана.
- **AS-IMPLEMENTED.** `services/payment/internal/service/initiate.go:19–95,154–234,237–295` — replica wait, локальная попытка со стабильным ключом и PSP Create; `services/payment/internal/service/events.go:76–85` — Kafka-link для courier. В `frontend/apps/web-app/src/pages/Order.tsx:203–261` registry, callback polling и redirect/poll. API-инициация связана с моделью оплаты и eventual availability. У PSP нет подтверждённого внешнего production-контракта в этом снимке.
- **AS-DOCUMENTED.** `payment` 108–120, customerOrders, 231/257–258/263/470; роль mock и режим доставки ссылки различимы.
- **Изменение по существу.** Payment принимает запрос клиента онлайн и автоматически инициирует оплату курьеру по снимку. Заказ и платёж — разные процессы и разные подтверждения. Ссылка не подтверждает оплату.
- **Историческая причина.** `55c32f1` — введение PSP mock и reconciler; `8adf1f8` обосновывает bounded wait для только что оформленного заказа.
- **Инженерное обоснование.** Локальная проекция исключает чтение orders для базовых платёжных данных, но клиент может прийти до Kafka; bounded wait скрывает короткий lag ценой запросов к БД. Для гостя всё равно есть verifier.
- **Сценарии.** S05, S06, трассировки в §7.
- **Плюсы и минусы A.** Синхронный PSP и обратный webhook заданы, связь потребителей ясна. Роль клиента и время готовности платёжных данных неизвестны.
- **Плюсы и минусы C.** Защита от второй попытки и повтор после lag, понятный unknown. После возврата или перезахода живой PSP URL не всегда прозрачно возобновляется в UI; см. комментарий и ветки `frontend/apps/web-app/src/pages/Order.tsx:218–257`.
- **Существенность и риски.** Ожидание при лаге держит HTTP-запросы; при длительном лаге 404/Retry-After или disabled button. Реальные redirect, webhook и реестр продавца не проверены.
- **Требования и предпосылки.** UX повторного открытия оплаты, PSP contract, сроки жизни ссылки, нагрузка массового checkout.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** Для строгой read-your-writes можно передать подтверждённый payment intent при оформлении или специфически читать orders. Это усложняет авторизацию и добавляет сеть/координацию времени.
- **Вердикт.** Предпочтительнее C для демо; зависит для PSP.
- **Рекомендация.** Сохранить явную воронку, проверить возобновление оплаты.
- **Уверенность.** Высокая по repo.
- **Уверенность и проверка.** Высокая по wiring. Проверить loss of response, новый браузер, редирект и callbacks с контрактным поставщиком.

### D-012

**Касса и выдача.** Расширены модель платежа/операции персонала.

- **AS-DESIGNED.** rel_con_17/21/22/39/44; наличные/терминал и фискализация обозначены, момент разрешения выдачи не определён.
- **AS-IMPLEMENTED.** `services/payment/internal/service/staff.go:71–121` — роль, ресторан, tender cash/card, способ POS; `apply.go:36–88,129–185` — signed webhook через HTTP, сверка, фискальный результат; `services/orders/internal/service/staff.go:92–149` — ready + paid и handover в одной транзакции. `tools/mock-externals/mock/payment.go` реализует профиль POS. Каждая «касса» зависит от проекции заказа и PSP/POS HTTP.
- **AS-DOCUMENTED.** staffOrders, payHttp, mockPos 20, 231/263/266. В UI явно есть ожидание, пока orders увидит paid.
- **Изменение по существу.** Фискальные поля и подтверждение оплаты принадлежат payment, выдача — orders. Асинхронный подтверждённый платёж отличается от нажатия кнопки/склада.
- **Историческая причина.** `5fe5e8f` — исходная детализация S6; `88906ec` фиксирует исправление зависшего UI ожидания кассы. Мотивация конкретного протокола интеграции с реальной кассой не установлена.
- **Инженерное обоснование.** Разделить фактическое списание, фискальный результат и выдачу — контролируемый денежный инвариант. Синхронный вызов POS не гарантирует завершение.
- **Сценарии.** S06, S07, трассировки в §7.
- **Плюсы и минусы A.** Терминальная и кассовая интеграция выделены. Нет соглашения о дубликатах, сверке и возврате.
- **Плюсы и минусы C.** ID попытки и блокировки, подтверждение роли и проверки ready/paid. При задержке оператор ждёт обновления; нет доказательства реального fiscal device и юридически значимого чека.
- **Существенность и риски.** Вручение физически вне транзакции. Потеря ответа между выдачей и фиксацией может потребовать ручной сверки.
- **Требования и предпосылки.** Оборудование, прошивки, требования к fiscal metadata, поведение при offline.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** Дать orders подтверждать оплату синхронно у кассы означало бы смешать владение и принимать vendor latency в staff API. Нужна миграция взаимодействий и статусов.
- **Вердикт.** Предпочтительнее C для подтверждаемой выдачи.
- **Рекомендация.** Оставить guards, сертифицировать POS.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** `services/orders/internal/service/staff_test.go:189–324`, `tools/mock-externals/mock/payment_test.go:425` прочитаны; проверка железа и PG-тесты здесь отсутствуют.

### D-013

**Неопределённый платёж и компенсация.** Новые механизмы сверки/отмены/возврата.

- **AS-DESIGNED.** rel_con_19/20/52/58/67 задают запрос статуса и callbacks. Состояние unknown, политика повторов и денежный возврат не заданы.
- **AS-IMPLEMENTED.** `services/payment/migrations/001_init.sql:26–58` — уникальность одного live/paid и refs; `services/payment/internal/service/initiate.go:191–295` — попытка до I/O, unknown при неопределённом исходе; `services/payment/internal/service/reconcile.go:49–221`, `services/payment/internal/service/refund.go:27–143` — сверка, поздний paid, отмена и refund; `services/payment/internal/service/apply.go:129–185` — сигнатурная проверка в HTTP плюс транзакционная дедупликация по источнику. `services/orders/internal/service/payments.go:71–118` не оживляет отменённый заказ.
- **AS-DOCUMENTED.** `payment`, pay reconciler/outbox, ordJanitor. Модель не показывает окно между эффекторами и отказами.
- **Изменение по существу.** Локальная атомарность, внешние эффекты через стабильные ключи и компенсацию. Внешний идемпотентный Create/Refund — зависимость, а не свойство pgx или Kafka. Возможность отличить retryable timeout от окончательного decline зависит от поставщика.
- **Историческая причина.** `55c32f1` явно вводит reconciler и подписанные webhooks, `5fe5e8f` фиксирует сценарии отмены/возврата. Историческая причина конкретных окон ожидания не установлена.
- **Инженерное обоснование.** Запись попытки перед PSP устраняет часть «успешный платёж без локальной записи». Плата — очередь сверок, управление сроками и разрыв между статусом заказа и фактами PSP.
- **Сценарии.** S05, S06, S10, S12, трассировки в §7.
- **Плюсы и минусы A.** Poll и webhook — две независимые точки наблюдения. При потере ответа результат для пользователя, защита от повторной оплаты и компенсация неизвестны.
- **Плюсы и минусы C.** При unknown повтор блокируется, expiry учитывает grace, late capture может вести к возврату. Один paid индекс ограничивает видимое DB-состояние, а завершение возврата гарантируют только PSP и операционный процесс. Callback сверяет сумму, когда она передана.
- **Существенность и риски.** Расхождение реестров при позднем callback, ошибках refund и внешних операциях после смены роли платежа. Локально подписанная корректная интеграция отличается от доказанного SLA возврата.
- **Требования и предпосылки.** Идемпотентность и retention ключей PSP/POS, время финализации отмены, settlement-файлы, аудит, access control.
- **Условия значимости.** Критичная при реальных деньгах.
- **Контрфактическая проверка.** Упростить до polling/webhook A возможно, если исключить амбивалентный исход договором; иначе понадобится тот же механизм сверки или операторский ledger.
- **Вердикт.** Предпочтительнее C при доказанном PSP contract.
- **Рекомендация.** Проверить late capture и повтор внешнего эффекта.
- **Уверенность.** Высокая для алгоритма, средняя для границ.
- **Уверенность и проверка.** `TestPaidAfterCancellationDoesNotReviveOrder`, `TestRefundFailedThenRefunded` описывают части протокола. Необходимы потеря ответа после PSP commit, задержка Kafka и восстановление refund.

### D-014

**Заявка на доставку и согласование выдачи.** Расширены состояние, оркестрация и отмена.

- **AS-DESIGNED.** `cont_deliveryApi`, rel_con_25/27/29/60–62: поиск, status, webhook. Момент вызова и критерии завершения не указаны.
- **AS-IMPLEMENTED.** `services/delivery/internal/service/consumer.go:71–176` проверяет delivery, способ/статус оплаты, координаты, отмену и revision; `services/delivery/internal/service/reconcile.go:134–269` — планирование, cancel/redispatch и статус, адрес берёт у restaurant; `services/orders/internal/service/delivery.go:51–140,195–212` выводит доставку после ready и закрывает после paid. `services/delivery/internal/service/webhook.go:70–117` применяет webhook с dedup.
- **AS-DOCUMENTED.** delConsumer, delWorker (B 131–143), связь 244 и 260. В B отражены владелец и I/O, но не ordering.
- **Изменение по существу.** Поиск курьера можно начать параллельно приготовлению после допуска заказа. Состояние заявки идёт вперёд независимо от статуса заказа, который согласуется после ready.
- **Историческая причина.** `789b7c7` добавляет доставку S7, `453dc9b` корректирует состыковку состояний. Историческая причина выбранного времени поиска относительно ready не установлена.
- **Инженерное обоснование.** Ранний старт экономит пользовательское ожидание при долгом поиске и короткой готовке. Нужна дисциплина у провайдера, чтобы ранний dispatch не означал забор до кухни.
- **Сценарии.** S08–S10, S12, трассировки в §7.
- **Плюсы и минусы A.** Чистая граница по сервисам и каналам. SLA совместного ожидания и переходы заказа не заданы.
- **Плюсы и минусы C.** Раннее назначение, учёт опережающих событий, фоновая сверка. При отказах провайдера растут polling/retries и возможен повтор Create, допустимый только при стабильном provider key.
- **Существенность и риски.** Out-of-order delivery/cancel, отсутствующие координаты legacy, ожидание связанного API. Внешний курьер и state orders не являются одной транзакцией.
- **Требования и предпосылки.** Срок поиска, допустимый простой курьера и связь готовности с контрактом провайдера.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** Запуск от ready или отдельной команды уменьшает риск раннего забора, добавляет latency и меняет ветки компенсаций/регрессии.
- **Вердикт.** Зависит от риска преждевременного забора.
- **Рекомендация.** Оставить разделение, согласовать момент забора.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** `services/delivery/internal/service/service_test.go:275–407` и `services/orders/internal/service/delivery_test.go:253–389` прочитаны, нужен живой provider parity.

### D-015

**Ссылка курьеру и переход на POS.** Расширение, денежный риск межпроекционной гонки.

- **AS-DESIGNED.** rel_con_28/51/59, `sys_deliverySystem`; резервный самовывоз и изменение ранее начатой операции не описаны.
- **AS-IMPLEMENTED.** `services/payment/internal/service/consumer.go:58–70,91–124` создаёт courier_card и ускоряет сверку при revision pickup/POS; `reconcile.go:49–97,144–221` проверяет статус и инициирует отмену при изменённом методе; `services/delivery/internal/service/reconcile.go:164–230` передаёт ссылку при Create либо позже; `services/orders/internal/service/delivery.go:143–190` меняет неоплаченный no_courier на POS. `services/orders/internal/service/payments.go:71–118` обрабатывает paid заказа без условия совпадения исходного payment method в этой ветке.
- **AS-DOCUMENTED.** pay/delivery/orders и Kafka-link показаны 108–145, 174, 258/260; смена fulfillment — в ordLife. Денежное переключение не видно явно (DOC-007).
- **Изменение по существу.** Появляется пересечение времени действия courier-ссылки и новой версии заказа. Локальный блок live попытки защищает часть переходов; наблюдение capture предшествует ветке отмены при pending.
- **Историческая причина.** `f4f1ddd` вводит пользовательский fallback, `453dc9b` согласует состояние/timeline. Историческая причина отсутствия handshake от PSP не установлена.
- **Инженерное обоснование.** Пользователь сохраняет готовую еду при отсутствии курьера. Прямая смена способа сохраняет короткий UI-путь, но возлагает безопасность позднего capture на сверку.
- **Сценарии.** S06, S09, S10, S12, трассировки в §7.
- **Плюсы и минусы A.** Один путь оплаты/доставки проще. Не обслуживает описанную ветку восстановления; нет правила о deadline ссылки.
- **Плюсы и минусы C.** Спасает часть заказов, ретраит погашение старой операции, блокирует concurrent live/paid локально. При позднем capture после отмены провайдера возможны неконсистентные наблюдения; это гипотеза, не зафиксированный случай двойной оплаты.
- **Существенность и риски.** Старый PSP платёж может стать paid после смены на POS и интерпретироваться как оплата заказа с новым способом. Двойной внешний capture дополнительно требует расхождения гарантий поставщика; локальный индекс его не доказывает.
- **Требования и предпосылки.** Finality cancel, TTL ссылки, требуется ли оплатить именно POS и правила отражения источника чека.
- **Условия значимости.** Критичная при реальных деньгах.
- **Контрфактическая проверка.** Без fallback сохраняется старый платежный протокол, теряется recovery UX. Вариант prepare→PSP cancel confirmation→commit POS потребует состояния переключения, idempotent saga, миграции и компенсационного теста.
- **Вердикт.** Зависит от контракта прекращения оплаты.
- **Рекомендация.** Проверить позднее списание до включения fallback.
- **Уверенность.** Средняя по внешнему эффекту.
- **Уверенность и проверка.** Прогнать управляемую перестановку orders.state, cancel/late capture и callback обоих каналов. Сверять платёжный ledger, фискальные данные и выдачу. Высокая уверенность в порядке проверок C, средняя в возможном эффекте.

### D-016

**Координаты курьера и TTL.** Уточнены polling/cache и локальный fallback.

- **AS-DESIGNED.** `db_deliveryRedis`, rel_con_24/26/42/43. Redis, пошаговый polling и отдельное чтение, правила свежести не заданы.
- **AS-IMPLEMENTED.** `services/delivery/cmd/delivery-service/main.go:78–95`, `services/delivery/internal/location/location.go:31–108`, `services/delivery/internal/service/reconcile.go:250–289`, `services/delivery/internal/service/access.go:70–99` — supplier status/location, Redis JSON или Memory, TTL, фильтр доступа и повторное чтение из браузера (`frontend/apps/web-app/src/pages/Order.tsx:313–348`).
- **AS-DOCUMENTED.** Redis container 184–185, 255, корректен в полном Compose. Memory fallback см. DOC-003.
- **Изменение по существу.** Хранятся эфемерные координаты, статус заявки владеет PostgreSQL. Отказ координат может отличаться от отказа доставки.
- **Историческая причина.** `789b7c7` фиксирует решение Redis для координат; историческая причина конкретного TTL и memory fallback не установлена.
- **Инженерное обоснование.** Быстрое истечение и меньше write amplification PostgreSQL при частом обновлении. Память снижает порог dev запуска, ограничена одним процессом.
- **Сценарии.** S09, S13, трассировки в §7.
- **Плюсы и минусы A.** Разделение координат и долговечной записи уже задумано; нет признака stale и политики восстановления.
- **Плюсы и минусы C.** Конкретная деградация и выбор хранилища. Нет непрерывного push-трекинга, возможен каскад polling клиентов и поставщика, а cache miss после рестарта допустим только при подходящем UX.
- **Существенность и риски.** Несогласованное чтение с нескольких инстансов в Memory, устаревшие точки при сбое провайдера, персональная геолокация.
- **Требования и предпосылки.** SLA обновления, число заказов и клиентов, провайдерские квоты, retention.
- **Условия значимости.** Средняя.
- **Контрфактическая проверка.** Один Redis как A улучшает согласованность координации экземпляров, увеличивает зависимость dev и требует production sizing/доступности.
- **Вердикт.** Зависит от профиля нагрузки.
- **Рекомендация.** Оставить TTL, валидировать scale-out.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** `services/delivery/internal/service/service_test.go:559` и `services/delivery/internal/location/location_test.go:48` прочитаны, тест с Redis пропущен.

### D-017

**Push токены, durable sender и отсутствие клиента.** Расширение backend, частичное end-to-end покрытие.

- **AS-DESIGNED.** rel_con_2/5/6/31–34/41/63–64. APNs, FCM и Huawei; подтверждение приёма, retries/TTL не заданы.
- **AS-IMPLEMENTED.** `services/notification/internal/httpapi/api.go:39–63`, `services/notification/internal/service/consumer.go:29–81`, `services/notification/internal/service/dispatcher.go:34–129`, `services/notification/internal/store/store.go:132–197`, `push/push.go:85–111,157–249`. Токен регистрируется авторизованным пользователем, события выбранных статусов с userId создают задания в БД, sender берёт lease и различает временные/окончательные ошибки и невалидные токены.
- **AS-DOCUMENTED.** `notification`, `mockPush`, 234/261/265; клиент-получатель в scope отсутствует (DOC-008).
- **Изменение по существу.** Внешний эффект вынесен из consumer transaction. Идемпотентная очередь снижает повторы, но между provider accept и MarkSent есть окно crash.
- **Историческая причина.** `de48d85` фиксирует правила S9 и userId. Историческая причина отсутствия consumer UX и production credentials не установлена.
- **Инженерное обоснование.** Один канал backend на несколько поставщиков; lease отделяет давление Kafka от скорости поставщика. Браузер опирается на polling, поэтому демонстрационный сценарий доступен без нативного push.
- **Сценарии.** S11, S12, трассировки в §7.
- **Плюсы и минусы A.** Видна полная цепочка до устройства. Нет состояния, retention и политики отказа.
- **Плюсы и минусы C.** Устойчивый worker и локальная проверяемость. При сбое после фактической отправки может быть дубликат, а прием simulator не гарантирует cert/OAuth/доставку на устройство.
- **Существенность и риски.** Пропущенные/дублированные уведомления, ротация ключей, ошибочная привязка устройства к пользователю. Только auth-токены, без guest userId уведомлений не ожидается.
- **Требования и предпосылки.** Мобильные клиенты, ключи, настройки провайдеров, consent, TTL и требования к дедупликации на устройстве.
- **Условия значимости.** Высокая при уведомлениях как канале SLA.
- **Контрфактическая проверка.** Для паритета с A нужны приложения, провайдеры, секреты и безопасная миграция регистраций; сохраняются API и durable queue при совместимых форматах.
- **Вердикт.** Зависит от реальных клиентов и провайдеров.
- **Рекомендация.** Проверить реальные device consent и отправку.
- **Уверенность.** Высокая по wiring.
- **Уверенность и проверка.** `services/notification/internal/push/push_test.go:46–164` проверяет формы и ошибки, прочитаны `services/notification/internal/service/service_test.go:236–545` и Kafka test. Реальные провайдеры/устройства не проверены.

### D-018

**Модульные симуляторы и режим MSW.** Добавлены уровни тестового замещения.

- **AS-DESIGNED.** Независимые внешние системы `sys_*` и real client integrations. Симуляторы не заданы.
- **AS-IMPLEMENTED.** `tools/mock-externals/main.go:27–61`, `mock/mock.go` и `deploy/compose/services/mock-externals.yml:1–30` — один процесс, отдельные HTTP listeners и Kafka для кухни. `frontend/apps/*/src/main.tsx` и `frontend/packages/mocks/src` — независимый MSW/локальные данные. CI использует также kfake и PostgreSQL по проверкам.
- **AS-DOCUMENTED.** `simulators`, `mocks` и browser mock components. Локальный scope верен; различия артефактов test и реальной интеграции см. DOC-006/DOC-008.
- **Изменение по существу.** Contract simulation и browser-only mock закрывают разные уровни. Успех MSW-сценария проверяет UI, успех Compose mock проверяет путь через сеть и код C.
- **Историческая причина.** `3c57de3`, `55c32f1`, `b0bee53` и `e44d403` фиксируют введение уровней; `17b6e2f` закрепил цель воспроизводимого стенда.
- **Инженерное обоснование.** Детерминированные отказы дешёвы в тесте, один процесс проще запустить. Производственные SLA, сторонние throttling и разные отказные домены этим не воспроизводятся.
- **Сценарии.** S01–S13, трассировки в §7.
- **Плюсы и минусы A.** Реальная граница и распределение рисков, высокая стоимость подключения и тестовых окружений; тестируемость не описана.
- **Плюсы и минусы C.** Воспроизводимость, управление отказами, локальные сценарии без сети. Связанный отказ всех mock listeners и дрейф MSW относительно gateway/схем.
- **Существенность и риски.** Подмена проверки внешнего SLA симуляцией ведёт к недостоверному readiness. Совмещение нескольких разных внешних отказов в одном процессе смещает branch coverage.
- **Требования и предпосылки.** Контрактные sandbox поставщиков, перечень допущений, требования совместимости.
- **Условия значимости.** Средняя для тестов, высокая для production parity.
- **Контрфактическая проверка.** Убрать mock — повышается стоимость разработки и исчезает воспроизводимый CI. Для production adapters выделить или специфицировать vendor protocols, добавив тесты совместимости.
- **Вердикт.** Зависит от среды.
- **Рекомендация.** Сохранить оба режима и отделить доказательства.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** `tools/mock-externals/mock/*_test.go`, HTTP-контракты и fixture Playwright прочитаны, запущена Go-часть без внешних БД.

### D-019

**Два Nginx-хоста и Go-периметр.** Разложение web runtime и расширение gateway.

- **AS-DESIGNED.** `cont_apiGateway`, rel_con_35–48 и rel_depl_43–50; один периметр и HTTPS; раздача SPA не выделена.
- **AS-IMPLEMENTED.** `frontend/nginx.conf.template:1–41`, `frontend/Dockerfile:8–38`, `frontend/apps/*/vite.config.ts:9–23`, `services/gateway/internal/gateway/gateway.go:88–125,139–281`, `services/gateway/internal/clientip/clientip.go:15–62`. Nginx раздаёт статику и same-origin /api; Go маршрутизирует по таблице, применяет CORS, лимиты, JWT, introspection и прокси. Лимит процесса, отдельный metrics listener. В gateway BFF не обнаружен.
- **AS-DOCUMENTED.** L2 219–241, proxy и gateway components 52–69. `AGENTS.md` упоминает Redis limiter как пример, в текущем Go wiring такого клиента нет (DOC-009).
- **Изменение по существу.** SPA host отделён от API boundary, added per-instance ingress controls и mode profiles. Same origin упрощает cookie, TLS локально не воспроизводится. K8s callback ingress идёт отдельно.
- **Историческая причина.** `26429f3` ввёл образ и Compose-срез Nginx. `9e3e13e` фиксирует более поздний Nginx perimeter на локальном origin/master; за scope этого аудита. Мотив отсутствия распределённого лимитера в текущем Go не установлен.
- **Инженерное обоснование.** Статика на web-сервере, API-правила централизованы. Лимиты процесса просты, но их совокупность меняется с числом реплик и балансировкой.
- **Сценарии.** S01–S07, S11, S13, трассировки в §7.
- **Плюсы и минусы A.** Ровная абстракция одной точки входа, указана production цепочка. Политика маршрутизации, межпроксийные заголовки и CORS не заданы.
- **Плюсы и минусы C.** Сверяемая route table, запуск без отдельных CORS-зависимостей в SPA. Два proxy hop в Compose, доверие к цепочке адресов и локальные burst budgets. Метрики gateway на отдельном listener.
- **Существенность и риски.** При масштабировании in-memory limiter не удерживает глобальный лимит. При прямых host-публикациях локальный трафик может идти в сервис напрямую по назначению профиля.
- **Требования и предпосылки.** Цели лимита по клиенту, маршруту или всему кластеру, TLS termination и trust proxy policy.
- **Условия значимости.** Высокая для доступа, средняя для latency.
- **Контрфактическая проверка.** Прямой клиент к A gateway избавляет от прокси SPA только при отдельном механизме статики/домена. Распределённый лимитер добавляет состояние, зависимость и режим деградации.
- **Вердикт.** Предпочтительнее C для конкретного локального периметра.
- **Рекомендация.** Сохранить route contract и уточнить rate scope.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** Статическая сверка 45 маршрутов прошла, unit gateway выполнены. Нужна проверка chain identity и quota с несколькими репликами.

### D-020

**Очередь персонала, факс, история и таймеры.** Новые явно реализованные сценарии.

- **AS-DESIGNED.** rel_con_10–12/44 и `cont_ordersApi`; поиск/выдача есть, очередь, факс, отдельная история и сроки невыкупа не описаны.
- **AS-IMPLEMENTED.** `services/orders/internal/httpapi/api.go:86–103`, `services/orders/internal/service/queue.go:39–111`, `services/orders/internal/service/list.go:34–71`, `service/order.go:47–91,143–146,420–476`, `services/orders/internal/service/staff.go:92–247`, `services/orders/internal/service/janitor.go:65–98`. Список клиента, роль staff и ресторан; факс — отдельный канал с контактом и без online-предоплаты; очередь, статус готовности, выдача, отмена и истечение.
- **AS-DOCUMENTED.** staffWorkplace, staffOrders, staffFax, customerOrders и ordJanitor; направления соответствуют Docker и Vite real.
- **Изменение по существу.** API расширился и отделил журнал staff от частных представлений клиента. Физическая выдача остаётся внешним действием; repeat API читает status history.
- **Историческая причина.** `21a6c7e` и `226b240` вводят списки, `826e0b8` — UC-STF/UC-PRM. Почему факс был выбран отдельным каналом по сравнению с другими интерфейсами — историческая причина не установлена.
- **Инженерное обоснование.** Работать по очереди дешевле, чем искать каждый номер. Отделение доступа и journal actor оправданы разными участниками и ответственностью.
- **Сценарии.** S03, S07, S08, S10, трассировки в §7.
- **Плюсы и минусы A.** Минимальный staff API, мало движущихся частей. Пропущен путь управления потоком заказов и support без клиентского приложения.
- **Плюсы и минусы C.** Наблюдаемый operational flow и область ресторанов; больше регрессий, кнопок, таймеров и API. Переходы после физической выдачи требуют процедуры сверки при потерянном ответе.
- **Существенность и риски.** Неправильная привязка роли/ресторана, невыкуп, неверная трактовка staff-only данных, исчерпание очереди при polling.
- **Требования и предпосылки.** Политика отмены/переоформления, сроки хранения и отображения PII, права разных видов персонала.
- **Условия значимости.** Средняя/высокая.
- **Контрфактическая проверка.** Минимизация до поиска и выдачи уберёт маршруты и UI, оставит ручную очередь. Сохранение ADR о конкретных функциях зависит от фактического use case.
- **Вердикт.** Предпочтительнее C при фактическом scope.
- **Рекомендация.** Сохранить разделение staff/customer DTO.
- **Уверенность.** Высокая.
- **Уверенность и проверка.** `frontend/apps/web-app-staff/e2e/staff.spec.ts`, `staff_test.go`, `queue_test.go` прочитаны. Реальный Playwright здесь не запускался.

### D-021

**Конверт Kafka, outbox/inbox, ordering и DLQ.** Уточнение гарантий и эксплуатационный компромисс.

- **AS-DESIGNED.** `cont_broker`, rel_con_49–67. Kafka и топики, без формата конверта, key, outbox, inbox, retention и DLQ.
- **AS-IMPLEMENTED.** `pkg/kafka/event.go:25–129`, `pkg/kafka/outbox.go:77–195`, `pkg/kafka/consumer.go:39–179`, `pkg/idempotency/idempotency.go:84–159,195–311`. Kafka headers, ключ orderId/restaurantId/promotionId соответственно, versioned типы и ревизии в AsyncAPI, 8 прикладных и 8 DLQ, retries и manual replay. Orders CreateOrder коммитит ответ идемпотентности вместе с заказом (`services/orders/internal/service/order.go:153–198`); для других мутаций гарантия зависит от места завершения записи и доменных ключей. Broker в Compose RF=1, отдельные группы. Некоторые сервисы запускают Kafka только при непустых brokers.
- **AS-DOCUMENTED.** kState–kDlq, ordConsumer и relay-узлы; DOC-010/011 о ключах, ошибках и готовности.
- **Изменение по существу.** Есть at-least-once при поступлении/обработке и локальная дедупликация по group/eventId. Падение после Kafka ACK до отметки published_at вызывает повтор. SKIP LOCKED и независимые flush могут опубликовать следующий batch раньше предыдущего, особенно при нескольких репликах; Kafka фиксирует порядок прибывших записей в одной партиции. Некорректный/длительно необрабатываемый факт после DLQ продвигает offset; временный отказ БД может также исчерпать attempts. Если DLQ недоступен, loop ждёт и блокирует обработку текущего batch.
- **Историческая причина.** `863bba9`, `58449b2`, `bbd6e29` фиксируют механизмы S0; S0 объясняет franz-go/kfake и модульные миграции. Историческая причина конкретной политики DLQ и упорядочивания batch не установлена.
- **Инженерное обоснование.** Локальная транзакция дешевле 2PC и даёт надёжную публикацию без обращения к брокеру в критической бизнес-транзакции. SQL-очередь зависит от размеров batch и доступности Kafka; offsets и DB восстанавливаются отдельно.
- **Сценарии.** S03–S13, трассировки в §7.
- **Плюсы и минусы A.** Достаточно выразить долгий асинхронный обмен, оставляет проектную свободу. В случае падения между коммитом данных и публикацией гарантия A неизвестна.
- **Плюсы и минусы C.** DB-транзакция фиксирует событие, можно найти backlog и replay, key/revision защищают значимые snapshots. Порядок между топиками и до брокера, exactly-once внешних эффектов, DLQ governance и совместимость версий остаются отдельными задачами. JSON handlers не валидируют все схемы AsyncAPI на runtime, event-type сам по себе не доказывает версионированный dispatch.
- **Существенность и риски.** Phantom stale проекция, блокировка batch, replay после retention, неограниченный рост inbox в отсутствие наблюдаемой политики его очистки. В `docs/recovery-runbook.md:20` имена заголовков отличаются от кода, DOC-011.
- **Требования и предпосылки.** Максимальный lag, сроки хранения, допустимая потеря/дубли и очередь операторов, схема ACL и rolling-upgrade совместимость.
- **Условия значимости.** Высокая.
- **Контрфактическая проверка.** Без outbox нужна эквивалентная оснастка CDC или транзакционная связь с брокером; keyed relay/partition-aware processor потребует нагрузки и проверки ревизий при миграции. Schema registry или contract compatibility gate добавляют сложность выпуска.
- **Вердикт.** Предпочтительнее C для устойчивости к сбоям, нужен контроль replay.
- **Рекомендация.** Формализовать порядок и recovery.
- **Уверенность.** Высокая по коду.
- **Уверенность и проверка.** `pkg/kafka/kafka_test.go:58–180` и runbook прочитаны, PG-варианты пропущены. Нужны два relay, задержка первой публикации, failover и восстановление проекций с периодами retention.

### D-022

**Database-per-service и физическое размещение.** Сохранены владельцы, изменён локальный failure domain.

- **AS-DESIGNED.** Восемь `db_*Db`, VM для каждой PRIMARY/REPLICA, rel_depl_51–59 и отдельный Redis.
- **AS-IMPLEMENTED.** `deploy/compose/postgres/init/01-databases.sh:2–10` создаёт отдельные database и role, `deploy/compose/infra.yml:8–26` — одна инстанция. Сервисные DSN и встроенные миграции указывают локальных владельцев, без прямых SQL-переходов между базами в обследованных путях. `deploy/k8s-dev/postgres.yaml` — один dev workload. Нет основания утверждать ту же production-топологию.
- **AS-DOCUMENTED.** postgres и pg* в B 155–164, физический локальный смысл показан правильно. C4-представление логических БД рассмотреть в DOC-010.
- **Изменение по существу.** Восемь логически независимых схем данных/ролей на одном отказном домене. Partitioning Kafka и раздельный выпуск процессов эту зависимость не устраняют.
- **Историческая причина.** `bbd6e29` фиксирует dev-стенд. Историческая причина production-размещения не установлена, детальная production-конфигурация отсутствует.
- **Инженерное обоснование.** Для разработки один инстанс уменьшает память, ресурсы и bootstrap. Изоляция CPU/I/O/backup/upgrade в A имеет смысл при отдельных SLA доменов.
- **Сценарии.** S03–S13, трассировки в §7.
- **Плюсы и минусы A.** Независимое масштабирование и выделенный отказный домен; много реплик, backup, мониторинга и ceremony, междоменный DR всё равно требует общей точки согласования.
- **Плюсы и минусы C.** Простота, отдельные SQL-схемы и роли. Отказ/исчерпание соединений сервера или плановая работа влияют на все восемь. Объединение локальных DB не даёт межсервисного участия в транзакции.
- **Существенность и риски.** Широкий blast radius локального сервера, noisy-neighbor и общий диск. Production величины неизвестны.
- **Требования и предпосылки.** Данные нагрузки по сервисам, бюджет, требуемые RTO/RPO и доступность ряда функций при изоляции повреждения.
- **Условия значимости.** Высокая для доступности.
- **Контрфактическая проверка.** Выделить физические PG через DSN, миграцию данных и backup/restore по владельцам. Переезд допускает поэтапный cutover, но проекции и offsets обязаны соответствовать восстановленному состоянию.
- **Вердикт.** Зависит от среды/SLO.
- **Рекомендация.** Сохранить логические DB и определить уровень физической изоляции.
- **Уверенность.** Высокая для Compose.
- **Уверенность и проверка.** Проверены роли, wiring и шаблоны. Нужны failover, pool sizing и restore test на согласованной нагрузке.

### D-023

**Целевой active/passive и доступные dev-топологии.** Различие среды и неопределённость production.

- **AS-DESIGNED.** `production`, `dc_active`, `dc_passive`, `dns_gslb`, два комплекта edge и Kubernetes, MM2, rel_depl_43–67. Указаны active/passive и warm standby.
- **AS-IMPLEMENTED.** `deploy/compose/infra.yml:8–84`, `deploy/k8s-dev/kafka.yaml:1–67`, `deploy/charts/service/values.yaml:8–75`, `tools/k8s-smoke/up.sh:69–131`. Один локальный KRaft broker/controller, init job, одна dev PG, ingress-nginx smoke, callbacks отдельно. Chart даёт probes, resources, migration hook, опциональный HPA и PDB (в зависимости от values). Нет доказанных WAF, Anti-DDoS, многозонности, backup, MM2 и fencing.
- **AS-DOCUMENTED.** B 499–636 документирует Compose/Observe. K8s уже назван в документации проекта, deployment view B локальный (DOC-001/DOC-012).
- **Изменение по существу.** Dev и production отвечают на разные вопросы. Даже с целевым размещением A продвижение БД, топики и offsets, входящие webhook/egress, JWT signing state и failback требуют процедуры.
- **Историческая причина.** `276ab16`, `36b7ed0` подтверждают dev Helm и smoke, `37a4ea4` вводит `docs/recovery-runbook.md:38–40` с областью учебной приёмки. Историческая причина наличия или отсутствия production DR не установлена.
- **Инженерное обоснование.** Один стенд минимизирует dev setup. Два ЦОД оправданы, когда согласован SLO и достаточно ресурсов на отработку всех фаз, у standby есть capacity для переключения.
- **Сценарии.** S12, S13, трассировки в §7.
- **Плюсы и минусы A.** Явно видны границы площадок, внешний routing и репликация. Нет политики MM2 offsets/фильтров/префиксов, согласования с DB restore, TLS/secret rotation и failback.
- **Плюсы и минусы C.** Дешёвые подтверждаемые конфиги и отдельные probes. При потере единственного брокера/PG локальный стенд деградирует целиком, dev smoke далеко от покрытия DR.
- **Существенность и риски.** Split-brain, repeat/skip события, callback на старую площадку, loss of payment and queue evidence. В production вероятность не установлена.
- **Требования и предпосылки.** RTO/RPO по заказу и деньгам, DNS TTL, failover/fencing owner, ACL/секреты, способ восстановления клиентов/projection.
- **Условия значимости.** Критичная при DR-требовании.
- **Контрфактическая проверка.** Развёртывание A поверх C потребует split-brain control, репликации volume/PG/Kafka offsets, переключения обратных адресов/webhooks, согласования ревизий и счётчиков, обратимого dual rehearsal.
- **Вердикт.** Недостаточно данных.
- **Рекомендация.** Проверить требования и провести DR tabletop.
- **Уверенность.** Высокая по конфигурации, низкая по production.
- **Уверенность и проверка.** YAML и Helm рендер прошли; DR испытание не выполнялось. Проверить crash consistency, lag, старую площадку, возврат, машиночитаемые SLO.

### D-024

**Метрики, корреляция и Observe.** Добавлен эксплуатационный контур.

- **AS-DESIGNED.** Стили deployment и replication существуют, распределённый мониторинг и операторы отсутствуют в model.
- **AS-IMPLEMENTED.** `pkg/logging/logging.go`, `pkg/kafka/event.go:62–98`, `pkg/metrics/metrics.go`, `deploy/compose/monitoring/prometheus.yml`, `deploy/compose/monitoring/compose.yml:64–99`, dashboard JSON и runbook. Метрики RED, backlog, возраст застрявших, отдельный exporter gateway. RequestID и traceparent коррелируют путь, централизованный tracing backend и проверенные alert/SLO не установлены.
- **AS-DOCUMENTED.** operator, Prometheus/Grafana, связи 217–218/268–277, Observe view. В текущем Compose Prometheus образ явно ARM64 (DOC-013).
- **Изменение по существу.** Появилось измерение бизнес-очередей и деградации. У Trace ID и наблюдаемости полного пути разные гарантии.
- **Историческая причина.** `f6af4ee` вводит локальный мониторинг, `37a4ea4` — операционные шаги и тест восстановления. Мотив конкретных dashboard/retention производственной среды неизвестен.
- **Инженерное обоснование.** Polling, reconciliation и outbox могут работать с задержкой при 200/health процесса. Возраст backlog и статусы полезнее одиночного readiness.
- **Сценарии.** S10–S13, трассировки в §7.
- **Плюсы и минусы A.** Production физическая архитектура видна, слабые точки можно перечислить. Их измеримость и оперативное оповещение не заданы.
- **Плюсы и минусы C.** Наблюдаемы технические и доменные признаки. Локальный TSDB, статические targets и анонимный Viewer ограничены dev, метрики мониторят сигнал, не согласованность денежных ledger.
- **Существенность и риски.** Невидимость задержки consumer group/inbox реплик и ложное чувство зелёного health. Восстановление без подтверждённых alert/runbook semantically incomplete.
- **Требования и предпосылки.** SLO/retention, дежурство, data minimization и единый уровень корреляции для провайдеров.
- **Условия значимости.** Высокая для обнаружения деградации.
- **Контрфактическая проверка.** Оставить только A — возрастает MTTR. Production monitoring потребует discovery, алертов, безопасности доступа, cross-site telemetry и стоимости хранения.
- **Вердикт.** Предпочтительнее C для конкретной диагностики.
- **Рекомендация.** Оставить метрики, определить сигналы end-to-end.
- **Уверенность.** Высокая по конфигу.
- **Уверенность и проверка.** Статическая конфигурация Observe проверена. Проверить метрики при отказе брокера, PSP и остановке worker, а также доступность дашборда на целевой архитектуре.

### D-025

**Контракты, миграции и проверяемый выпуск.** Добавлена инфраструктура эволюции, CI и dev tooling.

- **AS-DESIGNED.** Проект перечисляет технологии каналов, отсутствуют правила версионирования OpenAPI/AsyncAPI, миграций и проверок для rollout.
- **AS-IMPLEMENTED.** `contracts/README.md`, `contracts/openapi/`, `contracts/asyncapi/kafka-events.yaml`, `tools/contract-check/check_routes.py`, `frontend/packages/api/scripts/gen.mjs`, `pkg/pgxutil/migrate.go`, `deploy/charts/service/templates/migrate-job.yaml`, `.github/workflows/ci.yml:11–172`. Контракты, проверки маршрутов/запущенных API, автотипы, проверки схемы Helm, embedded migrations, build/runtime health, единый шаблон. Список topic policies генерируется, фактическое изменение уже созданного топика требует собственной процедуры.
- **AS-DOCUMENTED.** API-компоненты и kafka-init показаны; поставка, согласованность release и разные tool modes вне L2 (DOC-012).
- **Изменение по существу.** Формализован change control. Общие schema/type изменения требуют координации версий. Код общего мигратора и возможность pre-upgrade job сами по себе не гарантируют совместимость старых pod с новой схемой.
- **Историческая причина.** `58449b2`, `863bba9`, `276ab16`, `d37e06b` фиксируют S0; `docs/s0-foundation.md:18–26` объясняет единый Dockerfile, миграции по модулям и проверку дрейфа.
- **Инженерное обоснование.** Автоматическая сверка уменьшает drift, а одной модели C4 недостаточно для проверки wire. Межсервисный выпуск без единого окна требует compatibility policy.
- **Сценарии.** S01–S13, трассировки в §7.
- **Плюсы и минусы A.** Независимые runtime-единицы дают возможность независимого выпуска. Цена и безопасность миграции схемы не определены.
- **Плюсы и минусы C.** Граница API проверяема и изменения распространяются на клиентов. Runbook отката схемы, контрактная матрица старой/новой версий и полный pipeline интеграций с реальными поставщиками не установлены.
- **Существенность и риски.** Сломать активных консьюмеров редактированием enum/required или old pod новой схемой; CRD HPA/PDB/ServiceMonitor требуют инфраструктурных допущений выбранной среды.
- **Требования и предпосылки.** Длительность поддержки версий, rollout и откат, ownership topic/schema, окно сохранения событий.
- **Условия значимости.** Средняя.
- **Контрфактическая проверка.** Упростить CI можно для локального прототипа, придётся вручную ловить несогласованные маршруты и схемы. Для production нужны expand/contract и mixed-run verification.
- **Вердикт.** Предпочтительнее C для сопровождения.
- **Рекомендация.** Сохранить проверяемые контракты, добавить mixed-version rehearsal.
- **Уверенность.** Высокая по репозиторию.
- **Уверенность и проверка.** Routes/topics, типы, test -race, Compose, Helm прошли. Эволюция с legacy payload и эксплуатационный rollback здесь не запускались.


## 7. Сравнение сценариев

В таблице стадия C означает код и контракт, с явной пометкой для сценариев на симуляции. Для A указан уровень определённости исходного DSL. Паспорта `docs/services/` и локальный реестр use cases в `docs/defense-roadmap.md:11–51` использованы для поиска путей, а не для приписывания DSL отсутствующих шагов.

| ID | Инициатор и сценарий | Статус A | Статус C в данном снимке | Связанные отклонения |
| --- | --- | --- | --- | --- |
| S01 | Покупатель: ресторан, меню, карта и выбор канала | Каталог, меню, четыре поверхности, карта | Web реализован; native, пробки и встроенная маршрутизация не обнаружены | D-002, D-003, D-006, D-019 |
| S02 | Покупатель/персонал: вход, права и восстановление доступа | Auth, роли; протоколы сессии и гостя открыты | JWT-сессии, права и восстановление доступа гостя реализованы | D-004, D-005, D-019 |
| S03 | Покупатель: корзина, актуальность и оформление | Контейнер orders и Kafka state | Реализовано; HTTP-проверки, 409 и локальная транзакция | D-005–D-008, D-009, D-021 |
| S04 | HQ/франчайзи/покупатель: акции и цена | Акции/промокоды, управление и Kafka | Локальные/национальные акции реализованы, coupon/gift ограничены | D-004, D-007, D-009, D-021 |
| S05 | Покупатель: онлайн-оплата и повтор | PSP Create/Status/Webhook, Kafka | Основной PSP путь на mock, есть unknown/reconcile | D-005, D-008, D-011, D-013, D-021 |
| S06 | Сотрудник: касса и подтверждение | POS и webhook | Касса на mock, внешний fiscal contract открыт | D-004, D-012, D-013, D-015, D-020 |
| S07 | Персонал и покупатель: очередь, факс, поиск, выдача, история | Поиск и отметка выдачи | Реализовано, зависимости оплаты/кухни на mock | D-004, D-005, D-012, D-020 |
| S08 | Система: кухня, lead time и планирование слота | Kafka заказ/блюда/lead time | Mock и consumer C реализованы; до оформления ETA не обнаружен | D-006, D-008, D-010, D-014 |
| S09 | Система и покупатель: назначение, доставка, координаты, no_courier | Каналы/ссылка/Redis, без автомата | Путь на mock, согласование заказа и fallback реализованы | D-005, D-008, D-014–D-016, D-021 |
| S10 | Сотрудник/таймер/провайдер: отмена, поздняя оплата и возврат | Не определено в проекте | Реализовано поверх mock, внешний ledger не проверен | D-008, D-013–D-015, D-020, D-024 |
| S11 | Пользователь/устройство: token lifecycle и push | Полная топология до native | Backend + mock; локальные SPA не регистрируют токен автоматически | D-002, D-004, D-017, D-018 |
| S12 | Система/оператор: дубли, потери, отказ БД/Kafka/провайдера | Не определено в проекте | Частичная устойчивость: outbox, сверка, dedup, DLQ и процедуры | D-008, D-010–D-018, D-021–D-025 |
| S13 | SRE: пик, отказ экземпляра, ЦОД, восстановление и failback | Целевая топология задана, процедура и цели неизвестны | Dev/Compose конфигурация известна; DR production не установлен | D-001, D-016, D-019, D-021–D-025 |

### S01. Каталог, меню и карта

- **Цель и инварианты.** Пользователь выбирает ресторан, видит меню именно этой точки, доступность и возможность доставки. Необходимы активная точка, часовой пояс, расписание и позиции. Пользователь подтверждает точку до формирования корзины.
- **A.** Пользователь → web/Swift/Kotlin → gateway → restaurant/menu → соответствующие БД (rel_con_1/4/8/13/14/35/36/45–47). Карта — параллельный клиентский HTTP путь (3/7/9). Геокодер, проверка часов и поведение при отказе не определены.
- **C.** Браузер указывает город/точку или даёт consent на geolocation → Nginx/Vite → Go gateway → GET /restaurants → классы domain/геокодер города → DB → карточка и GET /restaurants/{restaurantId}/menu. Menu читает позиции/модификаторы в своей БД, использует ETag; приложение отображает результат. Тайлы/логотип идут из браузера, маршрут открывается внешней ссылкой. Отказ location/tiles не позволяет доказать точную карту, но пользователь может выбрать город/список. Не найдены полноценный поиск произвольного адреса, traffic layer и встроенный turn-by-turn.
- **Сравнение.** Совпадают владельцы, client-side внешний ресурс и пользовательский эффект выбора. У C дополнительные proxy hop в Compose, ясные отказы и web only; SDK A предпочтителен при обязательных нативных картах. Доказательства: `frontend/apps/web-app/src/pages/Home.tsx:63–115`, `frontend/packages/ui/src/MapPicker.tsx:9–76`, `services/restaurant/internal/httpapi/api.go:35–112`, `services/menu/internal/httpapi/api.go:44–124`.

### S02. Сессия, полномочия и гостевой заказ

- **Цель и инварианты.** Покупатель получает доступ к своему заказу, сотрудник к своей точке, HQ и franchise owner к положенному охвату. Прекращение сессии ограничивает срок доверия; только гость с корректным ключом получает свой заказ. Предусловия — зарегистрированная учётка с ролью либо гостевой заказ и код.
- **A.** Клиент/персонал → gateway → auth → users DB (rel_con_30/40), staff2/3 управляют промо по 11/12/37. Ротация, доставка JWT, карта ролей, revoke и гостевое восстановление не определены.
- **C.** Auth проверяет пароль, выпускает access и refresh; refresh ротируется, logout отзывает refresh. `@fp/api` управляет сессией и повтором auth. Gateway проверяет JWT/JWKS и introspection sensitive, сервисы применяют проверки ownership/restaurant, loyalty вызывает /auth/authorize. Ветка гостя: orders сохраняет хеш при checkout, выдаёт cookie; сотрудник выдаёт recovery code по своему ресторану, redeem условно погашает его в БД и выдаёт новый ключ. Payment/delivery сверяют guest cookie через internal orders. Ошибка доступа скрывает заказ, недоступность verifier возвращает 503. Параллельное погашение одного recovery code охвачено SQL-условием.
- **Сравнение.** У C дополнительно HTTP на sensitive/loyalty/guest, локальные JWKS и кэши оптимизируют обычный запрос, но logout и изменение привязки имеют окно. Для A такой выбор не установлен. Доказательства: `services/auth/internal/service/service.go:65–169`, `services/auth/internal/domain/authorize.go:53–109` в auth, `services/orders/internal/service/guest_access.go:53–98`, `services/orders/internal/store/guest_access.go:25–31`, `frontend/packages/api/src/session.ts`.

### S03. Корзина, подтверждение цены и создание заказа

- **Цель и инварианты.** Пользователь с корзиной выбранного ресторана, способом получения и допустимым платежом подтверждает позиции и сумму, получает один заказ на корзину. Ошибки меню/графика не должны создать второй заказ или незамеченный итог.
- **A.** Клиент → gateway → orders → orders DB → Kafka orders.state (rel_con_16/38/49). Источник перепроверки корзины, числовой формат и момент фиксации суммы не заданы. Возможный атомарный вариант A оставляет открытым способ получения свежего меню.
- **C.** POST carts, PUT items/fulfillment → orders и menu validation. POST orders повторно читает restaurant (открытие, доставка, зона) и menu (стоп-лист, цены, модификаторы); рассчитывает скидку из локального snapshot. При изменении возвращает 409 и требует пересмотра. После проверок orders блокирует cart, сверяет revision, сохраняет snapshot заказа и историю, закрывает cart, пишет два outbox и при наличии claim ответ в одной БД. HTTP подтверждает локальный заказ, Kafka и кухня идут после ответа.
- **Сравнение.** В гипотетическом прямом оформлении A без menu verification можно приобрести устаревшую позицию. C закрывает этот случай на момент чтения и гонку изменений самой cart. Между чтением menu/restaurant и commit ещё возможно изменение каталога. До атомарного резерва потребуется протокол владельца. Потеря ответа после commit проверяется повтором idempotency key. Доказательства: `services/orders/internal/service/order.go:47–213,218–279`; `services/orders/internal/httpapi/api.go:71–103,243–297`; `services/orders/internal/service/outbox_test.go:33`.

### S04. Акции, право и смена правила

- **Цель и инварианты.** Franchise owner создаёт локальную акцию только в доступной точке, HQ — национальную, покупатель подтверждает сумму. Активированная версия и история должны идентифицироваться, старая версия не должна затереть новую.
- **A.** Staff2/3 → staff web → gateway → loyalty DB → Kafka promotions.discount → orders (rel_con_11/12/15/37/53/54). Изменение, stacking, обработка code и время появления скидки после активации не определены.
- **C.** POST/изменения через staff SPA → loyalty → authorizer auth → транзакция с блокировкой активации, запись версии и истории → compacted Kafka → orders inbox/versioned SQL → локальный кэш → расчёт в корзине и финальный snapshot. Публичный GET акций идёт к loyalty и может опережать orders. HTTP активации подтверждает loyalty DB, shopper узнаёт итог при корзине/checkout или через 409 при expectedTotal. Подарки и промокоды имеют перечисленные ограничения.
- **Контрпример (гипотеза).** Новый промо-факт принят в loyalty, UI видит правило, broker lag или другой кэш держит старую проекцию. Предыдущий total может совпасть со старой корзиной, поэтому expectedTotal не обнаружит свежесть. Для требований bounded staleness в C нужен измеренный lag, а для немедленного применения — согласованный quote. A не устанавливает строгую гарантию ни одного варианта. Доказательства: `services/loyalty/internal/service/service.go:169–184,270–393`; `services/orders/internal/service/discount.go:43–81,108–155`; `services/orders/internal/service/order.go:127–141`.

### S05. Онлайн-оплата, неизвестность и повтор

- **Цель и инварианты.** У существующего неоплаченного online-заказа известна точная сумма; один платёж, устойчивая проверка финального исхода и допуск на кухню после оплаты. Инициаторы — пользователь, PSP и reconciler.
- **A.** Orders → Kafka state → payment; пользователь → gateway → payment → PSP получает ссылку. PSP webhook и polling статуса → payment → Kafka payments.status → orders. Из rel_con_18–20/39/49–52/58 нельзя вывести поведение после потери ответа, конкретное чтение суммы, гарантии повторной попытки и момент допуска.
- **C.** Пользователь запрашивает методы и инициирует операцию. Payment ждёт реплику bounded wait или отвечает Retry-After, проверяет доступ/сумму, пишет попытку с одним live-ограничением и статусом, вызывает PSP с paymentId, возвращает ссылку. UI redirect или poll. HMAC callback либо reconciler получает paid, транзакция payment пишёт status и outbox, orders под блокировкой переводит pending_payment → accepted и публикует новый state. UI наблюдает paid отдельно от ответа создания платежа.
- **Контрпример (порядок возможен по C).** PSP создал операцию, ответ потерян, клиент повторил. Новая попытка запрещена при pending/unknown; worker повторяет Create с тем же ключом и сверяет Status. Если PSP не сохраняет идемпотентность достаточный срок, внутренняя уникальность не устраняет второй внешний эффект. Потерянный callback компенсируется опросом, отсутствующая операция после дальнейших ошибок даёт работу оператору. Доказательства: `services/payment/internal/service/initiate.go:62–90,154–295`, `services/payment/internal/service/reconcile.go:49–172` в payment; `services/orders/internal/service/payments.go:56–118`; `frontend/apps/web-app/src/pages/Order.tsx:203–261`.

```mermaid
sequenceDiagram
    participant U as Пользователь
    participant O as orders
    participant K as Kafka
    participant P as payment
    participant G as PSP
    U->>O: A через gateway, создать заказ
    O-->>K: orders.state
    K-->>P: Снимок заказа
    U->>P: Оплата через gateway
    P->>G: Create / Status
    G-->>P: Webhook статуса
    P-->>K: orders.payments.status
    K-->>O: Доставка статуса
    Note over O,G: A не задаёт точку фиксации и повтор
    U->>O: C POST orders + ключ идемпотентности
    O-->>U: Заказ pending_payment после DB commit
    O-->>K: Relay orders.state
    K-->>P: Versioned replica
    U->>P: POST payments
    P->>G: Create по paymentId после записи попытки
    alt Ответ получен и платёж завершён
        G-->>P: Ссылка, затем подписанный paid
    else Ответ Create потерян
        P-->>U: Ожидание / unknown, повтор блокируется
        P->>G: Повтор Create с тем же ключом / Status
        G-->>P: Итог сверки
    end
    P-->>K: Outbox платежного результата
    K-->>O: Paid, если подтверждён
    O-->>K: Accepted и новый снимок при разрешённом переходе
    U->>O: Poll статуса
```

### S06. Касса и терминал

- **Цель и инварианты.** Сотрудник своего ресторана принимает cash/card для заказа POS. Подтверждение — устойчивая запись payment; выдача только после paid и ready, фискальные данные привязаны к операции.
- **A.** Staff web → gateway → payment → POS → payment webhook → Kafka → orders. Поиск/выдача по rel_con_44. Как подтверждается фискализация и как POS отвечает при неопределённости не задано (21/22/39/52/58).
- **C.** POST /orders/{orderId}/payments/pos → авторизация, сверка method/tender со снимком из payment DB → попытка → HTTP POS → HMAC webhook либо Status/reconcile → outbox paid → orders. UI персонала опрашивает заказ и видит ожидание до применения. Выдача блокируется при отсутствии paid/ready. Фискальные поля пишутся payment, гость не получает их через payment GetAs.
- **Сравнение.** C детализирует контроль и повтор, требует дополнительного согласования состояния двух сервисов. При потере связи после фактического расчёта сотрудник ждёт; второй запрос не даёт второй live платеж при корректном POS key. Доказательства: `services/payment/internal/service/staff.go:71–121`, `services/payment/internal/service/apply.go:129–186`, `services/orders/internal/service/staff.go:92–149`, `frontend/apps/web-app-staff/src/pages/OrderPage.tsx`.

### S07. Очередь, поиск, выдача и факс

- **Цель и инварианты.** Сотрудник привязан к ресторану, находит заказ и отмечает фактическую выдачу. Повтор не меняет terminal state, заказ другой точки недоступен. Гость/покупатель отдельно видит доступные ему заказы.
- **A.** Staff SPA → gateway → orders → DB: rel_con_10/16/44/48. Нет отдельного очередного workflow, факс и история покупателя не заданы.
- **C.** Staff SPA читает workplace из привязок, запрашивает GET /orders/queue или /orders/search → orders фильтрует область. POST issuance блокирует заказ, проверяет paid/ready/pickup и записывает handed_over → closed/историю и события. Повтор при уже состоявшейся выдаче читает историю. Факс — ввод сотрудником через menu и cart, POST orders с staff_fax, фиксируются actor и контакт гостя, выдаётся номер; при подключённой оплате/кухне путь продолжает соответствующий workflow. GET /orders требует аутентификацию.
- **Сравнение.** Очередь снижает ручной поиск, добавляет чтения и maintenance, а потеря HTTP ответа после реальной передачи требует сверки истории. DB обеспечивает единичную запись, физическую передачу контролирует персонал. Доказательства: `services/orders/internal/httpapi/api.go:86–103`, `service/order.go:47–91,143–146` и `services/orders/internal/service/staff.go:63–149` в orders; `frontend/apps/web-app-staff/src/pages/Queue.tsx`, `Fax.tsx`.

### S08. Кухня, lead time и слот

- **Цель и инварианты.** Оплаченный либо допустимый без предоплаты заказ ставится в очередь один раз; статус блюда и готовность не регрессируют, ETA честно отражает возраст измерения. Предусловия — стабильный orderId, снимок позиций, включённое производство.
- **A.** orders.state → производство → orders.dish.status / production.lead.time → orders (rel_con_49/55–57/65–66). Оплата и допуск отмечены разными стрелками. Условие старта, аналог стадий queued/cooking/ready и связь ETA с покупателем не определены.
- **C.** Mock пропускает неоплаченный online снимок, принимает paid или pending с courier/restaurant, сохраняет ревизию/позиции; подписка на orders.status записывает отмену. Таймеры публикуют snapshots, orders применяет время/статус, агрегирует полноту и переводит ready после cooking; lead time реплицируется по ресторану. GET eta использует свежий lead time или запасное время; выбор слота проверяет расписание после создания заказа. Клиент видит статус и ETA polling, а отсутствие кухни оставляет accepted до операционной эскалации.
- **Контрпример (гипотеза).** Если paid state прочитан до cancelled status и внешняя кухня уже начала необратимое действие, поздняя компенсация остаётся бизнес-процессом. При обратном порядке mock хранит tombstone отмены и второй раз не допускает. A не даёт правила для обоих порядков. Доказательства: `tools/mock-externals/mock/production.go:315–345,394–452,518–565`, `services/orders/internal/service/production.go:49–154`, `services/orders/internal/service/order.go:314–474` в orders.

### S09. Доставка, оплата курьеру, координаты и fallback

- **Цель и инварианты.** У заказа delivery есть адрес и подходящая оплата; отдельное состояние заявки, согласованное с готовностью и оплаченной выдачей. При no_courier пользователь видит понятный исход и допустимую альтернативу.
- **A.** Orders → Kafka → delivery → курьерская система, payment → Kafka link → delivery → courier, polling статуса/координат → Redis и gateway, обратный webhook → delivery → Kafka status → orders (rel_con_23–29/42/43/51/59–62). Не определены момент поиска, прекращение ссылки, fallback, возврат еды при отказе платить.
- **C.** Delivery consumer проверяет назначение, карту оплаты, координаты и отмену. Создаёт searching, worker получает ресторан, ждёт ссылку ограниченное время и отправляет Create c deliveryId, добавляет ссылку затем при необходимости. Courier callback или poll обновляет свой DB статус, координаты — отдельное TTL хранилище. Orders согласует ready/on_delivery/delivered и закрывает после paid, независимо от того, пришёл ли первым paid или delivered. При no_courier неподтверждённая оплата courier_card допускает смену на pickup/POS, новая ревизия ускоряет денежную сверку. При терминальном отказе UI показывает fallback или «заказ не получен» по условиям. В mock доставщик при вручении завершает оплату ссылкой через admin PSP mock, этим не доказан аналогичный реальный интерфейс.
- **Сравнение.** Параллельное назначение уменьшает ожидание при долгом поиске, увеличивает риск слишком ранней готовности курьера. Два уровня polling отделяют браузер от поставщика и создают два источника нагрузки. Переход на POS необходим только если политика разрешает самовывоз и погашение старой операции достаточно надёжно. Доказательства: `services/delivery/internal/service/consumer.go:71–176`, `services/delivery/internal/service/reconcile.go:164–289` в delivery; `services/orders/internal/service/delivery.go:91–212`; `tools/mock-externals/mock/courier.go:419–455`.

### S10. Отмена, возврат и позднее подтверждение

- **Цель и инварианты.** Таймер или сотрудник отменяет разрешённое состояние. Отмена не оживляется от paid. Незавершённая попытка гасится, подтверждённая оплаченная операция возвращается по проверяемому статусу. Невыкуп — отдельный переход.
- **A.** Есть поток orders.status в payment и webhook/poll у PSP. Отмена, возврат, late paid и актор не заданы. Не следует считать наличие rel_con_67 денежной компенсацией.
- **C.** Orders отменяет pending_payment/accepted с проверкой под lock и атомарным status outbox; janitor повторно проверяет pending_payment, unknown даёт более длинное окно. Payment читает cancelled, ускоряет reconcile, отменяет живую PSP операцию либо ставит paid на refund, затем публикует итог. Orders фиксирует поздний paid без возрождения и отслеживает refundStatus. Mock кухня/доставка видят отмену отдельно. Клиенту доступны отмена и стадии возврата через статус, независимое подтверждение зачисления остаётся у провайдера.
- **Сравнение.** C закрывает часть конкурирующих переходов и платёжный тайм-аут, цена — длительные согласования и операции reconciliation. У A отсутствует сравнимая наблюдаемая гарантия. Контрпример D-015: смена на POS успешна по DB заказа при ещё не отражённом paid courier; следующий paid старого метода может подтвердить заказ. Локальное ограничение paid препятствует второй записи, внешние эффекты нужно сверять отдельно. Доказательства: `services/orders/internal/service/janitor.go:16–78`, `services/orders/internal/service/staff.go:153–247` и `services/orders/internal/service/payments.go:71–118` в orders; `services/payment/internal/service/reconcile.go:49–221`, `services/payment/internal/service/refund.go:27–143` в payment.

```mermaid
sequenceDiagram
    participant C as Покупатель
    participant O as orders
    participant K as Kafka
    participant D as delivery
    participant P as payment
    participant E as PSP / POS
    P-->>K: A orders.payments.link
    K-->>D: Ссылка курьеру
    Note over O,E: В A fallback и окно закрытия ссылки не определены
    D-->>K: C failed / no_courier
    K-->>O: Проекция no_courier
    C->>O: Выбрать самовывоз
    O-->>C: Pickup / POS, новая ревизия сохранена
    O-->>K: orders.state с POS
    par Сверка отмены
        K-->>P: Новая ревизия
        P->>E: Status, для pending затем cancel
    and Гипотетический запоздалый исход
        E-->>P: Paid по прежней операции
        P-->>K: orders.payments.status
        K-->>O: Paid может относиться к старому способу
    end
```

### S11. Токен, событие и push

- **Цель и инварианты.** У авторизованного пользователя есть device token и согласие. Выбранные переходы создают ограниченное уведомление. Отозванный/невалидный токен не должен получать последующие отправки.
- **A.** Device/SPA → gateway → notification → PostgreSQL; orders.status → notification → APNs/FCM/Huawei → native (rel_con_2/5/6/31–34/41/63–64). Retries, токен пользователя, подтверждение и утечка контактов не специфицированы.
- **C.** Device tokens API создаёт или переносит запись, orders event с userId внутри inbox создаёт задания на токены. Worker lease + retry/backoff, инвалидный токен очищается, записи устаревают. Router выбирает HTTP payload/proxy конфигурацию. Клиентское получение native push и регистрация из SPA не обнаружены, видимый путь пользователя получает статусы poll. При падении worker после provider ACK, до MarkSent, возможна повторная отправка.
- **Сравнение.** A показывает больший охват, C лучше документирует очередь и отказ. Нужен контракт с настоящим поставщиком и проверка устройства, чтобы считать сценарий доставленным. Доказательства: `services/notification/internal/service/consumer.go:29–81`, `services/notification/internal/service/dispatcher.go:34–129`, `services/notification/internal/push/push.go:157–233`.

### S12. Повтор, сбой и восстановление

- **Цель и инварианты.** После потери HTTP ответа, дубля события, недоступности брокера/БД или временной ошибки партнёра заказ и деньги восстанавливаются без необъяснённого эффекта. Инициаторы — клиент, worker и оператор, бизнес-критерий — достигнут согласованный результат у владельцев.
- **A.** Синхронный CRUD/REST и Kafka определяют каналы, единственная явная инфраструктурная репликация относится к ProductionDeployment. Точки commit, retries и дедупликация не заданы. Ровно одна доставка из A не выводится.
- **C.** В одном commit сохраняются заказ, запись результата идемпотентности и outbox при checkout → при недоступном Kafka релэй накапливает backlog/повторяет → после восстановления публикация, consumer inbox + эффект в одной БД → commit offset. Crash после Kafka ACK до отметки публикует повтор с eventId. БД недоступна на запись — пользователь не получает успешный order; read path зависит от сервиса. Poison/исчерпание попыток → DLQ либо ожидание при недоступном DLQ, оператор сопоставляет ledger, revision и inbox и делает согласованный replay. Reconcile сглаживает отсутствие webhook, застревание приготовления/доставки требует эскалации. Третья сторона может уже исполнить операцию до видимого ответа.
- **Сравнение.** C отдельно использует HTTP key, order revision, pending registries и inbox. Ни один общий идентификатор не обеспечивает повторы внешней операции без контракта поставщика. Частичные проекции могут остаться устаревшими после перемещения в DLQ. Гипотеза ранней публикации новой версии при двух relay подтверждается устройством SKIP LOCKED, конкретное проявление в стенде не воспроизводилось. Доказательства: `pkg/kafka/outbox.go:77–195`, `pkg/kafka/consumer.go:77–179`, `docs/recovery-runbook.md:18–36`, сценарии `pkg/kafka/kafka_test.go`, `services/orders/internal/service/outbox_test.go`.

### S13. Нагрузка, потеря экземпляра/площадки и возврат трафика

- **Цель и инварианты.** Покупатель продолжает оформление, staff — выдачу, финансовую историю можно сверить. Предусловия — запас мощности, канал наблюдения, согласованные SLO и RPO, выверенный порядок смены владельца.
- **A.** При пике LB распределяет HTTP по нескольким K8s workloads, Kafka по партициям, физические PG на отдельных VM. При отказе ACTIVE GSLB направляет запрос к PASSIVE через вторую защитную цепочку, ранее поступившие данные представлены standby PG/Redis/Kafka. После потери площадки promotion, перенос смещений, остановка прежнего writer, проверка callback URL, догоняющая репликация и failback не определены (rel_depl_43–67).
- **C.** Локально Go gateway + Nginx и дев-хранилища: отказ одного экземпляра без реплики останавливает его путь. В Helm типично можно изменить replicas, PDB/HPA/requests, но readiness и лимит процесса не обеспечивают одинаковый глобальный quota. После рестарта процессы читают БД/outbox и продолжают; кэш координат в Memory пропадает, JSON кухни сохраняется только с файлом. При недоступности хоста текущего Compose проект не задаёт failover. Метрики и runbook дают ограниченную учебную приёмку, не подтверждение production DR.
- **Сравнение.** A покрывает архитектурное намерение с меньшим blast radius, дороже в эксплуатации и не задаёт целостность при promote/failback. C проще и проверяем на одном хосте. Потенциальный контрпример для A: PostgreSQL восстановлен на точку, где inbox ещё пуст, а зеркальный Kafka/offset уже после события. Обработка потеряется, если не делать согласованный rewind; обратный mismatch способен породить дубли и требует дедупликации. Доказательства: `deploy/compose/infra.yml:8–84`, `deploy/charts/service/values.yaml:9–75`, `docs/recovery-runbook.md:38–40`, A rel_depl_51–61 и 66–67.

## 8. Сравнение по атрибутам качества

| Атрибут | A | C | Когда различие существенно / доказательства |
| --- | --- | --- | --- |
| Функциональная полнота | Охват mobile и push до устройств, реальные провайдеры в целевой модели. Сценарии авторизации, скидки и ошибки слабо детализированы. | Полезные web и staff сценарии, recovery и компенсации, ограниченный coupon/native и mock интеграции. | Mobile и реальные платежи обязательны — функциональный пробел. Сравнивать только после проверки scope. S01–S11, D-002/D-005/D-017/D-018. |
| Согласованность | Владелец БД и каналы событий ясны, транзакции/ordering не указаны. | Локальные транзакции, snapshots, ревизии и дедупликация, eventual consistency проекций. | Цена и права требуют окон свежести; смена оплаты и отмена требуют протокола пересечения доменов. S03/S04/S09/S10; D-007–D-009/D-015/D-021. |
| Надёжность | Внешние webhook и polling, несколько экземпляров и проектная репликация. Нет описания неизвестного результата и повтора. | Устойчивый локальный факт, outbox, lease, retry и reconciliation; эффекты могут дублироваться во внешней системе. | Эффект сильнее при повторах/длительном отказе. Необходимы provider parity и совместная сверка. S05/S12, D-013/D-021. |
| Доступность | Запроектирован отказ площадки, параметры переключения неизвестны. | Дев-хост и общие PG/Kafka; типовые K8s механизмы без подтверждённой production топологии. | Shared failure domain экономичен в dev, production выбор зависит от SLA и порядка promotion. S13, D-022/D-023. |
| Производительность | Прямой API perimeter; детали SDK, состояние cache, сеть/DB и трафик не известны. | Дополнительные checkout HTTP-переходы, bounded wait и polling, выигрыш от проекций и чтения локальных БД. | На пике измерять p95/99 по воронке и Kafka lag. Путь через Nginx и gateway добавляет переход, а outbox снимает broker ACK из checkout critical path. D-006/D-009/D-011/D-016/D-019. |
| Масштабируемость | Реплики сервисов и по три Kafka broker на площадку, отдельные VM; ёмкости не обоснованы. | Можно масштабировать HTTP workloads, обработку ограничивают партиции/consumer group, отдельные caches и общий PG. | Локальный 1–3 partition профиль после насыщения требует пересмотра ключей, распределённого лимита, PostgreSQL I/O и pool sizing. D-019/D-021–D-023. |
| Безопасность | Явный production perimeter и auth-граница, нет политики RBAC/отзыва/PII и подписи webhook. | JWT/JWKS, selective introspection, контекст ресторана и владельца, signed webhook, guest key, ограниченные DTO. Dev identity, прямые host-публикации и API зависимости меняют trust boundary по среде. | Внешние секреты, TLS, transport auth Kafka и шифрование/retention PII должны быть подтверждены. A и C дополняют разные уровни. S02/S10, D-004/D-005/D-019/D-023. |
| Модифицируемость | Хорошие предметные границы, явные каналы, отсутствует описание схем и совместимости релизов. | REST/OpenAPI, AsyncAPI, типы клиентов, общие пакеты; автомат заказа зависит от схем нескольких доменов. | Любое изменение статусов/режима оплаты требует карты потребителей, mixed-version и migration plan. D-001/D-008/D-021/D-025. |
| Автономность релизов | Спроектированы отдельные workloads, наличие независимой поставки не устанавливается. | Раздельные бинарники, образы, миграции и Helm values; общие CI, contracts и go.mod могут требовать координации. | Нужен rollout в разных версиях, обратимая схема и rollback consumer. D-001/D-022/D-025. |
| Тестируемость | Выделены интеграционные границы, тестовые среды и отказные сценарии не показаны. | MSW, Go unit, тестовые Postgres/Redis, kfake/Kafka, mocks, Newman, CI и Playwright. | Локальный mock и удалённый sandbox внешнего поставщика дают разные свидетельства. Проверка курса ≠ проверка production SLA. D-018/D-025. |
| Наблюдаемость | Сигналы и runbook не описаны. | JSON logs, requestId/traceparent, Prometheus/Grafana, возраст backlog/unknown, руководства. | Для on-call нужна сквозная привязка поставщика, счётчики lag/replay, алерты и подтверждение восстановления. D-024, DOC-011. |
| Эксплуатационная сложность и стоимость | Два ЦОД, реплики БД и две Kafka площадки, WAF/Anti-DDoS и операторы DR. | Один дешёвый dev-хост, много самостоятельных процессов, воркеры и ручная работа при dead letters. | Если команда мала или нагрузка низкая, стоимость двух ЦОД может превысить пользу. При жёстких требованиях доступности простой дев-вариант не подходит. Бюджет и профили не заданы. D-018/D-021–D-025. |

## 9. Самостоятельная инженерная оценка A и C

### A

- **Что обоснованно.** Payment, fulfillment, производство и notification реагируют на длительные процессы отдельными владельцами. Kafka годится для передачи фактов, отдельная Redis запись соответствует эфемерной геопозиции. Явные WAF и GSLB защищают разные уровни, резервная площадка — осмысленное требование при согласованных RTO/RPO. Отдельные PostgreSQL уменьшают shared failure domain.
- **Внутренние неоднозначности.** DNS/GSLB на стрелках rel_depl_43–44 и 62–65 изображает и разрешение имени, и путь HTTPS. У rel_depl_47/50 указаны TLS termination и HTTPS к gateway, а re-encryption/зона доверия не определены. MirrorMaker 2 на rel_depl_60–61 — поток репликации, порт Connect REST не объясняет брокерные соединения. `ext_*` в ACTIVE/CLIENT и агрегированные rel_depl_66/67 не задают эффективные passive адреса, origin и inbound policy; есть пробел в C4-детализации. Комментарии 01/03/04 и оставленные видимыми HTTP push 22–24 могут влиять на вид диаграммы, семантика читается по логическим стрелкам.
- **Недоопределённые invariants.** Нет модели корзины/цены и stale, нельзя проследить приём денег, момент необратимого приготовления, отказ платить, отмену, полномочия и валидацию webhook. У Kafka нет контракта о порядке, партициях, retention и offsets при DR. Нет обоснования числа реплик, задержек CDN/DNS и размеров failover capacity. Это пробелы проекта, а не утверждение об отказе не написанной реализации.

### C

- **Что обоснованно.** Источники истины и внешние adapters видны в коде. Заказ и события локально атомарны, автоматы и проекции разделены, внешние эффекты обрабатываются фоновыми механизмами. Web UX, staff и access path конкретны. Раздельные dev, mock, Observe и K8s позволяют сравнивать типы проверок.
- **Подтверждённые ограничения и технические риски.** Есть несоответствие runbook фактическим заголовкам DLQ и заявленной в B retention Observe. Кэш JWKS/claims/introspection и кэш промо ограничивают свежесть, даже при синхронном HTTP каталоге. Ordering outbox/топиков требует явного контракта на producer и consumer. Документированный replay не заменяет проверку целостности payout или доставки. При отсутствии Kafka broker config код может поднимать HTTP без этих фоновых обработчиков, Compose/Helm выставляют параметры. Rating и production SLA неизвестны.
- **Частичная функциональность.** Swift/Kotlin, реальные integrations и браузерное получение push в текущем дереве не обнаружены. Купоны, подарки, встроенный маршрут, трафик и предварительный ETA не закрыты на уровне названных use cases. Осознанность исключения подтверждена только там, где `docs/defense-roadmap.md` формулирует scope демонстрации, например production кухня вне приёмки. Необнаруженная реализация за пределами репозитория не исключена.

| ID | Общий вопрос | Доказательства и влияние | Путь проверки |
| --- | --- | --- | --- |
| COMMON-001 | Граница реального внешнего эффекта | A rel_con_18–22/25–34/55–56 и C HTTP/Kafka adapters образуют распределённую транзакцию бизнеса. Бизнес-сценарии S05/S06/S08–S11 зависят от договора о повторе, таймере и компенсации. У A механизм открыт, у C есть сверка/lease и реальные доказательства ограничены mock. | Протокол с PSP/POS/курьером/кухней и push, реестр операций, поздние события, одинаковые ключи после восстановления. |
| COMMON-002 | Свежесть и причинный порядок на границе | A rel_con_49–67 показывает независимые каналы. C уточняет snapshot/revision и local guards, но порядок разных partitions/topics/DB различается, D-008/D-009/D-015/D-021. | Утвердить bounded staleness по проекциям и перестановки событий в парных тестах. |
| COMMON-003 | Восстановление всей бизнес-цепочки | A rel_depl_51–67 не задаёт consistency point и fencing. C runbook описывает отдельные операции, dev срез не поддерживает переключение площадки. Обоим требуются критерии завершения DR на уровне заказа и денег. | Утвердить RPO/RTO, провести тест partition/split-brain, restore, восстановить offsets и сверить денежный реестр. |
| COMMON-004 | Минимизация данных и операционный доступ | A видит auth/notification/delivery и бизнес связи без политики PII. C включает контакт и координаты в `services/orders/internal/service/events.go:35–106`, DTO/логирование уменьшают видимость лишь на отдельных границах. | Проверить ACL, retention Kafka/DLQ/DB и резервных копий, соглашение удаления/анонимизации и кто читает логи. |
| COMMON-005 | Стоимость согласования выпусков | В A и C независимые сети и владельцы, но совместимая эволюция заказа, оплаты и доставки требует действующего сочетания producer/consumer версий. D-001/D-021/D-025. | Совместимость JSON/статусов, replay старых событий и staged expand/contract. |

## 10. Аудит AS-DOCUMENTED

`docs/food-platform-as-is.dsl` лучше всего покрывает выбранную Go-ветку. Контекст B 201–210 и контейнерный уровень 213–277 сопоставлены в §§4–5, L3 сопоставлен по архитектурным ролям: client and hosts 280–316, auth/perimeter 317–345, menu и orders 347–375, payment/loyalty/delivery/notification и их хранилища/внешние узлы 376–469, provisioning/observability 470–497. Такие связи, как UI router → view, handler → service, service → store, controller → storage, не требуют отдельного deployment-узла. L3-стрелки чтения Kafka идут от потребителя к топику как доступ клиента, а A направляет от брокера к получателю как поток данных; направление меняется на диаграмме, семантика чтения сохраняется. `include` на views и выключенные implied relationships объясняют часть отсутствующих стрелок отдельных диаграмм. Следующий реестр отличает ошибки, пробелы, среду и границу версии.

| ID | B и наблюдение | C / интерпретация | Что требуется изменить |
| --- | --- | --- | --- |
| DOC-001 | DSL: локальные Compose/Observe (1, 499–636), HTML также описывает Go gateway. `docs/architecture-containers-as-is.md:1–5,179–183` и DOCX явно описывают другой SHA Nginx. | Оба описания имеют осмысленный scope. Go gateway подтверждён в текущей ветке, Nginx — в локальной истории и отдельном стенде. Смешение описаний приводит к неверным направлениям SPA/static и callback. См. AS-DEPLOYED ниже. | Только модель/навигация. Явно указывать SHA, среду и статус запуска в каждом экспорте. |
| DOC-002 | DSL 219–226, 294–295, 311–316 рисуют API через Nginx или перехват MSW. Для Vite real отдельного размещения нет. | Оба Vite config содержат /api proxy. HTML C4 упоминает его на строке 270. Browser fetch и Service Worker относятся к runtime одного устройства, Nginx/Vite — альтернативные frontdoor. | Только модель. Добавить dev view или relation condition. |
| DOC-003 | JWKS связи 235–241 справедливы для полного Compose; не универсальны для срезов. Fallback Redis уже назван в delLocation (138). | `Makefile:11–20`, `pkg/authclient/authclient.go:150–187`, `services/delivery/cmd/delivery-service/main.go:78–95` показывают параметры. Default Compose публикует порты, Observe снимает большую часть публикаций. | Уточнить labels env у модели. Проблема production trust требует проверки конфигурации целевой среды. |
| DOC-004 | `customer → images/fonts/maps` и `staffApp → fonts` (221–224) корректны; стили/текст могут восприниматься как API-шлюз или серверный геокодинг. | В реальности ресурсы загружает браузер, город resolve делает отдельный локальный backend restaurant. Font links содержатся в обоих `frontend/apps/*/index.html`, imageUrl идёт из каталога. | Только модель. Отдельно подпишите tile/render и поиск города. |
| DOC-005 | L3 и L2 245–246 показывают guest verification. Очистка cookies и отзыв ключа могут читаться как одно действие. | `services/orders/internal/httpapi/api.go` регистрирует разные операции clear/redeem/verify; замена hash при redeem отзывает прежний ключ, очистка браузера убирает cookies клиента. Cart guest по ID имеет иной scope. | Только модель для отображения. Отдельно проверить требования к корзине и явному revoke при logout. |
| DOC-006 | `simulators` правильно вне границы платформы для уровня системы; описание производства может выглядеть одинаково для всех запусков. | `tools/mock-externals/mock/production.go:241–345` и `tools/mock-externals/mock/production_store.go:20–88`: только mock, JSON опционален, прямые callbacks отделены от Kafka. Загрузка/lead time и mock-приём не доказывают production. | Только модель, добавить явный scope симуляции и стойкость по профилю. Подключение реального производства — отдельная продуктовая работа. |
| DOC-007 | B соответствует потокам 257–262 и pay/delivery/orders containers. Последовательность fallback проходит по разным агрегатам и не отрисована. | `services/orders/internal/service/delivery.go:144–190`, `services/payment/internal/service/reconcile.go:49–97`; POS смена и погашение старой операции имеют временной зазор. | Модель плюс проверка/уточнение денежной архитектуры, если гарантии поставщика его не закрывают. |
| DOC-008 | Подсистема push видна только до mockPush (24, 145–152, 265). Это верный локальный срез. | Ни одного мобильного клиента и браузерного получателя из итогового C, конечное устройство в A не сопоставлено. Provider adapter существует. | Только пометка границы проверки; продуктовая реализация клиента и реальных провайдеров — если подтверждено требование. |
| DOC-009 | `gwRate` (65) и HTML 332–334 описывают локальный token bucket. `AGENTS.md` перечисляет Redis-limiter как пример платформенной конфигурации. | `services/gateway/internal/gateway/gateway.go:88–97` создает in-process limiter, gateway Compose и main не связывают Redis. Это точный смысл для обследуемого Go-снимка. | Уточнить текст AGENTS/README при следующем обновлении документации. Изменение C для согласования описания не требуется. |
| DOC-010 | В B физический PostgreSQL и Kafka контейнеры содержат логические БД, топики и KRaft как L3-компоненты (155–177). | Это понятная техническая инвентаризация, однако C4 L3 обычно объясняет внутреннюю программную декомпозицию runnable. БД — логический bounded store, топик — ресурс. Порядок Kafka ограничен партицией и публикацией, `pkg/kafka/outbox.go:77–119`. | Только модель, хранить ресурсы как аннотации/таблицу и явно отображать несколько единиц размещения при production. |
| DOC-011 | Runbook §«Разбор записи DLQ» пишет `x-dlq-source`, `x-dlq-attempts`. | Код объявляет `x-source`, `x-attempts` (`pkg/kafka/event.go:30–34`, `pkg/kafka/consumer.go:144–165`). Неверный поиск поля может задержать восстановление. | Документация плюс проверка актуальности операторских инструментов, если они полагаются на текст. |
| DOC-012 | B не показывает dev Kubernetes и управление миграциями/релизом. В `docs/architecture-containers-as-is.md:167–177` раздел Kubernetes относится к Nginx-снимку. | В C старый ingress-nginx smoke, callbacks в самостоятельных values, chart на девять сервисов и ограниченная оркестрация. Доказательства §3 и D-023/D-025. | Только модель при текущем scope. Добавить dev K8s view, если документ должен покрывать её. |
| DOC-013 | `promStorage` обещает 7 дней и 512 MB (190), а prom образ описан общим именем версии. | В текущем `deploy/compose/monitoring/compose.yml:63–78` флаги указанного срока и лимита размера отсутствуют, образ ARM64. Источник чисел в B не установлен. Реальный retention на стенде другой ревизии не измерялся. | Модель и решение по retention/образу конфигурации, если лимиты являлись обязательными. |
| DOC-014 | DSL 263–267 и L3 показывают adapters, входящие webhook и связь производства со store, но опускают simulator courier → simulator PSP. HTML C4 307 обозначает эту связь. | `tools/mock-externals/mock/courier.go:419–455` после шага вручения имитирует подтверждение по ссылке HTTP-вызовом к административной ручке PSP mock. Компонентная связь объясняет, почему demo cash flow может завершиться без взаимодействия реального пассажира/покупателя. | Только DSL и подпись тестовой гарантии. Архитектуру настоящего курьерского платежа оценивать отдельно. |

### AS-DEPLOYED — отдельное локальное наблюдение

12 декабря 2026 года выполнены только команды чтения Docker Desktop. `docker context show` дал `desktop-linux`, endpoint — Unix socket Docker Desktop. В Compose-проекте `food-platform` наблюдались 17 запущенных контейнеров (gateway, восемь доменных сервисов, два web host, три хранилища, mock и два компонента мониторинга); `kafka-init` завершился с кодом 0. Метка gateway указала рабочий каталог `.dev/worktrees/task-098-implementation` и дополнительный локальный ARM64 override. В этом каталоге HEAD — `9e3e13e3ed1b97db642357ca269655f0c4b6173c`. Команда контейнера — `nginx -g "daemon off;"`, порты gateway опубликованы на loopback 3080/3081. Это независимое подтверждение другого локального runtime, совпадающее с заявленной областью MD/DOCX. Состояние контейнера и метка предполагаемого источника сборки не подтверждают digest всех бинарников, HTTP-семантику, health бизнес-цепочки или production. Сообщённые HTTP 200 и scrape targets в `docs/architecture-containers-as-is.md:179–183` в данном аудите не перепроверялись. Обследуемый Go-снимок `17b6e2f` к этому наблюдению не приравнивается.

## 11. Выводы и рекомендации

| Очерёдность | Класс | Решение и основание | Цена, зависимость и критерий |
| --- | --- | --- | --- |
| Перед внешними финансовыми операциями | Проверяемый риск D-013/D-015 | Закрыть условия позднего PSP capture, перехода courier → POS, фискального следа и возможного возврата. Первый шаг — договор и воспроизводимый сценарий на sandbox, затем решение о state machine переключения. | Средняя/высокая: внешние договорённости, переходные статусы и совместимость web и сервисов. Приёмка — один конечный результат, подтверждённый всеми ledger. |
| До обещания SLA восстановления | Технический и операционный риск D-021/D-023, DOC-011 | Согласовать порядок версии и retry/DLQ/replay, проверить consumer offsets и аварийную сверку. Исправление имен заголовков в runbook — независимое действие низкой стоимости. | Низкая для текста, средняя для нескольких relay и fault injection, высокая для DR. Сначала измерить и утвердить RPO/RTO, затем выбирать active/passive или другой standby. |
| Перед подключением реальных поставщиков | Функциональная граница D-002/D-010/D-017/D-018 | Согласовать native/mobile и push, проверить поставщиков, подписанные callbacks, политики provider keys и кухонные переходы. | Высокая, коннекторы и E2E зависят от внешних владельцев. Mock/test harness сохранить как инструмент deterministic failure. |
| Перед серьёзной мульти-репликой | Компромисс D-006/D-009/D-019/D-021/D-022/D-024 | Измерить lag, критический HTTP-путь, checkout availability, нагрузку polling и pool limits. Проверить другой экземпляр после акции/отзыва и поведение limiting при балансировке. | Средняя, нужны тестовые данные, шкала нагрузки и alerting. При нарушении SLA обсуждать quote, consumer ordering или распределённый limiter. |
| В плановом сопровождении | Полезные решения C | Сохранить владельцев данных, server-side цену и снимок, автомат заказа, guest grants, outbox/inbox, сверку, контрактные проверки и отдельные mock/real режимы. | Изменение технологии D-001 само по себе нейтрально без целевых ограничений. Реорганизация процессов ради сходства с A неоправданна. |
| В плановом сопровождении | Дрейф, область представления | Указать SHA у Go и Nginx моделей, разнести run modes, обозначить TTL политики, реальные внешние каналы и условия middleware. Подтвердить, какие пробелы UX действительно входят в scope. | Низкая для модели, меняет приоритет реализации только после согласования требований. DOC-001–DOC-014. |

Наиболее сильное улучшение C — явно проверяемая локальная фиксация заказа и обработка неопределённых событий. Наиболее существенное сокращение охвата — отсутствие подтверждённой цепочки mobile/push и реальных клиентов внешних интеграций в этом снимке. Крупное отличие по надёжности — сравнение целевого DR A и локального развертывания C без production-доказательств, поэтому техническое превосходство по SLA не установлено. Уменьшение стоимости эксплуатации на одном хосте и сохранение бюджета на независимый выпуск — разные цели.

## 12. Контроль полноты и открытые вопросы

- **Охват исходной модели.** §4 покрывает 36 элементов A: 4 актора, 9 систем (включая саму платформу), 23 контейнера. §5.1 — 67 активных логических связей, включая все 19 Kafka producer/consumer связей. По статусам §5.1: 9 не обнаружено, 3 расширено, 1 изменён интерфейс, 3 подтверждено, 8 сохранено логически с другим драйвером, 12 адаптер + mock, 10 сохранено/расширено, 2 заменён локальный маршрут/протокол, 16 сохранено с уточнением семантики, 3 подтверждено для mock. §5.3 — 64 активные deployment-связи, из них 39 логических дубликатов/агрегаций и 25 отдельных связей топологии; ещё три закомментированных ID отдельно учтены. §5.4 — 56 deployment nodes и 7 infrastructure nodes, 42 container instance, 8 software system instance, 3 группы и 1 environment. Числа извлечены из матриц по ID, экземпляры и их логические контейнеры не суммируются как разные бизнес-компоненты.
- **Обратное соответствие.** В матрице §4 есть 10 групп новых C-элементов (строка может обозначать несколько однотипных процессов/ресурсов); в §5.2 — 21 группа новых и уточняющих связей. Посчитаны 25 D-карточек, 14 DOC и 5 COMMON, оценены 13 групп сценариев. По вердиктам D: 12 «предпочтительнее C» (включая условные в своей области), 1 «недостаточно данных», 12 «зависит от условий» (сводная таблица — источник детализации). Для B инвентаризированы 5 акторов, 5 систем, 20 контейнеров, 124 L3-элемента и 280 объявленных связей (10 L1, 65 L2, 205 L3). B привязана к C через матрицы и тематические группы L3. Все идентификаторы A и D сверены с извлечением из DSL и таблицами. Группировка по архитектурной ответственности, отдельных SQL запросов и handler-кликов в подсчёте нет.
- **Обследованные модули.** `services/{gateway,auth,restaurant,menu,orders,payment,loyalty,delivery,notification}` от cmd до SQL/адаптеров, `pkg/{authclient,config,geo,guestaccess,httpx,idempotency,imageurl,kafka,logging,metrics,pgxutil,redisx,restaurantschedule,webhook}`, `frontend/{apps/web-app,apps/web-app-staff,packages/api,packages/ui,packages/shared,packages/design-tokens,packages/mocks}`, `tools/` (включая mock modules, kfake, Kafka provisioning, contract & k8s smoke), `contracts/`, `deploy/`, `postman/`, `.github/workflows/ci.yml`, инструкции и доступные локальные архитектурные материалы. Проверка архитектурных путей использует выборку релевантных методов и тестов, не является построчным аудитом каждой библиотеки, сгенерированного файла или тестовой фикстуры.
- **Что осталось без runtime-доказательства.** Нет запуска стенда исследуемого HEAD, реальных поставщиков, Playwright, живого Kubernetes, нагрузочного замера, совместимого rolling update, согласованного failover/failback и измерения SLO production. Docker observation относится к другой ревизии. Исходные учебные артефакты, на которые указывает предыдущий отчёт вне репозитория, отдельно не загружались. Уровень C4 оценён из исходного DSL, обработка implicit links не верифицировалась рендером. Необходимо подтвердить, какие сценарии учебной постановки являются production-требованиями.
- **Открытые вопросы, меняющие вердикты.** Обязательность native/push/coupons и корректной цены на момент checkout; какое окно устаревания разрешено для акций и прав; когда кухня и курьер вправе совершить необратимый шаг; как PSP/POS обеспечивают idempotency/refund и что считается окончательным cancel; какой охват полей допускается в Kafka и DLQ; при каких объёмах и SLO нужны выделенные PG, глобальный limiter, HA и второй ЦОД; кто владеет fencing, offsets, внешним callback, retention и failback; какая ревизия является будущим объектом production-оценки.
- **Итог покрытия.** Запрошенный сравнительный статический аудит завершён по текущему снимку. Пробелы формы A, различия B и неподтверждённое эксплуатационное поведение явно отмечены. В рабочем дереве создан только этот отчёт.

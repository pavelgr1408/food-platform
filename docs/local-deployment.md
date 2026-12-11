# Локальное развёртывание Food Platform

Local Compose — полный стенд продукта, Local Kubernetes включает оба веб-клиента, серверный срез и моки для проверки HTTP-периметра. Они могут работать одновременно на одном Docker Desktop. У каждого своя сеть, свой экземпляр PostgreSQL и свой брокер Kafka. Схемы используют имена сервисов и порты, поэтому смена IP контейнера или pod не требует правки документа.

Целевая схема [ProductionDeployment](https://github.com/pavelgr1408/architecture-homeworks/blob/master/homeworks/dz-1/structurizr/workspace.dsl) описывает активный и резервный ЦОД. Оба локальных стенда используют одну реплику каждого компонента, HTTP на входе без TLS и локальные подключения к хранилищам. Они не воспроизводят межЦОДовую репликацию, переключение на резервный ЦОД и подключения к реальным платёжным, кассовым, производственным, курьерским и push-системам. Карту бизнес-взаимодействий дополняет [C4 Container](c4-containers.html).

## Local Compose

```mermaid
flowchart TB
    Buyer["Браузер покупателя"]
    Staff["Браузер персонала"]
    Ops["Инженер на хосте"]
    subgraph Desktop["Docker Desktop · Compose food-platform · сеть food-platform_default"]
        Web["web-app · nginx :3000"]
        StaffWeb["web-app-staff · nginx :3000"]
        Gateway["gateway · API :8080 · метрики :9100"]
        App["auth :8081 · restaurant :8082 · menu :8083<br/>orders :8084 · payment :8085 · loyalty :8086<br/>delivery :8087 · notification :8088"]
        Mock["mock-externals<br/>PSP :9091 · производство :9092 · POS :9093<br/>курьер :9094 · push :9095"]
        PG[("postgres :5432<br/>8 логических БД · том pgdata")]
        Kafka[("kafka :9092<br/>один брокер KRaft · том kafkadata")]
        Redis[("redis :6379")]
        Prom["prometheus :9090"]
        Graf["grafana :3000"]

        Web -->|"HTTP /api → /"| Gateway
        StaffWeb -->|"HTTP /api → /"| Gateway
        Gateway -->|"HTTP API"| App
        App -->|"PostgreSQL / TCP"| PG
        App <-->|"Kafka / TCP"| Kafka
        Mock <-->|"Kafka / TCP · производство"| Kafka
        App -->|"HTTP · PSP, POS, курьер, push"| Mock
        Mock -->|"HTTP · вебхуки в payment и delivery"| App
        App -->|"Redis / TCP · координаты delivery"| Redis
        Prom -->|"HTTP /metrics"| Gateway
        Prom -->|"HTTP /metrics"| App
        Graf -->|"HTTP · запросы к Prometheus"| Prom
    end
    Buyer -->|"HTTP 127.0.0.1:3080 → :3000"| Web
    Staff -->|"HTTP 127.0.0.1:3081 → :3000"| StaffWeb
    Buyer -->|"HTTP 127.0.0.1:9191 → :9091 · ссылка PSP"| Mock
    Ops -->|"HTTP 127.0.0.1:3030 → :3000"| Graf
    Ops -->|"HTTP 127.0.0.1:9190 → :9090"| Prom
```

- Оба nginx отдают веб-клиенты и проксируют `/api/<путь>` на `http://gateway:8080/<путь>`. В полном профиле API gateway, PostgreSQL, Kafka и Redis доступны внутри сети Compose. Порты схемы относятся к полному профилю `make observe-up`. Срезы для разработки могут публиковать дополнительные порты.
- PSP и POS отправляют подписанные HTTP POST на `payment:8085/webhooks/payments/gateway` и `payment:8085/webhooks/payments/pos`. Курьерский мок отправляет подписанный HTTP POST на `delivery:8087/webhooks/delivery/status`. Производство обменивается событиями с `orders` через Kafka. Провайдеры push принимают запросы `notification` по HTTP на `mock-externals:9095`.
- PostgreSQL содержит отдельные БД и роли для `auth`, `restaurant`, `menu`, `orders`, `payment`, `loyalty`, `delivery` и `notification`. `kafka-init` создаёт топики по [списку проекта](../deploy/compose/kafka/topics.txt). Prometheus и Grafana используют собственные тома. Снимок очереди кухни хранится в каталоге хоста, смонтированном в `mock-externals`.
- Сверка 11 декабря 2026 года. В проекте `food-platform` работали 17 контейнеров, `kafka-init` завершился с кодом 0. Оба веб-клиента, `/api/actuator/health` и `/api/restaurants` на обоих входах, Grafana, readiness Prometheus и PSP `/_inspect/payments` вернули HTTP 200. Все девять целей Prometheus были `up`. PostgreSQL вернул все восемь БД сервисов, а все пять HTTP-модулей мока ответили на `/_admin/health` из сети Compose. В брокере были все 16 топиков из списка проекта. Адреса доставки вебхуков подтверждены по настройкам запущенного мока.

Конфигурация и команды проверки доступны в документации и файлах проекта. [локальный запуск](dev.md#локальный-стенд-с-grafana-и-prometheus), [профиль мониторинга](../deploy/compose/monitoring/compose.yml), [Compose-инфраструктура](../deploy/compose/infra.yml), [моки Compose](../deploy/compose/services/mock-externals.yml), [nginx веб-клиентов](../frontend/nginx.conf.template).

## Local Kubernetes

```mermaid
flowchart TB
    Host["HTTP-клиент на хосте"]
    Buyer["Браузер покупателя"]
    Staff["Браузер персонала"]
    subgraph Desktop["Docker Desktop · Kubernetes"]
        Ingress["ingress-nginx · HTTP :80"]
        subgraph Food["namespace food"]
            Web["Service web-app :80 → pod nginx :3000"]
            StaffWeb["Service web-app-staff :80 → pod nginx :3000"]
            GwSvc["Service gateway · HTTP :80 · метрики :9100"]
            PaySvc["Service payment · HTTP :80"]
            Gw["pod gateway · API :8080 · метрики :9100"]
            Pay["pod payment · :8085"]
            App["Service :80 → pod<br/>auth :8081 · restaurant :8082<br/>menu :8083 · orders :8084<br/>loyalty :8086"]
            Delivery["Service :80 → pod delivery :8087"]
            Notification["Service :80 → pod notification :8088"]
            Redis[("Service → pod redis :6379<br/>кеш координат")]
            Mock["Service → pod mock-externals<br/>HTTP :9090 ping · :9091 PSP<br/>:9092 производство · :9093 POS<br/>:9094 курьер · :9095 push"]
            PG[("Service → pod postgres :5432<br/>8 логических БД · emptyDir")]
            Kafka[("Service → pod kafka :9092<br/>один брокер KRaft · emptyDir")]

            GwSvc -->|"HTTP :80 → :8080<br/>метрики :9100 → :9100"| Gw
            PaySvc -->|"HTTP :80 → :8085"| Pay
            Gw -->|"HTTP API"| App
            Gw -->|"HTTP API"| PaySvc
            Gw -->|"HTTP API"| Delivery
            Gw -->|"HTTP API"| Notification
            Delivery -->|"HTTP :80 · restaurant, orders, JWKS"| App
            Delivery -->|"Redis / TCP · координаты"| Redis
            Delivery -->|"PostgreSQL / TCP"| PG
            Delivery <-->|"Kafka / TCP"| Kafka
            Pay -->|"HTTP :9091 и :9093"| Mock
            Mock -->|"HTTP POST · платёжные вебхуки на :80"| PaySvc
            Delivery -->|"HTTP :9094 · заявки"| Mock
            Mock -->|"HTTP POST /webhooks/delivery/status на :80"| Delivery
            Notification -->|"HTTP :9095 · APNs/FCM/HMS"| Mock
            Notification -->|"PostgreSQL / TCP"| PG
            Kafka -->|"Kafka / TCP · статусы заказа"| Notification
            App -->|"PostgreSQL / TCP"| PG
            Pay -->|"PostgreSQL / TCP"| PG
            App <-->|"Kafka / TCP · orders"| Kafka
            Pay <-->|"Kafka / TCP"| Kafka
            Mock <-->|"Kafka / TCP · производство"| Kafka
        end
        Ingress -->|"food.localhost · SPA"| Web
        Ingress -->|"staff.food.localhost · SPA"| StaffWeb
        Ingress -->|"оба веб-хоста · /api → /"| GwSvc
        Ingress -->|"localhost · HTTP /"| GwSvc
        Ingress -->|"HTTP /webhooks/payments"| PaySvc
        Ingress -->|"HTTP /webhooks/delivery/status"| Delivery
    end
    Host -->|"HTTP localhost:80"| Ingress
    Buyer -->|"HTTP food.localhost:80"| Ingress
    Staff -->|"HTTP staff.food.localhost:80"| Ingress
```

- Публичные API-запросы и вебхуки идут через Ingress с `Host: localhost`. Префикс `/webhooks/payments` направляется сразу в Service `payment:80`. Точный путь `/webhooks/delivery/status` направляется в Service `delivery:80`. Моки PSP, POS и курьера отправляют подписанные HTTP POST на те же пути через внутренние Service. Метрики gateway доступны внутри кластера на `gateway:9100/metrics`.
- PostgreSQL содержит отдельные БД и роли для `auth`, `restaurant`, `menu`, `orders`, `payment`, `loyalty`, `delivery` и `notification`. Данные PostgreSQL и Kafka размещены на `emptyDir` и теряются при удалении соответствующих pod. Job `kafka-topics` загружает тот же список топиков в отдельный локальный брокер.
- На веб-хостах Ingress передаёт `/api/<путь>` в gateway как `/<путь>`. SPA и статические файлы отдаёт nginx соответствующего клиента. Все три Kubernetes-хоста используют порт 80. Compose публикует клиентские порты 3080 и 3081. Prometheus и Grafana запускаются в полном Compose-стенде. [Запуск и проверка обоих клиентов](dev.md#веб-клиенты-через-kubernetes)
- Сверка базового среза до #80 от 11 декабря 2026 года. Kubernetes Observer подтвердил девять Deployment с одной готовой репликой на узле `docker-desktop`, девять Service типа ClusterIP с endpoints и два Ingress на `localhost:80`. По Deployment сверены порты pod, тома `emptyDir` PostgreSQL и Kafka, режим KRaft и URL вебхуков моков. Состав расширенного среза на схеме приведён по манифестам.
- Через `localhost:80` запросы `GET /restaurants` и `GET /actuator/health` вернули 200, `GET /metrics` и `GET /api/restaurants` вернули 404. Оба маршрута платёжных вебхуков вернули 405 с `Allow: POST` в ответ на GET. Сверка охватывала маршрутизацию и конфигурацию доставки вебхуков.

Конфигурация и команды проверки доступны в документации и файлах проекта. [локальная проверка периметра](dev.md#smoke-периметра-в-k8s-долг-37), [gateway](../deploy/values/gateway.yaml), [payment](../deploy/values/payment.yaml), [манифесты среза](../deploy/k8s-dev), [скрипт развёртывания](../tools/k8s-smoke/up.sh).

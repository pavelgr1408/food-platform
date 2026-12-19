# Инвентаризация демонстрационного стенда

Проверка 19.12.2026, время в результатах UTC, часовой пояс владельца Europe/Moscow (UTC+3).

Рабочий Compose-проект `food-platform-observe`, Docker context `desktop-linux`. Compose-конфигурация загружена из `.dev/worktrees/observability-expansion`, HEAD `ec31494fc9c4f3da916d72de9b0816de33463586`. Образы отдельных компонент не имеют встроенной ревизии, поэтому идентичность бинарного кода с HEAD не доказана. Идентификаторы фактически запущенных образов в `observability/containers.txt`.

| Канал | Результат предварительной проверки |
|---|---|
| 127.0.0.1:3080 | HTTP 200, buyer, API `/api` |
| 127.0.0.1:3081 | HTTP 200, staff, API `/api` |
| 127.0.0.1:3030 | HTTP 200, анонимный Viewer, dashboard food-platform-orders доступен |
| 127.0.0.1:9190 | Prometheus отвечает, 18 активных scrape targets up |
| 127.0.0.1:9191/_inspect/payments | HTTP 200, мок PSP, `Init=ok, Status=ok, Webhooks=on, Refund=ok` |
| PostgreSQL / Kafka / Redis | healthy в Docker |

22 контейнера стенда, по одному экземпляру сервисов, 6 vCPU Docker VM, 8 322 658 304 байта RAM. CPU quotas отсутствуют у контейнеров. Память прикладных Go-сервисов 64–128 МиБ, Kafka 1 ГиБ, PostgreSQL 512 МиБ. Свободно 58 GiB на файловой системе хоста перед испытаниями. Фоновые контейнеры локального Kubernetes работают на той же VM. Архитектуру и параметры не меняли. Подробные лимиты, версии и рестарты в `observability/containers.txt`.

## Критические пути

```mermaid
flowchart LR
  B[Покупатель :3080] --> G[NGINX]
  S[Персонал :3081] --> G
  G --> A[Auth]
  G --> R[Restaurant]
  G --> M[Menu]
  G --> O[Orders]
  G --> P[Payment]
  O --> M
  O --> R
  P --> M
  P --> PSP[Mock PSP :9091]
  PSP -->|webhook| P
  O --> DB[(PostgreSQL orders)]
  P --> PB[(PostgreSQL payment)]
  O -. outbox .-> K[Kafka]
  P -. outbox .-> K
  K -. events .-> O
  K -. events .-> P
  K -. events .-> PROD[Mock production]
  PROD -. dish status .-> K
  K -. events .-> N[Notification]
```

Синхронно: gateway проверяет доступ, маршрутизирует каталог и команды; создание заказа проверяет фактические данные; платежный сервис резервирует позиции и вызывает PSP. Асинхронно: реплика заказа, вебхук, события оплаты, production, переход в ready. Персонал выдаёт только известные тестовые ready/paid заказы. Конечный статус `closed` через `handed_over`.

Проверено по runtime environment: `APP_ENV=dev`, `AUTH_MODE=jwks`, payment gateway/pos, courier, push и production направлены в `mock-externals`, возврат PSP на loopback. Нагрузочный генератор жестко ограничен loopback. Источники контрактов: фактический worktree `contracts/openapi/{auth,orders,payment,restaurant,menu}.yaml`, `frontend/packages/api/src/client.ts`, `tools/mock-externals/mock/payment.go`.

| Сценарий | Фактический маршрут через клиент |
|---|---|
| BUY-READ | GET /api/restaurants?address=..., GET /api/restaurants/{id}/menu |
| BUY-ORDER | POST /api/carts, PUT /api/carts/{id}/items, PUT /api/carts/{id}/fulfillment, POST /api/orders (201) |
| BUY-PAY | POST /api/orders/{id}/payments (201/202), GET /api/orders/{id}/payments/{paymentId} |
| BUY-STATUS | GET /api/orders/{id}, GET /api/orders |
| STAFF | GET /api/orders/queue, POST /api/orders/{id}/issuance через :3081 |
| IDEMP | повтор POST /orders и /payments с тем же Idempotency-Key, проверка ID и Idempotent-Replay |

Четыре покупателя регистрируются через публичный API с синтетическими номерами зарезервированного диапазона +1 202 555 01xx. Сотрудник — штатная тестовая учётная запись ресторана №4. Для сравнимости используется существующее меню этого ресторана с вариацией доступных позиций без модификаторов. Новые товары и роли персонала не создавались, чтобы не менять каталог/доступы демонстрационного стенда. Все выдаваемые заказы созданы самим прогоном. Данные не удаляются, учетные данные хранятся вне каталога результатов в приватном временном файле. Корреляция по X-Request-Id, ID прогона и ID созданных заказов в локальных журналах.

Одна машина для генератора и Docker. Генератор Node.js 22.23.4, Python 3.9, встроенный fetch/async scheduler. Для открытой модели планировщик независим от ответов; предел 128 активных итераций. Отдельно снимаются CPU/RSS генератора и Docker stats по каждому контейнеру.

Версии runtime, измеренные командами: macOS 27.3 (26C62), PostgreSQL 17.11, Redis 7.4.11, NGINX 1.30.9, Kafka image 3.9.0, Prometheus 3.13.6, Grafana 12.4.16. Версия пользовательского генератора Node.js 22.23.4. Снимки Grafana и двух веб-клиентов сняты Chromium из локального образа Playwright в подтвержденной Docker-сети проекта, браузер блокировал запросы на любые другие hosts. Запуск Chrome на хосте завершился SIGABRT в песочнице, Docker-вариант успешно отработал.

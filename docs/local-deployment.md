# Локальное развёртывание Food Platform

В Compose и Kubernetes клиентский HTTP-трафик принимает NGINX.
Прикладные сервисы, базы, брокер и Redis доступны внутри сети стенда.
Сетевые адреса локальных стендов и команды перечислены
в [инструкции запуска](dev.md).

## Local Compose

```mermaid
flowchart LR
    B["Покупатель :3080"] --> N["NGINX gateway"]
    S["Персонал :3081"] --> N
    N -->|"страницы и статика"| W["web-app / web-app-staff :3000"]
    N -->|"/api/*"| A["Прикладные сервисы :8081–8088"]
    N -.->|"проверка JWT и sensitive"| H["auth :8081"]
    M["Моки PSP, POS и курьера"] -->|"подписанные вебхуки внутри сети"| A
    A --> DB[("PostgreSQL, Kafka, Redis")]
    P["Prometheus и Grafana"] -->|"метрики прикладных сервисов"| A
```

Публикацией на `127.0.0.1` управляет профиль `make observe-up`.
Веб-контейнеры обслуживают только сборки SPA. NGINX публикует оба
браузерных origin и снимает `/api`. В срезах порт 8080 используется
для Vite и Newman, фронтенды доступны через входы 3000 и 3001.
Контур мониторинга и платёжный мок имеют отдельные порты loopback.
Моки вызывают обработчики payment и delivery по внутренним адресам.
[Профиль Compose](../deploy/compose/monitoring/compose.yml).

## Local Kubernetes

```mermaid
flowchart LR
    B["food.localhost / staff.food.localhost"] --> L["LoadBalancer :80"]
    E["localhost · API и внешние вебхуки"] --> L
    L --> N["NGINX :8080"]
    N -->|"SPA по хосту"| W["web-app / web-app-staff · ClusterIP :80"]
    N -->|"маршруты API"| A["Приложения · ClusterIP :80"]
    N -.->|"внутренняя проверка"| H["Auth Service · ClusterIP :80"]
    N -->|"PSP и POS"| P["payment · ClusterIP :80"]
    N -->|"статус курьера"| D["delivery · ClusterIP :80"]
    M["Внутренние моки"] -->|"подписанные вебхуки"| P
    M -->|"подписанный вебхук"| D
```

Один LoadBalancer публикует HTTP-порт NGINX. API на обоих веб-хостах
остаётся same-origin. Для локального API-хоста NGINX направляет
`/webhooks/payments/gateway`, `/webhooks/payments/pos` и
`/webhooks/delivery/status` в обработчики нужного сервиса. Внутренние
моки продолжают вызывать обработчики по DNS Service. Прикладные
сервисы имеют тип ClusterIP, отражающий их внутреннюю роль.
[Values NGINX](../deploy/values/gateway.yaml),
[проверка Kubernetes](dev.md#smoke-периметра-в-k8s-долг-37).

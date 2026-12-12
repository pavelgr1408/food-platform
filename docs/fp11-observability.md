# FP-11. Метрики и локальные предупреждения

> Исторический отчёт по прежней реализации. Текущий периметр описан в [ADR #98](adr-098-http-perimeter.md).

Проверка 9 декабря 2026 года. База изменений — `master` `32fe40e618564ee846a9b7d30ab2bc35ad5cedbe`. Живые запросы выполнялись к существующему `food-platform-observe` с Prometheus 3.13.6 и Grafana 12.4.16. [Трекер](defense-roadmap.md#fp-11) · [Состав стенда FP-10](fp10-scenario-acceptance.md#условия-и-выполненные-проверки)

## Сбор и панели

В 12:24 UTC Prometheus подтвердил `UP` для всех девяти целей: `auth`, `delivery`, `gateway`, `loyalty`, `menu`, `notification`, `orders`, `payment` и `restaurant`. Scrape добавляет `job="food-platform"` и `component` из адреса цели. Бизнес- и RED-метрики также несут `service` из реестра приложения. Gateway отдаёт метрики на 9100, остальные цели используют порты своих HTTP-сервисов. [Scrape-конфигурация](../deploy/compose/monitoring/prometheus.yml) · [HTTP-коллектор](../pkg/metrics/metrics.go) · [Gateway](https://github.com/pavelgr1408/food-platform/blob/b6029c4f22365d247922ad6b9153f5f8bf301da2/services/gateway/cmd/gateway-service/main.go)

Для четырёх дашбордов сверены выражения в репозитории и ответы Grafana API. Каждый запрос панели выполнен через datasource `food-prometheus` за интервал 2026-12-08 12:25:16 — 2026-12-09 12:25:16 UTC с шагом 60 с. Для детализации проверены все девять значений `component`. [Provisioning datasource](../deploy/compose/monitoring/grafana/provisioning/datasources/prometheus.yml) · [Дашборды](../deploy/compose/monitoring/grafana/dashboards)

| Дашборд | Запросы с числовыми данными | Наблюдения |
| --- | ---: | --- |
| Сервисы | 16 / 19 | У всех девяти сервисов наблюдались положительный RPS и p95. Доля 4xx была положительной у auth, delivery, gateway, menu, orders, payment и restaurant. Доля 5xx была нулевой при наличии трафика. Пусты три ряда: маршруты с 5xx, ошибки апстримов gateway и отказы лимитера. |
| Детализация сервиса | 241 / 243 | Пусты результаты панели ошибок по маршрутам для loyalty и notification: выражение оставляет только положительный прирост 4xx/5xx. |
| Заказы и производство | 8 / 10 | Есть ряды создания, переходов, событий кухни, доставки и возвратов. Пусты запросы ошибок HTTP-зависимостей orders и ошибок загрузки реплики акций. |
| Оплата, события и интеграции | 24 / 24 | Есть ряды платежей, сверки, outbox, доставки, push и акций. Максимальный возраст `unknown` по исходным замерам — 4,59 с, возраст `accepted` — 2,37 с, возраст outbox — 0,51 с у orders. |

HTTP-запросы панелей используют `method`, `route` и `code` для счётчика, `route` и `le` для маршрутных квантилей гистограммы. `code` отсутствует у гистограммы. Метки интеграций совпадают с коллекторами: `op/result` у вызовов PSP и курьера, `platform/result` у push, `action/result` у операций с акциями, `event/result` у событий производства. Пустые выражения ошибок также сопоставлены с исходными коллекторами. Счётчики с метками появляются после события с соответствующим набором значений, панели ошибок дополнительно фильтруют нулевой прирост. [Gateway](services/gateway.md) · [Orders](../services/orders/internal/service/metrics.go) · [Payment](../services/payment/internal/service/metrics.go) · [Delivery](../services/delivery/internal/service/metrics.go) · [Notification](../services/notification/internal/service/metrics.go) · [Loyalty](../services/loyalty/internal/service/metrics.go)

## Предупреждения

| Правило | Условие | Когда очищается |
| --- | --- | --- |
| `FoodPlatformScrapeUnavailable` | `up == 0` в двух соседних оценках с шагом 30 с. Проверить scrape и readiness. | На первой оценке с `up == 1`. |
| `FoodPlatformPaymentUnknown` | Возраст старейшего `unknown` строго больше 120 с в двух соседних оценках. Порог критического разбора 10 мин остаётся в регламенте. | На первой оценке с возрастом до 120 с включительно. |
| `FoodPlatformOrderAcceptedTooLong` | Возраст старейшего `accepted` строго больше 60 с. Срабатывает при первой оценке. Проверить последний снимок кухни. | Когда старейший `accepted` укладывается в 60 с или заказов в этом статусе больше нет. |
| `FoodPlatformOutboxDelayed` | В одном экземпляре сервиса одновременно есть записи outbox и старейшая запись старше 60 с. Требуются две соседние оценки. | При опустошении очереди или снижении возраста до 60 с включительно. |

`/alerts` показывает состояние правил, а `/api/v1/rules?type=alert` возвращает состояние, активные предупреждения и ошибки оценки. `pending` означает, что правило ждёт подтверждающей оценки. `firing` означает, что выполнен порог срабатывания. При пропаже ряда или значении `-1` у DB gauge соответствующий бизнес-алерт очищается. В таком случае состояние проверяют по scrape, панели ошибок чтения БД и readiness перед выводом о восстановлении. [Правила](../deploy/compose/monitoring/alerts.yml) · [Регламент](recovery-runbook.md) · [Документация Prometheus](https://prometheus.io/docs/prometheus/latest/configuration/alerting_rules/)

### Проверка конфигурации на стенде

В 12:49 UTC пересоздан только контейнер Prometheus, каталог TSDB остался на томе `food-platform-observe_prometheus-data`. Идентификаторы остальных контейнеров совпали до и после обновления. `promtool check config` в контейнере подтвердил загрузку одного файла с четырьмя правилами. Все правила получили `health=ok` и `state=inactive`. Страница `/alerts` ответила HTTP 200, `/targets` показала 9 из 9 целей `UP`, запрос через Grafana вернул `sum(up{job="food-platform"}) = 9`.

### Повтор проверки

Из корня репозитория с `promtool` версии стенда:

```bash
promtool check config deploy/compose/monitoring/prometheus.yml
promtool test rules deploy/compose/monitoring/alerts.test.yml
```

`promtool` 3.13.6 подтвердил синтаксис четырёх правил и успешно выполнил оба сценария с синтетическими рядами в изолированном контейнере. В тесте на входе пороговые значения и здоровый scrape. На 30-й секунде scrape, оплата и outbox переходят в `pending`, а `accepted` — сразу в `firing`. На 60-й секунде все четыре правила в `firing`, на 90-й очищаются. Второй сценарий покрывает единичный сбой, ошибку чтения БД и условие совпадения экземпляров для outbox. [Тестовые ряды](../deploy/compose/monitoring/alerts.test.yml)

В стенде сверяйте [Targets](http://127.0.0.1:9190/targets), [Alerts](http://127.0.0.1:9190/alerts) и дашборд выбранного сигнала на одном временном интервале. Зафиксируйте UTC последнего здорового замера, порогового значения, срабатывания и первого здорового замера после восстановления. Для сценария отказа и для изменения данных используйте согласованный с владельцем тестовый контур. [Сценарии регламента](recovery-runbook.md#приёмка-на-тестовом-стенде)

## Границы наблюдаемости

- Outbox измеряет очередь публикации в delivery, loyalty, orders и payment. В targets отсутствуют Kafka и PostgreSQL. Отставание consumer group, новые записи в DLQ и серверные показатели PostgreSQL текущими рядами не покрыты. Значение `-1` и readiness помогают диагностировать сбой доступа приложения к БД. [Коллектор outbox](../pkg/kafka/metrics.go) · [Регламент DLQ](recovery-runbook.md)
- У `mock-externals` нет цели scrape. Платёжный шлюз, курьер и push видны по результатам и времени вызовов из приложений. Кухня видна по возрасту `accepted` и обработанным снимкам. Длину внутренней очереди кухни и акт её подтверждения проверяют по состоянию мока и снимку заказа. [Коллекторы заказов](../services/orders/internal/service/metrics.go) · [Приёмка моков](fp10-scenario-acceptance.md)
- Для выбранных правил достаточно существующих метрик. Добавление отдельных экспортёров и разделение возраста `accepted` по наличию снимка потребуются, если для этих сигналов понадобится самостоятельная автоматическая эскалация.

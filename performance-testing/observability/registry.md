# Реестр источников и покрытие наблюдаемости

Фактические имена series перечислены в `metric-names.txt`. Рабочие PromQL в `queries.json`, результаты `results/<run>/prometheus/<query>.json`. Приложения scrape 5 с, инфраструктура 15 с; экспорт query_range 5 с, окно rate 30 с/1 мин. Пустая series и NaN отражают отсутствие наблюдений. Метки component, route, method, code, operation/consumer group проверяются в JSON ответа (у разных метрик разные labels). Никаких ID заказов в метках.

| Показатели | Источник и запрос | Единицы / доказательство |
|---|---|---|
| Offered/started/completed/dropped, VU, errors, transport, p50/95/99/max | generator.jsonl, sessions.jsonl, requests.jsonl, summary.py | итерации/с, число, мс; клиентские raw |
| Входящий RPS | nginx_http_requests_total + клиентские requests.jsonl | req/s, edge_rps |
| RED по сервису, маршруту, методу, статусу | http_requests_total, http_request_duration_seconds_bucket, http_requests_in_flight | http_rps, http_p50/90/95/99, http_inflight |
| Вызовы зависимостей и защитные механизмы | http_client_requests_total, http_client_request_duration_seconds_bucket, http_client_retries_total, http_client_circuit_open, http_client_circuit_rejections_total | client_rps/retries/p95/p99, circuit |
| CPU, RSS, heap, goroutines, рестарт | process_cpu_seconds_total, process_resident_memory_bytes, go_memstats_heap_alloc_bytes, go_goroutines, process_start_time_seconds | cores, bytes, threads, seconds; process_cpu/rss/heap/goroutines/restart |
| CPU throttling, RAM, OOM | container_cpu_throttled_seconds_total, container_memory_usage_bytes, container_memory_limit_bytes, container_oom_kills_total | seconds/s, bytes, count; throttle/memory/memory_limit/oom; доступны для 9 instrumented components |
| Все контейнеры, диск/сеть | Docker stats, docker inspect, df | CPU % одного ядра, RAM/limit, сетевые/блочные переданные байты, рестарты; docker-stats.jsonl, containers.txt |
| DB QPS/latency | db_query_duration_seconds_count/bucket | req/s, seconds; db_qps/db_p95/db_p99 |
| DB TPS, ожидание, блокировки | pg_stat_database_xact_commit/rollback, db_pool_acquired_connections/max_connections, db_pool_wait_seconds_total, db_pool_empty_acquires_total, pg_locks_count, pg_stat_activity_count, pg_stat_activity_max_tx_duration, pg_stat_database_deadlocks | tx/s, count, seconds/s; db_* |
| DB IO/size | pg_stat_database_blk_read_time/write_time, pg_database_size_bytes | ms/s, bytes; db_read_time/db_write_time/db_size |
| Redis hit/miss, rate, memory, eviction | redis_keyspace_hits_total/misses_total, redis_commands_processed_total, redis_memory_used_bytes, redis_evicted_keys_total | ops/s, bytes; redis_* |
| Kafka publish/consume/lag/age | kafka_producer_records_total, kafka_consumer_events_total, kafka_consumergroup_lag_sum, kafka_consumer_message_age_seconds_bucket, kafka_consumergroup_members, kafka_topic_partition_current_offset | records/s, records, seconds, count; kafka_* |
| Outbox и notification backlog | outbox_pending/oldest_pending_age_seconds, notification_pending/pending_oldest_age_seconds | records, seconds |
| Business throughput | orders_created_total, orders_status_transitions_total, payment_status_transitions_total, payment_unknown_payments, payment_amount_mismatch_total | orders/s, payments/s, count |
| Внешняя PSP latency | payment_gateway_call_duration_seconds_bucket | seconds; psp_p50/90/95/99 |
| Business correctness | PSP inspector, orders/payment SQL по ID заказов теста, order_status_history | reconciliation.json, db-reconciliation.json, order timeline |

## Пробелы

Не подтверждены IOPS и задержки диска VM/конкретного контейнера, сетевые drops/errors на уровне VM, cgroup throttling для всех 22 контейнеров, детальная трассировка spans. Docker stats включает суммарный block I/O и network I/O; это не измерение IOPS и latency. Отсутствие scrape series контейнеров вне instrumented Go-компонентов означает пробел, а не отсутствие throttling. Распределенный trace backend отсутствует в Compose. Клиентские UUID запросов позволяют коррелировать доступные gateway logs. Часть runtime (NGINX/PSP) наблюдаема через docker stats/NGINX exporter, показатели Go runtime неприменимы к NGINX. Kafka — один брокер, HA failover N/A, проверка отключения брокера не разрешена. Ограничения учитываются при заключении о первопричине.

Grafana: оригинальная панель `orders-dashboard.json`, отдельная `performance-dashboard.json` скопирована в фактически смонтированную папку дашбордов, API Grafana подтвердил HTTP 200 по UID `food-platform-performance`. Изменение только provisioning, diff `dashboard.diff`. Для отката удалить именно этот добавленный файл из `.dev/worktrees/observability-expansion/deploy/compose/monitoring/grafana/dashboards/performance-testing.json`.

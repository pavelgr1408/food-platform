#!/usr/bin/env bash
# Контрактная проверка без Docker: собирает restaurant/menu/orders/payment/delivery и mock шлюза, запускает их на Postgres
# и гоняет tools/contract-check/check.py для сценариев catalog, orders, payment, staff и delivery.
# Снимки доступности проходят через kfake. Payment и delivery в этих сценариях
# используют фикстуры в своих БД вместо событий orders.state;
# возврат при отмене (нужен orders.status через Kafka) проверяется только на живом стенде: make contract-check SCENARIO=staff.
#   DB_ADMIN_URL  — админский URL Postgres (по умолчанию postgres://postgres:postgres@localhost:5432/postgres)
#   PYTHON        — интерпретатор с pyyaml/jsonschema (по умолчанию python3)
set -euo pipefail
cd "$(dirname "$0")/../.."

ADMIN="${DB_ADMIN_URL:-postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable}"
PY="${PYTHON:-python3}"
WORK="$(mktemp -d)"
PIDS=()

cleanup() {
  for p in "${PIDS[@]:-}"; do [ -n "$p" ] && kill "$p" 2>/dev/null || true; done
  wait 2>/dev/null || true
  rm -rf "$WORK"
}
trap cleanup EXIT

dburl() { echo "${ADMIN%/*}/$1?sslmode=disable"; }

for db in restaurant menu orders payment delivery; do
  psql "$ADMIN" -qc "DROP DATABASE IF EXISTS $db WITH (FORCE)" -c "CREATE DATABASE $db"
done

for svc in restaurant menu orders payment delivery; do
  go build -o "$WORK/$svc" "./services/$svc/cmd/$svc-service"
done
go build -o "$WORK/mock" ./tools/mock-externals
go build -o "$WORK/kfake" ./tools/kfake-broker
BROKER="${RESTAURANT_AVAILABILITY_TEST_BROKER:-127.0.0.1:19092}"
if [ -z "${RESTAURANT_AVAILABILITY_TEST_BROKER:-}" ]; then
  "$WORK/kfake" -port 19092 >"$WORK/kfake.log" 2>&1 &
  PIDS+=("$!")
fi

start() { # имя порт [env...]
  local name=$1 port=$2; shift 2
  env APP_ENV=dev AUTH_MODE=dev LOG_LEVEL=warn HTTP_PORT="$port" DATABASE_URL="$(dburl "$name")" "$@" \
    "$WORK/$name" >"$WORK/$name.log" 2>&1 &
  PIDS+=("$!")
}

start restaurant 8082 SEED_ON_START=true KAFKA_BROKERS="$BROKER" AVAILABILITY_REFRESH_INTERVAL=2s
RESTAURANT_PID=$!
start menu 8083 SEED_ON_START=true KAFKA_BROKERS="$BROKER"
start orders 8084 KAFKA_BROKERS="$BROKER"

start payment 8085 KAFKA_BROKERS="$BROKER" GATEWAY_URL=http://localhost:9091 POS_URL=http://localhost:9093 RECONCILE_BACKOFF_MIN=1s
start delivery 8087 RESTAURANT_URL=http://localhost:8082
env MOCKS=payment,pos MOCK_DELAY=1s MOCK_PAYMENT_WEBHOOK_URL=http://localhost:8085/webhooks/payments/gateway \
  MOCK_POS_WEBHOOK_URL=http://localhost:8085/webhooks/payments/pos "$WORK/mock" >"$WORK/mock.log" 2>&1 &
PIDS+=("$!")

for port in 8082 8083 8084 8085 8087; do
  for i in $(seq 1 60); do
    curl -fsS "http://localhost:$port/actuator/health" >/dev/null 2>&1 && break
    [ "$i" = 60 ] && { echo "сервис на :$port не поднялся"; tail -n 30 "$WORK"/*.log; exit 1; }
    sleep 1
  done
done

# Реальные проверки payment и delivery проходят внутренний маршрут orders.
# В тестовой БД создаём гостевые записи того же заказа с отдельным хешем ключа.
read -r guest_key guest_hash < <("$PY" -c 'import base64, hashlib, secrets; key = secrets.token_bytes(32); print(base64.urlsafe_b64encode(key).decode().rstrip("="), hashlib.sha256(key).hexdigest())')
psql "$(dburl orders)" -v ON_ERROR_STOP=1 -qc "INSERT INTO orders
  (id, number, cart_id, restaurant_id, status, payment_method, fulfillment_type, currency, subtotal, total, guest_access_hash, guest_access_until)
  SELECT oid::uuid, number, gen_random_uuid(), 'a1000000-0000-4000-8000-000000000004', 'accepted', method, fulfillment,
         'RUB', 34900, 34900, decode('$guest_hash', 'hex'), now() + interval '1 hour'
  FROM (VALUES
    ('a1000000-0000-4000-8000-0000000000a1', 'R1-CI-0001', 'pickup', 'online_card'),
    ('a1000000-0000-4000-8000-0000000000a2', 'R4-CI-0002', 'pickup', 'pos'),
    ('a1000000-0000-4000-8000-0000000000b1', 'R4-CI-0003', 'delivery', 'online_card'),
    ('a1000000-0000-4000-8000-0000000000b2', 'R4-CI-0004', 'delivery', 'online_card')
  ) AS seed(oid, number, fulfillment, method)"

menu_item=$(psql "$(dburl menu)" -XAtqc "SELECT id FROM items WHERE restaurant_id = 'a1000000-0000-4000-8000-000000000004' AND name = 'BLT Классик'")
[ -n "$menu_item" ]
psql "$(dburl payment)" -v ON_ERROR_STOP=1 -qc "INSERT INTO payment_orders (order_id, revision, order_number, restaurant_id, fulfillment, method, amount, currency, items)
  VALUES ('a1000000-0000-4000-8000-0000000000a1', 1, 'R1-CI-0001', 'a1000000-0000-4000-8000-000000000004', 'pickup', 'online_card', 34900, 'RUB', '[{\"menuItemId\":\"$menu_item\",\"quantity\":1}]'),
         ('a1000000-0000-4000-8000-0000000000a2', 1, 'R4-CI-0002', 'a1000000-0000-4000-8000-000000000004', 'pickup', 'pos', 34900, 'RUB', '[{\"menuItemId\":\"$menu_item\",\"quantity\":1}]')"

# Доставки для сценария delivery: курьер назначен / доставлено (контакты курьера после вручения не отдаются)
psql "$(dburl delivery)" -qc "INSERT INTO deliveries (id, order_id, order_number, restaurant_id, revision, status, address, dest_lat, dest_lon, contact_name, contact_phone,
    amount, courier_ref, courier_id, courier_name, courier_phone, eta_at, search_started_at, created_at, updated_at)
  VALUES ('d1000000-0000-4000-8000-0000000000d1', 'a1000000-0000-4000-8000-0000000000b1', 'R4-CI-0003', 'a1000000-0000-4000-8000-000000000004', 1, 'assigned',
          'Невский пр., 30', 59.94, 30.33, 'Иван', '+79990000001', 34900, 'cr_ci1', 'c01', 'Анна', '+79990000002', now() + interval '20 minutes', now(), now(), now()),
         ('d1000000-0000-4000-8000-0000000000d2', 'a1000000-0000-4000-8000-0000000000b2', 'R4-CI-0004', 'a1000000-0000-4000-8000-000000000004', 1, 'delivered',
          'Невский пр., 30', 59.94, 30.33, 'Иван', '+79990000001', 34900, 'cr_ci2', 'c01', 'Анна', '+79990000002', NULL, now(), now(), now())"

tools/contract-check/wait-availability.sh "$(dburl orders)" || { tail -n 30 "$WORK"/*.log; exit 1; }

# Изменение в исходном каталоге должно попасть в Kafka и обновить сохранённую реплику.
set_restaurant_active() {
  local expected=$1
  psql "$(dburl restaurant)" -v ON_ERROR_STOP=1 -qc "UPDATE restaurants SET active = $expected
    WHERE id = 'a1000000-0000-4000-8000-000000000006'"
  for _ in $(seq 1 30); do
    active=$(psql "$(dburl orders)" -XAtqc "SELECT snapshot->>'active' FROM restaurant_availability_replica
      WHERE restaurant_id = 'a1000000-0000-4000-8000-000000000006'")
    if [ "$active" = "$expected" ]; then
      echo "restaurant availability replicated: active=$expected"
      return 0
    fi
    sleep 1
  done
  echo "изменение доступности не применилось"
  tail -n 30 "$WORK"/*.log
  return 1
}
set_restaurant_active true
set_restaurant_active false

rc=0
"$PY" tools/contract-check/menu_reservation.py "$(dburl menu)" "$(dburl orders)" "$(dburl payment)" || rc=$?
for scenario in catalog payment staff delivery orders; do
  if [ "$scenario" = orders ]; then
    # Orders and pickup slot checks must use the persisted local state with the source offline.
    kill "$RESTAURANT_PID"
    wait "$RESTAURANT_PID"
    if curl -fsS --max-time 2 http://127.0.0.1:8082/health/ >/dev/null 2>&1; then
      echo "restaurant HTTP API is still reachable"
      exit 1
    fi
    echo "restaurant HTTP API stopped"
  fi
  echo "== contract-check $scenario"
  CC_PAYMENT_ORDER=a1000000-0000-4000-8000-0000000000a1 CC_PAYMENT_AMOUNT=34900 CC_POS_ORDER=a1000000-0000-4000-8000-0000000000a2 \
    CC_DELIVERY_ASSIGNED=a1000000-0000-4000-8000-0000000000b1 CC_DELIVERY_DELIVERED=a1000000-0000-4000-8000-0000000000b2 \
    CC_GUEST_KEY="$guest_key" \
    "$PY" tools/contract-check/check.py "$scenario" || rc=$?
done
# Ускоряем истечение снимка в тестовой БД при уже остановленном источнике.
psql "$(dburl orders)" -v ON_ERROR_STOP=1 -qc "UPDATE restaurant_availability_replica
  SET observed_at = now() - interval '3 minutes' WHERE restaurant_id = 'a1000000-0000-4000-8000-000000000004'"
status=$(curl -sS -o "$WORK/stale.json" -w '%{http_code}' -X POST http://127.0.0.1:8084/carts \
  -H 'Content-Type: application/json' -d '{"restaurantId":"a1000000-0000-4000-8000-000000000004","guest":true}')
if [ "$status" = 503 ] && "$PY" -c 'import json, sys; sys.exit(json.load(sys.stdin).get("code") != "RESTAURANT_UNAVAILABLE")' < "$WORK/stale.json"; then
  echo "OK   createCart: просроченный снимок → 503 RESTAURANT_UNAVAILABLE"
else
  echo "FAIL createCart: просроченный снимок, HTTP $status"
  rc=1
fi

[ "$rc" = 0 ] || { echo "--- логи сервисов"; tail -n 40 "$WORK"/*.log; }
exit "$rc"

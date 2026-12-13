#!/usr/bin/env bash
# Wait for orders to consume the seeded catalog before exercising checkout.
set -euo pipefail

for _ in $(seq 1 30); do
  ready=$(psql "$1" -XAtqc "SELECT count(*) FROM restaurant_availability_replica
    WHERE restaurant_id IN ('a1000000-0000-4000-8000-000000000004', 'a1000000-0000-4000-8000-000000000006')
      AND observed_at > now() - interval '1 minute'" 2>/dev/null) || ready=0
  menus=$(psql "$1" -XAtqc "SELECT count(*) FROM menu_replica
    WHERE restaurant_id = 'a1000000-0000-4000-8000-000000000004'
      AND observed_at > now() - interval '1 minute'" 2>/dev/null) || menus=0
  [ "$ready" = 2 ] && [ "$menus" = 1 ] && exit 0
  sleep 1
done
echo "orders did not receive the seeded restaurant availability and menu snapshots" >&2
exit 1

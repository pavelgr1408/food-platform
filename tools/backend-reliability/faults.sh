#!/usr/bin/env bash
# Controlled failures on this task's local Compose project.
set -euo pipefail
cd "$(dirname "$0")/../.."
if [[ $(docker context show) != desktop-linux || -n ${DOCKER_HOST:-} ]]; then
  echo 'Fault tests require the local Docker Desktop context.' >&2
  exit 1
fi

out=${1:?Usage: faults.sh OUTPUT_DIRECTORY}
mkdir "$out"
container() {
  docker ps -q --filter label=com.docker.compose.project=food-platform-be --filter "label=com.docker.compose.service=$1"
}
redis=$(container redis)
restaurant=$(container restaurant)
[[ $(printf '%s\n' "$redis" | wc -l) = 1 && -n "$redis" ]]
[[ $(printf '%s\n' "$restaurant" | wc -l) = 1 && -n "$restaurant" ]]
paused=
cleanup() {
  if [[ -n "$paused" ]]; then docker unpause "$paused" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT
pause_target() {
  docker pause "$1" >/dev/null
  paused=$1
}
resume() {
  docker unpause "$paused" >/dev/null
  paused=
}
metric_scrape() {
  curl --noproxy '*' -fsS --max-time 3 "$1"
}

metric_scrape http://127.0.0.1:18081/metrics > "$out/auth-before.prom"
pause_target "$redis"
node tools/backend-reliability/auth-load.mjs http://127.0.0.1:18081 hit 20 8 "$out/redis-outage.json"
metric_scrape http://127.0.0.1:18081/metrics > "$out/auth-outage.prom"
resume
node tools/backend-reliability/auth-load.mjs http://127.0.0.1:18081 hit 20 8 "$out/redis-recovery.json"
metric_scrape http://127.0.0.1:18081/metrics > "$out/auth-recovered.prom"

postgres=$(container postgres)
[[ $(printf '%s\n' "$postgres" | wc -l) = 1 && -n "$postgres" ]]
token=$(curl --noproxy '*' -fsS --max-time 3 -H 'Content-Type: application/json' \
  --data '{"phone":"+79990000000","password":"123456"}' http://127.0.0.1:18081/auth/login |
  node -p "JSON.parse(require('node:fs').readFileSync(0)).accessToken")
introspect() {
  printf '{"token":"%s"}' "$token" |
    curl --noproxy '*' -sS -o /dev/null --max-time 3 -w '%{http_code} %{time_total}\n' \
      -H 'Content-Type: application/json' --data-binary @- http://127.0.0.1:18081/auth/introspect
}
introspect > "$out/auth-lease-before-outage.txt"
pause_target "$postgres"
sleep 1
introspect > "$out/auth-lease-expired.txt"
grep -q '^500 ' "$out/auth-lease-expired.txt"
resume
unset token

get() {
  curl --noproxy '*' -sS -o /dev/null --max-time 14 -w '%{http_code} %{time_total}\n' "http://127.0.0.1:18080$1"
}
edge() {
  metric_scrape http://127.0.0.1:19113/metrics
}
wait_state() {
  local target=$1
  for ((i=0;i<30;i++)); do
    if edge > "$out/latest.prom" &&
      grep -Fxq "circuit_breaker_state{service=\"gateway\",integration=\"restaurant\"} $target" "$out/latest.prom"; then
      return 0
    fi
    sleep 1
  done
  return 1
}
pause_target "$restaurant"
for i in {1..10}; do get '/restaurants' > "$out/restaurant-timeout-$i.txt" & done
get '/promotions' > "$out/loyalty-during-restaurant-outage.txt"
wait
wait_state 1
cp "$out/latest.prom" "$out/restaurant-open.prom"
get '/restaurants' > "$out/restaurant-open-rejected.txt"
wait_state 2
get '/restaurants' > "$out/restaurant-half-open-failed.txt"
wait_state 1
cp "$out/latest.prom" "$out/restaurant-open-again.prom"
for ((i=0;i<10;i++)); do
  metric_scrape http://127.0.0.1:19090/api/v1/alerts > "$out/alerts-outage.json"
  if grep -q 'FoodPlatformBreakerRepeatedlyOpen' "$out/alerts-outage.json"; then break; fi
  sleep 1
done
resume
wait_state 2
get '/restaurants' > "$out/restaurant-half-open-recovered.txt"
wait_state 0
mv "$out/latest.prom" "$out/restaurant-closed.prom"

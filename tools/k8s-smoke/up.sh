#!/usr/bin/env bash
# Smoke периметра в локальном k8s (долг 37): NGINX + postgres + kafka + redis + сервисы платформы.
#   up.sh           — поднять стенд, прогнать newman (gateway: папки 0,1,2,4) и checks.py
#   up.sh checks    — только checks.py (стенд уже поднят)
#   up.sh clean     — удалить стенд (релизы, namespace)
# Переменные: NS (food), INGRESS_HOST (localhost), INGRESS_URL (http://$INGRESS_HOST), KIND_CLUSTER, FRESH (по умолчанию 0; 1: пересоздать namespace),
#   BUYER_HOST (food.localhost), STAFF_HOST (staff.food.localhost),
#   SMOKE_ANY_CONTEXT=1 (разрешить не-локальный kube-context), SKIP_BUILD=1 (образы уже собраны).
# Совместим с bash 3.2 (macOS).
set -euo pipefail
cd "$(dirname "$0")/../.."

NS="${NS:-food}"
INGRESS_HOST="${INGRESS_HOST:-localhost}"
INGRESS_URL="${INGRESS_URL:-http://$INGRESS_HOST}"
BUYER_HOST="${BUYER_HOST:-food.localhost}"
STAFF_HOST="${STAFF_HOST:-staff.food.localhost}"
FRESH="${FRESH:-0}"
SERVICES=(auth restaurant menu orders payment loyalty delivery notification gateway)
WEB_APPS=(web-app web-app-staff)
DB_SERVICES=(auth restaurant menu orders payment loyalty delivery notification)
PY="${PYTHON:-python3}"
CMD="${1:-up}"

log() { printf '\n== %s\n' "$*"; }
die() { echo "ОШИБКА: $*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "нужен $1"; }

[ "$INGRESS_HOST" != "$BUYER_HOST" ] && [ "$INGRESS_HOST" != "$STAFF_HOST" ] && [ "$BUYER_HOST" != "$STAFF_HOST" ] \
  || die "INGRESS_HOST, BUYER_HOST и STAFF_HOST должны различаться"

for t in kubectl helm docker; do need "$t"; done
CTX="$(kubectl config current-context)"
case "$CTX" in
  docker-desktop|kind-*|minikube|rancher-desktop|orbstack) ;;
  *) [ "${SMOKE_ANY_CONTEXT:-}" = 1 ] || die "kube-context '$CTX' не похож на локальный (docker-desktop|kind-*|minikube|…). Если уверены: SMOKE_ANY_CONTEXT=1" ;;
esac
echo "kube-context: $CTX · namespace: $NS · ingress: $INGRESS_URL"

dump() {
  echo "--- диагностика (namespace $NS)"
  kubectl -n "$NS" get pods,jobs,ingress -o wide || true
  for p in $(kubectl -n "$NS" get pods --no-headers 2>/dev/null | awk '$3!="Running" && $3!="Completed"{print $1}'); do
    echo "--- describe/logs $p"
    kubectl -n "$NS" describe pod "$p" | tail -n 25 || true
    kubectl -n "$NS" logs "$p" --all-containers --tail=40 || true
  done
}

wait_deploy() { kubectl -n "$NS" rollout status "deploy/$1" --timeout="${2:-180s}"; }

checks() {
  log "checks.py (топология, HTTP через ingress, лимиты)"
  local fresh=()
  if [ "$FRESH" = 1 ]; then fresh=(--fresh); fi
  "$PY" tools/k8s-smoke/checks.py --ingress-url "$INGRESS_URL" --host "$INGRESS_HOST" --buyer-host "$BUYER_HOST" --staff-host "$STAFF_HOST" --namespace "$NS" ${fresh[@]+"${fresh[@]}"}
}

clean() {
  log "удаляю стенд"
  for r in "${SERVICES[@]}" "${WEB_APPS[@]}"; do helm uninstall "$r" -n "$NS" >/dev/null 2>&1 || true; done
  kubectl delete namespace "$NS" --ignore-not-found --wait=true
}

case "$CMD" in
  checks) checks; exit $? ;;
  clean) clean; exit 0 ;;
  up) ;;
  *) die "неизвестная команда '$CMD' (up|checks|clean)" ;;
esac

trap 'rc=$?; if [ $rc -ne 0 ]; then dump; fi; exit $rc' EXIT

if [ "$FRESH" = 1 ]; then clean; fi

if [ "${SKIP_BUILD:-}" != 1 ]; then
  log "сборка образов"
  for s in "${SERVICES[@]}"; do make docker-build SERVICE="$s"; done
  for app in "${WEB_APPS[@]}"; do
    docker build -f frontend/Dockerfile --build-arg APP="$app" --build-arg VITE_API_MODE=real --build-arg VITE_PAYMENT_MODE=poll \
      -t "food/$app:dev" .
  done
  docker build -f deploy/docker/Dockerfile --build-arg SRC=tools/mock-externals --build-arg TARGET=./tools/mock-externals \
    -t food/mock-externals:dev .
fi
if [ -n "${KIND_CLUSTER:-}" ]; then
  for s in "${SERVICES[@]}" "${WEB_APPS[@]}" mock-externals; do kind load docker-image "food/$s:dev" --name "$KIND_CLUSTER"; done
fi

log "namespace, секреты, Postgres"
make k8s-dev-secrets NS="$NS"
kubectl -n "$NS" apply -f deploy/k8s-dev/postgres.yaml
wait_deploy postgres 180s
# Init-скрипт образа работает только на пустом каталоге. При обновлении добавляем
# недостающие роли и БД без пересоздания Postgres и без изменения существующих владельцев.
# Временный сервер инициализации слушает только Unix-сокет; ждём основной сервер по TCP.
for i in $(seq 1 45); do
  if kubectl -n "$NS" exec deploy/postgres -- pg_isready -q -h 127.0.0.1; then break; fi
  [ "$i" != 45 ] || die "PostgreSQL не слушает TCP"
  sleep 2
done
kubectl -n "$NS" exec -i deploy/postgres -- psql -U postgres -d postgres -v ON_ERROR_STOP=1 \
  -v "services=${DB_SERVICES[*]}" <<'SQL'
SELECT pg_advisory_lock(43671080);
SELECT format('CREATE ROLE %I LOGIN PASSWORD %L', svc, svc)
  FROM unnest(string_to_array(:'services', ' ')) AS svc
  WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = svc)
\gexec
SELECT format('CREATE DATABASE %I OWNER %I', svc, svc)
  FROM unnest(string_to_array(:'services', ' ')) AS svc
  WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = svc)
\gexec
SQL

log "Redis"
kubectl -n "$NS" apply -f deploy/k8s-dev/redis.yaml
wait_deploy redis 120s

log "Kafka и топики"
kubectl -n "$NS" delete job kafka-topics --ignore-not-found
kubectl -n "$NS" create configmap kafka-init \
  --from-file=create-topics.sh=deploy/compose/kafka/create-topics.sh --from-file=topics.txt=deploy/compose/kafka/topics.txt \
  --dry-run=client -o yaml | kubectl apply -f -
kubectl -n "$NS" apply -f deploy/k8s-dev/kafka.yaml
wait_deploy kafka 240s
kubectl -n "$NS" wait --for=condition=complete job/kafka-topics --timeout=240s

log "сервисы (helm, 1 реплика)"
COMMON=(-n "$NS" --set replicas=1 --wait --timeout 4m)
install_service() {
  local values="$1" image_id
  local name="${values##*/}"
  name="${name%.yaml}"
  local image_version=()
  shift
  # :dev остаётся постоянным. Идентификатор меняет шаблон pod только при изменении локального образа.
  if image_id="$(docker image inspect -f '{{.Id}}' "food/$name:dev" 2>/dev/null)"; then
    image_version=(--set-string "podAnnotations.food-platform\\.local/image-id=$image_id")
  fi
  helm upgrade --install "$name" deploy/charts/service -f "$values" "${COMMON[@]}" \
    ${image_version[@]+"${image_version[@]}"} "$@"
}
install_service deploy/values/auth.yaml
for s in restaurant menu orders payment loyalty notification; do
  seed=()
  # демо-каталог (ресторан №4 и меню) нужен сценарию заказа в newman; в values его нет — только для smoke
  case "$s" in restaurant|menu) seed=(--set-string env.SEED_ON_START=true) ;; esac
  install_service "deploy/values/$s.yaml" ${seed[@]+"${seed[@]}"}
done
install_service deploy/values/delivery.yaml
kubectl -n "$NS" apply -f deploy/k8s-dev/mock-externals.yaml
if mock_image="$(docker image inspect -f '{{.Id}}' food/mock-externals:dev 2>/dev/null)"; then
  kubectl -n "$NS" patch deploy mock-externals --type=merge \
    -p "{\"spec\":{\"template\":{\"metadata\":{\"annotations\":{\"food-platform.local/image-id\":\"$mock_image\"}}}}}"
fi
wait_deploy mock-externals 120s
install_service deploy/k8s-dev/values/web-app.yaml
install_service deploy/k8s-dev/values/web-app-staff.yaml

EDGE_ARGS=(--set-string "env.EDGE_API_HOST=$INGRESS_HOST"
           --set-string "env.EDGE_BUYER_HOST=$BUYER_HOST"
           --set-string "env.EDGE_STAFF_HOST=$STAFF_HOST")
for svc in auth restaurant menu orders payment loyalty delivery notification; do
  key="$(printf '%s' "$svc" | tr '[:lower:]' '[:upper:]')"
  EDGE_ARGS+=(--set-string "env.EDGE_${key}_ADDR=$svc.$NS.svc.cluster.local:80")
done
EDGE_ARGS+=(--set-string "env.EDGE_BUYER_ADDR=web-app.$NS.svc.cluster.local:80"
            --set-string "env.EDGE_STAFF_ADDR=web-app-staff.$NS.svc.cluster.local:80")
install_service deploy/values/gateway.yaml "${EDGE_ARGS[@]}"

log "жду ответа ingress"
ok=0
for i in $(seq 1 60); do
  if curl -fsS --max-time 5 -H "Host: $INGRESS_HOST" "$INGRESS_URL/actuator/health" >/dev/null 2>&1 &&
     curl -fsS --max-time 5 -H "Host: $BUYER_HOST" "$INGRESS_URL/readyz" >/dev/null 2>&1 &&
     curl -fsS --max-time 5 -H "Host: $STAFF_HOST" "$INGRESS_URL/readyz" >/dev/null 2>&1; then
    ok=1
    break
  fi
  sleep 2
done
[ "$ok" = 1 ] || die "не готовы маршруты Ingress на $INGRESS_URL (hosts: $INGRESS_HOST, $BUYER_HOST, $STAFF_HOST)"

log "newman: gateway через ingress (папки 0,1,2,4; 3 и 5 — в checks.py)"
if command -v newman >/dev/null 2>&1; then NEW=newman; else NEW="npx -y newman@6"; fi
$NEW run postman/gateway/gateway.postman_collection.json --env-var "baseUrl=$INGRESS_URL" \
  --folder "0. Пробы и ключи" --folder "1. Вход и токены" --folder "2. Отказы на периметре (до сервисов)" \
  --folder "4. Заказ клиента через периметр (владелец — из JWT)"

checks
trap - EXIT
echo
echo "smoke периметра NGINX пройден"

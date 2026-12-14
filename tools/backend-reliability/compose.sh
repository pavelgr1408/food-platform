#!/usr/bin/env bash
# Isolated exploratory load-test project. Ports are bound to loopback.
set -euo pipefail
cd "$(dirname "$0")/../.."
if [[ $(docker context show) != desktop-linux || -n ${DOCKER_HOST:-} ]]; then
  echo 'Backend reliability runs require the local Docker Desktop context.' >&2
  exit 1
fi

export AUTH_MODE=jwks REDIS_ADDR=redis:6379 FP_AUTH_UID_GID="$(id -u):$(id -g)"
export FP_AUTH_KEYS_DIR=./.dev/be/keys OBSERVE_PRODUCTION_DIR=.dev/be/production
export OBSERVE_WEB_PORT=18080 OBSERVE_STAFF_PORT=18089 OBSERVE_PSP_PORT=19091
export OBSERVE_PROMETHEUS_PORT=19090 OBSERVE_GRAFANA_PORT=18030

services=(auth restaurant menu orders payment loyalty delivery notification mock-externals)
args=(--project-directory . -p food-platform-be --profile redis -f deploy/compose/infra.yml)
for service in gateway "${services[@]}" web-app web-app-staff; do
  args+=(-f "deploy/compose/services/$service.yml")
done
args+=(-f deploy/compose/monitoring/compose.yml)
mkdir -p .dev/be
override=.dev/be/local.yml
index=0
{
  echo 'services:'
  for service in "${services[@]}"; do
    binary="$service-service"
    [[ $service != mock-externals ]] || binary=$service
    printf '  %s:\n    image: gcr.io/distroless/static-debian12:nonroot\n    entrypoint: ["/be-bin/%s"]\n    volumes: [".dev/be-bin:/be-bin:ro"]\n' "$service" "$binary"
    if [[ $service == mock-externals ]]; then
      printf '    mem_limit: "%s"\n' "${BE_MOCK_MEMORY:-64m}"
    else
      port=$((18081 + index))
      printf '    ports: !override ["127.0.0.1:%s:%s"]\n' "$port" "$((port - 10000))"
      index=$((index + 1))
    fi
  done
  printf '  gateway:\n    image: food/gateway:be-reliability\n    ports: !override ["127.0.0.1:18080:8080", "127.0.0.1:19113:9113"]\n'
  printf '  postgres:\n    ports: !override ["127.0.0.1:15468:5432"]\n'
  printf '  prometheus:\n    image: "%s"\n' "${BE_PROMETHEUS_IMAGE:-prom/prometheus:v3.13.6-distroless}"
  printf 'networks:\n  default:\n    ipam:\n      config: [{subnet: "%s"}]\n' "${BE_NETWORK_CIDR:-10.245.74.0/24}"
} > "$override"
args+=(-f "$override")

if [[ ${1:-} == prepare ]]; then
  make keys SERVICE=auth
  (umask 077; mkdir -p "$OBSERVE_PRODUCTION_DIR")
  mkdir -p .dev/be-bin .dev/be/buildx
  CGO_ENABLED=0 GOOS=linux go build -p 3 -trimpath -o .dev/be-bin/ ./services/*/cmd/* ./tools/mock-externals
  BUILDX_CONFIG="$PWD/.dev/be/buildx" docker build -f deploy/nginx/Dockerfile -t food/gateway:be-reliability .
  exit 0
fi
exec docker compose "${args[@]}" "$@"

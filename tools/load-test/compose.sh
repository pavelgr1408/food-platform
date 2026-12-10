#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."
if [[ $(docker context show) != desktop-linux || -n ${DOCKER_HOST:-} ]]; then
  echo 'FP-12 requires the local Docker Desktop context' >&2
  exit 1
fi

export AUTH_MODE=jwks REDIS_ADDR=redis:6379 FP_AUTH_UID_GID="$(id -u):$(id -g)"
export OBSERVE_WEB_PORT=13080 OBSERVE_STAFF_PORT=13081 OBSERVE_GRAFANA_PORT=13030
export OBSERVE_PROMETHEUS_PORT=19190 OBSERVE_PSP_PORT=19191
export FP_AUTH_KEYS_DIR=./.dev/fp12/keys OBSERVE_PRODUCTION_DIR=.dev/fp12/production

services=(auth gateway restaurant menu orders payment loyalty delivery notification mock-externals web-app web-app-staff)
args=(--project-directory . -p food-platform-fp12 --profile redis -f deploy/compose/infra.yml)
for service in "${services[@]}"; do
  args+=(-f "deploy/compose/services/$service.yml")
done
args+=(-f deploy/compose/monitoring/compose.yml -f tools/load-test/compose.yml)

if [[ ${1:-} == up ]]; then
  make keys SERVICE=auth
  (umask 077; mkdir -p "$OBSERVE_PRODUCTION_DIR")
fi
if [[ -n ${FP12_IMAGE_TAG:-} ]]; then
  images=.dev/fp12/images.yml
  {
    echo 'services:'
    for service in "${services[@]}"; do
      printf '  %s:\n    image: food-platform-%s:%s\n' "$service" "$service" "$FP12_IMAGE_TAG"
    done
  } > "$images"
  args+=(-f "$images")
fi
exec docker compose "${args[@]}" "$@"

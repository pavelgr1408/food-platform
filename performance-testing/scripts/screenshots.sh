#!/bin/sh
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
case "$1" in /*) OUT=$1;; *) OUT="$ROOT/$1";; esac
[ "$(docker context show)" = desktop-linux ]
docker run --rm --init --network food-platform-observe_default --shm-size=512m \
  -e PERF_GRAFANA_ONLY=${PERF_GRAFANA_ONLY:-} -e NODE_PATH=/modules -e PERF_PLAYWRIGHT_MODULE=/modules/playwright -e PERF_BROWSER_EDGE=gateway -e PERF_BROWSER_GRAFANA=grafana:3000 \
  --mount "type=bind,source=$ROOT/frontend/node_modules,target=/modules,readonly" \
  --mount "type=bind,source=$ROOT/performance-testing/scripts,target=/scripts,readonly" \
  --mount "type=bind,source=$OUT,target=/results" \
  mcr.microsoft.com/playwright:v1.65.0-noble node /scripts/screenshots.cjs /results

#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."
if [[ $(docker context show) != desktop-linux || -n ${DOCKER_HOST:-} ]]; then
  echo 'FP-12 requires the local Docker Desktop context' >&2
  exit 1
fi
output=${1:?Usage: tools/load-test/run.sh OUTPUT}
ids=$(docker ps -q --filter label=com.docker.compose.project=food-platform-fp12)
containers=()
while IFS= read -r container; do
  [[ -z "$container" ]] || containers+=("$container")
done <<< "$ids"
if [[ ${#containers[@]} != 17 ]]; then
  echo 'Expected 17 running containers in food-platform-fp12' >&2
  exit 1
fi

mkdir "$output"
shasum -a 256 tools/load-test/load.mjs > "$output/generator.sha256"
export NO_PROXY=127.0.0.1,localhost no_proxy=127.0.0.1,localhost
{
  date -u '+%Y-%m-%dT%H:%M:%SZ'
  git rev-parse HEAD
  sw_vers
  uname -m
  if [[ -r /Applications/Docker.app/Contents/Info.plist ]]; then
    printf 'Docker Desktop '
    /usr/libexec/PlistBuddy -c 'Print CFBundleShortVersionString' /Applications/Docker.app/Contents/Info.plist
  fi
  node --version
  docker compose version
  docker info --format 'Docker Engine {{.ServerVersion}} · {{.Architecture}} · CPUs {{.NCPU}} · RAM {{.MemTotal}} bytes · {{.OperatingSystem}}'
  docker inspect --format '{{index .Config.Labels "com.docker.compose.service"}} {{.Config.Image}} {{.Image}} {{.HostConfig.NanoCpus}} {{.HostConfig.Memory}}' "${containers[@]}"
  docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' food-platform-fp12-gateway-1 |
    awk -F= '$1 ~ /^(RATE_LIMIT_RPS|RATE_LIMIT_BURST|AUTH_RATE_PER_MIN|AUTH_RATE_BURST)$/'
  docker ps --filter label=com.docker.compose.project=food-platform-fp12 --format '{{.Image}}' |
    while IFS= read -r image; do
      if [[ "$image" == food-platform-* ]]; then
        docker image inspect --format '{{index .RepoTags 0}} {{index .Config.Labels "org.opencontainers.image.revision"}}' "$image"
      fi
    done
} > "$output/environment.txt"

kafka() {
  docker exec food-platform-fp12-kafka-1 "/opt/kafka/bin/kafka-$1.sh" --bootstrap-server localhost:9092 "${@:2}"
}
checkpoint() {
  date -u '+%Y-%m-%dT%H:%M:%SZ' > "$output/$1-time.txt"
  kafka consumer-groups --all-groups --describe |
    awk 'NF >= 6 {print $1, $2, $3, $4, $5, $6}' > "$output/$1-lag.txt"
  kafka get-offsets --topic '.*[Dd][Ll][Qq].*' > "$output/$1-dlq.txt"
}
checkpoint before
(
  while true; do
    date -u '+%Y-%m-%dT%H:%M:%SZ'
    docker stats --no-stream --format '{{json .}}' "${containers[@]}"
    sleep 3
  done
) > "$output/docker-stats.jsonl" &
sampler=$!
trap 'kill "$sampler" 2>/dev/null || true' EXIT

node tools/load-test/load.mjs main "$output/client"
checkpoint after
python3 tools/load-test/evidence.py "$output"

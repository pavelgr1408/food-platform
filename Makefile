# food-platform — единая точка входа разработчика.  `make help`
SHELL := /bin/bash
.DEFAULT_GOAL := help

# Каждый локальный запуск использует один Compose-проект, в том числе из worktree.
SLICE        ?=
PG_URL_TEST  ?= postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable
COMPOSE_BASE := docker compose --project-directory . -p food-platform -f deploy/compose/infra.yml
COMPOSE      := $(COMPOSE_BASE) $(foreach s,$(SLICE),-f deploy/compose/services/$(s).yml)
PLATFORM_SERVICES := auth gateway restaurant menu orders payment loyalty delivery notification mock-externals web-app web-app-staff
FP_RUNTIME_DIR ?= .dev/food-platform
FP_AUTH_KEYS_DIR ?= ./services/auth/config/keys
FP_AUTH_UID_GID ?= $(shell id -u):$(shell id -g)
export FP_AUTH_KEYS_DIR FP_AUTH_UID_GID
export OBSERVE_WEB_PORT ?= 3080
export OBSERVE_STAFF_PORT ?= 3081
export OBSERVE_GRAFANA_PORT ?= 3030
export OBSERVE_PROMETHEUS_PORT ?= 9190
# The release manifest is missing ARM64; use the architecture-specific image on Apple Silicon.
export OBSERVE_PROMETHEUS_IMAGE ?= $(if $(filter arm64 aarch64,$(shell uname -m)),prom/prometheus-linux-arm64:v3.13.6-distroless,prom/prometheus:v3.13.6-distroless)
export OBSERVE_PSP_PORT ?= 9191
OBSERVE_PRODUCTION_DIR := $(FP_RUNTIME_DIR)/production
OBSERVE_COMPOSE := AUTH_MODE=jwks REDIS_ADDR=redis:6379 OBSERVE_PRODUCTION_DIR="$(OBSERVE_PRODUCTION_DIR)" \
	$(COMPOSE_BASE) --profile redis \
	$(foreach s,$(PLATFORM_SERVICES),-f deploy/compose/services/$(s).yml) \
	-f deploy/compose/monitoring/compose.yml
GO_PKGS      := ./...
NS           ?= food
SERVICE      ?=
BASE_URL     ?=
# Python-утилиты (gen-topics, validate-values): venv из `make py-deps`, иначе системный python3
PYTHON       = $(if $(wildcard .dev/venv/bin/python),$(CURDIR)/.dev/venv/bin/python,python3)
export PYTHON

.PHONY: help
help: ## Список команд
	@awk 'BEGIN{FS=":.*##"} /^[a-zA-Z0-9_.-]+:.*##/{printf "  \033[36m%-20s\033[0m %s\n",$$1,$$2}' $(MAKEFILE_LIST)

## ---------- стенд ----------
.PHONY: up down reset ps logs topics check-topics observe-up observe-stop observe-config observe-ps observe-check
up: ## Postgres + Kafka (+ срез SLICE="svc …"); Redis: COMPOSE_PROFILES=redis
	$(COMPOSE) up -d --build
	@echo "Postgres :5432 · Kafka (host) :29092 · топики создаёт kafka-init (docker compose logs kafka-init)"
down: ## Удалить контейнеры общего стенда с сохранением томов
	$(OBSERVE_COMPOSE) down
reset: ## Остановить и УДАЛИТЬ тома (чистые БД и топики)
	$(COMPOSE) down -v
ps: ## Состояние контейнеров
	$(OBSERVE_COMPOSE) ps
logs: ## Логи: make logs SERVICE=kafka
	$(OBSERVE_COMPOSE) logs -f --tail=100 $(SERVICE)
observe-up: observe-config ## Запустить Food Platform, Prometheus и Grafana на localhost
	$(MAKE) keys SERVICE=auth
	@umask 077; mkdir -p "$(OBSERVE_PRODUCTION_DIR)"
	$(OBSERVE_COMPOSE) up --build --wait --wait-timeout 240
	@curl --noproxy 127.0.0.1 -fsS --max-time 5 --retry 10 --retry-connrefused --retry-max-time 60 -o /dev/null http://127.0.0.1:$(OBSERVE_WEB_PORT)/api/actuator/health
	@curl --noproxy 127.0.0.1 -fsS --max-time 5 -o /dev/null http://127.0.0.1:$(OBSERVE_STAFF_PORT)/api/actuator/health
	@curl --noproxy 127.0.0.1 -fsS --max-time 5 -o /dev/null http://127.0.0.1:$(OBSERVE_GRAFANA_PORT)/api/dashboards/uid/food-platform-orders
	@echo 'Grafana: http://127.0.0.1:$(OBSERVE_GRAFANA_PORT)/d/food-platform-orders'
observe-stop: ## Остановить стенд с мониторингом и сохранить его данные
	$(OBSERVE_COMPOSE) stop
observe-config: ## Проверить конфигурацию стенда с мониторингом
	$(OBSERVE_COMPOSE) config -q
observe-ps: ## Состояние контейнеров стенда с мониторингом
	$(OBSERVE_COMPOSE) ps -a
observe-check: ## Сохранить состояние стенда и HTTP-проверки в .dev/<проект>/observe-check.log
	@umask 077; report_dir="$(FP_RUNTIME_DIR)"; mkdir -p "$$report_dir" || exit 1; \
	report=$$(mktemp "$$report_dir/observe-check.XXXXXX") || exit 1; \
	status=0; \
	{ \
	  date '+%Y-%m-%dT%H:%M:%S%z'; \
	  printf '%-18s %-11s %-10s %s\n' SERVICE STATE HEALTH EXIT_CODE; \
	  $(OBSERVE_COMPOSE) ps -a --format '{{printf "%-18s %-11s %-10s %d" .Service .State .Health .ExitCode}}' || status=1; \
	  for port in $(OBSERVE_WEB_PORT) $(OBSERVE_STAFF_PORT); do \
	    for path in / /api/actuator/health /api/restaurants; do \
	      url="http://127.0.0.1:$$port$$path"; \
	      code=$$(curl --noproxy 127.0.0.1 -sS --max-time 5 -o /dev/null -w '%{http_code}' "$$url") || status=1; \
	      printf '%s HTTP %s\n' "$$url" "$$code"; \
	      [ "$$code" = 200 ] || status=1; \
	    done; \
	  done; \
	  printf 'Код завершения проверки: %s\n' "$$status"; \
	} > "$$report" 2>&1; \
	mv -f "$$report" "$$report_dir/observe-check.log" || exit 1; \
	printf 'Отчёт сохранён в %s/observe-check.log\n' "$$report_dir"; \
	exit "$$status"
topics: pydeps-check ## Перегенерировать deploy/compose/kafka/topics.txt из AsyncAPI
	$(PYTHON) tools/gen-topics/gen_topics.py
check-topics: pydeps-check ## topics.txt соответствует AsyncAPI
	$(PYTHON) tools/gen-topics/gen_topics.py --check

## ---------- код ----------
.PHONY: fmt fmt-check vet lint test test-int build
fmt: ## gofmt -w
	gofmt -w pkg services tools
fmt-check: ## gofmt без правок: падает, если есть неотформатированное
	@test -z "$$(gofmt -l pkg services tools)" || { gofmt -l pkg services tools; echo "gofmt needed: make fmt"; exit 1; }
vet: ## go vet
	go vet $(GO_PKGS)
lint: vet fmt-check ## vet + gofmt + staticcheck
	go run honnef.co/go/tools/cmd/staticcheck@2025.1.1 $(GO_PKGS)
test: ## Unit-тесты (интеграционные с Postgres пропускаются)
	go test -race $(GO_PKGS)
test-int: ## Все тесты, включая Postgres (нужен `make up`)
	TEST_DATABASE_URL='$(PG_URL_TEST)' go test -race -count=1 $(GO_PKGS)
build: ## Собрать все пакеты
	go build $(GO_PKGS)

## ---------- frontend (web-app, S10) ----------
.PHONY: web-install web-dev web-dev-mock web-staff-dev web-staff-dev-mock web-check web-e2e web-staff-e2e web-gen
web-install: ## npm ci во frontend/
	cd frontend && npm ci
web-dev: ## web-app на :3000 против gateway :8080 (dev-proxy /api; бэкенд: см. frontend/README.md)
	cd frontend && npm run dev
web-dev-mock: ## web-app на :3000 с MSW-моками, бэкенд не нужен
	cd frontend/apps/web-app && npm run dev:mock
web-staff-dev: ## web-app-staff на :3001 против gateway :8080
	cd frontend && npm run dev:staff
web-staff-dev-mock: ## web-app-staff на :3001 с MSW-моками (вход: +79990000010 / secret1)
	cd frontend/apps/web-app-staff && npm run dev:mock
web-check: ## Типы из OpenAPI не разошлись + typecheck + lint + unit + build
	cd frontend && npm run gen:check --workspace @fp/api && npm run typecheck && npm run lint && npm test && npm run build
web-e2e: ## Playwright против сборки в режиме mock (нужны браузеры: npx playwright install chromium)
	cd frontend/apps/web-app && npx playwright test
web-staff-e2e: ## Playwright для web-app-staff (планшет и десктоп, режим mock)
	cd frontend/apps/web-app-staff && npx playwright test
# Каждый прогон сохраняет результаты в собственном каталоге.
.PHONY: web-e2e-docker web-staff-e2e-docker
web-e2e-docker: PLAYWRIGHT_WORKSPACE := web-app
web-staff-e2e-docker: PLAYWRIGHT_WORKSPACE := web-app-staff
web-e2e-docker: ## Playwright для покупателя в Docker (mock)
web-staff-e2e-docker: ## Playwright для персонала в Docker (mock)
web-e2e-docker web-staff-e2e-docker:
	@set -eu; \
	uid=$$(id -u); gid=$$(id -g); \
	mkdir -p .dev/playwright/buildx; \
	image=$$(BUILDX_CONFIG="$(CURDIR)/.dev/playwright/buildx" docker build --quiet \
	  --build-arg HOST_UID="$$uid" --build-arg HOST_GID="$$gid" \
	  -f frontend/Dockerfile.playwright frontend); \
	output=$$(mktemp -d "$(CURDIR)/.dev/playwright/$(PLAYWRIGHT_WORKSPACE).XXXXXXXX"); \
	printf 'Результаты Playwright: %s\n' "$$output"; \
	docker run --rm --init --network none --shm-size=1g \
	  --label food-platform.purpose=playwright \
	  --mount "type=bind,source=$$output,target=/artifacts" \
	  "$$image" npm run e2e --workspace "$(PLAYWRIGHT_WORKSPACE)" -- --output=/artifacts/test-results
web-gen: ## Перегенерировать TS-типы из contracts/openapi
	cd frontend && npm run gen:api

## ---------- сервисы ----------
.PHONY: new-service keys docker-build newman newman-e2e-gateway newman-staff-timeout check-template contract-check contract-check-ci check-routes perimeter-check loyalty-e2e notification-e2e
new-service: ## Новый сервис из шаблона: make new-service NAME=orders PORT=8084
	tools/new-service/new-service.sh "$(NAME)" "$(PORT)"
keys: ## Dev RSA-ключи JWT: make keys SERVICE=auth (в git не попадают)
	@test -n "$(SERVICE)" || { echo "SERVICE is required"; exit 2; }
	@d="$(if $(filter auth,$(SERVICE)),$(FP_AUTH_KEYS_DIR),services/$(SERVICE)/config/keys)"; mkdir -p "$$d"; \
	if [ ! -f "$$d/private.pem" ]; then \
	  openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "$$d/private.pem" 2>/dev/null && \
	  openssl pkey -in "$$d/private.pem" -pubout -out "$$d/public.pem" && chmod 600 "$$d/private.pem" && echo "generated $$d"; \
	else echo "$$d already has keys"; fi
SRC          ?= services/$(SERVICE)
TARGET       ?= ./services/$(SERVICE)/cmd/$(SERVICE)-service
docker-build: ## Образ: make docker-build SERVICE=auth [TAG=dev]; для не-сервисов SRC/TARGET (mock-externals: SERVICE=mock-externals SRC=tools/mock-externals TARGET=./tools/mock-externals)
	@test -n "$(SERVICE)" || { echo "SERVICE is required"; exit 2; }
ifeq ($(SERVICE),gateway)
	docker build -f deploy/nginx/Dockerfile -t food/gateway:$${TAG:-dev} .
else
	docker build -f deploy/docker/Dockerfile --build-arg SRC=$(SRC) \
	  --build-arg TARGET=$(TARGET) -t food/$(SERVICE):$${TAG:-dev} .
endif
newman: ## Postman-коллекция сервиса: make newman SERVICE=auth [BASE_URL=http://arch.homework]
	@test -n "$(SERVICE)" || { echo "SERVICE is required"; exit 2; }
	npx -y newman@6 run postman/$(SERVICE)/$(SERVICE).postman_collection.json $(if $(BASE_URL),--env-var baseUrl=$(BASE_URL))
newman-e2e-gateway: ## S7: сквозной e2e через gateway с JWT сотрудника (стенд: AUTH_MODE=jwks make up SLICE="auth gateway restaurant menu orders payment delivery loyalty mock-externals")
	@T=$$(curl -fsS -X POST localhost:8080/auth/login -H 'Content-Type: application/json' -d '{"phone":"+79993333333","password":"staff123"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["accessToken"])') && \
	  O=$$(curl -fsS -X POST localhost:8080/auth/login -H 'Content-Type: application/json' -d '{"phone":"+79995555555","password":"owner123"}' | python3 -c 'import sys,json;print(json.load(sys.stdin)["accessToken"])') && \
	  npx -y newman@6 run postman/e2e/e2e.postman_collection.json -e postman/e2e/gateway.postman_environment.json --env-var staffToken=$$T --env-var ownerToken=$$O
newman-staff-timeout: ## S6: not_received по таймеру (orders запущен с NOT_RECEIVED_AFTER=10s JANITOR_INTERVAL=2s, см. docs/dev.md)
	npx -y newman@6 run postman/staff/not-received.postman_collection.json
SCENARIO     ?= catalog
contract-check: pydeps-check ## Живые ответы против OpenAPI: сценарий catalog, orders, payment, staff или delivery (см. docs/dev.md)
	$(PYTHON) tools/contract-check/check.py $(SCENARIO)
contract-check-ci: pydeps-check ## contract-check без Docker: сам собирает и запускает restaurant/menu/orders (нужен Postgres на :5432)
	PYTHON=$(PYTHON) tools/contract-check/ci.sh
check-template: pydeps-check ## Шаблон сервиса генерирует собираемый и тестируемый сервис
	tools/new-service/check-template.sh

## ---------- контракты ----------
.PHONY: lint-contracts
lint-contracts: check-topics check-routes ## Redocly (OpenAPI) + AsyncAPI validate + topics.txt + таблица маршрутов gateway
	@for f in contracts/openapi/*.yaml; do npx -y @redocly/cli@1.34.5 lint --config redocly.yaml $$f || exit 1; done
	cd tools/validate-asyncapi && npm ci --silent && node validate.mjs ../../contracts/asyncapi/kafka-events.yaml

check-routes: pydeps-check ## Таблица маршрутов gateway ↔ x-routes ↔ контракты сервисов (без запуска)
	$(PYTHON) tools/contract-check/check_routes.py
perimeter-check: ## NGINX в Docker и реальные сервисы на тестовом PostgreSQL, Newman и сценарии отказа auth
	tools/perimeter/ci.sh
loyalty-e2e: ## S8 без Docker: loyalty → Kafka (in-memory kfake) → orders, скидка в корзине/заказе, newman папка 12 (нужны Go, psql, newman/npx)
	tools/loyalty-e2e/ci.sh
notification-e2e: ## S9 без Docker: заказ → Kafka (kfake) → notification → mock APNs/FCM/HMS, newman notification и папка 13 (нужны Go, psql, newman/npx)
	tools/notification-e2e/ci.sh

## ---------- Kubernetes / Helm ----------
.PHONY: validate-values helm-lint k8s-dev-secrets k8s-smoke-auth k8s-smoke-perimeter k8s-smoke-perimeter-checks k8s-smoke-web k8s-clean
validate-values: pydeps-check ## deploy/values/*.yaml против values.schema.json
	$(PYTHON) tools/validate-values/validate_values.py
helm-lint: validate-values ## helm lint + template для каждого values-файла
	@for v in deploy/values/*.yaml deploy/k8s-dev/values/web-app*.yaml; do n=$$(basename $$v .yaml); \
	  helm lint deploy/charts/service -f $$v && helm template $$n deploy/charts/service -f $$v >/dev/null || exit 1; done
k8s-dev-secrets: ## Secret'ы dev-стенда в NS (БД сервисов + JWT-ключи auth); в git не попадают
	kubectl create namespace $(NS) --dry-run=client -o yaml | kubectl apply -f -
	$(MAKE) keys SERVICE=auth
	@for svc in auth restaurant menu orders payment delivery loyalty notification; do \
	  kubectl -n $(NS) create secret generic $$svc-secrets \
	    --from-literal=DATABASE_URL="postgres://$$svc:$$svc@postgres:5432/$$svc?sslmode=disable" --dry-run=client -o yaml | kubectl apply -f - || exit 1; done
	kubectl -n $(NS) create secret generic auth-jwt \
	  --from-file=private.pem=services/auth/config/keys/private.pem --from-file=public.pem=services/auth/config/keys/public.pem \
	  --dry-run=client -o yaml | kubectl apply -f -
k8s-smoke-auth: SERVICE := auth
k8s-smoke-auth: docker-build k8s-dev-secrets ## Smoke: auth в локальном k8s (Docker Desktop k8s / kind: KIND_CLUSTER=kind)
	$(if $(KIND_CLUSTER),kind load docker-image food/auth:dev --name $(KIND_CLUSTER),@echo "образ берётся из локального Docker (Docker Desktop k8s)")
	kubectl -n $(NS) apply -f deploy/k8s-dev/postgres.yaml
	kubectl -n $(NS) rollout status deploy/postgres --timeout=120s
	helm upgrade --install auth deploy/charts/service -n $(NS) -f deploy/values/auth.yaml --wait --timeout 3m
	@echo "→ port-forward: kubectl -n $(NS) port-forward svc/auth 8081:80 ; curl localhost:8081/actuator/health"
k8s-smoke-perimeter: ## Smoke периметра в локальном k8s: NGINX + PostgreSQL + Kafka + сервисы, Newman и проверки через NGINX (см. docs/dev.md)
	tools/k8s-smoke/up.sh
k8s-smoke-perimeter-checks: ## Только проверки периметра через ingress (стенд уже поднят)
	tools/k8s-smoke/up.sh checks
k8s-smoke-web: ## Playwright real через Kubernetes, установленный стенд и тестовый каталог
	cd frontend && npx --no-install playwright test --config k8s-smoke/playwright.config.ts
k8s-clean: ## Удалить smoke-стенд (релизы и namespace)
	tools/k8s-smoke/up.sh clean

## ---------- python-утилиты ----------
.PHONY: py-deps pydeps-check
py-deps: ## Создать .dev/venv и поставить pyyaml/jsonschema (нужно для topics, validate-values, check-template)
	python3 -m venv .dev/venv
	.dev/venv/bin/pip install -q -r tools/requirements.txt
	@echo "готово: .dev/venv"
pydeps-check:
	@$(PYTHON) -c 'import yaml, jsonschema' 2>/dev/null || { echo "Нет python-зависимостей (pyyaml, jsonschema). Выполните: make py-deps"; exit 1; }

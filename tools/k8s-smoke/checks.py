#!/usr/bin/env python3
"""Проверки периметра через настоящий ingress (долг 37). Только stdlib; kubectl нужен для топологии и запросов из pod.

  A. Топология (kubectl): маршруты API, вебхуков и обоих веб-клиентов, все Service — ClusterIP,
     новые сервисы готовы, delivery видит Redis; TRUSTED_PROXY_CIDRS покрывает IP pod'а ingress-controller.
  B. HTTP через ingress: /metrics наружу не виден; внутренние пути auth закрыты; вебхуки идут МИМО gateway
     (подпись проверяют payment и delivery); заказ с доставкой оплачен, push получен моком.
  C. Лимиты (запускаются последними, «сжигают» бакеты): ingress по IP на вебхуках; gateway по реальному IP клиента,
     устойчивость к подделке X-Forwarded-For; другой реальный клиент лимитом первого не затронут.

Код возврата 0 — все проверки прошли. Отладка без кластера (эмуляция ingress, см. docs/dev.md):
  --no-kubectl --source 127.0.0.2 --alt-source 127.0.0.3
"""
import argparse
import concurrent.futures as cf
import datetime as dt
import hashlib
import hmac
import http.client
import json
import subprocess
import sys
import time
import urllib.parse
import uuid

GW_SECRET = b"dev-gateway-webhook-secret"
POS_SECRET = b"dev-pos-webhook-secret"
COURIER_SECRET = b"dev-courier-webhook-secret"
DELIVERY_WEBHOOK = "/webhooks/delivery/status"

ap = argparse.ArgumentParser()
ap.add_argument("--ingress-url", default="http://localhost")
ap.add_argument("--host", default="", help="заголовок Host (по умолчанию — хост из --ingress-url)")
ap.add_argument("--buyer-host", default="food.localhost")
ap.add_argument("--staff-host", default="staff.food.localhost")
ap.add_argument("--namespace", default="food")
ap.add_argument("--fresh", action="store_true", help="требовать нулевой счётчик перезапусков с момента создания pod")
ap.add_argument("--no-kubectl", action="store_true", help="пропустить секцию A и pod-клиента")
ap.add_argument("--source", default="", help="локальный адрес исходящих соединений (отладка)")
ap.add_argument("--alt-source", default="", help="второй «реальный клиент» по другому source-IP (отладка); иначе pod через kubectl")
ap.add_argument("--auth-requests", type=int, default=60, help="сколько неверных логинов слать для проверки лимита auth")
ap.add_argument("--skip-limits", action="store_true", help="не выполнять секцию C")
ap.add_argument("--ingress-svc", default="ingress-nginx-controller.ingress-nginx.svc", help="адрес controller внутри кластера (для pod-клиента)")
args = ap.parse_args()

u = urllib.parse.urlparse(args.ingress_url)
HOST, PORT = u.hostname, u.port or 80
HOSTHDR = args.host or (u.hostname if not u.port else f"{u.hostname}:{u.port}")

results = []


def check(name, ok, detail=""):
    ok = bool(ok)
    results.append(ok)
    print(("  ok    " if ok else "  FAIL  ") + name + (f"   [{detail}]" if detail and not ok else ""))
    return ok


def req(method, path, headers=None, body=None, source=None, timeout=15):
    h = {"Host": HOSTHDR, "Connection": "close"}
    h.update(headers or {})
    src = (source if source is not None else args.source) or None
    try:
        c = http.client.HTTPConnection(HOST, PORT, timeout=timeout, source_address=(src, 0) if src else None)
        c.request(method, path, body=body, headers=h)
        r = c.getresponse()
        data = r.read()
        out = (r.status, dict(r.getheaders()), data)
        c.close()
        return out
    except Exception as e:  # сетевой сбой = код 0, проверка упадёт с понятным detail
        return (0, {}, str(e).encode())


def sign(secret, body, ts=None):
    ts = int(time.time()) if ts is None else ts
    mac = hmac.new(secret, f"{ts}.".encode() + body, hashlib.sha256).hexdigest()
    return f"t={ts},v1={mac}"


def jcode(data):
    try:
        return json.loads(data).get("code", "")
    except Exception:
        return ""


def kubectl(*a):
    return subprocess.run(["kubectl", "-n", args.namespace, *a], capture_output=True, text=True, timeout=120)


def pod_state():
    r = kubectl("get", "pods", "-o", "json")
    r.check_returncode()
    restarts, broken = {}, []
    for pod in json.loads(r.stdout)["items"]:
        name = pod["metadata"]["name"]
        status = pod["status"]
        phase = status.get("phase")
        ready = any(c["type"] == "Ready" and c["status"] == "True" for c in status.get("conditions", []))
        count = sum(c.get("restartCount", 0) for c in status.get("containerStatuses", []))
        restarts[name] = count
        if phase != "Succeeded" and (phase != "Running" or not ready):
            broken.append(f"{name}: {phase}, ready={ready}, restarts={count}")
    check("pod'ы Ready или Succeeded", not broken, "; ".join(broken))
    return restarts


def check_service_deployments(services):
    r = kubectl("get", "deployments", "-o", "json")
    r.check_returncode()
    deployments = {d["metadata"]["name"]: d for d in json.loads(r.stdout)["items"]}
    for name, service_port, container_port, port_name in (
        ("loyalty", 80, 8086, "http"),
        ("delivery", 80, 8087, "http"),
        ("notification", 80, 8088, "http"),
        ("redis", 6379, 6379, "redis"),
        ("web-app", 80, 3000, "http"),
        ("web-app-staff", 80, 3000, "http"),
    ):
        spec = deployments.get(name, {}).get("spec", {})
        status = deployments.get(name, {}).get("status", {})
        containers = spec.get("template", {}).get("spec", {}).get("containers", [])
        container = next((c for c in containers if c["name"] == name), {})
        exposed_ports = {(p["name"], p["containerPort"]) for p in container.get("ports", [])}
        limits = container.get("resources", {}).get("limits", {})
        check(f"{name}: одна готовая реплика, обе пробы и лимит памяти",
              spec.get("replicas") == status.get("readyReplicas") == status.get("updatedReplicas") == 1
              and "readinessProbe" in container and "livenessProbe" in container and "memory" in limits,
              f'готово {status.get("readyReplicas", 0)}, обновлено {status.get("updatedReplicas", 0)}')
        ports = {(p["port"], p.get("targetPort"), p.get("nodePort"))
                 for p in services.get(name, {}).get("ports", [])}
        check(f"{name}: внутренний Service {service_port} → pod {container_port}",
              ports == {(service_port, port_name, None)} and (port_name, container_port) in exposed_ports,
              f"Service: {ports}, pod: {exposed_ports}")

    mock = deployments.get("mock-externals", {}).get("spec", {}).get("template", {}).get("spec", {})
    mock_container = next((c for c in mock.get("containers", []) if c["name"] == "mock-externals"), {})
    mock_pod_ports = {p["name"]: p["containerPort"] for p in mock_container.get("ports", [])}
    mock_service_ports = {p["name"]: (p["port"], p.get("targetPort"))
                          for p in services.get("mock-externals", {}).get("ports", [])}
    expected_mock_ports = dict(ping=9090, gateway=9091, production=9092, pos=9093, courier=9094, push=9095)
    check("mock-externals: внутренние порты Service и pod 9090–9095",
          mock_pod_ports == expected_mock_ports
          and mock_service_ports == {name: (port, name) for name, port in expected_mock_ports.items()},
          f"Service: {mock_service_ports}, pod: {mock_pod_ports}")

    r = pod_curl("redis", "--fail", "--silent", "--show-error", "http://delivery/metrics")
    check("delivery подключён к Redis (delivery_redis_up = 1)",
          r.returncode == 0 and 'delivery_redis_up{service="delivery"} 1' in r.stdout.splitlines(),
          r.stderr.strip() or "метрика отсутствует или Redis недоступен")


# ---------------------------------------------------------------- A. топология
def section_a():
    print("== A. топология кластера (kubectl)")
    r = kubectl("get", "ingress", "-o", "json")
    if r.returncode != 0:
        return check("kubectl get ingress", False, r.stderr.strip())
    items = json.loads(r.stdout)["items"]
    routes = sorted((rule.get("host", ""), p["path"], p["pathType"], p["backend"]["service"]["name"])
                    for ing in items for rule in ing["spec"].get("rules", []) for p in rule["http"]["paths"])
    host = args.host or HOST
    expected_routes = [(host, "/", "Prefix", "gateway"),
                       (host, DELIVERY_WEBHOOK, "Exact", "delivery"),
                       (host, "/webhooks/payments", "Prefix", "payment")]
    for web_host, name in ((args.buyer_host, "web-app"), (args.staff_host, "web-app-staff")):
        expected_routes += [(web_host, "/", "Prefix", name),
                            (web_host, "/api(/|$)(.*)", "ImplementationSpecific", "gateway")]
    check("Ingress: маршруты API, обоих веб-клиентов и вебхуков", routes == sorted(expected_routes), str(routes))
    web_api = next((i for i in items if i["metadata"]["name"] == "gateway-web-api"), {})
    check("Ingress веб-клиентов снимает префикс /api",
          web_api.get("metadata", {}).get("annotations", {}).get("nginx.ingress.kubernetes.io/rewrite-target") == "/$2")
    for name in ("payment", "delivery"):
        ingress = next((i for i in items if i["metadata"]["name"] == name), {})
        ann = ingress.get("metadata", {}).get("annotations", {})
        check(f"ingress {name}: limit-rps и proxy-body-size на месте",
              ann.get("nginx.ingress.kubernetes.io/limit-rps")
              and ann.get("nginx.ingress.kubernetes.io/proxy-body-size"), str(ann))

    svcs = json.loads(kubectl("get", "svc", "-o", "json").stdout)["items"]
    bad = [s["metadata"]["name"] for s in svcs if s["spec"].get("type", "ClusterIP") != "ClusterIP"]
    check("все Service — ClusterIP (наружу только через ingress)", not bad, str(bad))
    gw = next((s for s in svcs if s["metadata"]["name"] == "gateway"), None)
    ports = {p["name"]: p["port"] for p in (gw or {}).get("spec", {}).get("ports", [])}
    check("Service gateway публикует порт metrics отдельно от http (9100)", ports.get("metrics") == 9100 and "http" in ports, str(ports))
    ing_ports = {p["backend"]["service"]["port"].get("name") for ing in items for rule in ing["spec"]["rules"] for p in rule["http"]["paths"]}
    check("ingress смотрит только на порт http", ing_ports == {"http"}, str(ing_ports))

    check_service_deployments({s["metadata"]["name"]: s["spec"] for s in svcs})

    cm = json.loads(kubectl("get", "configmap", "gateway-config", "-o", "json").stdout)["data"]
    cidrs = cm.get("TRUSTED_PROXY_CIDRS", "")
    r = subprocess.run(["kubectl", "-n", "ingress-nginx", "get", "pods", "-l", "app.kubernetes.io/component=controller",
                        "-o", "jsonpath={.items[*].status.podIP}"], capture_output=True, text=True, timeout=60)
    ips = r.stdout.split()
    import ipaddress
    nets = [ipaddress.ip_network(c.strip(), strict=False) for c in cidrs.split(",") if c.strip()]
    check(f"TRUSTED_PROXY_CIDRS gateway ({cidrs}) покрывает pod ingress-controller {ips}",
          bool(ips) and all(any(ipaddress.ip_address(i) in n for n in nets) for i in ips))
    print(f"  info  controller pod IP: {' '.join(ips)}  → TRUSTED_PROXY_CIDRS для values: подсеть pod'ов вашего кластера, а не /32")


# ---------------------------------------------------------------- B. HTTP через ingress
def section_b():
    print("== B. HTTP через ingress")
    s, _, _ = req("GET", "/actuator/health")
    check("GET /actuator/health → 200 (через gateway)", s == 200, s)
    s, _, d = req("GET", "/auth/.well-known/jwks.json")
    check("JWKS публичен через gateway", s == 200 and b'"keys"' in d, s)
    for path in ("/metrics", "//metrics", "/webhooks/payments/metrics", "/auth/metrics", "/%6detrics"):
        s, _, d = req("GET", path)
        check(f"GET {path} наружу не отдаётся", s != 200 and b"# HELP" not in d and b"go_goroutines" not in d, f"{s} {d[:80]!r}")
    for path in ("/auth/introspect", "/auth/authorize"):
        s, _, d = req("POST", path, {"Content-Type": "application/json"}, b"{}")
        check(f"POST {path} через gateway → 404", s == 404, f"{s} {d[:80]!r}")
    s, _, d = req("GET", "/restaurants")
    check("GET /restaurants → 200 (маршрут gateway → restaurant)", s == 200, s)

    s, _, _ = req("GET", "/promotions")
    check("GET /promotions → 200 (маршрут gateway → loyalty)", s == 200, s)

    # Вебхуки: ingress отдаёт /webhooks/payments напрямую payment. Если бы запрос шёл через gateway, был бы 404 ROUTE_NOT_FOUND.
    body = json.dumps({"eventId": "smoke-1", "orderId": "00000000-0000-4000-8000-0000000000aa",
                       "paymentId": "00000000-0000-4000-8000-0000000000bb", "status": "succeeded"}).encode()
    hj = {"Content-Type": "application/json"}
    for src, sec in (("gateway", GW_SECRET), ("pos", POS_SECRET)):
        path = f"/webhooks/payments/{src}"
        s, _, d = req("POST", path, hj, body)
        check(f"{path} без подписи → 401 INVALID_SIGNATURE (отвечает сам payment, мимо gateway)",
              s == 401 and jcode(d) == "INVALID_SIGNATURE", f"{s} {d[:100]!r}")
        s, _, d = req("POST", path, {**hj, "X-Signature": sign(sec, body)}, body)
        check(f"{path} с верной подписью, неизвестный платёж → 400 (подпись принята)", s == 400, f"{s} {d[:100]!r}")
        s, _, d = req("POST", path, {**hj, "X-Signature": sign(sec, body, int(time.time()) - 3600)}, body)
        check(f"{path} с просроченной подписью → 401", s == 401 and jcode(d) == "INVALID_SIGNATURE", f"{s} {d[:100]!r}")
        s, _, d = req("POST", path, {**hj, "X-Signature": sign(b"wrong-secret", body)}, body)
        check(f"{path} с чужим секретом → 401", s == 401, s)
    big = b'{"x":"' + b"a" * 100_000 + b'"}'
    s, _, d = req("POST", "/webhooks/payments/gateway", hj, big)
    check("вебхук 100 КБ → 413 (proxy-body-size 64k на ingress)", s == 413, f"{s} {d[:80]!r}")
    s, _, d = req("GET", "/webhooks/payments/gateway")
    check("GET на вебхук → не 200", s != 200, s)

    for headers in (hj, {**hj, "X-Signature": sign(b"wrong-secret", body)}):
        s, _, d = req("POST", DELIVERY_WEBHOOK, headers, body)
        signature = "без подписи" if headers == hj else "с неверной подписью"
        check(f"{DELIVERY_WEBHOOK} {signature} → 401 INVALID_SIGNATURE от delivery",
              s == 401 and jcode(d) == "INVALID_SIGNATURE", f"{s} {jcode(d)}")
    s, _, d = req("POST", DELIVERY_WEBHOOK + "/extra", hj, body)
    check("курьерский маршрут точный: соседний путь обрабатывает gateway",
          s == 404 and jcode(d) == "ROUTE_NOT_FOUND", f"{s} {jcode(d)}")


def request_json(method, path, expected, headers=None, payload=None):
    headers = dict(headers or {})
    body = None
    if payload is not None:
        headers["Content-Type"] = "application/json"
        body = json.dumps(payload).encode()
    status, _, data = req(method, path, headers, body)
    if status != expected:
        raise ValueError(f"{method} {path}: ожидался HTTP {expected}, получен {status} {jcode(data)}")
    return json.loads(data) if data else None


def mock_inspect(name, address):
    response = pod_curl(name, "--fail", "--silent", "--show-error", f"http://mock-externals:{address}")
    if response.returncode != 0:
        raise ValueError(f"GET mock-externals:{address}: curl завершился с кодом {response.returncode}")
    return json.loads(response.stdout)


def verify_callback(path, secret, payload):
    body = json.dumps(payload).encode()
    status, _, data = req("POST", path, {"Content-Type": "application/json", "X-Signature": sign(secret, body)}, body)
    accepted = status == 200 and json.loads(data).get("status") == "accepted"
    check(f"{path}: подписанный повтор принят через Ingress", accepted, f"HTTP {status} {jcode(data)}")


def check_web_clients():
    print("== Веб-клиенты через Ingress")
    for host, deep_link in ((args.buyer_host, "/login"), (args.staff_host, "/o/smoke")):
        headers = {"Host": host}
        status, _, index = req("GET", "/", headers)
        deep_status, _, deep = req("GET", deep_link, headers)
        check(f"{host}: глубокая ссылка {deep_link} отдаёт SPA",
              status == deep_status == 200 and b'<div id="root">' in index and deep == index,
              f"HTTP {status}, HTTP {deep_status}")
        status, response_headers, _ = req("GET", "/api/restaurants?limit=1", headers)
        content_type = next((value for name, value in response_headers.items() if name.lower() == "content-type"), "")
        check(f"{host}: /api/restaurants отдаёт каталог gateway",
              status == 200 and "json" in content_type.lower(),
              f"HTTP {status}")
        status, _, data = req("POST", "/api/auth/introspect", {**headers, "Content-Type": "application/json"}, b"{}")
        check(f"{host}: внутренний маршрут auth закрыт", status == 404 and jcode(data) == "ROUTE_NOT_FOUND",
              f"HTTP {status} {jcode(data)}")


def check_external_mocks():
    print("== B. заказ с оплатой, курьером и push")
    device_path = "/notifications/device-tokens"
    headers, token_id = {}, None
    try:
        login = request_json("POST", "/auth/login", 200, payload={"phone": "+79990000000", "password": "123456"})
        headers["Authorization"] = f"Bearer {login['accessToken']}"
        device_token = f"k8s-smoke-{uuid.uuid4()}"
        token_id = request_json("POST", device_path, 201, headers, {"platform": "fcm", "token": device_token})["id"]

        # Тот же круглосуточный демо-ресторан №4 и адрес в зоне доставки, что в Postman.
        restaurant = "a1000000-0000-4000-8000-000000000004"
        menu = request_json("GET", f"/restaurants/{restaurant}/menu", 200)
        item = next(i for c in menu["categories"] for i in c["items"] if i["available"])
        cart = request_json("POST", "/carts", 201, headers, {"restaurantId": restaurant})["id"]
        request_json("PUT", f"/carts/{cart}/items", 200, headers,
                      {"items": [{"menuItemId": item["id"], "quantity": 1}]})
        request_json("PUT", f"/carts/{cart}/fulfillment", 200, headers,
                      {"type": "delivery", "address": {"raw": "Санкт-Петербург, Невский пр., 30",
                                                       "location": {"lat": 59.94, "lon": 30.33}}})
        order = request_json("POST", "/orders", 201, {**headers, "Idempotency-Key": str(uuid.uuid4())},
                              {"cartId": cart, "paymentMethod": "online_card"})["id"]
        order_path = f"/orders/{order}"
        payment = request_json("POST", f"{order_path}/payments", 201,
                                {**headers, "Idempotency-Key": str(uuid.uuid4())}, {"method": "online_card"})["id"]
        deadline = time.monotonic() + 90
        while True:
            current = request_json("GET", order_path, 200, headers)
            if current["status"] == "closed" or time.monotonic() >= deadline:
                break
            time.sleep(2)
        check("оплаченный заказ закрыт после доставки", current["paymentStatus"] == "paid"
              and current["status"] == "closed" and current.get("statusReason") == "delivered",
              f"{current['status']} / {current['paymentStatus']} / {current.get('statusReason')}")

        psp = mock_inspect("psp", "9091/_inspect/payments")
        operations = [op for op in psp["operations"] if op["reference"] == payment and op["orderId"] == order]
        if check("PSP создал одну оплаченную операцию", len(operations) == 1 and operations[0]["status"] == "paid"):
            op = operations[0]
            callbacks = [e for e in psp["deliveries"] or [] if e["opId"] == op["id"] and e["status"] == "paid"]
            paid = next((e for e in callbacks if e["http"] == 200), None)
            if check("payment принял реальный callback мока PSP", paid is not None):
                verify_callback("/webhooks/payments/gateway", GW_SECRET,
                                {"eventId": paid["eventId"], "orderId": order, "paymentId": payment, "status": "paid",
                                 "externalRef": op["id"], "amount": {"amount": op["amount"], "currency": op["currency"]},
                                 "occurredAt": op["finalAt"]})

        courier = mock_inspect("courier", "9094/_inspect/courier")
        jobs = [job for job in courier["deliveries"] if job["orderId"] == order]
        if check("курьерский мок получил одну заявку и доставил заказ", len(jobs) == 1 and jobs[0]["status"] == "delivered"):
            job = jobs[0]
            delivered = next((e for e in courier["webhooks"] or []
                              if e["id"] == job["id"] and e["status"] == "delivered" and e["http"] == 200), None)
            if check("delivery принял реальный callback курьерского мока", delivered is not None):
                verify_callback(DELIVERY_WEBHOOK, COURIER_SECRET,
                                {"eventId": delivered["eventId"], "orderId": order, "deliveryId": job["key"],
                                 "status": "delivered", "timestamp": dt.datetime.now(dt.timezone.utc).isoformat()})

        query = urllib.parse.urlencode({"orderId": order, "token": device_token})
        pushes = mock_inspect("push", f"9095/_inspect/pushes?{query}")
        check("FCM-мок получил push по тому же заказу и токену",
              any(p["provider"] == "fcm" and p["orderId"] == order and p["token"] == device_token for p in pushes))
    except (ValueError, KeyError, StopIteration, subprocess.TimeoutExpired) as e:
        check("сквозной сценарий внешних моков", False, str(e))
    finally:
        if token_id is not None:
            status, _, _ = req("DELETE", f"{device_path}/{token_id}", headers)
            check("тестовый push-токен удалён", status == 204, f"HTTP {status}")


# ---------------------------------------------------------------- C. лимиты
def burst(n, method, path, headers_fn, body=None, workers=60, source=None):
    def one(i):
        s, h, _ = req(method, path, headers_fn(i), body, source=source)
        return s, h
    with cf.ThreadPoolExecutor(workers) as ex:
        return list(ex.map(one, range(n)))


def pod_curl(suffix, *curl_args):
    return kubectl("run", f"smoke-{suffix}-{time.time_ns()}", "--rm", "-i", "--restart=Never", "--quiet",
                   "--image=curlimages/curl:8.11.1", "--command", "--", "curl", "--max-time", "15", *curl_args)


def pod_login():
    """Один неверный логин от настоящего pod'а внутри кластера: другой source-IP, чем у основного клиента."""
    r = pod_curl("alt", "-s", "-o", "/dev/null", "-w", "%{http_code}", "-X", "POST",
                 f"http://{args.ingress_svc}/auth/login", "-H", f"Host: {HOSTHDR}", "-H", "Content-Type: application/json",
                 "-d", '{"phone":"+79990009998","password":"wrong-password"}')
    return r.stdout.strip()[-3:] or r.stderr.strip()[-200:]


def section_c():
    print("== C. лимиты (бакеты «сжигаются», секция последняя)")
    hj = {"Content-Type": "application/json"}
    body = b'{"eventId":"flood"}'
    rs = burst(600, "POST", "/webhooks/payments/gateway", lambda i: hj, body)
    codes = sorted({s for s, _ in rs})
    n503 = sum(1 for s, _ in rs if s in (503, 429))
    n401 = sum(1 for s, _ in rs if s == 401)
    check(f"ingress: 600 вебхуков за секунды → часть отсечена лимитом 503/429 ({n503}), остальные дошли до payment (401: {n401})",
          n503 > 0 and n401 > 0, f"коды: {codes}")

    login = json.dumps({"phone": "+79990009999", "password": "wrong-password"}).encode()
    rs = []
    for _ in range(args.auth_requests):
        s, h, d = req("POST", "/auth/login", hj, login)
        rs.append((s, h))
    n429 = sum(1 for s, _ in rs if s == 429)
    check(f"gateway: {args.auth_requests} неверных логинов с одного IP → 429 RATE_LIMITED ({n429}), до лимита — 401",
          n429 > 0 and rs[0][0] == 401, f"коды: {sorted({s for s, _ in rs})}")

    rs = burst(600, "GET", "/restaurants", lambda i: {})
    n429 = sum(1 for s, _ in rs if s == 429)
    ra = any(h.get("Retry-After") for s, h in rs if s == 429)
    check(f"gateway: всплеск GET /restaurants → 429 ({n429}) с Retry-After", n429 > 0 and ra, f"коды: {sorted({s for s, _ in rs})}")

    rs = burst(300, "GET", "/restaurants", lambda i: {"X-Forwarded-For": "203.0.113.77"})
    check("постоянный поддельный X-Forwarded-For не снимает лимит (ingress переписывает заголовок на реальный адрес)",
          any(s == 429 for s, _ in rs), f"коды: {sorted({s for s, _ in rs})}")
    rs = burst(200, "GET", "/restaurants", lambda i: {"X-Forwarded-For": f"198.51.100.{i % 250 + 1}"})
    check("ротация поддельных X-Forwarded-For не обходит лимит", any(s == 429 for s, _ in rs), f"коды: {sorted({s for s, _ in rs})}")

    # Другой реальный клиент: его IP для gateway другой, значит бакет свой.
    if args.alt_source:
        s, _, d = req("POST", "/auth/login", hj, login, source=args.alt_source)
        who = f"source {args.alt_source}"
    elif not args.no_kubectl:
        s, who = (int(x) if (x := pod_login()).isdigit() else 0), "pod в кластере"
    else:
        print("  skip  другой клиент: нужен kubectl или --alt-source")
        return
    check(f"другой реальный клиент ({who}) лимитом первого не затронут → 401 INVALID_CREDENTIALS, не 429", s == 401, s)


if __name__ == "__main__":
    if args.no_kubectl:
        print("== A. пропущена (--no-kubectl)")
    else:
        before = pod_state()
        section_a()
        if args.fresh:
            restarted = {name: count for name, count in before.items() if count}
            check("на чистом стенде не было перезапусков", not restarted, str(restarted))
    section_b()
    if not args.no_kubectl:
        check_web_clients()
        check_external_mocks()
    if not args.skip_limits:
        section_c()
    if not args.no_kubectl:
        after = pod_state()
        changed = {name: (before.get(name, 0), count) for name, count in after.items() if count > before.get(name, 0)}
        removed = sorted(before.keys() - after.keys())
        check("за время проверок pod'ы не перезапускались и не заменялись",
              not changed and not removed, f"перезапуски: {changed}, исчезли pod: {removed}")
    print(f"\nитого: {sum(results)}/{len(results)} проверок")
    sys.exit(0 if all(results) else 1)

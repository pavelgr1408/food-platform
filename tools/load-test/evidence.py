"""Collect and summarize FP-12 evidence without recording payloads or credentials."""
import gzip
import json
import math
import subprocess
import sys
from collections import Counter
from datetime import datetime
from pathlib import Path
from urllib.parse import urlencode
from urllib.request import build_opener, ProxyHandler
from uuid import UUID


PROM = "http://127.0.0.1:19190"
HTTP_TOTAL = 'http_requests_total{route!~"(GET|HEAD) /(metrics|health/?|actuator/health)"}'
HTTP_BUCKET = 'http_request_duration_seconds_bucket{route!~"(GET|HEAD) /(metrics|health/?|actuator/health)"}'
GAUGES = (
    "up", "outbox_pending", "outbox_oldest_pending_age_seconds", "notification_pending",
    "notification_pending_oldest_age_seconds", "delivery_active", "orders_accepted",
    "payment_unknown_payments", "payment_refunds_pending", "process_resident_memory_bytes",
)
QUERIES = {
    **{metric: metric for metric in GAUGES},
    "http_rps": f"sum by (component) (rate({HTTP_TOTAL}[20s]))",
    "http_responses": f"sum by (component, code) (rate({HTTP_TOTAL}[20s]))",
    "process_cpu_cores": "rate(process_cpu_seconds_total[20s])",
    "rate_limiter": "gateway_rate_limited_total",
    "gateway_introspection_rps": "sum by (result) (rate(gateway_introspections_total[20s]))",
    "mock_push": "sum by (component, result) (notification_push_total)",
    "alerts": "ALERTS",
}
for q in (0.50, 0.95, 0.99):
    QUERIES[f"http_p{int(q * 100)}"] = (
        f"histogram_quantile({q}, sum by (component, le) (rate({HTTP_BUCKET}[20s])))"
    )

client = build_opener(ProxyHandler({}))


def get_json(url):
    with client.open(url, timeout=30) as response:
        return json.load(response)


def write_json(path, data):
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2, allow_nan=False) + "\n")


def quantiles(requests):
    samples = sorted(request["ms"] for request in requests)
    return {
        f"p{p}": samples[math.ceil(len(samples) * p / 100) - 1] if samples else None
        for p in (50, 95, 99)
    }


def summarize(stage):
    start, end = stage["started"], stage["scheduledUntil"]
    requests = stage["requests"]
    errors = Counter(f'{r["operation"]} {r["status"]} {r["result"]}' for r in requests if r["result"] != "ok")
    http_codes = Counter(r["status"] for r in requests)
    sessions = Counter(s["result"] for s in stage["sessions"])
    return {
        "started": start, "scheduled_until": end, "finished": stage["finished"],
        "sessions_planned": stage["planned"], "sessions_dropped": stage["dropped"],
        "sessions": sessions, "http_codes": http_codes, "http_errors": errors,
        "requests_started_rps": round(sum(start <= r["started"] < end for r in requests) / stage["seconds"], 2),
        "requests_completed_rps": round(sum(start <= r["ended"] < end and r["status"] != 0 for r in requests) / stage["seconds"], 2),
        "completed_ok": sum(r["result"] == "ok" for r in requests),
        "requests_after_window": sum(r["started"] >= end for r in requests),
        "responses_after_window": sum(r["ended"] >= end and r["status"] != 0 for r in requests),
        "expected_transient_404": Counter(r["operation"] for r in requests if r["status"] == 404 and r["result"] == "ok"),
        "all_http_ms": quantiles(requests),
        "by_operation_ms": {
            op: quantiles([r for r in requests if r["operation"] == op])
            for op in sorted({r["operation"] for r in requests})
        },
    }


def postgres(database, query):
    stdout = subprocess.check_output([
        "docker", "exec", "food-platform-fp12-postgres-1", "psql", "-X", "-U", "postgres",
        "-d", database, "-At", "-F", "|", "-v", "ON_ERROR_STOP=1", "-c", query,
    ], text=True)
    return [line.split("|") for line in stdout.splitlines()]


def business_results(stages):
    orders = [s["order"]["id"] for stage in stages for s in stage["sessions"] if "order" in s]
    if not orders:
        return {}, {}
    ids = ", ".join(f"'{UUID(order)}'" for order in orders)
    start = int(stages[0]["started"])
    end = int(stages[-1]["finished"])
    order_rows = {
        row[0]: row[1:] for row in postgres(
            "orders", "SELECT id, status, payment_status, fulfillment_type, subtotal, discount_total FROM orders "
            f"WHERE created_at >= to_timestamp({start} / 1000.0) AND created_at <= to_timestamp({end} / 1000.0)"
        )
    }
    payments = dict(postgres("payment", f"SELECT order_id, count(*) FROM payments WHERE status = 'paid' AND "
                                       f"order_id IN ({ids}) GROUP BY order_id"))
    deliveries = dict(postgres("delivery", f"SELECT order_id, status FROM deliveries WHERE order_id IN ({ids})"))
    ready_push = Counter(
        row["orderId"] for row in get_json("http://127.0.0.1:19195/_inspect/pushes")
        if row.get("type") == "order_ready"
    )
    details = {}
    per_stage = {}
    for stage in stages:
        counts = Counter()
        for session in stage["sessions"]:
            if "order" not in session:
                continue
            order = session["order"]
            order_id = order["id"]
            status, payment, kind, subtotal, discount = order_rows.get(order_id, ["missing"] * 3 + ["0", "0"])
            delivered = order["deliver"]
            discount_ok = int(subtotal) > 0 and int(discount) == int(subtotal) // 10
            paid = payment == "paid" and payments.get(order_id) == "1"
            terminal = (
                kind == "delivery" and status in {"delivered", "closed"} and deliveries.get(order_id) == "delivered"
                if delivered else kind == "pickup" and status == "ready"
            )
            counts["orders"] += 1
            counts["delivery" if delivered else "pickup"] += 1
            counts["paid_once"] += paid
            counts["discount_10_percent"] += discount_ok
            counts["expected_final_status"] += terminal
            counts["ready_push_once"] += ready_push[order_id] == 1
            details[order_id] = {"status": status, "payment": payment, "type": kind, "discount_ok": discount_ok,
                                 "paid_count": int(payments.get(order_id, "0")), "ready_push": ready_push[order_id],
                                 "delivery_status": deliveries.get(order_id)}
        per_stage[stage["name"]] = counts
    unacknowledged = {
        order_id: {"status": row[0], "payment": row[1], "type": row[2]}
        for order_id, row in order_rows.items() if order_id not in details
    }
    return per_stage, {"acknowledged": details, "unacknowledged": unacknowledged}


def prometheus(start, end):
    results = {}
    for name, expr in QUERIES.items():
        args = urlencode({"query": expr, "start": start, "end": end, "step": "5s"})
        response = get_json(f"{PROM}/api/v1/query_range?{args}")
        if response["status"] != "success":
            raise RuntimeError(f"Prometheus query failed: {name}")
        results[name] = response["data"]["result"]
    return results


def memory_mib(value):
    units = {"B": 1 / 2**20, "KiB": 1 / 1024, "MiB": 1, "GiB": 1024}
    memory = value.split("/")[0].strip()
    for unit in sorted(units, key=len, reverse=True):
        if memory.endswith(unit):
            return float(memory[:-len(unit)]) * units[unit]
    raise ValueError(f"Unrecognized Docker memory value: {memory}")


def docker_samples(path):
    stamp = None
    samples = []
    for line in path.read_text().splitlines():
        if line.startswith("{"):
            row = json.loads(line)
            service = row["Name"].removeprefix("food-platform-fp12-").removesuffix("-1")
            samples.append((stamp, service, float(row["CPUPerc"].rstrip("%")), memory_mib(row["MemUsage"])))
        else:
            stamp = datetime.fromisoformat(line.replace("Z", "+00:00")).timestamp()
    return samples


def summarize_infra(stage, samples, prom):
    start = stage["started"] / 1000
    end = stage["scheduledUntil"] / 1000
    docker = {}
    for stamp, service, cpu, memory in samples:
        if start <= stamp < end:
            entry = docker.setdefault(service, {"samples": 0, "max_cpu_percent_one_core": 0, "max_mib": 0})
            entry["samples"] += 1
            entry["max_cpu_percent_one_core"] = max(entry["max_cpu_percent_one_core"], cpu)
            entry["max_mib"] = round(max(entry["max_mib"], memory), 2)
    metrics = {}
    for metric, series in prom.items():
        metrics[metric] = []
        for entry in series:
            values = [float(value) for stamp, value in entry["values"] if start <= stamp < end]
            finite = [v for v in values if math.isfinite(v)]
            if finite:
                metrics[metric].append({"labels": entry["metric"], "min": min(finite), "max": max(finite), "last": finite[-1]})
    return {"docker": docker, "prometheus": metrics}



def queue_checks(directory, drain):
    rows = [line.split() for line in (directory / "after-lag.txt").read_text().splitlines()]
    partitions = [row for row in rows if len(row) >= 6 and row[2].isdigit()]
    lag_zero = bool(partitions) and all(
        row[5] == "0" or (row[3:6] == ["-", "0", "-"]) for row in partitions
    )
    before = set((directory / "before-dlq.txt").read_text().splitlines())
    after = set((directory / "after-dlq.txt").read_text().splitlines())
    metrics = drain["infra"]["prometheus"]
    return {
        "kafka_lag_zero": lag_zero,
        "dlq_unchanged": bool(before) and before == after,
        "outbox_drained": len(metrics["outbox_pending"]) == 4 and all(
            row["last"] == 0 for row in metrics["outbox_pending"]
        ),
        "push_drained": len(metrics["notification_pending"]) == 1 and metrics["notification_pending"][0]["last"] == 0,
    }


def criteria(summary, queues):
    business = summary["business"]
    metrics = summary["infra"]["prometheus"]
    planned = summary["sessions_planned"]
    sent = planned - summary["sessions_dropped"]
    codes = summary["http_codes"]
    ages = list(metrics["outbox_oldest_pending_age_seconds"]) + list(metrics["notification_pending_oldest_age_seconds"])
    return {
        "sessions_sent": sent >= planned * .99,
        "sessions_successful": summary["sessions"].get("ok", 0) >= sent * .99,
        "http_p95": (summary["all_http_ms"]["p95"] or math.inf) <= 500,
        "catalog_p95": all(
            (summary["by_operation_ms"].get(op, {}).get("p95") or math.inf) <= 250
            for op in ("restaurants", "menu", "promotions")
        ),
        "no_5xx_or_timeouts": not any(500 <= code < 600 for code in codes)
        and not any(error.endswith(" timeout") for error in summary["http_errors"]),
        "all_orders_verified": bool(business.get("orders")) and all(
            business["orders"] == business[key]
            for key in ("paid_once", "discount_10_percent", "expected_final_status", "ready_push_once")
        ),
        "queue_age": len(ages) == 5 and all(0 <= row["min"] <= row["max"] <= 60 for row in ages),
        **queues,
    }


def main():
    directory = Path(sys.argv[1])
    stages = sorted(
        (json.loads(path.read_text()) for path in (directory / "client").glob("*.json") if path.stem != "fixtures"),
        key=lambda stage: stage["started"],
    )
    if not stages or stages[0]["name"] != "baseline" or stages[-1]["name"] != "drain":
        raise RuntimeError("The baseline or drain data is missing")
    start = stages[0]["started"] / 1000
    end = stages[-1]["finished"] / 1000
    prom = prometheus(start, end)
    with gzip.open(directory / "prometheus.json.gz", "wt", encoding="utf-8") as file:
        json.dump({"queries": QUERIES, "series": prom}, file)
    samples = docker_samples(directory / "docker-stats.jsonl")
    per_stage, details = business_results(stages)
    write_json(directory / "orders.json", details)
    summary = {}
    for stage in stages:
        name = stage["name"]
        summary[name] = summarize(stage)
        summary[name]["business"] = per_stage.get(name, {})
        summary[name]["infra"] = summarize_infra(stage, samples, prom)
    queues = queue_checks(directory, summary["drain"])
    for name, result in summary.items():
        if name.startswith("step-"):
            result["criteria"] = criteria(result, queues)
            result["stable"] = all(result["criteria"].values())
    write_json(directory / "summary.json", summary)


if __name__ == "__main__":
    main()

"""Summarize sanitized backend load output and produce Plotly chart definitions."""
import json
import math
import sys
from pathlib import Path


def read(path):
    return json.loads(path.read_text())


def quantile(values, q):
    return sorted(values)[math.ceil(len(values) * q) - 1] if values else 0


def chart(title, x_title, y_title, series):
    return {"title": title, "xaxis": {"title": x_title}, "yaxis": {"title": y_title}, "series": series}


def series(name, x, y, kind="scatter"):
    return {"name": name, "x": x, "y": y, "type": kind, "mode": "lines+markers"}


def stages(folder):
    selected = [read(path) for path in folder.glob("*.json") if path.name != "fixtures.json"]
    return sorted(selected, key=lambda stage: stage["started"])


def main(root, output):
    reports = root / "verified-auth"
    auth = {}
    for variant in ("baseline", "final"):
        runs = []
        for index in range(1, 4):
            path = reports / f"{variant}-{index}"
            before = path.with_suffix(".pg-before").read_text()
            after = path.with_suffix(".pg-after").read_text()
            run = read(path.with_suffix(".json"))["summary"]
            run["pg_commits"] = int(after.split("|")[0]) - int(before.split("|")[0])
            runs.append(run)
        auth[variant] = runs

    platform = root / "platform"
    direct = [result["summary"] for result in read(platform / "isolated.json")["results"]]
    perimeter = [result["summary"] for result in read(platform / "perimeter.json")["results"]]
    load = []
    for stage in stages(platform / "checkout-run"):
        requests = stage["requests"]
        latency = [req["ms"] for req in requests]
        elapsed = (stage["finished"] - stage["started"]) / 1000
        statuses = {}
        for req in requests:
            key = req["result"]
            statuses[key] = statuses.get(key, 0) + 1
        load.append({
            "name": stage["name"], "offered_sessions_per_s": stage["rate"],
            "planned": stage["planned"], "dropped": stage["dropped"],
            "sessions": len(stage["sessions"]), "http": len(requests),
            "failed_sessions": sum(s["result"] != "ok" for s in stage["sessions"]),
            "http_rps": len(requests) / max(stage["seconds"], elapsed),
            "p50_ms": quantile(latency, .50), "p95_ms": quantile(latency, .95),
            "p99_ms": quantile(latency, .99), "results": statuses,
        })
    labels = [stage["name"] for stage in load]

    charts = [
        chart("Авторизация · p95 по прогонам", "Прогон", "мс", [
            series(variant, [1, 2, 3], [r["p95_ms"] for r in runs], "bar") for variant, runs in auth.items()
        ]),
        chart("Авторизация · транзакции PostgreSQL", "Прогон", "COMMIT", [
            series(variant, [1, 2, 3], [r["pg_commits"] for r in runs], "bar") for variant, runs in auth.items()
        ]),
        chart("Изолированные операции · p95", "Сервис", "мс", [
            series("Напрямую", [x["operation"] for x in direct], [x["p95_ms"] for x in direct], "bar"),
            series("Через NGINX", [x["operation"] for x in perimeter], [x["p95_ms"] for x in perimeter], "bar"),
        ]),
        chart("Checkout · задержка HTTP", "Профиль", "мс", [
            series(f"p{q}", labels, [s[f"p{q}_ms"] for s in load]) for q in (50, 95, 99)
        ]),
        chart("Checkout · фактические ответы и доля сбоев", "Профиль", "ответы/с или %", [
            series("HTTP ответов/с", labels, [s["http_rps"] for s in load]),
            series("Сессии с ошибкой, %", labels, [100 * s["failed_sessions"] / s["sessions"] for s in load]),
        ]),
    ]
    for file, title, unit in (
        ("http-cpu", "CPU Go-сервисов", "ядра"),
        ("http-memory", "Resident memory Go-сервисов", "МиБ"),
    ):
        path = platform / (file + ".json")
        if not path.exists():
            continue
        data = read(path)["data"]["result"]
        graphs = []
        for line in data:
            scale = 1048576 if file == "http-memory" else 1
            figures = line["values"]
            graphs.append(series(line["metric"]["service"], [value[0] for value in figures],
                                 [float(value[1]) / scale for value in figures]))
        charts.append(chart(title, "Unix time, UTC", unit, graphs))

    output.write_text(json.dumps({"auth": auth, "direct": direct, "perimeter": perimeter,
                                  "load": load, "charts": charts}, ensure_ascii=False, indent=2) + "\n")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))

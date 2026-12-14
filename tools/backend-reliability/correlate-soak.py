"""Join slow and failed client requests with local NGINX access log records."""
import json
import sys
from pathlib import Path


def correlate(stage, access_log):
    selected = {
        request["requestId"]: request
        for request in stage["requests"]
        if request["result"] != "ok" or request["ms"] >= 1000
    }
    matches = {}
    for line in access_log:
        try:
            record = json.loads(line[line.index("{"):])
        except ValueError:
            continue
        request_id = record.get("request_id")
        if request_id in selected:
            matches.setdefault(request_id, []).append({
                key: record[key]
                for key in ("at", "status", "duration", "upstream_status",
                            "upstream_connect", "upstream_header", "upstream_response")
                if key in record
            })
    return {
        "stage": stage["name"],
        "requests": [
            {
                **{key: request[key] for key in (
                    "requestId", "operation", "started", "ended", "ms", "headersMs", "status", "result"
                )},
                "edge": matches.get(request_id, []),
            }
            for request_id, request in selected.items()
        ],
    }


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit("Usage: correlate-soak.py CLIENT_STAGE_JSON < NGINX_LOG")
    stage = json.loads(Path(sys.argv[1]).read_text())
    print(json.dumps(correlate(stage, sys.stdin), indent=2))

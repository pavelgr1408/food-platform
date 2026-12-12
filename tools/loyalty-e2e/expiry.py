"""Test a promotion update and local expiry with the loyalty process stopped."""

import http.cookiejar
import json
import os
import signal
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime, timedelta, timezone
from uuid import uuid4


RESTAURANT_ID = "a1000000-0000-4000-8000-000000000004"
OWNER = {
    "X-User-Id": "owner4",
    "X-User-Roles": "FRANCHISE_OWNER",
    "X-Restaurant-Ids": RESTAURANT_ID,
}
CLIENT = urllib.request.build_opener(
    urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar())
)


def request(method, url, status, body=None, headers=None):
    req = urllib.request.Request(url, method=method, headers=headers or {})
    if body is not None:
        req.add_header("Content-Type", "application/json")
        req.data = json.dumps(body).encode()
    try:
        with CLIENT.open(req, timeout=3) as response:
            if response.status != status:
                raise RuntimeError(f"{method} {url}: expected HTTP {status}, got {response.status}")
            return json.load(response)
    except urllib.error.HTTPError as err:
        raise RuntimeError(f"{method} {url}: HTTP {err.code}: {err.read().decode()}") from err


def wait_discount(cart_url, expected_amount, expected_promotions, reason, timeout=12):
    deadline = time.monotonic() + timeout
    while True:
        cart = request("GET", cart_url, 200)
        actual = cart["discountTotal"]["amount"], [
            promo["promotionId"] for promo in cart["appliedPromotions"]
        ]
        if actual == (expected_amount, expected_promotions):
            print(reason, flush=True)
            return
        if time.monotonic() >= deadline:
            raise RuntimeError(f"{reason}: expected {(expected_amount, expected_promotions)}, got {actual}")
        time.sleep(0.25)


def stop_loyalty(loyalty_url, loyalty_pid):
    os.kill(loyalty_pid, signal.SIGTERM)
    deadline = time.monotonic() + 8
    while time.monotonic() < deadline:
        try:
            request("GET", loyalty_url + "/actuator/health", 200)
        except urllib.error.URLError as err:
            if isinstance(err.reason, ConnectionRefusedError):
                return
            raise
        time.sleep(0.25)
    raise RuntimeError("loyalty HTTP is still reachable after SIGTERM")


def run(loyalty_url, menu_url, orders_url, loyalty_pid):
    menu = request("GET", f"{menu_url}/restaurants/{RESTAURANT_ID}/menu", 200)
    burger = next(
        item for category in menu["categories"] for item in category["items"]
        if item["name"] == "BLT Классик"
    )
    cart = request("POST", orders_url + "/carts", 201, {"restaurantId": RESTAURANT_ID, "guest": True})
    cart_url = f"{orders_url}/carts/{cart['id']}"
    request("PUT", cart_url + "/items", 200, {"items": [{"menuItemId": burger["id"], "quantity": 1}]})
    wait_discount(cart_url, 0, [], "No discount before activation")

    now = datetime.now(timezone.utc)
    definition = {
        "title": "Promotion expiry E2E",
        "scope": "local",
        "restaurantId": RESTAURANT_ID,
        "startsAt": (now - timedelta(minutes=1)).isoformat(),
        "endsAt": (now + timedelta(minutes=5)).isoformat(),
        "discount": {"type": "fixed", "value": 1000},
    }
    promo = request("POST", loyalty_url + "/promotions", 201, definition, {
        **OWNER, "Idempotency-Key": str(uuid4()),
    })
    promo_id = promo["id"]
    promo_url = f"{loyalty_url}/promotions/{promo_id}"
    request("POST", promo_url + "/activation", 200, headers=OWNER)
    wait_discount(cart_url, 1000, [promo_id], "Kafka activation applies the discount")

    expires_at = datetime.now(timezone.utc) + timedelta(seconds=20)
    definition["endsAt"] = expires_at.isoformat()
    definition["discount"]["value"] = 500
    definition["conditions"] = {"fulfillment": "pickup"}
    request("PUT", promo_url, 200, definition, OWNER)
    wait_discount(cart_url, 0, [], "Kafka update excludes a cart without pickup")

    stop_loyalty(loyalty_url, loyalty_pid)
    request("PUT", cart_url + "/fulfillment", 200, {"type": "pickup"})
    wait_discount(cart_url, 500, [promo_id], "Updated discount applies while loyalty HTTP is down")
    time.sleep(max(0, (expires_at - datetime.now(timezone.utc)).total_seconds()))
    wait_discount(cart_url, 0, [], "Local validity check expires the promotion without a completion event")


if __name__ == "__main__":
    run(*sys.argv[1:4], int(sys.argv[4]))

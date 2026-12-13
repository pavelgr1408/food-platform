#!/usr/bin/env python3
"""Exercise the menu replica and the live payment gate using the isolated CI databases."""
from datetime import datetime
import subprocess
import sys
import time
from uuid import uuid4

from check import FAILS, check


MENU, ORDERS, PAYMENT = "http://localhost:8083", "http://localhost:8084", "http://localhost:8085"
RESTAURANT = "a1000000-0000-4000-8000-000000000004"
MENU_SPEC, ORDER_SPEC, PAY_SPEC = "menu.yaml", "orders.yaml", "payment.yaml"
MENU_DB, ORDERS_DB, PAYMENT_DB = sys.argv[1:]
CUSTOMER = {"X-User-Id": "menu-ci-customer", "X-User-Roles": "CUSTOMER"}


def sql(db, query):
    return subprocess.check_output(["psql", db, "-XAtq", "-v", "ON_ERROR_STOP=1", "-c", query], text=True).strip()


def eventually(test, reason, timeout=40):
    until = time.monotonic() + timeout
    while not test():
        if time.monotonic() >= until:
            raise AssertionError(reason)
        time.sleep(0.25)


def expiry(result):
    return datetime.fromisoformat(result["expiresAt"].replace("Z", "+00:00"))


def run():
    path = f"/restaurants/{RESTAURANT}/menu"
    menu = check(MENU_SPEC, "GET", MENU, path, 200)
    dishes = [item for category in menu["categories"] for item in category["items"]]
    burger = next(item for item in dishes if item["name"] == "BLT Классик")
    cola = next(item for item in dishes if item["name"].startswith("Кола"))
    burger_id = burger["id"]
    lines = {"items": [
        {"menuItemId": burger_id, "quantity": 2, "modifierIds": [burger["modifiers"][0]["id"]]},
        {"menuItemId": cola["id"], "quantity": 1},
    ]}

    cart = check(ORDER_SPEC, "POST", ORDERS, "/carts", 201, {"restaurantId": RESTAURANT}, CUSTOMER)
    cart_path = f"/carts/{cart['id']}"
    updated = check(ORDER_SPEC, "PUT", ORDERS, f"{cart_path}/items", 200, lines, CUSTOMER)
    assert updated["items"][0]["modifierIds"] == lines["items"][0]["modifierIds"]
    check(ORDER_SPEC, "PUT", ORDERS, f"{cart_path}/fulfillment", 200, {"type": "pickup"}, CUSTOMER)
    order = check(ORDER_SPEC, "POST", ORDERS, "/orders", 201,
                  {"cartId": cart["id"], "paymentMethod": "online_card"},
                  {**CUSTOMER, "Idempotency-Key": str(uuid4())})
    order_id = order["id"]
    eventually(lambda: sql(PAYMENT_DB, f"SELECT jsonb_array_length(items) FROM payment_orders WHERE order_id = '{order_id}'") == "2",
               "payment did not consume both order lines")
    heartbeat = f"/orders/{order_id}/payment-reservation"
    first = check(PAY_SPEC, "POST", PAYMENT, heartbeat, 200, headers=CUSTOMER)
    second = check(PAY_SPEC, "POST", PAYMENT, heartbeat, 200, headers=CUSTOMER)
    assert expiry(second) > expiry(first)
    ttl = sql(MENU_DB, f"SELECT extract(epoch FROM expires_at - clock_timestamp()) FROM menu_reservations WHERE order_id = '{order_id}'")
    assert 115 < float(ttl) <= 120

    # Apply the kitchen stop-list in the source while the replica still contains version 1.
    # Publish a new version after checking the fail-closed payment path deterministically.
    sql(MENU_DB, f"UPDATE items SET available = false WHERE id = '{burger_id}'")
    other = check(ORDER_SPEC, "POST", ORDERS, "/carts", 201, {"restaurantId": RESTAURANT}, CUSTOMER)
    other_items = f"/carts/{other['id']}/items"
    check(ORDER_SPEC, "PUT", ORDERS, other_items, 200, lines, CUSTOMER, label="orders still reads earlier snapshot")
    declined = check(PAY_SPEC, "POST", PAYMENT, f"/orders/{order_id}/payments", 409, {"method": "online_card"},
                     {**CUSTOMER, "Idempotency-Key": str(uuid4())}, label="payment refuses live stop-list before starting")
    assert declined["code"] == "ITEMS_UNAVAILABLE"
    assert [(item["lineIndex"], item["menuItemId"], item["reasonCode"]) for item in declined["unavailableItems"]] == [
        (0, burger_id, "ITEM_UNAVAILABLE")]
    assert sql(PAYMENT_DB, f"SELECT count(*) FROM payments WHERE order_id = '{order_id}'") == "0"
    assert sql(MENU_DB, f"SELECT count(*) FROM menu_reservations WHERE order_id = '{order_id}'") == "0"

    try:
        version = int(sql(MENU_DB, f"UPDATE menus SET version = version + 1 WHERE restaurant_id = '{RESTAURANT}' RETURNING version"))
        eventually(lambda: sql(ORDERS_DB, f"SELECT version FROM menu_replica WHERE restaurant_id = '{RESTAURANT}'") == str(version),
                   "orders did not receive the new menu version")
        updated = check(ORDER_SPEC, "PUT", ORDERS, other_items, 409, lines, CUSTOMER, label="orders applies the stop-list snapshot")
        assert updated["unavailableItems"][0]["menuItemId"] == burger_id
    finally:
        sql(MENU_DB, f"BEGIN; UPDATE items SET available = true WHERE id = '{burger_id}'; "
                     f"UPDATE menus SET version = version + 1 WHERE restaurant_id = '{RESTAURANT}'; COMMIT;")
    eventually(lambda: sql(ORDERS_DB, f"SELECT version FROM menu_replica WHERE restaurant_id = '{RESTAURANT}'") == str(version + 1),
               "orders did not receive the restored menu")
    assert not FAILS, FAILS


if __name__ == "__main__":
    run()

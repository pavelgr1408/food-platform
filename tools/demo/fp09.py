#!/usr/bin/env python3
"""Подготовить и проверить синтетические сценарии FP-09 через локальный gateway."""

import argparse
from contextlib import ExitStack
from datetime import datetime, timedelta, timezone
from getpass import getpass
import http.cookiejar
import json
import secrets
import sys
import time
from urllib.error import HTTPError, URLError
from urllib.parse import urlsplit
from urllib.request import (
    HTTPCookieProcessor, HTTPRedirectHandler, Request, build_opener,
)
from uuid import uuid4


TVERSKAYA, NEVSKY, BAUMANA, VASILIEVSKY = (
    f"a1000000-0000-4000-8000-000000000{i:03d}" for i in (1, 4, 5, 8)
)
ACTORS = {
    "customer": (1, "CUSTOMER", []),
    "hq": (2, "HQ_STAFF", []),
    "blocked": (3, "CUSTOMER", []),
    "staff_nevsky": (4, "STAFF", [NEVSKY]),
    "staff_tverskaya": (5, "STAFF", [TVERSKAYA]),
    "owner": (6, "FRANCHISE_OWNER", [NEVSKY]),
}


class Failure(Exception):
    pass


def require(condition, label):
    if not condition:
        raise Failure(label)


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class Session:
    def __init__(self, base):
        self.base = base
        self.cookies = http.cookiejar.CookieJar()
        self.opener = build_opener(NoRedirect(), HTTPCookieProcessor(self.cookies))
        self.token = None

    def call(self, method, path, status, body=None, *, key=None, code=None, replay=False):
        headers = {}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        if key:
            headers["Idempotency-Key"] = key
        data = None
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        request = Request(self.base + path, data=data, headers=headers, method=method)
        try:
            response = self.opener.open(request, timeout=5)
        except HTTPError as error:
            response = error
        label = f"{method} {path}"
        with response:
            require(response.status == status, f"{label}: HTTP {response.status}, ожидался {status}")
            if replay:
                require(response.headers.get("Idempotent-Replay") == "true", f"{label}: нет признака повтора")
            result = None if status == 204 else json.load(response)
        if code:
            require(result.get("code") == code, f"{label}: ожидался код {code}")
        return result


def credentials():
    if not sys.stdin.isatty():
        values = json.load(sys.stdin)
        return {actor: {k: values[actor][k] for k in ("phone", "password")} for actor in ACTORS}
    return {
        actor: {"phone": input(f"{actor}, телефон: "), "password": getpass(f"{actor}, пароль: ")}
        for actor in ACTORS
    }


def login(base, accounts, cleanup):
    sessions = {}
    for actor, (number, role, restaurants) in ACTORS.items():
        client = Session(base)
        if actor == "blocked":
            client.call("POST", "/auth/login", 403, accounts[actor], code="USER_NOT_ACTIVE")
            continue
        tokens = client.call("POST", "/auth/login", 200, accounts[actor])
        cleanup.callback(client.call, "POST", "/auth/logout", 200, {"refreshToken": tokens["refreshToken"]})
        client.token = tokens["accessToken"]
        me = client.call("GET", "/auth/me", 200)
        require(
            me["userId"] == f"00000000-0000-0000-0000-{number:012d}"
            and me["status"] == "ACTIVE" and me["roles"] == [role]
            and (me.get("restaurants") or []) == restaurants,
            f"{actor}: неожиданный статус, роль или привязка seed",
        )
        sessions[actor] = client
    print("OK Вход пяти акторов, привязки и отказ заблокированному", flush=True)
    return sessions


def make_cart(client, restaurant, item, *, guest=False):
    cart = client.call("POST", "/carts", 201, {"restaurantId": restaurant, "guest": guest})
    path = "/carts/" + cart["id"]
    client.call("PUT", path + "/items", 200, {"items": [{"menuItemId": item, "quantity": 1}]})
    client.call("PUT", path + "/fulfillment", 200, {"type": "pickup"})
    return path


def order(client, cart, run, actor, **fields):
    body = {"cartId": cart.rsplit("/", 1)[1], "paymentMethod": "pos", **fields}
    key = f"fp09-{run}-{actor}"
    result = client.call("POST", "/orders", 201, body, key=key)
    repeated = client.call("POST", "/orders", 201, body, key=key, replay=True)
    require(result["id"] == repeated["id"], "Повтор оформления создал другой заказ")
    return result


def orders(base, actors, burger, run):
    customer = actors["customer"]
    staff = actors["staff_nevsky"]
    other = actors["staff_tverskaya"]
    guest, fresh = Session(base), Session(base)
    cart = make_cart(customer, NEVSKY, burger)
    fresh.call("GET", cart, 404)
    purchase = order(customer, cart, run, "customer")
    my_orders = customer.call("GET", "/orders", 200)["items"]
    require(purchase["id"] in {item["id"] for item in my_orders}, "В истории покупателя нет созданного заказа")
    fresh.call("GET", "/orders/" + purchase["id"], 404)
    fresh.call("GET", "/orders", 401)
    customer.call("GET", "/orders/queue", 403)

    contact = {"name": "Учебный заказ FP-09", "phone": "+79990000099"}
    cart = make_cart(staff, NEVSKY, burger)
    fax = order(staff, cart, run, "fax", channel="staff_fax", contact=contact)
    require(fax["channel"] == "staff_fax", "Ожидался факсовый заказ")
    search = "/orders/search?number=" + fax["number"]
    require(staff.call("GET", search, 200)["id"] == fax["id"], "Сотрудник не нашёл свой факсовый заказ")
    other.call("GET", search, 404)
    for client, own, foreign in ((staff, NEVSKY, TVERSKAYA), (other, TVERSKAYA, NEVSKY)):
        queue = "/orders/queue?restaurantId="
        client.call("GET", queue + own, 200)
        rows = client.call("GET", "/orders/queue?sort=newest", 200)["items"]
        require(all(row["restaurantId"] == own for row in rows), "Очередь содержит заказы чужого ресторана")
        if own == NEVSKY:
            require(fax["id"] in {row["id"] for row in rows}, "В очереди Невского нет созданного факсового заказа")
        client.call("GET", queue + foreign, 403)

    cart = make_cart(guest, NEVSKY, burger, guest=True)
    purchase_guest = order(guest, cart, run, "guest", paymentMethod="online_card",
                           contact=contact, guestAccessKey=secrets.token_urlsafe(32))
    path = "/orders/" + purchase_guest["id"]
    cookie = next((c for c in guest.cookies if c.name == "fp_guest_" + purchase_guest["id"]), None)
    require(cookie is not None and cookie.has_nonstandard_attr("HttpOnly"), "Ожидалась гостевая HttpOnly cookie")
    guest.call("GET", path, 200)
    fresh.call("GET", path, 404)
    other.call("POST", path + "/guest-recovery", 404)
    grant = staff.call("POST", path + "/guest-recovery", 201)
    fresh.call("POST", path + "/guest-access", 204, {"code": grant["code"]})
    fresh.call("POST", path + "/guest-access", 404, {"code": grant["code"]})
    guest.call("GET", path, 404)
    fresh.call("GET", path, 200)
    fresh.call("DELETE", "/orders/guest-access", 204)
    fresh.call("GET", path, 404)
    print("OK История покупателя, факс, границы очередей и восстановление гостевого доступа", flush=True)
    print(f"Заказы Невского: покупатель {purchase['number']}, факс {fax['number']}, гость {purchase_guest['number']}")


def applied(cart):
    return {entry["promotionId"]: entry["discount"]["amount"] for entry in cart["appliedPromotions"]}


def wait_for_discount(client, path, promotion_id, amount):
    deadline = time.monotonic() + 20
    while True:
        cart = client.call("GET", path, 200)
        if applied(cart).get(promotion_id) == amount:
            return cart
        require(time.monotonic() < deadline, "Реплика orders не вернула ожидаемую скидку за 20 секунд")
        time.sleep(0.5)


def promotions(public, actors, items, run):
    owner, hq, customer = (actors[name] for name in ("owner", "hq", "customer"))
    now = datetime.now(timezone.utc).replace(microsecond=0)
    common = {"startsAt": (now - timedelta(minutes=1)).isoformat(),
              "endsAt": (now + timedelta(minutes=10)).isoformat()}
    local = {**common, "title": f"FP-09 {run} Невский −10%",
             "scope": "local", "restaurantId": NEVSKY, "priority": 910,
             "discount": {"type": "percent", "value": 1000}}
    national = {**common, "title": f"FP-09 {run} Самовывоз −50 ₽",
                "scope": "national", "priority": 900, "conditions": {"fulfillment": "pickup"},
                "discount": {"type": "fixed", "value": 5000}}
    owner.call("POST", "/promotions", 403, national, key=f"fp09-{run}-denied-scope", code="SCOPE_NOT_ALLOWED")
    owner.call("POST", "/promotions", 403, {**local, "restaurantId": TVERSKAYA},
               key=f"fp09-{run}-denied-restaurant", code="NOT_BOUND_TO_RESTAURANT")
    actors["staff_nevsky"].call("POST", "/promotions", 403, local, key=f"fp09-{run}-denied-staff")

    carts = {rid: make_cart(customer, rid, item) for rid, item in items.items()}
    with ExitStack() as completion:
        ids = []
        for client, body in ((owner, local), (hq, national)):
            key = f"fp09-{run}-{body['scope']}"
            draft = client.call("POST", "/promotions", 201, body, key=key)
            pid = draft["id"]
            path = "/promotions/" + pid
            completion.callback(client.call, "POST", path + "/completion", 200)
            repeated = client.call("POST", "/promotions", 201, body, key=key, replay=True)
            require(draft["status"] == "draft" and repeated["id"] == pid, "Повтор создания акции вернул другой черновик")
            live = client.call("POST", path + "/activation", 200)
            repeated = client.call("POST", path + "/activation", 200)
            require(live["status"] == "active" and live["version"] == repeated["version"],
                    "Повтор активации изменил версию акции")
            ids.append(pid)
        local_id, national_id = ids
        for restaurant in (None, NEVSKY, TVERSKAYA, BAUMANA, VASILIEVSKY):
            query = "" if restaurant is None else "?restaurantId=" + restaurant
            visible = {p["id"] for p in public.call("GET", "/promotions" + query, 200)}
            expected = {local_id, national_id} if restaurant == NEVSKY else {national_id}
            require(visible.intersection(ids) == expected, "Публичный список вернул неверный охват акций")
        for restaurant, path in carts.items():
            local_cart = restaurant == NEVSKY
            pid, amount = (local_id, 3490) if local_cart else (national_id, 5000)
            cart = wait_for_discount(customer, path, pid, amount)
            require(applied(cart) == {pid: amount} and cart["subtotal"]["amount"] == 34900
                    and cart["total"]["amount"] == 34900 - amount,
                    "Сумма корзины или приоритет начисления скидки не совпали с FP-09")
    for restaurant, path in carts.items():
        cart = wait_for_discount(customer, path, local_id if restaurant == NEVSKY else national_id, None)
        require(not applied(cart) and cart["total"]["amount"] == 34900, "После завершения сохранилась скидка")
    print("OK Права на акции, охват, расчёт трёх корзин, повтор и завершение акций", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--gateway", required=True, help="Адрес gateway выделенного демостенда")
    args = parser.parse_args()
    base = args.gateway.rstrip("/")
    address = urlsplit(base)
    if (address.scheme not in ("http", "https") or address.hostname not in ("127.0.0.1", "localhost", "::1")
            or address.username or address.password or address.query or address.fragment):
        parser.error("--gateway должен указывать на локальный демостенд")
    public = Session(base)
    # Дополнительная точка из FP-08 помогает обнаружить запуск против старого seed.
    public.call("GET", f"/restaurants/{VASILIEVSKY}", 200)
    items = {}
    for rid in (NEVSKY, TVERSKAYA, BAUMANA):
        menu = public.call("GET", f"/restaurants/{rid}/menu", 200)
        burger = next((i for c in menu["categories"] for i in c["items"]
                       if i["name"] == "BLT Классик" and i["available"]), None)
        require(len(menu["categories"]) == 8 and burger is not None, "Ожидалось активное меню FP-08 с BLT Классик")
        items[rid] = burger["id"]
    run = uuid4().hex[:12]
    print(f"FP-09 {run}", flush=True)
    with ExitStack() as cleanup:
        actors = login(base, credentials(), cleanup)
        orders(base, actors, items[NEVSKY], run)
        promotions(public, actors, items, run)
    print("OK FP-09 завершён")


if __name__ == "__main__":
    try:
        main()
    except Failure as error:
        sys.exit(f"FAIL {error}")
    except (OSError, URLError, ValueError, KeyError, TypeError) as error:
        sys.exit(f"FAIL Сбой ввода или ответа API ({type(error).__name__})")

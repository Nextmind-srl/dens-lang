#!/usr/bin/env python3
"""Minimal 6-check smoke test that agents are allowed to run against their server.
Usage: python smoke_test.py http://127.0.0.1:<PORT>
"""
import json, sys, urllib.request, urllib.error

BASE = sys.argv[1].rstrip("/")

def req(method, path, body=None, key=None):
    data = json.dumps(body).encode() if body is not None else None
    hdrs = {"Content-Type": "application/json"}
    if key:
        hdrs["X-API-Key"] = key
    r = urllib.request.Request(BASE + path, data=data, headers=hdrs, method=method)
    try:
        with urllib.request.urlopen(r, timeout=5) as resp:
            raw = resp.read().decode()
            return resp.status, json.loads(raw) if raw.strip() else None
    except urllib.error.HTTPError as e:
        raw = e.read().decode()
        try:
            return e.code, json.loads(raw)
        except Exception:
            return e.code, raw

def main():
    st, d = req("GET", "/health")
    assert st == 200 and d.get("status") == "ok", f"health: {st} {d}"

    st, d = req("GET", "/api/customers")
    assert st == 401 and "error" in d, f"auth 401: {st} {d}"

    st, c = req("POST", "/api/customers", {"name": "Smoke User", "email": "smoke@example.com"}, "admin-key-1")
    assert st == 201 and c.get("id", 0) > 0, f"create customer: {st} {c}"

    st, p = req("POST", "/api/products", {"sku": "SMOKE-1", "name": "Widget", "price_cents": 500, "stock": 10}, "admin-key-1")
    assert st == 201 and p.get("id", 0) > 0, f"create product: {st} {p}"

    st, o = req("POST", "/api/orders", {"customer_id": c["id"], "items": [{"product_id": p["id"], "qty": 2}]}, "customer-key-1")
    assert st == 201 and o.get("total_cents") == 1000 and o.get("status") == "created", f"create order: {st} {o}"

    st, o2 = req("GET", f"/api/orders/{o['id']}", key="customer-key-1")
    assert st == 200 and o2.get("id") == o["id"], f"get order: {st} {o2}"

    print("SMOKE OK (6/6)")

if __name__ == "__main__":
    main()

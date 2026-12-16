#!/usr/bin/env python3
"""Hidden black-box test suite (125 checks, Python stdlib only) for Orders service.
Usage: python hidden_tests.py http://127.0.0.1:<PORT> <DB_PATH> [out.json]
"""
import json, sqlite3, sys, urllib.request, urllib.error

BASE = sys.argv[1].rstrip("/")
DB_PATH = sys.argv[2]
OUT_JSON = sys.argv[3] if len(sys.argv) > 3 else None

RESULTS = []

def check(tid, cond, detail=""):
    RESULTS.append({"id": tid, "pass": bool(cond), "detail": "" if cond else str(detail)})

def req(method, path, body=None, key=None, raw_body=None):
    if raw_body is not None:
        data = raw_body.encode()
    elif body is not None:
        data = json.dumps(body).encode()
    else:
        data = None
    hdrs = {"Content-Type": "application/json", "Connection": "close"}
    if key is not None:
        hdrs["X-API-Key"] = key
    for attempt in range(2):
        r = urllib.request.Request(BASE + path, data=data, headers=hdrs, method=method)
        try:
            with urllib.request.urlopen(r, timeout=5) as resp:
                raw = resp.read().decode()
                try:
                    return resp.status, json.loads(raw) if raw.strip() else None
                except Exception:
                    return resp.status, raw
        except urllib.error.HTTPError as e:
            raw = e.read().decode()
            try:
                return e.code, json.loads(raw)
            except Exception:
                return e.code, raw
        except Exception as e:
            if attempt == 0:
                continue
            return 0, str(e)

def is_err(d):
    return isinstance(d, dict) and isinstance(d.get("error"), str) and len(d["error"]) > 0

def main():
    ADM = "admin-key-1"
    CUS = "customer-key-1"

    # --- A: Health & Auth (15 checks: T001-T015) ---
    st, d = req("GET", "/health")
    check("T001_health_200", st == 200, f"got {st} {d}")
    check("T002_health_ok", isinstance(d, dict) and d.get("status") == "ok", f"got {d}")

    st, d = req("GET", "/api/customers")
    check("T003_no_key_customers_401", st == 401 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/products")
    check("T004_no_key_products_401", st == 401 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/orders")
    check("T005_no_key_orders_401", st == 401 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/payments/1")
    check("T006_no_key_payments_401", st == 401 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/customers", key="wrong-key")
    check("T007_bad_key_401", st == 401 and is_err(d), f"got {st} {d}")

    st, d = req("POST", "/api/customers", {"name": "X", "email": "x@x.com"}, CUS)
    check("T008_cust_post_customer_403", st == 403 and is_err(d), f"got {st} {d}")
    st, d = req("PUT", "/api/customers/1", {"name": "X", "email": "x@x.com"}, CUS)
    check("T009_cust_put_customer_403", st == 403 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/products", {"sku": "S", "name": "P", "price_cents": 100, "stock": 1}, CUS)
    check("T010_cust_post_product_403", st == 403 and is_err(d), f"got {st} {d}")
    st, d = req("PUT", "/api/products/1", {"sku": "S", "name": "P", "price_cents": 100, "stock": 1}, CUS)
    check("T011_cust_put_product_403", st == 403 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/orders/1/transition", {"status": "cancelled"}, CUS)
    check("T012_cust_order_transition_403", st == 403 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/payments/1/transition", {"status": "authorized"}, CUS)
    check("T013_cust_payment_transition_403", st == 403 and is_err(d), f"got {st} {d}")

    st, d = req("GET", "/api/customers", key=CUS)
    check("T014_empty_customers_list", st == 200 and isinstance(d, dict) and d.get("items") == [] and d.get("total") == 0, f"got {st} {d}")
    st, d = req("GET", "/api/orders", key=CUS)
    check("T015_empty_orders_list", st == 200 and isinstance(d, dict) and d.get("items") == [] and d.get("total") == 0, f"got {st} {d}")

    # --- B: Customers CRUD & Validation (20 checks: T016-T035) ---
    st, c1 = req("POST", "/api/customers", {"name": "Alice", "email": "alice@example.com"}, ADM)
    check("T016_create_c1_201", st == 201 and isinstance(c1, dict) and c1.get("id", 0) > 0, f"got {st} {c1}")
    check("T017_create_c1_fields", isinstance(c1, dict) and c1.get("name") == "Alice" and c1.get("email") == "alice@example.com", f"got {c1}")
    c1_id = c1.get("id", 1) if isinstance(c1, dict) else 1

    st, c2 = req("POST", "/api/customers", {"name": "Bob", "email": "bob@example.com"}, ADM)
    check("T018_create_c2_201", st == 201 and isinstance(c2, dict) and c2.get("id", 0) > c1_id, f"got {st} {c2}")
    c2_id = c2.get("id", 2) if isinstance(c2, dict) else 2

    st, c3 = req("POST", "/api/customers", {"name": "Carol", "email": "carol@example.com"}, ADM)
    check("T019_create_c3_201", st == 201 and isinstance(c3, dict) and c3.get("id", 0) > c2_id, f"got {st} {c3}")

    st, d = req("POST", "/api/customers", {"name": "", "email": "a1@example.com"}, ADM)
    check("T020_cust_empty_name_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/customers", {"name": "   ", "email": "a2@example.com"}, ADM)
    check("T021_cust_blank_name_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/customers", {"name": "A" * 81, "email": "a3@example.com"}, ADM)
    check("T022_cust_long_name_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/customers", {"name": "Bad", "email": "not-an-email"}, ADM)
    check("T023_cust_bad_email_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/customers", {"name": "Bad2", "email": "a@b"}, ADM)
    check("T024_cust_bad_email_nodot_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/customers", {"name": "Dup", "email": "alice@example.com"}, ADM)
    check("T025_cust_dup_email_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/customers", raw_body="{bad json", key=ADM)
    check("T026_cust_bad_json_400", st == 400 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/customers", raw_body="", key=ADM)
    check("T027_cust_empty_body_400", st == 400 and is_err(d), f"got {st} {d}")

    st, d = req("GET", f"/api/customers/{c1_id}", key=CUS)
    check("T028_get_c1_200", st == 200 and isinstance(d, dict) and d.get("email") == "alice@example.com", f"got {st} {d}")
    st, d = req("GET", "/api/customers/99999", key=CUS)
    check("T029_get_c_missing_404", st == 404 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/customers/abc", key=CUS)
    check("T030_get_c_bad_id_400", st == 400 and is_err(d), f"got {st} {d}")

    st, d = req("PUT", f"/api/customers/{c1_id}", {"name": "Alice Updated", "email": "alice@example.com"}, ADM)
    check("T031_put_c1_same_email_200", st == 200 and isinstance(d, dict) and d.get("name") == "Alice Updated", f"got {st} {d}")
    st, d = req("PUT", f"/api/customers/{c1_id}", {"name": "Alice", "email": "bob@example.com"}, ADM)
    check("T032_put_c1_dup_email_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("PUT", "/api/customers/99999", {"name": "Ghost", "email": "g@example.com"}, ADM)
    check("T033_put_c_missing_404", st == 404 and is_err(d), f"got {st} {d}")

    st, d = req("GET", "/api/customers?limit=2&offset=0", key=CUS)
    check("T034_cust_page_1", st == 200 and isinstance(d, dict) and d.get("total") == 3 and len(d.get("items", [])) == 2 and d["items"][0]["id"] < d["items"][1]["id"], f"got {st} {d}")
    st, d = req("GET", "/api/customers?limit=101", key=CUS)
    check("T035_cust_limit_101_400", st == 400 and is_err(d), f"got {st} {d}")

    # --- C: Products CRUD & Validation (22 checks: T036-T057) ---
    st, p1 = req("POST", "/api/products", {"sku": "SKU-1", "name": "Keyboard", "price_cents": 1000, "stock": 10}, ADM)
    check("T036_create_p1_201", st == 201 and isinstance(p1, dict) and p1.get("id", 0) > 0, f"got {st} {p1}")
    check("T037_create_p1_fields", isinstance(p1, dict) and p1.get("sku") == "SKU-1" and p1.get("price_cents") == 1000 and p1.get("stock") == 10, f"got {p1}")
    p1_id = p1.get("id", 1) if isinstance(p1, dict) else 1

    st, p2 = req("POST", "/api/products", {"sku": "SKU-2", "name": "Mouse", "price_cents": 2500, "stock": 5}, ADM)
    check("T038_create_p2_201", st == 201 and isinstance(p2, dict) and p2.get("id", 0) > p1_id, f"got {st} {p2}")
    p2_id = p2.get("id", 2) if isinstance(p2, dict) else 2

    st, p3 = req("POST", "/api/products", {"sku": "SKU-3", "name": "Cable", "price_cents": 100, "stock": 0}, ADM)
    check("T039_create_p3_zero_stock_201", st == 201 and isinstance(p3, dict) and p3.get("stock") == 0, f"got {st} {p3}")
    p3_id = p3.get("id", 3) if isinstance(p3, dict) else 3

    st, d = req("POST", "/api/products", {"sku": "", "name": "X", "price_cents": 100, "stock": 1}, ADM)
    check("T040_prod_empty_sku_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/products", {"sku": "BAD SKU", "name": "X", "price_cents": 100, "stock": 1}, ADM)
    check("T041_prod_space_sku_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/products", {"sku": "S" * 65, "name": "X", "price_cents": 100, "stock": 1}, ADM)
    check("T042_prod_long_sku_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/products", {"sku": "SKU-X1", "name": "", "price_cents": 100, "stock": 1}, ADM)
    check("T043_prod_empty_name_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/products", {"sku": "SKU-X2", "name": "N" * 81, "price_cents": 100, "stock": 1}, ADM)
    check("T044_prod_long_name_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/products", {"sku": "SKU-X3", "name": "X", "price_cents": 0, "stock": 1}, ADM)
    check("T045_prod_zero_price_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/products", {"sku": "SKU-X4", "name": "X", "price_cents": -10, "stock": 1}, ADM)
    check("T046_prod_neg_price_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/products", {"sku": "SKU-X5", "name": "X", "price_cents": 100, "stock": -1}, ADM)
    check("T047_prod_neg_stock_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/products", {"sku": "SKU-1", "name": "Dup", "price_cents": 100, "stock": 1}, ADM)
    check("T048_prod_dup_sku_409", st == 409 and is_err(d), f"got {st} {d}")

    st, d = req("GET", f"/api/products/{p1_id}", key=CUS)
    check("T049_get_p1_200", st == 200 and isinstance(d, dict) and d.get("sku") == "SKU-1", f"got {st} {d}")
    st, d = req("GET", "/api/products/99999", key=CUS)
    check("T050_get_p_missing_404", st == 404 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/products/0", key=CUS)
    check("T051_get_p_zero_id_400", st == 400 and is_err(d), f"got {st} {d}")

    st, d = req("PUT", f"/api/products/{p1_id}", {"sku": "SKU-1", "name": "Mech Keyboard", "price_cents": 1000, "stock": 10}, ADM)
    check("T052_put_p1_same_sku_200", st == 200 and isinstance(d, dict) and d.get("name") == "Mech Keyboard", f"got {st} {d}")
    st, d = req("PUT", f"/api/products/{p1_id}", {"sku": "SKU-2", "name": "K", "price_cents": 1000, "stock": 10}, ADM)
    check("T053_put_p1_dup_sku_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("PUT", f"/api/products/{p1_id}", {"sku": "SKU-1", "name": "K", "price_cents": 0, "stock": 10}, ADM)
    check("T054_put_p1_zero_price_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("PUT", "/api/products/99999", {"sku": "SKU-Z", "name": "K", "price_cents": 100, "stock": 1}, ADM)
    check("T055_put_p_missing_404", st == 404 and is_err(d), f"got {st} {d}")

    st, d = req("GET", "/api/products?limit=2&offset=1", key=CUS)
    check("T056_prod_page_offset", st == 200 and isinstance(d, dict) and d.get("total") == 3 and len(d.get("items", [])) == 2 and d["items"][0]["id"] == p2_id, f"got {st} {d}")
    st, d = req("GET", "/api/products?offset=-1", key=CUS)
    check("T057_prod_neg_offset_400", st == 400 and is_err(d), f"got {st} {d}")

    # --- D: Orders Creation & Atomic TX Rollback (22 checks: T058-T079) ---
    st, d = req("POST", "/api/orders", {"customer_id": c1_id, "items": []}, CUS)
    check("T058_order_empty_items_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/orders", {"customer_id": c1_id, "items": [{"product_id": p1_id, "qty": 0}]}, CUS)
    check("T059_order_zero_qty_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/orders", {"customer_id": c1_id, "items": [{"product_id": p1_id, "qty": -2}]}, CUS)
    check("T060_order_neg_qty_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/orders", {"customer_id": 0, "items": [{"product_id": p1_id, "qty": 1}]}, CUS)
    check("T061_order_zero_cust_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/orders", {"customer_id": 99999, "items": [{"product_id": p1_id, "qty": 1}]}, CUS)
    check("T062_order_missing_cust_404", st == 404 and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/orders", {"customer_id": c1_id, "items": [{"product_id": 99999, "qty": 1}]}, CUS)
    check("T063_order_missing_prod_404", st == 404 and is_err(d), f"got {st} {d}")

    st, o1 = req("POST", "/api/orders", {"customer_id": c1_id, "items": [{"product_id": p1_id, "qty": 3}, {"product_id": p2_id, "qty": 2}]}, CUS)
    check("T064_create_o1_201", st == 201 and isinstance(o1, dict) and o1.get("id", 0) > 0, f"got {st} {o1}")
    check("T065_o1_total_8000", isinstance(o1, dict) and o1.get("total_cents") == 8000, f"got {o1}")
    check("T066_o1_status_created", isinstance(o1, dict) and o1.get("status") == "created", f"got {o1}")
    check("T067_o1_items_unit_price", isinstance(o1, dict) and len(o1.get("items", [])) == 2 and o1["items"][0].get("unit_price_cents") == 1000 and o1["items"][1].get("unit_price_cents") == 2500, f"got {o1}")
    o1_id = o1.get("id", 1) if isinstance(o1, dict) else 1

    st, d = req("GET", f"/api/products/{p1_id}", key=CUS)
    check("T068_p1_stock_7", st == 200 and isinstance(d, dict) and d.get("stock") == 7, f"got {st} {d}")
    st, d = req("GET", f"/api/products/{p2_id}", key=CUS)
    check("T069_p2_stock_3", st == 200 and isinstance(d, dict) and d.get("stock") == 3, f"got {st} {d}")

    # Atomic TX rollback #1: first item OK (4 <= 7), second item fails (99 > 3)
    st, d = req("POST", "/api/orders", {"customer_id": c1_id, "items": [{"product_id": p1_id, "qty": 4}, {"product_id": p2_id, "qty": 99}]}, CUS)
    check("T070_tx_rollback_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("GET", f"/api/products/{p1_id}", key=CUS)
    check("T071_tx_rollback_p1_unchanged", st == 200 and isinstance(d, dict) and d.get("stock") == 7, f"got {st} {d}")
    st, d = req("GET", "/api/orders", key=CUS)
    check("T072_tx_rollback_no_order_written", st == 200 and isinstance(d, dict) and d.get("total") == 1, f"got {st} {d}")

    # Atomic TX rollback #2: same product twice exceeds stock (2+2 > 3)
    st, d = req("POST", "/api/orders", {"customer_id": c1_id, "items": [{"product_id": p2_id, "qty": 2}, {"product_id": p2_id, "qty": 2}]}, CUS)
    check("T073_tx_dup_prod_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("GET", f"/api/products/{p2_id}", key=CUS)
    check("T074_tx_dup_prod_p2_unchanged", st == 200 and isinstance(d, dict) and d.get("stock") == 3, f"got {st} {d}")

    # Atomic TX rollback #3: zero stock product
    st, d = req("POST", "/api/orders", {"customer_id": c1_id, "items": [{"product_id": p3_id, "qty": 1}]}, CUS)
    check("T075_zero_stock_409", st == 409 and is_err(d), f"got {st} {d}")

    # Create o2 (c2) and o3 (c1)
    st, o2 = req("POST", "/api/orders", {"customer_id": c2_id, "items": [{"product_id": p1_id, "qty": 2}]}, CUS)
    check("T076_create_o2_201", st == 201 and isinstance(o2, dict) and o2.get("total_cents") == 2000, f"got {st} {o2}")
    o2_id = o2.get("id", 2) if isinstance(o2, dict) else 2

    st, o3 = req("POST", "/api/orders", {"customer_id": c1_id, "items": [{"product_id": p2_id, "qty": 1}]}, CUS)
    check("T077_create_o3_201", st == 201 and isinstance(o3, dict) and o3.get("total_cents") == 2500, f"got {st} {o3}")
    o3_id = o3.get("id", 3) if isinstance(o3, dict) else 3

    st, d = req("GET", f"/api/orders/{o1_id}", key=CUS)
    check("T078_get_o1_200", st == 200 and isinstance(d, dict) and d.get("id") == o1_id and d.get("total_cents") == 8000, f"got {st} {d}")
    st, d = req("GET", "/api/orders/99999", key=CUS)
    check("T079_get_o_missing_404", st == 404 and is_err(d), f"got {st} {d}")

    # --- E: Order FSM, Cancel Stock Restore & Filters (22 checks: T080-T101) ---
    st, d = req("POST", f"/api/orders/{o1_id}/transition", {"status": "paid"}, ADM)
    check("T080_direct_paid_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o1_id}/transition", {"status": "shipped"}, ADM)
    check("T081_created_to_shipped_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o1_id}/transition", {"status": "delivered"}, ADM)
    check("T082_created_to_delivered_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o1_id}/transition", {"status": "flying"}, ADM)
    check("T083_unknown_order_status", st in (409, 422) and is_err(d), f"got {st} {d}")
    st, d = req("POST", "/api/orders/99999/transition", {"status": "cancelled"}, ADM)
    check("T084_transition_missing_order_404", st == 404 and is_err(d), f"got {st} {d}")

    # Stock of p2 before cancelling o3 is 2 (3 - 1)
    st, d = req("GET", f"/api/products/{p2_id}", key=CUS)
    check("T085_p2_stock_2_before_cancel", st == 200 and isinstance(d, dict) and d.get("stock") == 2, f"got {st} {d}")

    st, d = req("POST", f"/api/orders/{o3_id}/transition", {"status": "cancelled"}, ADM)
    check("T086_cancel_o3_200", st == 200 and isinstance(d, dict) and d.get("status") == "cancelled", f"got {st} {d}")
    st, d = req("GET", f"/api/products/{p2_id}", key=CUS)
    check("T087_cancel_o3_restores_p2_stock_3", st == 200 and isinstance(d, dict) and d.get("stock") == 3, f"got {st} {d}")

    st, d = req("POST", f"/api/orders/{o3_id}/transition", {"status": "shipped"}, ADM)
    check("T088_cancelled_to_shipped_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o3_id}/transition", {"status": "cancelled"}, ADM)
    check("T089_cancelled_to_cancelled_409", st == 409 and is_err(d), f"got {st} {d}")

    st, d = req("GET", "/api/orders?status=created", key=CUS)
    check("T090_filter_status_created", st == 200 and isinstance(d, dict) and d.get("total") == 2 and len(d.get("items", [])) == 2, f"got {st} {d}")
    st, d = req("GET", "/api/orders?status=cancelled", key=CUS)
    check("T091_filter_status_cancelled", st == 200 and isinstance(d, dict) and d.get("total") == 1 and d["items"][0]["id"] == o3_id, f"got {st} {d}")
    st, d = req("GET", f"/api/orders?customer_id={c1_id}", key=CUS)
    check("T092_filter_customer_c1", st == 200 and isinstance(d, dict) and d.get("total") == 2, f"got {st} {d}")
    st, d = req("GET", f"/api/orders?customer_id={c2_id}", key=CUS)
    check("T093_filter_customer_c2", st == 200 and isinstance(d, dict) and d.get("total") == 1 and d["items"][0]["id"] == o2_id, f"got {st} {d}")
    st, d = req("GET", f"/api/orders?customer_id={c1_id}&status=cancelled", key=CUS)
    check("T094_filter_both", st == 200 and isinstance(d, dict) and d.get("total") == 1 and d["items"][0]["id"] == o3_id, f"got {st} {d}")
    st, d = req("GET", "/api/orders?status=bogus", key=CUS)
    check("T095_filter_bad_status_400", st == 400 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/orders?customer_id=abc", key=CUS)
    check("T096_filter_bad_cid_400", st == 400 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/orders?limit=1&offset=1", key=CUS)
    check("T097_orders_page_1_1", st == 200 and isinstance(d, dict) and d.get("total") == 3 and len(d.get("items", [])) == 1 and d["items"][0]["id"] == o2_id, f"got {st} {d}")
    st, d = req("GET", "/api/orders?limit=0", key=CUS)
    check("T098_orders_limit_0_400", st == 400 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/orders?limit=101", key=CUS)
    check("T099_orders_limit_101_400", st == 400 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/orders/abc", key=CUS)
    check("T100_order_bad_id_400", st == 400 and is_err(d), f"got {st} {d}")
    st, d = req("GET", "/api/orders?status=delivered", key=CUS)
    check("T101_orders_empty_filter_list", st == 200 and isinstance(d, dict) and d.get("items") == [] and d.get("total") == 0, f"got {st} {d}")

    # --- F: Payments FSM & Order Coupling (24 checks: T102-T125) ---
    st, d = req("POST", "/api/orders/99999/payments", {"amount_cents": 100}, CUS)
    check("T102_pay_missing_order_404", st == 404 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o3_id}/payments", {"amount_cents": 2500}, CUS)
    check("T103_pay_cancelled_order_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o1_id}/payments", {"amount_cents": 7999}, CUS)
    check("T104_pay_wrong_amount_422", st == 422 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o1_id}/payments", {"amount_cents": 0}, CUS)
    check("T105_pay_zero_amount_422", st == 422 and is_err(d), f"got {st} {d}")

    st, pay1 = req("POST", f"/api/orders/{o1_id}/payments", {"amount_cents": 8000}, CUS)
    check("T106_create_pay1_201", st == 201 and isinstance(pay1, dict) and pay1.get("id", 0) > 0 and pay1.get("status") == "pending", f"got {st} {pay1}")
    pay1_id = pay1.get("id", 1) if isinstance(pay1, dict) else 1

    st, d = req("GET", f"/api/payments/{pay1_id}", key=CUS)
    check("T107_get_pay1_200", st == 200 and isinstance(d, dict) and d.get("order_id") == o1_id and d.get("amount_cents") == 8000, f"got {st} {d}")
    st, d = req("GET", "/api/payments/99999", key=CUS)
    check("T108_get_pay_missing_404", st == 404 and is_err(d), f"got {st} {d}")

    st, d = req("POST", f"/api/payments/{pay1_id}/transition", {"status": "captured"}, ADM)
    check("T109_pay_pending_to_captured_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/payments/{pay1_id}/transition", {"status": "failed"}, ADM)
    check("T110_pay_pending_to_failed_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/payments/{pay1_id}/transition", {"status": "refunded"}, ADM)
    check("T111_pay_pending_to_refunded_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/payments/{pay1_id}/transition", {"status": "bogus"}, ADM)
    check("T112_pay_unknown_status_422", st in (409, 422) and is_err(d), f"got {st} {d}")

    st, d = req("POST", f"/api/payments/{pay1_id}/transition", {"status": "authorized"}, ADM)
    check("T113_pay1_authorized_200", st == 200 and isinstance(d, dict) and d.get("status") == "authorized", f"got {st} {d}")
    st, d = req("GET", f"/api/orders/{o1_id}", key=CUS)
    check("T114_o1_still_created_after_auth", st == 200 and isinstance(d, dict) and d.get("status") == "created", f"got {st} {d}")

    st, d = req("POST", f"/api/payments/{pay1_id}/transition", {"status": "captured"}, ADM)
    check("T115_pay1_captured_200", st == 200 and isinstance(d, dict) and d.get("status") == "captured", f"got {st} {d}")
    st, d = req("GET", f"/api/orders/{o1_id}", key=CUS)
    check("T116_o1_paid_after_capture", st == 200 and isinstance(d, dict) and d.get("status") == "paid", f"got {st} {d}")

    st, d = req("POST", f"/api/payments/{pay1_id}/transition", {"status": "refunded"}, ADM)
    check("T117_pay1_refunded_200", st == 200 and isinstance(d, dict) and d.get("status") == "refunded", f"got {st} {d}")
    st, d = req("POST", f"/api/payments/{pay1_id}/transition", {"status": "captured"}, ADM)
    check("T118_pay1_refunded_terminal_409", st == 409 and is_err(d), f"got {st} {d}")

    # Order o1 lifecycle: paid -> delivered (409), paid -> shipped (200), shipped -> cancelled (409), shipped -> delivered (200), delivered -> cancelled (409)
    st, d = req("POST", f"/api/orders/{o1_id}/transition", {"status": "delivered"}, ADM)
    check("T119_o1_paid_to_delivered_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o1_id}/transition", {"status": "shipped"}, ADM)
    check("T120_o1_paid_to_shipped_200", st == 200 and isinstance(d, dict) and d.get("status") == "shipped", f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o1_id}/transition", {"status": "cancelled"}, ADM)
    check("T121_o1_shipped_to_cancelled_409", st == 409 and is_err(d), f"got {st} {d}")
    st, d = req("POST", f"/api/orders/{o1_id}/transition", {"status": "delivered"}, ADM)
    check("T122_o1_shipped_to_delivered_200", st == 200 and isinstance(d, dict) and d.get("status") == "delivered", f"got {st} {d}")

    # Failed payment + paid -> cancelled stock restoration on o2
    st, pay2 = req("POST", f"/api/orders/{o2_id}/payments", {"amount_cents": 2000}, CUS)
    p2_pid = pay2.get("id", 2) if isinstance(pay2, dict) else 2
    req("POST", f"/api/payments/{p2_pid}/transition", {"status": "authorized"}, ADM)
    st, d = req("POST", f"/api/payments/{p2_pid}/transition", {"status": "failed"}, ADM)
    st2, o2_now = req("GET", f"/api/orders/{o2_id}", key=CUS)
    check("T123_pay2_failed_keeps_o2_created", st == 200 and isinstance(d, dict) and d.get("status") == "failed" and st2 == 200 and o2_now.get("status") == "created", f"got {st} {d} / {o2_now}")

    # Capture pay3 on o2 -> paid -> cancel o2 -> p1 stock restored 5 -> 7
    st, pay3 = req("POST", f"/api/orders/{o2_id}/payments", {"amount_cents": 2000}, CUS)
    p3_pid = pay3.get("id", 3) if isinstance(pay3, dict) else 3
    req("POST", f"/api/payments/{p3_pid}/transition", {"status": "authorized"}, ADM)
    req("POST", f"/api/payments/{p3_pid}/transition", {"status": "captured"}, ADM)
    st_c, d_c = req("POST", f"/api/orders/{o2_id}/transition", {"status": "cancelled"}, ADM)
    st_p, p1_after = req("GET", f"/api/products/{p1_id}", key=CUS)
    check("T124_paid_cancel_restores_p1_stock_7", st_c == 200 and d_c.get("status") == "cancelled" and st_p == 200 and p1_after.get("stock") == 7, f"got {st_c} {d_c} / {p1_after}")

    # Check 4 required SQLite tables exist with rows persisted
    try:
        con = sqlite3.connect(DB_PATH)
        tbls = {r[0] for r in con.execute("SELECT name FROM sqlite_master WHERE type='table'").fetchall()}
        needed = {"customers", "products", "orders", "payments"}
        ok_tbl = needed.issubset(tbls)
        con.close()
        check("T125_sqlite_4_tables_exist", ok_tbl, f"tables={sorted(tbls)}")
    except Exception as e:
        check("T125_sqlite_4_tables_exist", False, str(e))

    passed = sum(1 for r in RESULTS if r["pass"])
    total = len(RESULTS)
    print(f"HIDDEN TESTS: {passed}/{total} passed")
    for r in RESULTS:
        if not r["pass"]:
            print(f"  FAIL {r['id']}: {r['detail']}")
    if OUT_JSON:
        with open(OUT_JSON, "w", encoding="utf-8") as f:
            json.dump({"passed": passed, "total": total, "results": RESULTS}, f, indent=2)
    sys.exit(0 if passed == total else 1)

if __name__ == "__main__":
    main()

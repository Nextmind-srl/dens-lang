# Orders HTTP+JSON Service — Specification

Build a standalone HTTP+JSON backend service named **Orders** with SQLite persistence.

## 1. Runtime & Persistence
- Environment variables:
  - `PORT`: TCP port to listen on (default `8080`). Bind `:<PORT>`.
  - `DB_PATH`: SQLite file path (default `orders.db`).
- On startup, automatically create/migrate 4 SQLite tables if they do not exist:
  1. `customers`
  2. `products`
  3. `orders`
  4. `payments`
- Data MUST persist in the SQLite file across server restarts.
- All JSON responses have `Content-Type: application/json`.
- **Error format (every non-2xx response):**
  ```json
  {"error": "<non-empty human-readable message>"}
  ```
- Malformed JSON or empty body on endpoints requiring a JSON body → `400`.
- Non-integer or `<= 0` `:id` path parameter → `400`.

## 2. Authentication & Authorization (`X-API-Key`)
Every `/api/*` endpoint requires the HTTP header `X-API-Key`.
- Known API keys (pre-seeded/recognized on startup):
  - `admin-key-1` → role `admin`
  - `customer-key-1` → role `customer`
- Missing or unknown `X-API-Key` → **`401`** `{"error": "..."}`.
- Valid key whose role is not permitted for the endpoint → **`403`** `{"error": "..."}`.
- `GET /health` is public (no `X-API-Key` required).

## 3. Domain Models & Validation Rules

### Customer (`customers` table)
- JSON object: `{"id": int, "name": string, "email": string}`
- Validation:
  - `name`: required, length `1..80` (trimmed non-empty) → else `422`.
  - `email`: required, valid email format (no whitespace, one `@`, non-empty local part, domain with `.` not at start/end) → else `422`.
  - `email` must be **unique** across customers → duplicate returns **`409`**.

### Product (`products` table)
- JSON object: `{"id": int, "sku": string, "name": string, "price_cents": int, "stock": int}`
- Validation:
  - `sku`: required, length `1..64` (no whitespace) → else `422`; must be **unique** across products → duplicate returns **`409`**.
  - `name`: required, length `1..80` (trimmed non-empty) → else `422`.
  - `price_cents`: required integer `> 0` → else `422`.
  - `stock`: required integer `>= 0` → else `422`.

### Order (`orders` table)
- JSON object:
  ```json
  {
    "id": 1,
    "customer_id": 1,
    "items": [{"product_id": 1, "qty": 2, "unit_price_cents": 500}],
    "total_cents": 1000,
    "status": "created"
  }
  ```
- Order items may be stored as a JSON column in `orders` (or a child table, as long as the 4 required tables exist and the JSON response matches above).
- Input on `POST /api/orders`:
  ```json
  {"customer_id": 1, "items": [{"product_id": 1, "qty": 2}]}
  ```
- Validation & atomic transaction:
  - `customer_id > 0`, `items` non-empty array, every item has `product_id > 0` and `qty > 0` → else `422`.
  - Customer must exist → else **`404`**.
  - Every referenced product must exist → else **`404`**.
  - **Single atomic SQLite transaction:** for every item, check `product.stock >= item.qty` and decrement `product.stock -= item.qty`. If ANY item has insufficient stock (including cumulative qty if the same `product_id` appears twice in `items`), **roll back the entire transaction**, write NOTHING to `products` or `orders`, and return **`409`**.
  - `unit_price_cents` is copied from `product.price_cents` at order creation time; `total_cents = sum(qty * unit_price_cents)`.
  - Initial `status` is `"created"`.
- **Order FSM:**
  - `created` → `paid`, `cancelled`
  - `paid` → `shipped`, `cancelled`
  - `shipped` → `delivered`
  - `delivered`, `cancelled` are **terminal** (no outgoing transitions).
  - Any other transition (or unknown target status) → **`409`** (unknown status string → `422` or `409`; transitions between valid states not listed above MUST be **`409`**).
  - **Important:** `created -> paid` happens ONLY via payment capture (see Payments below); calling `POST /api/orders/:id/transition` with `{"status":"paid"}` directly MUST return **`409`**.
  - **Cancellation stock restoration:** transitioning an order from `created` or `paid` to `cancelled` MUST atomically restore `product.stock += item.qty` for every item in the order inside **one SQLite transaction**.

### Payment (`payments` table)
- JSON object:
  ```json
  {
    "id": 1,
    "order_id": 1,
    "amount_cents": 1000,
    "status": "pending"
  }
  ```
- Input on `POST /api/orders/:id/payments`:
  ```json
  {"amount_cents": 1000}
  ```
- Validation:
  - Order `:id` must exist → else **`404`**.
  - Order must currently be in `"created"` status → else **`409`**.
  - `amount_cents` must be `> 0` and MUST equal `order.total_cents` → else **`422`**.
  - Initial payment `status` is `"pending"`.
- **Payment FSM:**
  - `pending` → `authorized`
  - `authorized` → `captured`, `failed`
  - `captured` → `refunded`
  - `failed`, `refunded` are **terminal**.
  - Any other transition between valid states → **`409`** (unknown status string → `422`).
  - **Order coupling on `captured`:** when a payment transitions `authorized -> captured`, in the **same SQLite transaction**, check that its order is still `"created"` (else rollback and return **`409`**) and transition the order to `"paid"`. Transitioning a payment to `authorized`, `failed`, or `refunded` does NOT change the order status.

## 4. Endpoints (16 total)

Pagination rules for all list endpoints (`GET /api/customers`, `GET /api/products`, `GET /api/orders`):
- Query params: `limit` (default `20`, must be integer `1..100`, else `400`), `offset` (default `0`, must be integer `>= 0`, else `400`).
- Always ordered by **`id ASC`**.
- Response shape: `{"items": [...], "total": <total matching count before limit/offset>}` (`items` MUST be `[]`, never `null`, when empty).

| # | Method & Path | Allowed Roles | Success | Errors | Notes |
|---|---|---|---|---|---|
| 1 | `GET /health` | public | `200` `{"status":"ok"}` | — | Health check |
| 2 | `POST /api/customers` | `admin` | `201` Customer | `400, 401, 403, 409, 422` | Create customer |
| 3 | `GET /api/customers` | `admin,customer` | `200` `{items, total}` | `400, 401` | Paginated list, `id ASC` |
| 4 | `GET /api/customers/:id` | `admin,customer` | `200` Customer | `400, 401, 404` | Get by ID |
| 5 | `PUT /api/customers/:id` | `admin` | `200` Customer | `400, 401, 403, 404, 409, 422` | Update `name` and `email` |
| 6 | `POST /api/products` | `admin` | `201` Product | `400, 401, 403, 409, 422` | Create product |
| 7 | `GET /api/products` | `admin,customer` | `200` `{items, total}` | `400, 401` | Paginated list, `id ASC` |
| 8 | `GET /api/products/:id` | `admin,customer` | `200` Product | `400, 401, 404` | Get by ID |
| 9 | `PUT /api/products/:id` | `admin` | `200` Product | `400, 401, 403, 404, 409, 422` | Update `sku`, `name`, `price_cents`, `stock` |
| 10 | `POST /api/orders` | `admin,customer` | `201` Order | `400, 401, 404, 409, 422` | Atomic stock decrement + order create |
| 11 | `GET /api/orders` | `admin,customer` | `200` `{items, total}` | `400, 401` | Optional `?status=<s1>` (invalid status → `400`) and `?customer_id=<int>` (invalid int → `400`), paginated, `id ASC` |
| 12 | `GET /api/orders/:id` | `admin,customer` | `200` Order | `400, 401, 404` | Get order by ID |
| 13 | `POST /api/orders/:id/transition` | `admin` | `200` Order | `400, 401, 403, 404, 409, 422` | Body `{"status":"shipped"\|"delivered"\|"cancelled"}`; cancel restores stock atomically |
| 14 | `POST /api/orders/:id/payments` | `admin,customer` | `201` Payment | `400, 401, 404, 409, 422` | Body `{"amount_cents": int}`; creates `pending` payment |
| 15 | `GET /api/payments/:id` | `admin,customer` | `200` Payment | `400, 401, 404` | Get payment by ID |
| 16 | `POST /api/payments/:id/transition` | `admin` | `200` Payment | `400, 401, 403, 404, 409, 422` | Body `{"status":"authorized"\|"captured"\|"failed"\|"refunded"}`; `captured` atomically marks order `paid` |

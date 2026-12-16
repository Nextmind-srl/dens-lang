# Order & Payment Fulfillment API in Dens (vs. Go), checked with Schemathesis

A transactional **Order & Payment Fulfillment** API (OpenAPI 3.0.3, 13 operations, SQLite persistence) written in **Dens** and in equivalent idiomatic **Go**, both verified against the exact same OpenAPI spec with [Schemathesis](https://schemathesis.readthedocs.io).

Unlike the [Petstore example](../petstore/) (which exercises HTTP routing and dynamic JSON preservation), this example puts **all of Dens's core domain macros** to work together:

- **`T[...]`** — typed models and input DTOs with declarative validation constraints (`[nonempty]`, `[email]`, `[>0]`, `[1..1000]`, `[0..1000000]`).
- **`FSM`** — strict order lifecycle state machine (`Pending -> Paid|Cancelled`, `Paid -> Shipped|Refunded`, `Shipped -> Delivered`, with terminal states `Delivered`, `Cancelled`, `Refunded` returning `409 Conflict`).
- **`STORE ... in db`** — SQLite persistence (`modernc.org/sqlite`) for `Product`, `Order`, and `OrderEvent`.
- **`TX in db { ... }`** — real atomic SQL transactions: placing an order atomically decrements product stock, inserts the order, and writes an audit event; cancelling or refunding atomically restores stock, transitions the FSM, and logs the event.
- **`QUERY`** — custom SQL aggregates (`revenueByStatus`) and indexed event lookups (`eventsForOrder`).
- **`HTTP * [lock]` + `[auth=*]` + `[status=201]`** — JWT-protected routes with RW-lock serialization.
- **Pipelines (`|`)** — filtering (`?(...)`), mapping (`@(...)`), and summing (`sum(i)`).

## Headline comparison (Dens vs. Go)

| Implementation | Non-blank lines (prod) | Code tokens (`cl100k_base`) | Schemathesis (3 seeds, `--checks all`) | Server errors |
|---|---:|---:|---|---:|
| **Dens** (`01_domain` + `02_api` + `03_server`) | **217** (−65.9%) | **2,397** (−58.2%) | **6,293 / 6,293 passed** (836 stateful scenarios) | **0** |
| **Go** (`go_ref/main.go`, stdlib + `modernc.org/sqlite`) | 637 | 5,731 | **6,412 / 6,412 passed** (877 stateful scenarios) | **0** |

Tests are excluded from the size count. Both implementations use the exact same SQLite driver (`modernc.org/sqlite`), the same HS256 JWT format, the same SQL schema, and the same OpenAPI 3.0.3 contract (`openapi.yaml`). Read [RESULTS.md](RESULTS.md) for the full breakdown, findings from earlier runs, and experiment limits.

## Run it

From this folder:

```bash
# 1. Dens server (transpiles, runs inline TEST blocks, builds binary)
dens build .
JWT_SECRET=bench-secret PORT=8085 .dens_build/order_fulfillment/order_fulfillment &
pip install schemathesis
HOST=http://127.0.0.1:8085 bench/run_schemathesis.sh

# 2. Equivalent Go reference server
(cd go_ref && go build -o order_fulfillment_go . && JWT_SECRET=bench-secret PORT=8086 ./order_fulfillment_go &)
HOST=http://127.0.0.1:8086 bench/run_schemathesis.sh
```

`dens emit .` prints the generated Go (~1,360 lines of standard `gofmt` Go, plus 172 `//line` source-map comments).

## Layout

| Path | Content |
|---|---|
| `01_domain.dens` | `FSM OrderStatus`, `T[...]` models/DTOs, `STORE`, `QUERY`, SQLite setup, strict JSON decoder |
| `02_api.dens` | 13 `HTTP` routes, atomic `TX in db` stock reservation/restoration, FSM transitions, summary pipeline |
| `03_server.dens` | `main`: SQLite init + `net/http` server |
| `04_test.dens` | inline `TEST` blocks (`fsm_and_validation`, `api_e2e` covering auth, stock rollback, FSM, summary) |
| `go_ref/` | equivalent idiomatic Go implementation (`main.go`, `go.mod`) against the same spec |
| `openapi.yaml` | OpenAPI 3.0.3 specification (13 operations, bearer JWT auth, strict request/response schemas) |
| `bench/` | Schemathesis runner script and raw logs of all runs (initial run + 3 final seeds for both Dens and Go) |

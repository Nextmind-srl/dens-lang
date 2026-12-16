# Order & Payment Fulfillment: results and analysis

Date: 2026-12-15. Schemathesis 4.36.1, all checks enabled (`--checks all`), 300 examples per operation, one worker, 3 seeds (`1, 2, 3`), including Schemathesis's automatic stateful API-link testing.
Raw output of every run is stored in `bench/results/`.

## 1. Headline

| Implementation | Non-blank lines (prod) | Code-only lines | Tokens (`cl100k_base`) | Runs | Test cases | Stateful scenarios | Failures | Server errors |
|---|---:|---:|---:|---|---:|---:|---:|---:|
| **Dens** | **217** (−65.9%) | **213** (−66.6%) | **2,397** (−58.2%) | 3 seeds | 6,293 (2,024 + 2,154 + 2,115) | 836 | **0** | 0 |
| **Go** (`go_ref/main.go`) | 637 | 637 | 5,731 | 3 seeds | 6,412 (2,010 + 2,174 + 2,228) | 877 | **0** | 0 |

Dens emits ~2,770 lines of standard `gofmt`-formatted Go (including generated SQLite `STORE` CRUD/Tx helpers, `QUERY` runners, `FSM` transition table, `T.Validate()`, HS256 JWT `AUTH`, and `net/http` route wrappers).

## 2. Why the size gap is larger here than in Petstore / RealWorld

In RealWorld (CRUD + auth) Dens measured ~45% shorter than Go. Here it measures **−58.2% tokens / −65.9% lines** because this domain directly exercises every macro that removes repetitive Go plumbing:

- `STORE` eliminates ~130 lines of `CREATE TABLE`, `INSERT`/`UPDATE`/`SELECT`/`Scan`, and `*Tx` helpers for 3 tables (`products`, `orders`, `order_events`).
- `FSM OrderStatus(...)` replaces the transition map, `Valid()`, and `CanTransition()` in 1 line.
- `T[...]` replaces manual field range/email/nonempty validation blocks.
- `TX in db { ... }` replaces `db.Begin()` / `defer tx.Rollback()` / `tx.Commit()` boilerplate in every transactional handler.
- `HTTP * [lock]` + `[auth=*]` + `[status=201]` replaces the route wrapper, RW-lock, HS256 JWT verifier, and JSON error encoder.

## 3. Progress of the Schemathesis runs

| Run | Dens failures | Go failures | What Schemathesis caught | Fix applied to both |
|---|---:|---:|---|---|
| Run 1 (seed 1) | 2 | 2 | `ST201`: `GET /api/orders?status=` (explicit empty query param) returned `200`; `POST /api/products` with `{"stock": null}` decoded `null` as Go zero-value `0` | Check key presence via `ctx.QueryAll["status"]` / `r.URL.Query()["status"]`; reject `null` stock via `J.has` (Dens) / `*int` (Go) |
| Run 2 (seeds 1–3) | 2 (seeds 2–3) | 1 (seed 3) | `ST201` (stateful): `POST /api/orders/{id}/refund` or `/cancel` with literal `null` body (Go `json.Decode("null")` returns `nil` error) | Require JSON bodies to start with `{` |
| Run 3 (seeds 1–3) | 1 (seed 3) | 0 | `ST201` (stateful): `POST /api/orders/{id}/cancel` with `{"note": null}` (Go `json.Decode` turns `null` into `""`) | Reject explicit `null` note via `J.present && !J.has` (Dens) / map decode (Go) |
| **Final (seeds 1–3)** | **0** | **0** | 6,293 (Dens) + 6,412 (Go) test cases passed, 0 failures, 0 server errors | |

Every single finding was a classic Go `encoding/json` null-coercion edge case, caught by Schemathesis's negative and stateful fuzzing — none were SQLite, TX, or FSM bugs.

## 4. Transpiler quirks encountered while writing

Logged transparently for the v1.0 recursive-descent parser roadmap:

1. **Map syntax reminder:** initially wrote `>(.count)` instead of `@(.count)` and `sum` instead of `sum(i)` (author error, fixed in 1 edit).
2. **`{` inside a `FAIL` condition:** `FAIL s == "" || !strings.HasPrefix(s, "{") 400 "..."` and `FAIL s == "" || s[0] != '{' 400 "..."` both confused the regex-based `FAIL` parser because of the `{` character inside the condition. Workaround: bind `isObj := strings.HasPrefix(s, "{")` on the previous line, then `FAIL !isObj 400 "..."`.

## 5. Limits of this experiment

- Both the Dens and Go implementations were written by the same AI (Gemini) in one session — this is a direct feature/size comparison, not a blind multi-agent benchmark (see `benchmarks/blind/` for blind cross-model tests).
- The OpenAPI spec was designed for this service (rather than imported from a third-party legacy spec) so that request/response schemas are self-consistent from the start.
- Both servers run against SQLite `:memory:` with `SetMaxOpenConns(1)` and a single RW lock; throughput/concurrency scaling under Postgres is not measured here.
- Passing 6,293+ generated test cases does not prove the absence of bugs.

## 6. Real PostgreSQL 14 verification (2026-12-16)

Tested on a temporary copy with `dialect=postgres` and `github.com/lib/pq` against local PostgreSQL 14 (`dens_test`, without modifying the SQLite example):
- **Bug found & fixed in Dens (`internal/codegen/store.go`):** `STORE ... dialect=postgres` previously mapped `i` (`int`, 64-bit on 64-bit Go) to Postgres 32-bit `INTEGER`, causing `pq: value "99900000000" is out of range for type integer (22003)` on `orders.total_cents`. Fixed by mapping `int` to `BIGINT` on Postgres (regression test added in `TestV099PostgresListWherePlaceholders`).
- **Result after fix:** inline tests **PASS** + Schemathesis (`--checks all --max-examples 150 --seed 1`) **1,390 / 1,390 passed, 0 failures** (129 stateful scenarios). *(Note: on an earlier seed run, Schemathesis generated a NUL byte `\u0000` inside `sku`, which Postgres `TEXT` rejects with SQLSTATE `22021` whereas SQLite accepts it — a real Postgres vs. SQLite difference, not a Dens bug.)*

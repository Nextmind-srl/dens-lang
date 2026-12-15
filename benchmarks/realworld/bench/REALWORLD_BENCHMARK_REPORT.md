# RealWorld (Conduit) — Dens vs Go vs FastAPI

Generated 2026-12-15 00:39 · machine: 2 CPU · load: 10000 requests × 50 concurrent, 3 reps (median), 1 warm-up discarded.

All three implementations pass the official RealWorld API suite (Bruno collection generated from the Hurl source of truth, `gothinkster/realworld` specs/api): **157/157 requests, 157/157 assertions** each (see API_SUITE_RESULT.md).

## 1. Code size (application code only, no tests)

| Implementation | Files | Lines | Chars | Tokens (cl100k) | vs Go |
|---|---|---|---|---|---|
| Dens | 5 | 311 | 11139 | 3426 | 63% |
| Go (stdlib) | 1 | 586 | 18500 | 5470 | 100% |
| FastAPI (same design) | 1 | 307 | 14092 | 3702 | 68% |
| FastAPI reference (nsidnev, Postgres) | 75 | 1987 | 73183 | 15293 | 280% |

Dens manual a model needs in context to write Dens: **3940 tokens** (docs/DENS_AI_MANUAL.md); the Go/Python models need none.

## 2. AI context to edit `createArticle`

Rule (same for all): the function plus the transitive closure of the top-level declarations it references.

| Implementation | Tokens | How |
|---|---|---|
| Dens | 965 | dens context examples/realworld createArticle |
| Go (stdlib) | 1130 | ctxgo.go (go/ast transitive closure) |
| FastAPI (same design) | 1085 | ctxpy.py (ast transitive closure) |

## 3. HTTP load (in-memory state, single process)

### GET /api/articles

| Implementation | RPS | p50 ms | p95 ms | p99 ms | errors |
|---|---|---|---|---|---|
| Dens | 11560.97 | 3.96 | 9.09 | 14.4 | 0 |
| Go (stdlib) | 10940.72 | 4.13 | 10.88 | 16.78 | 0 |
| FastAPI (same design) | 1166.81 | 42.32 | 51.29 | 61.59 | 0 |

### GET /api/tags

| Implementation | RPS | p50 ms | p95 ms | p99 ms | errors |
|---|---|---|---|---|---|
| Dens | 38537.1 | 0.95 | 3.32 | 5.15 | 0 |
| Go (stdlib) | 41919.15 | 0.92 | 3.15 | 4.96 | 0 |
| FastAPI (same design) | 3240.09 | 15.04 | 19.06 | 24.15 | 0 |

### POST /api/articles

| Implementation | RPS | p50 ms | p95 ms | p99 ms | errors |
|---|---|---|---|---|---|
| Dens | 20705.1 | 1.82 | 6.46 | 8.39 | 0 |
| Go (stdlib) | 21306.35 | 1.83 | 6.67 | 9.37 | 0 |
| FastAPI (same design) | 2323.43 | 21.0 | 27.08 | 39.16 | 0 |

| Implementation | Cold start ms | Peak RSS MB |
|---|---|---|
| Dens | 14.6 | 47.2 |
| Go (stdlib) | 8.4 | 46.1 |
| FastAPI (same design) | 410.6 | 85.3 |

## Notes

- Dens compiles to Go, so Dens and Go runtime numbers are expected to be close: the runtime comparison says nothing about Dens itself, only about Go vs Python. The Dens-specific result is size and context.
- State is in memory for all three (no SQLite Go driver was reachable in the build sandbox, see GAPS.md). FastAPI runs one uvicorn worker (in-memory state cannot be shared between workers); Go/Dens use all cores.
- The load generator runs on the same machine as the server and competes for the same CPUs.
- The FastAPI reference repo (nsidnev) is counted for size only: it targets Postgres and the 2021 API, so it is not load-tested here.

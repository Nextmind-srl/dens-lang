# RealWorld ("Conduit") backend in Dens

A complete backend for the [RealWorld](https://github.com/gothinkster/realworld) API spec (19 routes: auth, profiles,
articles, favorites, comments, tags, feed, pagination, errors), written in **Dens** — a macro language that
transpiles to Go — in 6 files / 311 non-blank lines.

It passes the **official RealWorld API suite: 157/157 requests** (the Bruno collection generated from the Hurl
source of truth in `specs/api`), unmodified.

## Run it

Dens emits Go, so you need a Go toolchain and the `dens` binary (from the repository root:
`go build -o dens ./cmd/dens`). Run the commands below from this folder.

```bash
dens build .                                   # transpile, run the inline tests, build the binary
PORT=8000 JWT_SECRET=change-me .dens_build/realworld/realworld
HOST=http://localhost:8000 bench/run_api_suite.sh   # official suite (needs git + node)
```

State is kept in memory (a SQLite variant using three `QUERY` declarations also passes 157/157).

## Layout

| File | Content |
|---|---|
| `01_model.dens` | types with validation constraints, shared helpers |
| `02_users.dens` | register / login / current user / update / profiles / follow |
| `03_articles.dens` | articles CRUD, feed, favorites, tags, pagination |
| `04_comments.dens` | comments |
| `05_server.dens` | `main`: routes + `net/http` server |
| `06_test.dens` | inline `TEST` blocks (helpers + an in-process API walk-through) |

## How an AI writes it (the comparison that matters)

Dens is designed to be written by AI models, so the fair comparison is *the same AI writing the same backend in
each language*, not human-written code. In a blind test, independent Claude Sonnet agents each wrote this backend
from scratch against the official 157-request suite (Dens agents learned the language only from a ~2.7k-token
manual). All 9 implementations pass 157/157.

| Per language, `n=3` | Code tokens | Lines | Total agent tokens (incl. reading, fixing) |
|---|---:|---:|---:|
| **Dens** | **3,342** | 324 | 93.5k (+13% vs Python) |
| Python (FastAPI-style) | 3,442 | 352 | 82.6k |
| Go (stdlib) | 6,111 | 747 | 85.9k |

So Dens code is about 45% shorter than Go and on par with Python; writing it cold from scratch costs 9–13% more
total tokens than Python or Go (the model reads the manual and fixes 0–2 build errors). When *modifying* an existing
backend, the cost was at parity. We report this unfavourable number on purpose: the benefit of Dens is Go-like
speed and binary with HTTP, validation and state machines in the language, not fewer tokens than Python.

## The reference implementation in this folder

Code only, `cl100k_base` tokens, tests excluded: **311 non-blank lines, 3,424 tokens**. For orientation, a Go (stdlib)
version of the same design is 586 lines / 5,470 tokens and a FastAPI version 307 lines / 3,702 tokens; both were
written by the same AI that wrote this one (not independently), so treat them as context, not as a benchmark.

## Status

Dens is a v0.9 release candidate; its transpiler is still heuristic (regex-based). This folder is a showcase
and a reproducible test, not yet an entry in the RealWorld implementation list, which expects a framework with
a large community.

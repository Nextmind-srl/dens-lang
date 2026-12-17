# Dens (`.dens`) — Python-sized code, Go runtime and binary

**Dens is a macro language designed to be written by AI agents.** It gives you the compactness of Python with the runtime speed, concurrency and single native binary of Go — packing the patterns that make up most backend code (HTTP routes, typed SQL `QUERY`/`STORE`, validated structs, state machines, transactions, bounded worker pools) into one-line verified constructs, while keeping every program a flat dependency graph.

Dens transpiles to idiomatic, `gofmt`-formatted **Go** with no runtime library to install (the few helpers a program needs are emitted as plain Go in its own package), so every program is normal Go you can read, audit and build without Dens.

> **Status:** **v0.9.0-rc.8 (Public Preview)** — syntax frozen ([docs/DENS_SPEC_V1.md](docs/DENS_SPEC_V1.md)), 38 codegen tests and 15 Dens RealWorld implementations (2 hand-checked + 13 written by blind agents) passing 157/157. `main` still uses the regex/heuristic transpiler; the v1.0 replacement is already underway on the [`parser-v2`](https://github.com/Nextmind-srl/dens-lang/tree/parser-v2) branch (see below). We report unfavourable numbers alongside favourable ones.

### In active development: new AST transpiler ([`parser-v2`](https://github.com/Nextmind-srl/dens-lang/tree/parser-v2) branch)

To replace the regex/heuristic engine before v1.0, a new zero-regex parser and static checker is already live for preview on the **`parser-v2`** branch ([`internal/parser2/ROADMAP.md`](https://github.com/Nextmind-srl/dens-lang/blob/parser-v2/internal/parser2/ROADMAP.md)):

- **Span-tracked lexer + Pratt expression parser + recursive-descent statements:** closes regex-class bugs by construction (nested `??`, pipelines inside function arguments and composite literals, `R` inside Go closures, hex literals, tuple returns, slice expressions).
- **Nim-style pre-transpilation diagnostics (`dens check` / `dens build --v2`):** catches errors directly on the Dens AST (`file.dens:line:col`, source snippet, `^~~~` caret, and fix hint) before calling `go build` — e.g. `FAIL`/`!`/`TX` in non-error functions, unknown struct fields (`.complted` or `td.Titl` with `snake_case → PascalCase` mapping), unknown `STORE` types or `HTTP` handlers.
- **Compile-time HTTP data-race guard (`E016`, blocking by default):** catches HTTP handlers without `[lock]` (or explicit `sync.Mutex`) that mutate a module-level `VAR` (`=`, `+=`, `map[k] = ...`, `delete(...)`) before `go build` runs, with `--allow-races` to downgrade to a warning when using atomics/channels.
- **Local type inference:** infers slice types for `xs += v` (`append` without regex heuristics) and real field types for `@(.field)` projections (e.g. `[]string` instead of `[]any`).
- **Verified progress so far:** `0` false positives across all 6 examples, and **223/223 functions** across `todobackend`, `petstore`, `order_fulfillment`, `google_login`, `realworld` and `s3_server` already emit `gofmt`'d Go validated by `go/parser` in ~40 ms. Full macro wiring (`STORE`/`FSM`/`HTTP`/`par`/`retry`/`timeout`) and the v1.0 release battery are the next steps on that branch.

---

## Why Dens: write less, break less, read less

1. **Write less.** One-line constructs (`HTTP`, `QUERY`, `STORE`, `T[...]`, `FSM`, `FAIL`, `R cond => v`, pipelines `|`, `par(N)`, `TX`) replace what is typically dozens of lines of boilerplate Go (our estimate, not a measurement).
2. **Break less.** Code an agent does not write is code it cannot get wrong (each construct is implemented and tested once in the transpiler instead of being re-written in every program): a declared `FSM` cannot take an illegal transition, `T[...]` always validates with the declared error code, `TX` always rolls back on error, `QUERY` binds parameters and scans typed rows.
3. **Read less.** Programs are flat top-level nodes with explicit dependencies and declared effects: no classes, no inheritance, no hidden state. Dens code is about half the size of the equivalent Go, agents maintain it without opening the manual, and `dens context <symbol> --sigs` extracts only the subgraph needed for an edit.

---

## Measured results (v0.9 RC)

All token counts use `cl100k_base`. Raw code, logs and verification scripts are in [benchmarks/realworld/](benchmarks/realworld/), [benchmarks/blind/](benchmarks/blind/) and [benchmarks/blind_gemini/](benchmarks/blind_gemini/).

### 1. Full backend correctness & speed: RealWorld ("Conduit", 19 routes, 157 official tests)

| Implementation | Official suite | GET `/api/articles` | POST `/api/articles` | Peak RAM |
|---|---|---:|---:|---:|
| **Dens (in-memory)** | **157/157** | **11,561 req/s** | **20,705 req/s** | 47 MB |
| Go (stdlib, in-memory) | 157/157 | 10,941 req/s | 21,306 req/s | 46 MB |
| Python (FastAPI, in-memory) | 157/157 | 1,167 req/s | 2,323 req/s | 85 MB |
| **Dens (SQLite + `QUERY`)** | **157/157** | **1,937 req/s** (p99 79 ms) | **3,853 req/s** | 25 MB |

Dens compiles to Go, so matching Go (~10× FastAPI) is expected: the point is **no runtime overhead** for Python-sized code. The Go and FastAPI baselines here were written by the same AI to the same design, not independently; the blind tests in §2 are the fair size comparison.

### 2. Blind tests from scratch (two independent model families, zero prior exposure to Dens)

Independent subagents with zero access to existing implementations wrote the complete RealWorld backend from scratch against the official 157-request suite. Dens agents learned the language **only** from the manual (`docs/manual/` + `docs/HELPDEV.md`). Every implementation was rebuilt and re-verified independently.

| Model family | Dens code tokens | Python (FastAPI) | Go (stdlib) | Dens vs Python | Dens vs Go | Pass@1 (157/157) | Build errors before suite |
|---|---:|---:|---:|---:|---:|---:|---:|
| **Claude Sonnet** (`n=3` per lang, modular manual 2.6k tok) | **3,342** | 3,442 | 6,111 | **−3%** (−5% over 5 runs) | **−45%** | 9/9 (100%) | 0–2 (avg 1.0) |
| **Gemini** (`n=1` per lang, full manual Variant B) | **4,457** | 5,841 | 10,013 | **−24%** | **−55%** | 3/3 (100%) | **0** |

*Honest note on cold-start total tokens:* on Claude (`n=3`), total session tokens for writing RealWorld from scratch were **93.5k** in Dens vs **82.6k** in Python (**+13%**) and **85.9k** in Go (**+9%**). A model that has never seen Dens pays to read the manual and fix 0–2 build errors. On cold one-shot generation with an untrained model, Dens does **not** beat Python on total tokens yet.

### 3. Held-out task across 6 frontier models (`H07_ROOM_BOOKING`, never in manual or training)

Six frontier models (Claude Opus, Claude Sonnet, Gemini 4 Neon, Gemini 3.8 Flash, Kimi K3, DeepSeek V4.1 Flash) solved a brand-new interval/conflict-booking specification with hidden tests using the modular manual (`dens_few_shot`):

| Language | Pass@1 (6 models) | Avg code tokens | Dens vs lang |
|---|---:|---:|---:|
| **Dens (`dens_few_shot`, free-form)** | **6/6** | **530** (452–649) | — |
| Dens (`dens_strict`, no plain-Go `if`/`append`) | 4/6 first try (Opus passed on attempt 2; DeepSeek hit an API error) | 422–605 | — |
| Python | 6/6 | 852 (737–1,122) | **−38%** |
| Go | 6/6 | 981 (825–1,135) | **−46%** |

Every model wrote shorter code in Dens than in both Go and Python, using the Dens constructs the prompt asked for (`FAIL`, `R cond => v`, guards, pipelines, `+=`).

*Read this as indicative, not as a general claim:* one task, one run per cell; the Python/Go prompts did not ask for brevity and the Python answers are fairly defensive; on the RealWorld web backend Dens is on par with Python, not shorter. Claude Opus/Sonnet were run through agents (token and thinking counts not measured). We do not publish runtimes: a single test of a few milliseconds is not a benchmark.

### 4. Maintenance on unfamiliar code (3 change requests on someone else's RealWorld)

Blind agents received a RealWorld backend written by *another* blind agent and applied 3 change requests with the smallest possible edit, keeping the official suite at 157/157. Two independent experiments:

**Claude Sonnet (`n=3` per language, codebases from §2):** pagination cap, new `GET /api/tags/popular` endpoint, length limits on title/body. Verified by Claude with 25 hidden tests + the official suite.

| Mean of 3 runs | Hidden tests | Suite | Total agent tokens | Tool calls | Diff (lines · tokens) | Failed builds |
|---|---:|---:|---:|---:|---:|---:|
| **Dens, manual optional** | **25/25 ×3** | 157/157 ×3 | **60.0k** | 8.7 | +33/−0 · 311 | 1 (of 3 runs) |
| Dens, manual given as required reading | 25/25 ×3 | 157/157 ×3 | 70.1k | 10.3 | +26/−1 · 318 | 3 |
| Python (FastAPI) | 25/25 ×3 | 157/157 ×3 | 59.0k | 7.3 | +21/−1 · 245 | 0 |
| Go (stdlib) | 25/25 ×3 | 157/157 ×3 | 59.6k | 8.3 | +44/−0 · 401 | 1 |

**Gemini (`n=1` per language, codebases `densF3`/`pyF3`/`goF3`):** max-5-tags validation, `?q=` search filter, derived `readingTimeMinutes` field; 11/11 change-request checks for all three, 0 build errors. The Dens agent did not open the manual and read 3,359 code tokens (1 read) vs 3,377 for Python (2 reads) and 5,384 for Go (4 reads). Details: [benchmarks/blind_gemini/MAINTENANCE_TEST_GEMINI.md](benchmarks/blind_gemini/MAINTENANCE_TEST_GEMINI.md).

What this shows, honestly:
- **Agents can maintain Dens code they have never seen without reading the manual** (0 manual opens in 4 of 4 runs where it was optional), with the same correctness as Python and Go.
- **Total cost is at parity, not lower:** with the manual optional, Dens used 60.0k tokens vs 59.0k (Python) and 59.6k (Go). Dens code is about half the size of Go, but reading the code is a small share of a maintenance session; most tokens go to the task, the tool loop and test output.
- **Telling the agent to study the manual first costs ~17%** (70.1k): don't do it for maintenance.
- Diffs are 22% smaller than Go and 27% larger than Python.
- Every failed build was a transpiler limit, fixed since (`@(J.obj(...))` element type; `xs += v` inside a one-line `if`).

### 5. Known limits (what is NOT solved yet)
- **Cold-start reasoning ("thinking") overhead:** the modular manual keeps the prompt overhead at ~1.3k tokens (`core.md`, a fixed prefix) plus the task-category module (for a web API: `http` + `sql`, ~3.1k tokens in total, up from ~2.8k before the HTTP additions of v0.9.2–0.9.8), and prompt caching (where the provider supports it) cuts repeated input cost substantially, by about 90% on some providers. However, on cold one-shot tasks like `H07`, reasoning models (Gemini, DeepSeek, Kimi) still spend **7.5k–17.1k internal thinking tokens** (harness estimate: total − prompt − completion; Claude not measured) translating into an unseen syntax (vs 2.8k–6.2k in Go/Python), making cold one-shot total tokens roughly 1.8×–4.1× the Python ones (n=1 per model; the cause is plausible, not proven). Beating Python on *total* cold-start tokens requires native/fine-tuned model knowledge (go/no-go criterion for v1.0: pass@1 ≥ base+manual AND fewer total tokens on `H01–H07`).
- **Small local models (7B–14B):** still lag frontier models on Dens; training on the verified v0.7/v0.8 corpus is in progress.
- **Maintenance cost:** on unfamiliar code Dens is at parity with Python and Go on total agent tokens (§4), not cheaper yet.
- **Parser:** still line-oriented regex/heuristics; recursive-descent parser + local type inference is planned before v1.0.

---

## A taste of Dens

```text
M billing
FSM InvSt(DRAFT->ISSUED|VOID,ISSUED->PAID|VOID) err="CONFLICT"
T Line(sku:s[nonempty],qty:i[1..10000],unitCents:i64[1..10000000]) err="VALIDATION"
T Contact(email:s[email],vatPct:i[0..30]) err="VALIDATION"

HTTP * [lock]
HTTP P /api/invoices/total calcTotal [auth=*] [status=200]

F calcTotal(email:s,vatPct:i,lines:[]Line)->?i64{
FAIL len(lines) == 0 422 "lines: must not be empty"
Contact{Email: email, VatPct: vatPct}.Validate()!
for _, l := range lines {
  l.Validate()!
}
sub := lines | @(int64(.qty)*.unitCents) | sum
R sub + (sub*int64(vatPct)+50)/100
}
```

These 15 lines emit a typed Go state machine, validated structs, an authenticated thread-safe HTTP endpoint, structured error codes (`VALIDATION:`, `CONFLICT:`, HTTP `422`), integer-cent arithmetic and railway error handling in standard `gofmt` Go.

---

## Quick start

```bash
# Install the CLI (Windows / Linux / macOS; needs Go 1.27+)
go install github.com/Nextmind-srl/dens-lang/cmd/dens@latest

# ...or from a clone, if you want to modify the transpiler
git clone https://github.com/Nextmind-srl/dens-lang.git
cd dens-lang
go install ./cmd/dens

# Transpile, run inline tests, build a native binary
dens build examples/realworld

# See the generated Go
dens emit examples/realworld

# Extract only the dependency subgraph (or signatures) of one symbol
dens context examples/realworld createArticle --sigs
dens callers examples/realworld createArticle

# Run the hidden-test multi-LLM evaluation harness
dens build apps/dens_eval_harness.dens -o bin/dens_eval_harness
./bin/dens_eval_harness --port=8096
```

## Roadmap

| Milestone | Goal | Status |
|---|---|---|
| **v0.9 RC** | Frozen v1 syntax, RealWorld 157/157 (memory + SQLite), modular manual, cross-model blind tests (Claude + Gemini), maintenance benchmark (Claude `n=3` + Gemini `n=1`) | **Done** |
| **v1.0** | Recursive-descent parser + local type inference (replacing regex heuristics), verified fine-tune beating base+manual on `H01–H07` (hold-out) | **Next** |
| **v1.x+** | Large multi-module codebase graph benchmarks, GBNF constrained decoding for local models, target-independent spec | Planned |

## Documentation
- **Language Specification (v0.9 RC, frozen syntax):** [docs/DENS_SPEC_V1.md](docs/DENS_SPEC_V1.md)
- **Modular LLM Manual:** [docs/manual/core.md](docs/manual/core.md) (`+ http.md, sql.md, fsm.md, concurrency.md`) and [docs/HELPDEV.md](docs/HELPDEV.md)
- **Petstore + Schemathesis (property-based API testing, with an analysis of the findings):** [examples/petstore/](examples/petstore/) and [RESULTS.md](examples/petstore/RESULTS.md)
- **Todo-Backend (official browser spec, 16/16):** [examples/todobackend/](examples/todobackend/) and [RESULTS.md](examples/todobackend/RESULTS.md)
- **Order & Payment Fulfillment (`FSM` + `STORE` + `TX`, Dens vs Go, Schemathesis):** [examples/order_fulfillment/](examples/order_fulfillment/) and [RESULTS.md](examples/order_fulfillment/RESULTS.md)
- **Sign in with Google (OpenID Connect, PKCE, RS256 verification; try it with your own client):** [examples/google_login/](examples/google_login/) and [RESULTS.md](examples/google_login/RESULTS.md)
- **S3-Compatible Object Storage Server (AWS SigV4, streaming disk blobs, browser POST policy, SQLite `STORE`, `FSM`+`TX` multipart; `ceph/s3-tests` 272/272 in core scope):** [examples/s3_server/](examples/s3_server/) and [RESULTS.md](examples/s3_server/RESULTS.md)
- **Databases and Go libraries (Postgres, MySQL/MariaDB, Redis: how to add a driver, `STORE` dialects, every column type, bugs found):** [examples/db_matrix/](examples/db_matrix/) and [RESULTS.md](examples/db_matrix/RESULTS.md)
- **RealWorld Report & Blind Tests:** [benchmarks/realworld/FINAL_REPORT.md](benchmarks/realworld/FINAL_REPORT.md), [benchmarks/blind/BLIND_TEST.md](benchmarks/blind/BLIND_TEST.md), [benchmarks/blind_gemini/MAINTENANCE_TEST_GEMINI.md](benchmarks/blind_gemini/MAINTENANCE_TEST_GEMINI.md), [benchmarks/blind/MAINTENANCE_TEST.md](benchmarks/blind/MAINTENANCE_TEST.md)
- **Hidden-test LLM Harness (`H01–H06` here; `H07` is kept private as a hold-out):** [apps/dens_eval_harness.dens](apps/dens_eval_harness.dens) and [benchmarks/harnesses/](benchmarks/harnesses/)

## License

Apache License 2.0 — see [LICENSE](LICENSE) and [NOTICE](NOTICE). Copyright 2026 Nextmind S.r.l. The license covers the Dens transpiler and tools; programs you write in Dens are yours (the generated Go may include small Dens runtime helpers under this same license).

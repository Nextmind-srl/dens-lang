# Consistency Experiment: Dens vs. Go ("Orders" Backend, n=5)

Date: 2026-12-16.
Task: `SPEC.md` (16 HTTP+JSON endpoints, 4 SQLite tables `customers`/`products`/`orders`/`payments`, `X-API-Key` auth with 2 roles, validated domain models, 2 coupled FSMs, atomic stock decrement & cancellation restoration transactions, filtering and pagination).
Hidden black-box suite: `hidden_tests.py` (125 checks, Python stdlib `urllib` + `sqlite3`, validated **125/125** against `ref_go/` before launching agents).
Agents: 5 independent cold Go agents (`samples/go_1..5`) and 5 independent cold Dens agents (`samples/dens_1..5`), each seeing only `SPEC.md`, `smoke_test.py` (6 checks), and (for Dens) `docs/DENS_AI_MANUAL.md`.

---

## Executive Verdict (Honest)

1. **Correctness & behavioral consistency: TIE (100% on both).** All 5 Go samples and all 5 Dens samples scored **125/125** on the hidden suite on the first evaluation (**0 divergent tests** in either language). Because `SPEC.md` was unambiguous, both languages achieved identical black-box behavior.
2. **Final Go code consistency: DENS IS SUBSTANTIALLY HIGHER**, even after stripping Dens's shared runtime builtins:
   - Full final Go (raw token sequence, exact `difflib` `autojunk=False`): **Dens 0.8175** (`0.7181..0.9337`) vs **Go 0.4649** (`0.0601..0.6807`).
   - Full final Go (normalized identifiers, exact `difflib` `autojunk=False`): **Dens 0.8633** (`0.7272..0.9470`) vs **Go 0.5325** (`0.1117..0.7038`).
   - **Control check — Dens final Go WITHOUT runtime builtins (`J.*`, `ReqCtx`, `AUTH` stripped, `autojunk=True`):** raw **0.7856** (`0.7134..0.8857`), normalized **0.6061** (`0.4313..0.7812`) — proving the higher similarity is **not** merely an artifact of appended runtime helpers, but comes from `STORE`, `FSM`, `T.Validate()`, `TX`, and `RegisterRoutes` expanding into the same tested Go structure.
   - **Source-to-source raw similarity:** Dens `.dens` **0.4957** (`0.3673..0.6808`) vs Go `.go` **0.1721** (`0.0462..0.5727`).
   - *Important methodological caveat (see Section 5):* `difflib.SequenceMatcher` is order-sensitive; Go agents split their code across 1, 3, or 4 files in varying orders, which lowers pairwise `SequenceMatcher` ratios compared to Dens's single-module deterministic emitter order.
3. **Source size: DENS IS −63.8% LINES / −53.1% TOKENS** (`409.4` lines / `4,256.8` tokens vs Go `1,131.6` lines / `9,077.0` tokens), expanding to `3,033.8` lines of `gofmt` Go.
4. **Schema consistency: MIXED / SLIGHT EDGE TO GO ON COLUMN NAMING.** Go had identical SQLite columns across 5/5 samples on **3/4 tables** (`orders` split 2× `items` vs 3× `items_json`). Dens had identical columns across **4/5 samples on all 4 tables**, but `dens_2` used `camelCase` field names in `T(...)` (`priceCents`, `customerId`, `amountCents`), making only **1/4 tables** (`customers`) match across all 5/5 Dens samples. JSON API field names were 100% identical across all 10 samples (enforced by 125/125 hidden tests).
5. **Cold-start build cost: GO IS CHEAPER.** Go averaged **1.20 build cycles** (4/5 compiled on the 1st try) vs Dens **3.60 build cycles** (`3..5`), and smaller agent transcripts (`28.9 KB` mean vs `38.1 KB` mean for Dens).

---

## (a) Correctness & (c) Size & (g) Cost — Raw Per-Sample Table

| Sample | Hidden Tests | Pass@1 (125/125) | Build Cycles | Transcript Events / KB | Source Files | Source Non-Blank Lines | Source Tokens (`cl100k_base`) | Final Go Non-Blank Lines |
|---|---:|:---:|---:|---:|---|---:|---:|---:|
| `go_1` | 125 / 125 | Yes | 2 | 24 / 25.5 KB | `main.go` | 1,047 | 8,691 | 1,047 |
| `go_2` | 125 / 125 | Yes | 1 | 20 / 31.3 KB | `db.go, handlers.go, main.go, models.go` | 1,109 | 9,045 | 1,109 |
| `go_3` | 125 / 125 | Yes | 1 | 20 / 29.7 KB | `db.go, handlers.go, main.go` | 1,176 | 9,276 | 1,176 |
| `go_4` | 125 / 125 | Yes | 1 | 19 / 28.9 KB | `db.go, handlers.go, main.go, models.go` | 1,237 | 9,483 | 1,237 |
| `go_5` | 125 / 125 | Yes | 1 | 19 / 29.3 KB | `db.go, handlers.go, main.go, models.go` | 1,089 | 8,890 | 1,089 |
| **Go mean** | **125.0** | **5 / 5** | **1.20** | **20.4 / 28.9 KB** | 1–4 files | **1,131.6** | **9,077.0** | **1,131.6** |
| `dens_1` | 125 / 125 | Yes | 3 | 24 / 38.7 KB | `main.dens` | 383 | 3,828 | 3,071 |
| `dens_2` | 125 / 125 | Yes | 5 | 32 / 41.3 KB | `main.dens` | 432 | 4,289 | 3,074 |
| `dens_3` | 125 / 125 | Yes | 3 | 24 / 34.3 KB | `main.dens` | 409 | 4,270 | 3,016 |
| `dens_4` | 125 / 125 | Yes | 3 | 24 / 34.9 KB | `main.dens` | 409 | 4,449 | 2,992 |
| `dens_5` | 125 / 125 | Yes | 4 | 26 / 41.4 KB | `main.dens` | 414 | 4,448 | 3,016 |
| **Dens mean** | **125.0** | **5 / 5** | **3.60** | **26.0 / 38.1 KB** | 1 file | **409.4** (−63.8%) | **4,256.8** (−53.1%) | **3,033.8** |

*(Exact per-call LLM token usage is not exposed in the subagent logs; `transcript_events` and `transcript_kb` plus `build_cycles` are reported as objective cost proxies.)*

---

## (b) Dens Constructs Actually Used

| Sample | `STORE` | `FSM` | Validated `T[...]` | `TX in db` | `HTTP [auth=...]` | `QUERY` | `FAIL` |
|---|---:|---:|---:|---:|---:|---:|---:|
| `dens_1` | 4 | 2 | 5 | 3 | 15 (via `AuthResolver`) | 0 | 59 |
| `dens_2` | 4 | 2 | 5 | 3 | 0 (manual `X-API-Key` helper) | 0 | 58 |
| `dens_3` | 4 | 2 | 5 | 3 | 0 (manual `X-API-Key` helper) | 0 | 65 |
| `dens_4` | 4 | 2 | 5 | 3 | 0 (manual `X-API-Key` helper) | 0 | 73 |
| `dens_5` | 4 | 2 | 5 | 3 | 0 (manual `X-API-Key` helper) | 0 | 65 |

- **Success:** `STORE` (4/4 tables), `FSM` (2/2 state machines), validated `T[...]` (5/5), and `TX in db` (3/3 transactional flows) were used by **5/5** Dens samples.
- **Honest gap:** Only **1/5** (`dens_1`) wired `X-API-Key` into `AuthResolver` + `HTTP ... [auth=admin]`; the other 4/5 wrote a small manual `requireAuth(ctx, ...)` helper because `DENS_AI_MANUAL.md` describes `[auth=...]` mainly in terms of `Authorization: Bearer` tokens and does not show an `AuthResolver` example for custom headers like `X-API-Key`.

---

## (d) Code Consistency (Pairwise `difflib.SequenceMatcher` on Token Sequences)

### Summary (10 pairs per language)

| Metric | Go Mean | Go Min | Go Max | Dens Mean | Dens Min | Dens Max |
|---|---:|---:|---:|---:|---:|---:|
| **Final Go — RAW identifiers (`autojunk=False`)** | 0.4649 | 0.0601 | 0.6807 | **0.8175** | **0.7181** | **0.9337** |
| **Final Go — NORMALIZED identifiers (`autojunk=False`)** | 0.5325 | 0.1117 | 0.7038 | **0.8633** | **0.7272** | **0.9470** |
| *Control:* Dens final Go **without runtime builtins** (RAW, `autojunk=True`) | — | — | — | **0.7856** | **0.7134** | **0.8857** |
| *Control:* Dens final Go **without runtime builtins** (NORM, `autojunk=True`) | — | — | — | **0.6061** | **0.4313** | **0.7812** |
| *Control:* Source-to-source (`.dens` vs `.go`, RAW, `autojunk=True`) | 0.1721 | 0.0462 | 0.5727 | **0.4957** | **0.3673** | **0.6808** |

### Raw Pairwise Matrices (Final Go, exact `autojunk=False`, from `analysis_raw/metrics.json`)

- **Go RAW:** `go_1-go_2: 0.5857`, `go_1-go_3: 0.5350`, `go_1-go_4: 0.0601`, `go_1-go_5: 0.5913`, `go_2-go_3: 0.6626`, `go_2-go_4: 0.6807`, `go_2-go_5: 0.6497`, `go_3-go_4: 0.1113`, `go_3-go_5: 0.6311`, `go_4-go_5: 0.1417`.
- **Go NORM:** `go_1-go_2: 0.6141`, `go_1-go_3: 0.5419`, `go_1-go_4: 0.5768`, `go_1-go_5: 0.6117`, `go_2-go_3: 0.6824`, `go_2-go_4: 0.7038`, `go_2-go_5: 0.6776`, `go_3-go_4: 0.1117`, `go_3-go_5: 0.6550`, `go_4-go_5: 0.1495`.
- **Dens RAW:** `dens_1-dens_2: 0.7181`, `dens_1-dens_3: 0.7261`, `dens_1-dens_4: 0.7272`, `dens_1-dens_5: 0.8699`, `dens_2-dens_3: 0.8942`, `dens_2-dens_4: 0.8791`, `dens_2-dens_5: 0.7437`, `dens_3-dens_4: 0.9337`, `dens_3-dens_5: 0.7514`, `dens_4-dens_5: 0.9316`.
- **Dens NORM:** `dens_1-dens_2: 0.7272`, `dens_1-dens_3: 0.8579`, `dens_1-dens_4: 0.8687`, `dens_1-dens_5: 0.8785`, `dens_2-dens_3: 0.8853`, `dens_2-dens_4: 0.8521`, `dens_2-dens_5: 0.7472`, `dens_3-dens_4: 0.9470`, `dens_3-dens_5: 0.9280`, `dens_4-dens_5: 0.9408`.

---

## (e) Behavioral Consistency

- **Go:** **125 / 125 unanimous** (125 unanimous pass, 0 unanimous fail, **0 divergent tests**).
- **Dens:** **125 / 125 unanimous** (125 unanimous pass, 0 unanimous fail, **0 divergent tests**).

Because all 10 samples passed 125/125, behavioral consistency was identical (100%) in both languages; this experiment cannot claim a behavioral consistency advantage for Dens over Go on a tightly specified task.

---

## (f) Schema Consistency (Real SQLite `PRAGMA table_info` + JSON Fields)

### SQLite Column Names Across 5 Samples

| Table | Go (all 5 identical?) | Go Variations | Dens (all 5 identical?) | Dens Variations |
|---|:---:|---|:---:|---|
| `customers` | **Yes (5/5)** | `id, name, email` | **Yes (5/5)** | `id, name, email` |
| `products` | **Yes (5/5)** | `id, sku, name, price_cents, stock` | **No (4/5)** | 4× `price_cents`; `dens_2` used `priceCents` |
| `orders` | **No (3/5 vs 2/5)** | 3× `items_json`; 2× `items` | **No (4/5)** | 4× `customer_id, items, total_cents`; `dens_2` used `customerId, totalCents` |
| `payments` | **Yes (5/5)** | `id, order_id, amount_cents, status` | **No (4/5)** | 4× `order_id, amount_cents`; `dens_2` used `orderId, amountCents` |

- **JSON response fields:** 100% identical across all 5 Go and all 5 Dens samples (verified by `hidden_tests.py`).
- **Takeaway:** `SPEC.md` specified JSON field names in `snake_case` but did not mandate SQLite column names. Go agents naturally wrote SQL `CREATE TABLE` with `snake_case` columns (only diverging on `items` vs `items_json`). Dens `STORE` derives SQLite column names directly from `T` struct field names: 4/5 Dens agents wrote `snake_case` in `T`, while `dens_2` wrote `camelCase` (`priceCents`, `customerId`, etc.) and had to serialize custom JSON maps.

---

## 5. Limits & Honest Interpretation

1. **Small sample size & single task:** `n = 5` per language on one backend specification (`Orders`), all run with the same underlying LLM family in one session (2026-12-16, Dens `v0.9.0-rc.7` + `modernc.org/sqlite v1.34.5`).
2. **Order sensitivity of `difflib.SequenceMatcher`:** Go agents split their code into 1, 3, or 4 `.go` files and ordered functions differently across samples, which penalizes `SequenceMatcher` heavily even when two handlers do the same thing (hence `go_1-go_4 = 0.0601` while `go_2-go_4 = 0.6807`). That structural freedom is genuinely lower consistency in Go, but an AST/function-aligned metric would show a smaller gap than `0.82 vs 0.46`.
3. **Behavioral tie:** Both Go and Dens hit 5/5 × 125/125, so this experiment shows **structural/code consistency** in favor of Dens, **not** a behavioral consistency win.
4. **Cold-start friction:** Dens required **3× as many build cycles** (`3.60` vs `1.20`) and larger agent transcripts (`38.1 KB` vs `28.9 KB`) because cold agents still make syntax/transpiler mistakes when learning Dens from `DENS_AI_MANUAL.md`.
5. **Spec / manual gaps revealed:**
   - `SPEC.md` left SQLite column names unspecified, exposing `camelCase` vs `snake_case` drift in `dens_2`.
   - `DENS_AI_MANUAL.md` did not show an `AuthResolver` snippet for `X-API-Key`, causing 4/5 Dens agents to skip `HTTP [auth=...]` and write a manual auth helper instead.

---

## 6. Addendum — Re-emission under `v0.9.0-rc.8` (Same 5 `.dens` Sources)

Re-emitting the exact same 5 `.dens` samples (`dens_1..5`, unchanged; written by cold agents given `DENS_AI_MANUAL.md`, averaging `3.60` build cycles vs Go's `1.20`) with `v0.9.0-rc.8` (shared `_densHandler`, on-demand `_parseForm`, `STORE` tree-shaking for `M main`):

- **Scope:** this comparison is **against Go only** (no Python samples were run in this benchmark).
- **Final Go non-blank lines:** `3,033.8` → **`2,206.2`** (**−27.3%**; range `2,110..2,260`, mean `19,079` `cl100k_base` tokens), of which **1,850.4** are actual Go code lines and **355.8** are `//line` source-map comments.
- **Pairwise similarity (`autojunk=False`, 10 pairs):**
  - RAW: **`0.7621`** (`0.5970..0.9027`) vs Go `0.4649` (`0.0601..0.6807`)
  - NORM: **`0.7622`** (`0.5970..0.9027`) vs Go `0.5325` (`0.1117..0.7038`)
  - Stripped of runtime helpers (RAW, `autojunk=False`): **`0.7066`** (`0.5040..0.8799`). *Method:* emitted Go truncated at the first runtime-helper marker (`type _densJSON struct`, `type ReqCtx struct`, or `func _httpErrStatus(`), `//` comments and `//line` directives removed, tokenized with the same regex as Section (d), then `difflib.SequenceMatcher(..., autojunk=False)`.
- **Why similarity moved slightly from `0.8175` to `0.7621`:** removing ~828 lines of repeated per-route/unused-CRUD boilerplate increases the relative weight of each agent's own handler code. Even after stripping both boilerplate and runtime helpers, Dens remains **+0.24 to +0.30** above Go.

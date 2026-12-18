# Dens Parser v2 (`internal/parser2`) — Status, Verified Results & v1.0 Roadmap

Branch: `parser-v2` (non-breaking parallel branch; `main` stays on `v0.9.0-rc.8`).
Goal: replace the regex/heuristic body transpiler with a recursive-descent + Pratt expression parser, local type inference, and **Nim-style pre-transpilation diagnostics** (catching errors on the Dens AST before `go build` ever runs).

---

## 1. What Is Already Implemented & Wired

- **Span-tracked Lexer (`lexer.go`, `diag.go`):** every token carries `(File, Line, Col, Length)` (Nim `TLineInfo`-style), supporting string/raw/rune literals, hex literals (`0xFF`), `!!`, `??`, `=>`, `->`, `:=`, `+=`, `...`, and `//`/`/* */` comments.
- **Pratt Expression Parser + Recursive-Descent Statements (`ast.go`, `parser.go`):** zero regexes. Handles:
  - Nested right-associative `??` (`a ?? b ?? "default"`).
  - First-class pipelines anywhere (`| ?(pred)`, `| @(proj)`, `| fold(init, (acc, x) => ...)`, `| first`, `| sum`, `| count`), including inside function call arguments and composite literals.
  - Dens statements: `FAIL cond [status] ["msg" | => expr]`, `R [cond =>] val`, `TX [in db] { ... }`, `expr !! e => handler`, `? cond => a | _ => b` (`MatchExpr`), `xs += v` / `xs += ...ys`.
  - Go interop inside `F` bodies: `{s:any}` map shorthand, tuple returns `(T, U)`, slice expressions (`sum[:]`, `xs[lo:hi]`), qualified & local composite literals (`url.Values{}`, `kv{...}`), inline `type ... struct { ... }`, `func(...)` types, and Go closures with Dens bodies (`FuncLitExpr`).
- **Pre-Transpilation Static Checker & Local Type Inference (`checker.go`):**
  - `E001`: `FAIL` inside a non-`?T` function.
  - `E002`: `!` error propagation inside a non-`?T` function.
  - `E003`: unknown `.field` on inferred struct `T` inside a pipeline (lists valid fields).
  - `E004`: `STORE` referencing an undeclared `T` type.
  - `E005`: `HTTP` route referencing an undeclared handler `F`.
  - `E006` / `E007` / `E008` / `E009`: invalid HTTP method, invalid `FAIL` status/message, unclosed `(`, unknown pipeline stage.
  - `E014`: `TX` in a non-`?T` function or referencing an undeclared DB variable.
  - `E015`: direct struct field typo `x.Foo` on any variable with an inferred `T` type (handles `snake_case → PascalCase`, e.g. `user_id → UserId`).
  - `E016`: **compile-time data-race guard (blocking by default; `--allow-races` downgrades to warning)** — catches HTTP handlers without `[lock]` (or explicit `sync.Mutex` `Lock()`) that mutate a module-level `VAR` (`=`, `+=`, `map[k] = ...`, `delete(...)`).
  - Annotates `AssignStmt.IsSliceAppend` (from inferred `[]T` LHS) and `PipeStage.ProjType` (from `T`'s real field type, e.g. `@(.title)` → `[]string`).
- **AST-Driven Go Expression/Statement Emitter (`emit_expr.go`):** emits `gofmt`-formatted Go directly from the typed AST without regexes.
- **CLI Integration (`cmd/dens/main.go`):**
  - `dens check <file_or_dir>` runs Nim-style pre-transpilation diagnostics directly.
  - `dens build <file_or_dir> --v2` / `dens test <file_or_dir> --v2` (or `DENS_PARSER_V2=1`) runs `parser2` checks before calling `go build`.

---

## 2. Verified Successes (All Green)

Run `go test -v ./internal/parser2/...` (~0.04 s for all 6 real examples):

| Test | Scope | Result |
|---|---|---|
| `TestNimStyleDiagnosticsPreTranspilation` | `E001`, `E002`, `E003`, `E004`, `E005` with exact `file:line:col`, source snippet, `^~~~` caret, and hint | **PASS** |
| `TestPrattNestedCoalesceAndPipelineInCallArg` | Blind-test regex killers (`a ?? b ?? "fallback"`, pipeline inside `fmt.Sprintf(...)`) | **PASS** |
| `TestRealExamplesZeroFalsePositives` | Static checker on all 6 real `examples/*` (223 functions, ~3,000+ lines of Dens) | **6/6 OK, 0 false positives** (0.02 s) |
| `TestPhase2ChecksAndASTGoEmitter` | `E014` (`TX`), `E015` (`td.Titl`), AST Go emit validated by `go/parser` + `go/format` | **PASS** |
| `TestPhase2bFoldMatchTXAndTodobackendEmit` | Typed `@(.title)` (`[]string`), `fold` lambda, `MatchExpr`, `TX in db`, full `examples/todobackend` (12/12 funcs) | **PASS** |
| `TestPhase2cEmitAllSixRealExamples` | AST Go emit + `go/parser` + `go/format` on **every function of all 6 real examples** | **223 / 223 valid Go (100%)** in 0.04 s |
| CLI smoke (`dens check examples/s3_server` + `dens build examples/todobackend --v2`) | End-to-end binary check & build | **PASS** |
| **Full Step 3 E2E (`dens build . --v2`) on all 6 real examples** | AST `parser2.EmitFuncGo` wired into `internal/codegen`, compiled with `go build` + all runtime `go test` suites PASS | **6 / 6 PASS** (`todobackend`, `order_fulfillment`, `google_login`, `petstore`, `realworld`, `s3_server`) |
| `TestDataRaceErrorE016AndAllowRacesOptOut` | Compile-time `E016` HTTP data-race guard (blocking by default, `--allow-races` opt-out, 0 false positives on 6 examples) | **PASS** |
| `TestSwitchVariadicAndNestedCompLit` | `switch`/`case`/`default`, variadic `...T`/spread, nested elided `[]T{{...}}`, `<<`/`>>`, multi-line `if`/`&&`/`\|\|` | **PASS** |

Breakdown of the **223 / 223** real functions emitted from AST and validated by `go/parser`:
- `examples/todobackend`: **12 / 12**
- `examples/petstore`: **42 / 42**
- `examples/order_fulfillment`: **21 / 21**
- `examples/google_login`: **16 / 16**
- `examples/realworld`: **42 / 42**
- `examples/s3_server`: **90 / 90**

---

## 3. Work Plan to Complete v1.0

### Step 3 — Full Codegen Integration & Remaining Macros ✅ DONE
- Connected `parser2.EmitFuncGo` into `internal/codegen.GenerateWithOptions` (reusing `STORE`, `FSM`, `T.Validate()`, `QUERY`, `_densHandler`).
- Added clean `dens emit` (strips `//line` comments by default on `parser-v2` for readable audit Go) while `dens build` keeps 1 `//line` per function (reducing `s3_server` emitted Go from 5,218 to **4,046** lines, and `petstore` from ~2,900 to **1,479** lines).
- Implemented remaining macros in `parser2`:
  - Concurrency: `par { ... }`, `retry(n) { ... }`, `timeout(ms) { ... }`, `spawn { ... }`.
  - In-memory `TX { ... }` (auto-detected when no SQL `db` is in scope).
  - Pipeline stages: `| sort(.field [asc|desc])`, `| take(n)`, `| rev`, `| uniq`, `| join(sep)`, `| last`.
  - Inline `TEST` block parsing and checking + typed `??` (string, numeric `== 0`, bool, slice/pointer/map/any `== nil`).

### Step 4 — Deeper Static Checks (Nim-Style Pre-Transpilation) ✅ DONE
- **`E017`:** validates `T(...)` field types against built-in Dens types, top-level Go `type` declarations, and declared `T`/`FSM` names.
- **`E018`:** validates `FSM` literal state names in `CanTransition<FSM>`, `Transition<FSM>`, `Next<FSM>` calls before Go.
- **`E019`:** checks argument count (`arity`) on calls to local `F` functions and generated `STORE` CRUD functions (`Save*`, `Get*`, `Delete*`, `List*`, `Count*` and `*Tx`).
- Verified **0 false positives** across all 6 real examples (223/223 functions) and a 10-file real-world application (106 functions, 45 types).

### Step 5 — Default Switch & v1.0 Release Gate (Default Active on `parser-v2` Branch ✅)
- **`parser2` is now the default compiler** for `dens build`, `dens test`, and `dens emit` on the `parser-v2` branch (`--legacy` or `DENS_PARSER_LEGACY=1` available as fallback).
- **Verified with default `parser2` (no `--v2` flag needed):**
  - `gofmt -l internal cmd` clean, `go test ./internal/parser2/... ./internal/graph/...` PASS (100% green including `TestStep3MacrosConcurrencyPipelinesAndTypedCoalesce` & `TestStep4StaticChecksE017E018E019`).
  - **6 / 6 real examples build & pass all inline `go test` suites:**
    - `examples/todobackend`: 131 → 930 lines Go — **PASS**
    - `examples/petstore`: 436 → 1,479 lines Go — **PASS**
    - `examples/order_fulfillment`: 316 → 1,835 lines Go — **PASS**
    - `examples/google_login`: 318 → 1,246 lines Go — **PASS**
    - `examples/realworld`: 366 → 1,371 lines Go — **PASS**
    - `examples/s3_server`: 1,720 → 4,046 lines Go — **PASS**
- **Canonical formatter (`dens fmt`):** added `parser2.FormatDens` + `dens fmt <file_or_dir> [--check] [--stdout]` normalizing HTTP shorthands (`G/P/U/D/H/O` → `GET/POST/PUT/DELETE/HEAD/OPTIONS`), stdlib imports (`I "fmt"` → `I fmt`), and 2-space block indentation (verified idempotent across all 6 examples; documented in `docs/manual/core.md`, `docs/HELPDEV.md`, `docs/DENS_AI_MANUAL.md`).
- **External third-party suites verified on `parser-v2` binaries (ZERO regressions):**
  - `ceph/s3-tests` on `examples/s3_server`: **272 / 272 PASS** (`157 + 80 + 2 + 33`, 0 panics).
  - Official RealWorld (Conduit) Bruno suite on `examples/realworld`: **157 / 157 PASS** (13/13 folders).
  - Schemathesis v4.36.1 (`--checks all`) on `examples/order_fulfillment`: **975 / 975 PASS**, 0 failures.
  - Schemathesis v4.36.1 (`--checks all`) on `examples/petstore`: **1,306 / 1,306 PASS**, 0 failures.
- **Local-LLM diagnostic benchmark (`benchmarks/parser_v2_diag/RESULTS.md`):** controlled 5-task repair benchmark (`temp=0.0`, max 4 cycles) after tightening the `E002` canonical hint, adding `E020` (uppercase `IF`/`FOR`/`SWITCH` guard), and extending `E018` to `FSM(...)` type conversions:
  - **`qwen2.5-coder:14b`:** `parser-v2` **4/5 PASS** vs `--legacy` **3/5 PASS** — avg cycles **1.60 vs 2.40**, output tokens **901 vs 1,444 (−37.6%)**, LLM time **98.3s vs 180.6s (−45.6%)**. Tightening `E002` resolved `T1` in 1 cycle / 118 tokens; remaining `T4` failure on 14B was a secondary Go `string(code)` `go vet` error after 14B fixed both `E018` and `E019` on cycle 1.
  - **`qwen2.5-coder:7b`:** `parser-v2` **4/5 PASS** vs `--legacy` **3/5 PASS** — avg cycles **1.60 vs 2.20**, output tokens **954 vs 1,321 (−27.8%)**, LLM time **22.7s vs 46.4s (−51.1%)**. Passed `T4` in 1 cycle / 102 tokens.
- **DB matrix compilation check:** `examples/db_matrix/postgres`, `mysql`, and `redis` all pass `dens check` and transpile cleanly with `parser-v2` (added `d`, `ts`, `dt`, `uuid`, `json` built-ins to `E017`). Live execution against Docker containers pending Docker Desktop startup.
- **Remaining before merging `parser-v2` → `main` as `v1.0.0`:**
  1. Re-run live Docker DB matrix (`Postgres 14/16`, `MySQL 9.7`, `Redis 8`) once Docker Desktop is running.
  2. Add any regression cases from GitHub Issue #1, update `README.md`, cross-compile `v1.0.0` binaries in `dist/`, and merge `parser-v2` → `main`.

---

## 4. Planned Design Idea for v1.0 / v1.1 (To Review Before Implementation)

### Quantized / Indexed Cross-Package Graph Slicing (`dens context`)
Full design proposal with pros, cons, alternatives, and open review questions: [`docs/DESIGN_QUANTIZED_CONTEXT.md`](../../docs/DESIGN_QUANTIZED_CONTEXT.md).

Prompted by community feedback on how `dens context` stops at package boundaries and avoids pulling too much of the program into an agent's context:

1. **Incremental Node Index (`.dens_index.json`):** workspace-level index keyed by `package.Symbol` with per-file SHA256 hashes (re-parses only modified `.dens` files, sub-5ms queries), storing kind, signature, estimated token count, outgoing `calls` (including across local packages), and reverse `called_by`.
2. **3-Level Detail Quantization (LOD):**
   - **Hop 0 (Target):** full body of the target symbol + directly referenced `T` / `FSM` / `STORE` definitions.
   - **Hop 1 (Direct callees, including cross-package):** **signature + static contract only** (no body); agents drill down on demand with a follow-up `dens context pkg.Sym`.
   - **Hop 2+ & external Go modules (`USE`/`I`):** pruned (import line only).
3. **Explicit Token Budget (`dens context <dir> <sym> --budget 1200`):** BFS ordered by distance degrades nodes automatically from *full body → signature → omitted (with drill-down hint)* so god-functions never blow up the agent's context.
4. **Static 1-Line Contract Cards (AST-extracted, zero LLM):** for each `F`, extract statically its signature, `?T` fallibility, touched `STORE`/`VAR` state, and emitted HTTP `FAIL` codes (~15 tokens per cross-package dependency instead of full bodies).

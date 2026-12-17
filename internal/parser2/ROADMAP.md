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

### Step 3 — Full Codegen Integration Behind `--v2` ✅ DONE (6 / 6 real examples passing `dens build . --v2`)
- Connected `parser2.EmitFuncGo` into `internal/codegen.GenerateWithOptions` behind `--v2` (reusing `STORE`, `FSM`, `T.Validate()`, `QUERY`, `_densHandler`).
- Added clean `dens emit --v2` / `--clean` (strips `//line` comments for readable audit Go) while `dens build --v2` keeps 1 `//line` per function (reducing `s3_server` emitted Go from 5,218 to **4,046** lines).
- Verified **6 / 6 real examples** (`todobackend`, `order_fulfillment`, `google_login`, `petstore`, `realworld`, `s3_server`) compile and pass all runtime `go test` checks end-to-end under `dens build . --v2`.
- Remaining macros to add before default switch:
  - Concurrency: `par { ... }`, `retry(n) { ... }`, `timeout(d) { ... }`, `spawn { ... }`.
  - In-memory module-`VAR` `TX { ... }` (snapshot/rollback without `in db`).
  - Remaining pipeline stages: `| sort(...)`, `| take(n)`, `| rev`, `| uniq`, `| join(sep)`, `| last`.
  - Inline `TEST` block parsing and checking.
  - `??` inside `VAR` initializers and non-string zero-value `??` (numeric/slice/pointer).

### Step 4 — Deeper Static Checks (Nim-Style Pre-Transpilation)
- Validate `T[...]` field types against built-in Dens types + declared `T` and `FSM` names.
- Validate `FSM` transition states and catch invalid `FSM` state literals before Go.
- Check `F` argument count on calls to local `F` and generated `STORE` functions (`Save*`, `Get*`, `List*`, `Delete*`, `Count*`, `Page*`).
- Collect and add every bug report from GitHub Issue #1 and local-LLM (27B) feedback as a dedicated regression test.

### Step 5 — Default Switch & v1.0 Release Gate
Switch `--v2` to the default transpiler **only when 100% of this acceptance battery is green**:

1. **Unit & regression suite:** `go test ./internal/...` (all 38 existing `codegen` tests + all `parser2` tests + Issue #1 regression cases) and `gofmt -l internal cmd` clean.
2. **All 6 examples build & pass inline tests:** `todobackend`, `petstore`, `order_fulfillment`, `google_login`, `realworld`, `s3_server`.
3. **External third-party suites (zero regressions):**
   - `ceph/s3-tests` on `examples/s3_server`: **272/272 pass**, 0 panics.
   - Official RealWorld (Conduit) Bruno suite: **157/157 pass**.
   - Todo-Backend official spec: **16/16 pass**.
   - Schemathesis on `examples/petstore` and `examples/order_fulfillment` (`--checks all`): **0 failures**.
   - Real DB servers: PostgreSQL 14 (`run_postgres.sh` → `OK expected 43` + `db_matrix/postgres`), MySQL 9.7 (`db_matrix/mysql`), Redis (`db_matrix/redis`).
4. **LLM / Local-Model validation (measuring the real goal):**
   - Re-run blind test on a small local model (e.g. 27B) and cold frontier agents comparing `v0.9.0-rc.8` vs `v1.0` on **build cycles and total tokens spent** (verifying that Nim-style pre-transpilation diagnostics measurably reduce retries).

# Dens Language Specification — v1 (0.9 Release Candidate)

Status: **0.9 RC, syntax frozen.** Decided by Marco Mancini (Nextmind), Gemini and Claude on 2026-12-15.
v1.0 is tagged after the regex parser is replaced by a recursive-descent parser (section 12) that passes the acceptance suite unchanged.
Freeze rule: no new syntax without (a) a measured case (tokens, errors or a bug found by a test) and (b) a test in the codegen suite.

Dens is a line-oriented language for code written by language models. It compiles (transpiles) to Go 1.22+ and produces
a single native binary or a Go package. Positioning: **code the size of Python, the speed and single binary of Go, with HTTP,
SQL, validation and state machines built into the language.**

---

## 1. Source files

- Encoding UTF-8; identifiers and operators ASCII. Non-ASCII is allowed only inside string literals and comments.
- A module is one `.dens` file or a directory of `.dens` files; all files of a directory share the module (they must declare the same `M`).
- One statement per line. Comments: `//` to end of line.
- Line continuation: a line starting with `|` continues the previous pipeline; a line ending inside an open `(`, `?(` or `@(` continues.
- Blocks use `{ ... }` with the opening brace at the end of the line and the closing brace on its own line.
- String literals: Go syntax (`"..."` with escapes, `` `raw` ``, `'r'` runes).

## 2. Grammar (EBNF)

Terminals in quotes; `NL` = end of line; `GoExpr` / `GoStmt` = a Go expression / statement (passes through unchanged).

```ebnf
Module      = { TopDecl NL } .
TopDecl     = ModuleDecl | ImportDecl | UseDecl | VarDecl | TypeDecl | FsmDecl | StoreDecl | QueryDecl
            | HttpDecl | HttpDefaults | CronDecl | FuncDecl | TestDecl | GoBlock | Comment .

ModuleDecl  = "M" ident .
ImportDecl  = "I" importPath { "," importPath } .
UseDecl     = "USE" [ "_" | ident ] string [ "as" ident ] .
VarDecl     = "VAR" ident ":" Type [ "=" GoExpr [ "??" GoExpr ] ] .
TypeDecl    = "T" Ident "(" Field { "," Field } ")" [ "err=" string ] .
Field       = ident ":" Type [ Constraint ] .
Constraint  = "[" ( cmpOp number | number ".." number | "len" cmpOp number | "nonempty" | "email" | word { "|" word } ) "]" .
FsmDecl     = "FSM" Ident "(" Edge { "," Edge } ")" [ "err=" string ] .
Edge        = State [ "->" State { "|" State } ] .
StoreDecl   = "STORE" Ident "in" ident [ "as" string ] [ "dialect=" ( "sqlite" | "postgres" ) ] .
QueryDecl   = "QUERY" ident "(" [ Params ] ")" "->" ( "[]" Ident | Ident | Type ) "in" ident [ "dialect=" ( "sqlite" | "postgres" ) ] string .
HttpDecl    = "HTTP" Method path ident { RouteOpt } .
HttpDefaults= "HTTP" "*" RouteOpt { RouteOpt } .
Method      = "GET" | "POST" | "PUT" | "PATCH" | "DELETE" | "G" | "P" | "U" | "D" .
RouteOpt    = "[" ( "auth=" ( "*" | Role { "," Role } ) | "audit=" word | "status=" int | "lock" | "as" mime ) "]" .
CronDecl    = "CRON" string ident .
FuncDecl    = [ "memo(" duration ")" ] "F" ident "(" [ Params ] ")" [ "->" RetType ] [ "[" effects "]" ] "{" NL
              { Stmt NL } "}" .
Params      = Param { "," Param } .   Param = ident ":" Type .
RetType     = "?" [ Type ] | Type | "(" Type { "," Type } ")" .
TestDecl    = "TEST" ident "{" NL { TestStmt NL } "}" .
GoBlock     = "GO" "{" NL { GoStmt NL } "}" .

Type        = "s" | "i" | "i64" | "f" | "b" | "m" | "money" | "d" | "ts" | "any" | Ident | QualIdent
            | "[]" Type | "*" Type | "{" Type ":" Type "}" | "map[" Type "]" Type | "func(" [ Types ] ")" [ Type ] .

Stmt        = Return | Fail | CondReturn | GuardReturn | GuardAssign | Assign | Append | Loop | TxBlock | MemTx
            | ParReturn | Batch | Spawn | With | GoStmt .
Return      = "R" Expr .
CondReturn  = "R" GoExpr "=>" Expr [ "," GoExpr ] .
GuardReturn = "R" "?" Branch { "|" Branch } .
GuardAssign = Lhs ( ":=" | "=" ) "?" Branch { "|" Branch } .          (* ":=" requires a final "_ => v" branch *)
Branch      = ( GoExpr | "_" ) "=>" GoExpr .                          (* a branch value is never a pipeline *)
Fail        = "FAIL" GoExpr ( string | "=>" GoExpr | status string | status "=>" GoExpr ) .
status      = digit4xx5xx .                                            (* 400..599 *)
Assign      = Lhs { "," Lhs } ( ":=" | "=" ) Rhs .
Rhs         = Pipeline | Call "!" | Call "??" GoExpr | GoExpr "??" GoExpr | Call "!!" ident "=>" Action
            | "retry(" int "," duration ")" [ "timeout(" duration ")" ] Call "!" | GoExpr .
Append      = Lhs "+=" ( GoExpr | "..." GoExpr ) .
Loop        = "loop(" GoSimpleStmt "," GoExpr ")->" GoSimpleStmt "{" .
TxBlock     = "TX" "in" ident "{" .        MemTx = "TX" "{" .
ParReturn   = "R" "par(" GoExpr ")" GoExpr "|" { Resil } ident [ "!" ] .
Batch       = "batch(" int ")" GoExpr "|" ident [ "!" ] .
Spawn       = "spawn" ( "{" | Call ) .
With        = "WITH" ident "=" Call "!" "{" .

Expr        = Pipeline | GoExpr .
Pipeline    = Source { "|" Stage } [ "|" Terminal ] .
Stage       = "?(" ItemExpr ")" | "@(" ItemExpr ")" | "@(" "?" ItemBranch { "|" ItemBranch } ")" .
Terminal    = "count" | "first" | "collect" | "sum" [ "(" ( "i" | "i64" | "f" | "m" ) ")" ] | "fold(" GoExpr "," ident ")" [ "!" ] .
ItemExpr    = GoExpr in which ".field" is the field of the current item and a bare "." is the item itself .

TestStmt    = GoExpr "==" GoExpr | Call "!ok" | Call "!err" | GoStmt .
```

## 3. Types

| Dens | Go | Notes |
|---|---|---|
| `s` `i` `i64` `f` `b` | `string` `int` `int64` `float64` `bool` | |
| `m`, `money` | `int64` | exact cents |
| `d`, `ts` | `string` | date / RFC3339 timestamp |
| `any` | `any` | zero value `nil` |
| `[]T` `*T` `{K:V}` `map[K]V` | slice, pointer, map | |
| `?T` (return only) | `(T, error)` | `?` alone = `error` |
| `(T1,T2)` (return only) | two results | |

Field names are written camelCase in `.dens` and generated PascalCase in Go (`createdAt` → `CreatedAt`, JSON tag `createdAt`).
Inside pipeline stages `.field` uses the Dens (camelCase) name; outside, Go field access uses PascalCase.

## 4. Declarations

- **`M pkg`** — Go package. `M main` + `F main()` builds an executable (`M main` with HTTP routes and no `F main()` is a build error); any other name builds a package. There are no methods: functions take the value as a parameter.
- **`I`** — extra imports. Common stdlib packages are imported automatically when used and pruned when unused:
  `fmt strings strconv errors time math os sort slices maps cmp regexp sync context json http io log url hex base64 sha256 hmac filepath exec atomic rand utf8 unicode bytes csv flag runtime sql`.
- **`USE`** — external Go module (`go mod tidy` at build).
- **`VAR`** — package variable. Initializer may use `??` (section 5.6).
- **`T`** — struct + JSON tags + `Validate() error` (checks constraints in field order; first failure wins).
  Constraint messages (`<f>` = Dens field name; with `err="CODE"` prefixed by `"CODE: "`):
  `[>N]` `<f> must be > N` (likewise `>=`, `<`, `<=`); `[A..B]` `<f> out of range [A..B]: <v>`; `[len>N]` `<f> length must be > N`;
  `[nonempty]` `<f> cannot be empty` (after trim); `[email]` `invalid email for <f>: "<v>"`; `[A|B]` `invalid <f>: "<v>"`; FSM field `invalid <f> value: "<v>"`.
- **`FSM`** — string type; each state is a constant equal to its name; `Valid() bool`; `CanTransition(to) error` with message
  `invalid <Fsm> transition: <from> -> <to>` (prefixed by `CODE: `). A state without `->` is terminal. State names unique per module.
- **`STORE T in db`** — `T` must have `id:i`. Generates `Init<T>Table`, `Save<T>` (insert when `Id == 0`, else update), `Get<T>`, `List<T>(where, args...)`,
  `Page<T>(where, limit, offset, args...)` (items, total), `Count<T>`, `Delete<T>`, `Save<T>Tx`, `Delete<T>Tx`. Slice/map fields are JSON text, bool 0/1, FSM text.
- **`QUERY name(params)->R in db [dialect=sqlite|postgres] "SQL"`** — typed query. `:param` binds by name (repeatable; ignored inside SQL string literals) as `?` (SQLite/MySQL default) or `$1, $2, ...` (`dialect=postgres`, also inherited from a `STORE ... in db dialect=postgres`). Any Go `database/sql` driver can be imported with `USE _ "<driver>"` (`dens build` runs `go mod tidy` automatically).
  `->[]T` all rows, `->T` first row (`sql.ErrNoRows` if none), `->i|s|f|b|i64` one value. Columns fill `T`'s fields in order.
- **`HTTP`** — route on Go 1.22 `ServeMux`; `:x` path params become `{x}`. Generates `RegisterRoutes(mux)`. Options:
  `[auth=*|roles]` (`*` = any valid token, any role; roles → 403 when not matched; missing/invalid token → 401), `[status=N]` (`204` = no body), `[lock]` (one shared RW lock: GET read, others write), `[audit=ACTION]`, `[as mime]` (string/`[]byte`/`io.Reader` written as is), `[stream]` (request body left unread in `ctx.BodyReader`), `[sse]` (Server-Sent Events: `ctx.SSE` is a non-nil `*SSE` with `Send(event, data)`/`Comment(text)` — each call flushes immediately — and `Started() bool`/`Done() <-chan struct{}`; the handler's own return value is ignored once `Started()` is true, since the status is already committed; on any other route `ctx.SSE` is `nil` and its methods are safe no-ops that return an error).
  Methods: `GET POST PUT PATCH DELETE OPTIONS HEAD`; a last path segment `/:key...` matches the rest of the path (`ctx.Params["key"]`).
  `HTTP * [opts]` applies options to every route of the module (additive).
  Handlers: `()`, `(ctx:ReqCtx)`, `(body:T)`, `(ctx:ReqCtx, body:T)` returning `R` or `?R`; the result is JSON (or text with `as`).
- **`CRON`** — `"every 1m"` or a 5-field cron expression; `StartCrons(ctx)`.
- **`F`** — function. `memo(d)` caches results for `d`.
- **`TEST`** — inline Go test; see section 9.
- **`GO { }`** — verbatim Go.

## 5. Statements

| # | Form | Semantics |
|---|---|---|
| 5.1 | `R e` | return `e`; in `->?T` adds `, nil`; `R a, b` returns both; `R f(...)` where `f` is a Dens `->?T` returns f's two results |
| 5.2 | `FAIL c "CODE: msg"` · `FAIL c => e` · `FAIL c 404 "f: msg"` · `FAIL c 422 => e` | if `c`: return zero values and `errors.New(msg)` / `errors.New(e)` / `HTTPErr(code, msg)`; `e` that already builds an error (`HTTPErr(`, `errors.New(`, `fmt.Errorf(`) is returned as is. Only in `->?` / `->?T` functions |
| 5.3 | `R c => v` (`, err`) | early return |
| 5.4 | `R ? c1 => v1 \| ... \| _ => d` · `x := ? ...` · `x = ? c => v` | first true branch wins; `:=` requires `_ => d` (it fixes the type); `=` without default leaves `x` unchanged |
| 5.5 | `x := f()!` · `a, b := f()!` · `f()!` | propagate the error (inside `TX` the error also rolls back); `f()!` on a `->?T` F discards the value |
| 5.6 | `x := e ?? d` (also inside call arguments: `f(e ?? d)`) | if `e` is a call returning `(T, error)` (Dens `->?T`, known Go calls such as `strconv.Atoi`, method calls): `d` on error. If `e` is a single value (variable, `m[k]`, field, `os.Getenv(...)`, `strings.*`, `J.*`): `d` when `e` is the zero value |
| 5.7 | `x := f() !! e => action` | on error bind `e` and run `action` (`return ...`, `R ...`, `continue`, a block, or a value) |
| 5.8 | `xs += v` · `xs += ...ys` | append when `xs` is a known slice (or `v` is a composite literal); otherwise Go `+=` |
| 5.9 | `loop(init, cond)->post {` | `for init; cond; post {` (no spaces in `post`) |
| 5.10 | `TX in db { }` | SQL transaction `tx`; commit at the end, rollback on any error exit |
| 5.11 | `TX { }` | in-memory transaction: snapshot of all module `VAR`s, restored on any error exit (O(state); no lock) |
| 5.12 | `R par(N) xs \| [retry(k,d)] [timeout(d)] fn[!]` | worker pool, input order preserved, `N < 1` → 1 |
| 5.13 | `x := retry(k,d) timeout(d) f(a)!` | retry with backoff, context timeout (`f` receives the context first) |
| 5.14 | `batch(n) xs \| fn[!]` · `spawn { }` · `WITH f = open(p)! { }` | chunks · goroutine · `defer f.Close()` |

`R` / `FAIL` inside a Go function literal (`func(...) T {`) return from the literal, using its result types.

## 6. Pipelines

`Source | stage | ... | terminal`, evaluated left to right over the elements of `Source` (a slice).
- `?(cond)` keeps elements; `@(expr)` maps; `@(? c => v | _ => d)` maps by cases.
- `.field` is the current element's field, a bare `.` is the element.
- Terminals: `count` (int), `first` (element or zero value), `collect` / none (slice), `sum` (float64 by default; `sum(i|i64|f|m)` or the mapped type),
  `fold(init, fn)` (`fn(acc, x) -> acc`; `fold(...)!` when `fn` returns `(acc, error)`).
- Result element type of `@(e)`: a composite literal `T{...}` → `T`; a call to a Dens F → its return type; otherwise inferred from literals and fields.
- **Pipelines are expressions**: in a `FAIL` / `R` / assignment condition (`FAIL xs | ?(...) | count > 0 ...`), as call arguments
  (`len(xs | ?(.ok))`), in parentheses (`(xs | count) > 0`), and as values of composite literals (`map[string]any{"items": xs | @(v(.))}`).
  Inside `&&` / `||` they must be parenthesized. They are evaluated before the statement that contains them.
- **Not allowed**: a pipeline as the value of a guard branch (`x := ? c => xs | ...`), because it would be evaluated even when `c` is false.
- `xs = xs | ...` is safe (the result is computed into a temporary first).

## 7. Built-ins (no imports)

- `J`: `obj(k, v, ...)`, `arr(...)`, `encode(v)`, `path(raw, "a.0.b")`, `str(raw, p [, default])` (default when the key is absent), `strs(raw, p [, default])` (never nil),
  `int`, `float`, `bool`, `has` (non-null), `present` (key exists, even null), `sub(raw, p)` (sub-document as JSON text). Parsed documents are cached.
- `AUTH`: `setSecret`, `setSchemes`, `sign(uid string, role, tenant, secret)` (never expires — kept for compatibility), `signTTL(uid, role, tenant string, ttlSeconds int, secret string)` (adds an `exp` claim when `ttlSeconds > 0`), `verify(token, secret) (ReqCtx, error)` (rejects with `token expired` once `exp` has passed; tokens without `exp` — i.e. made by `sign` or `signTTL` with `ttlSeconds<=0` — never expire).
  Hooks: `AuthResolver`, `AuthCheck func(ReqCtx) error`, `HTTPErrorBody func(status int, msg string) any`, `AuditHook`.
- `ReqCtx{UserId, Role, TenantId, Method, Path, RawQuery, Body string; BodyReader io.Reader; SSE *SSE; Params, Query, Headers, Out map[string]string; QueryAll map[string][]string}` (`Headers["Host"]` is the request host; `Out` holds response headers, `Out[":status"]` overrides the status code; `SSE` is set only on `[sse]` routes); `HTTPErr(status, msg) error`.
- `NET` (HTTP client), `SH` (processes), `MONEY` (cents).

## 8. Style rule (v1, "variant B") and the strict linter

- Exits and single assignments MUST use the Dens form. The strict linter (`dens_strict`) reports:
  `if c { return ..., err }` → `FAIL`; `if c { return v }` → `R c => v`; `if c { x = v }` → `x = ? c => v`; `x = append(x, v)` → `x += v`.
- Plain `if` / `else` / `for` are allowed inside algorithm bodies. `switch` is allowed but discouraged.
- Measured basis (blind test, 3+3 independent agents, `benchmarks/blind/BLIND_TEST.md`): variant B code −8% tokens versus "never `if`", −6% versus Python, −47% versus Go.

## 9. Tests

`TEST name { }` becomes `func TestName(t *testing.T)`. A line `a == b` asserts equality (message shows both values);
`call()!ok` / `call()!err` assert a nil / non-nil error; other lines are Go. The variable name `t` is reserved.
`dens build` runs the tests before building; `dens test` only tests.

## 10. Code generation contract

- Output: one Go file per module plus `go.mod`; `//line file.dens:N` directives map compiler errors to Dens lines.
- Generated identifiers starting with `_` (`_it`, `_err`, `_pipeN`, `_pselfN`, `_densOr`, `_densFirst`, ...) are reserved.
- Errors are plain Go `error` values; HTTP errors carry a status (`HTTPErr`).
- Runtime helpers (`J`, `AUTH`, `NET`, ...) are emitted only when used.

## 11. Outside v1

Not part of v1 (no plans unless a measured case appears): pipelines as guard values; multi-line `QUERY`; generics in `F` signatures;
user-defined operators; a second backend other than Go; implicit `if`-less rewriting of algorithm bodies.

## 12. Road to 1.0: the parser

1. **0.9 RC (now):** this document frozen; current regex-based transpiler.
2. **Parser:** hand-written recursive-descent parser in pure Go (no tree-sitter, no CGO) producing an AST with positions; `//line` from AST positions;
   Go fragments kept as balanced token ranges. Local type inference per `F` (slices for `+=`, element types for pipelines, single-value vs `(T, error)` for `??`).
   Replaces these heuristics: `hoistPipelines`, `fallbackOnError` (+ its two lists of Go functions), `reFailStatus`, bare `.` detection,
   the closure stack, `isSliceAppendLine`, `inferMapType`.
3. **Acceptance suite** (must pass unchanged): 38 codegen tests, 32 legacy solutions, 14 Dens RealWorld implementations (Claude's in-memory and SQLite +
   12 blind agents) against the official RealWorld suite 157/157, the eval harness and bench arena apps, H01–H07 hidden tests.
4. **1.0:** tag; dataset v0.8 regenerated against 1.0; fine-tuning criterion: pass@1 ≥ base model with manual on H01–H06 **and** on hold-out H07, with fewer total tokens.

## 13. Changes since 0.7

0.8: HTTP `[status]`, `[lock]`, `HTTP *`, `HTTPErrorBody`, `AuthCheck`, `Token` scheme, `ReqCtx.Body`; `FAIL c 4xx`; railway on several values;
closures; bare `.`; pipelines as expressions; `??` on single values; `J.sub/present/strs/str default`; `STORE` JSON columns; `QUERY`; `->map[K]V`;
`| first` as element; `xs = xs | ...`; `HTTP PATCH`; composite-literal element types. Style rule changed to variant B. Manual split into core + modules
(`docs/manual/`). Hold-out task H07.
0.9.1 (final blind test): `x.Field += v` appends to a slice field; `??` inside nested calls; a pipeline inside a `?()`/`@()` stage is a
clear error (use a helper `F`); built-in calls (`J.obj`, `fmt.Sprintf`, …) as map-stage values have a known element type;
`xs += v` inside a one-line `if`/`for` block.
0.9.2–0.9.8 (additive, found writing `examples/`; no existing syntax changed): `ctx.Out` response headers, `ctx.QueryAll`, `ctx.Headers["Host"]`,
`ctx.Method/Path/RawQuery`, `HTTP OPTIONS` and `HEAD`, `[stream]` + `ctx.BodyReader`, `/:key...` wildcard, `[as mime]` in brackets and raw `[]byte`/`io.Reader`
responses, optional default for `J.int/float/bool`, `HTTPErrorBodyCtx(ctx,status,msg)` hook, `ctx.Form`/`ctx.FormAll` (urlencoded + multipart text fields), `X.*` XML helpers, `STORE dialect=mysql`, NULL-tolerant `QUERY` scanning, Postgres `?`→`$n` in `List/Count/Page` WHERE, `STORE` quotes reserved SQL column names, explicit `I` imports win over auto-imports and are usable in `TEST`,
`dens build .`.
0.9.9 (additive, found porting a real Quarkus app to Dens; no existing syntax changed): `[sse]` route modifier for native Server-Sent Events
(`ctx.SSE.Send`/`Comment`/`Started`/`Done`, nil-safe on every other route); `AUTH.signTTL(uid,role,tenant,ttlSeconds,secret)` and an `exp` check in
`AUTH.verify` so access tokens can actually expire (plain `AUTH.sign` keeps never expiring, so no existing program's behavior changes).

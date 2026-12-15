# DENS v0.3 — AI-NATIVE LANGUAGE SPEC (LLM REFERENCE)

Emit valid, self-contained `.dens` (ASCII only; compiles single file OR multi-file directory via `dens build <file|dir>`).

## 1. FILE HEADER & DECLARATIONS
```text
M <pkg>                                    // package name (e.g. `M demo`; use `M main` ONLY if you define `F main()`)
I pkg1,pkg2                                // Go stdlib imports (comma-separated, no quotes)
USE "github.com/..."                       // external Go module import (auto `go mod tidy`; optional: `USE "pkg" as alias`)
USE _ "modernc.org/sqlite"                 // side-effect import
VAR name:type[=initExpr]                   // package-level variable (e.g. VAR db:*sql.DB)
```

## 2. TYPES, FSM & ENTERPRISE SQL STORE
Primitive types: `s`(string) `i`(int) `i64`(int64) `m`|`money`(exact cents `int64`) `f`(float64) `b`(bool) `d`(date `string`) `ts`(RFC3339 `string`) `[]T` `{K:V}` `*T`.
Error return: prefix `?` -> `->?T` means `(T, error)`; `->?` means `error`.

```text
FSM InvoiceSt(InvDraft->InvIssued|InvVoid,InvIssued->InvPaid|InvVoid) err="CONFLICT"   // err=... is optional
// Generates string enum (each state is a Go const whose value is its own name, e.g. InvDraft == "InvDraft")
// + Valid() bool + CanTransition(to) error. State names MUST be unique in module. A state with no "->" is terminal.
// CanTransition error text: "invalid InvoiceSt transition: <from> -> <to>"; with err="CONFLICT": "CONFLICT: invalid ...".

T Invoice(id:i,tenantId:s[nonempty],email:s[email],total:money,st:InvoiceSt,createdAt:ts) err="VALIDATION"   // err=... is optional
// Generates PascalCase Go struct + json tags + Validate() error (checks fields in order, returns the FIRST failure).
// With err="CODE" every Validate() message starts with "CODE: " (e.g. "VALIDATION: invalid email for email: \"x\"").
```
Exact constraint semantics (message shown without err= prefix; <f> = field name as written in .dens):
| Constraint | Passes when | Error text |
|---|---|---|
| `[>N]` `[>=N]` `[<N]` `[<=N]` | numeric comparison | `<f> must be > N` (etc.) |
| `[A..B]` | A <= v <= B (inclusive) | `<f> out of range [A..B]: <v>` |
| `[len>N]` `[len>=N]` | byte length | `<f> length must be > N` |
| `[nonempty]` | strings.TrimSpace(v) != "" | `<f> cannot be empty` |
| `[email]` | exactly one `@`, non-empty part before it, a `.` inside the domain that is not its first/last char, no whitespace | `invalid email for <f>: "<v>"` |
| `[A\|B\|C]` | v is one of the listed strings | `invalid <f>: "<v>"` |
| field of FSM type | `v.Valid()` | `invalid <f> value: "<v>"` |
```text

STORE Invoice in dbVar [as "invoices"] [dialect=sqlite|postgres]
// Auto-generates CRUD + Auto-Migration (CREATE TABLE + idempotent ALTER TABLE ADD COLUMN) + TX + Pagination:
//   InitInvoiceTable() error
//   SaveInvoice(v Invoice) (Invoice, error)           // INSERT if Id==0 (sets Id), UPDATE if Id>0
//   SaveInvoiceTx(tx *sql.Tx, v Invoice) (Invoice, error)
//   GetInvoice(id int) (Invoice, error)
//   ListInvoice(whereSQL string, args ...any) ([]Invoice, error)
//   PageInvoice(whereSQL string, limit, offset int, args ...any) ([]Invoice, int, error)
//   DeleteInvoice(id int) error / DeleteInvoiceTx(tx *sql.Tx, id int) error
//   CountInvoice(whereSQL string, args ...any) (int, error)
// Slice/map fields ([]s, {s:i}) are stored as JSON text. Page/List accept "where ORDER BY ..." clauses.

QUERY rows(viewer:i,tag:s,limit:i)->[]Row in dbVar "SELECT a.id, u.name, EXISTS(...), (SELECT COUNT(*) ...) FROM a JOIN u ... WHERE (:tag = '' OR a.tag = :tag) LIMIT :limit"
// Typed SQL (joins, aggregates; avoids N+1): `:name` binds a parameter (repeat freely), columns fill Row's fields in order.
// ->[]Row (all rows) | ->Row (first row, error if none) | ->i / ->s / ->f (single value, e.g. COUNT(*)).
```

## 3. FUNCTIONS & SUPER-OPERATORS
```text
[memo(5m)] F name(p1:t1,p2:t2)[->retType][effects]{
  <body>
}
```
Inside `F`, both `=` and `:=` work with `!`, `??`, `!!`, `|`; reassigning declared vars/fields uses `=`.
**Style rule: write as little plain Go as possible.** Valid Go statements do pass through, but use them ONLY for algorithm bodies (loops, arithmetic, string scanning). Everything else has a Dens construct: errors `FAIL`/`!`/`??`/`!!`, early return `R cond => v`, choices `R ? ...`, lists `|` pipelines, states `FSM`, validation `T[...]`, concurrency `par`. Use the Dens form for every exit and assignment: error exit `FAIL cond "CODE: msg"` (never `if c { return ..., err }`), value exit `R cond => v` (never `if c { return v }`), conditional assignment `x = ? cond => v` (never `if c { x = v }`), choice `x := ? c=>v | _=>d`. Plain `if`/`else` IS allowed inside algorithm bodies (loops, string scanning, branching logic that is not an early exit or a single assignment); avoid `switch` unless it is clearly shorter. Loops: `for` and `loop(i:=0,i<n)->i++ {` (no spaces in `next`) are both fine; when the loop only transforms or filters a list, use a pipeline `|`; to carry state from step to step, use `| fold(...)`. Use PascalCase for struct fields in Go (`u.Email`), `.camelCase` inside pipeline `?(...)`/`@(...)`.

| Construct | Syntax | Semantics |
|---|---|---|
| Return | `R expr` | Returns `expr` (adds `, nil` if `->?T`; if `expr` has 2 comma-separated values `v, err`, emits `return v, err`; `R f(...)` with a Dens F that also returns `?T` forwards both values) |
| Early Fail | `FAIL cond "CODE: msg"` · `FAIL cond => expr` · `FAIL cond 404 "field: msg"` | Inside `->?`/`->?T`: if `cond` is true, returns `(zero, errors.New(msg))` (auto-infers zero value; use `=>` for dynamic `fmt.Sprintf`; `=> HTTPErr(...)`/`errors.New(...)` is returned as-is). A 4xx/5xx code before the message = `HTTPErr(code, msg)` |
| Cond Return | `R cond => val` · `R cond => val, err` | Single-line early return: if `cond` is true, returns `val` (auto `, nil` on `->?T` when single value) |
| Flat Guard | `R ? c1=>v1 \| c2=>v2 \| _=>def` | Switch-case return (`&&`/`\|\|` ok; ALWAYS end with `_=>def`) |
| Guard Assign | `x := ? c1=>v1 \| _=>def` · `x = ? c1=>v1 \| c2=>v2` | `:=` declares x from the `_` value (REQUIRED; it also fixes the type: write `0.0` for floats); `=` updates an existing var, field or element (`inv.St = ? …`, `m[k] = ? …`), `_` optional |
| Pipeline | `[v = \| R] xs \| ?(.st==Paid) \| @(.amt*0.9) \| sum\|count\|first\|collect` | Token-aware `.field`; a bare `.` is the whole item (`?(keep(.))`, `@(view(., uid))`; the result type comes from the called F); a pipeline is also an expression: `FAIL users \| ?(.name == n) \| count > 0 409 "name: taken"`, `len(xs \| ?(.ok))`, `J.obj("items", xs \| @(view(.)))`, `(xs \| count) > 0`; multi-`@(...)` ok; sum type: from the field / `int64(...)` cast, or force with `sum(i)` `sum(f)` `sum(i64)` `sum(m)` (default float64) |
| Per-item guard | `xs \| @(? .cur=="EUR"=>.amt*0.9 \| .cur=="USD"=>.amt*0.8 \| _=>0.0) \| sum(f)` | Picks a value per element (same syntax as the flat guard). `_=>def` optional when the result type is known (`sum(...)`, `collect` into a typed return); otherwise required (its value sets the type) |
| Filtered list | `ok := xs \| ?(.paid)` | A pipeline with no terminal = `collect` (returns the filtered/mapped slice) |
| Multi-line pipeline | `R xs` / `  \| ?(...)` / `  \| @(...)` / `  \| sum` | A line starting with `\|`, or an open `@(`/`?(`, continues the previous line |
| Sequential Fold | `[v := \| R] xs \| fold(init, fn)[!]` | Reduces `xs` carrying state via `fn(acc:A, x:T)->A` (or `->?A` with `!` to propagate errors; optional `?()`/`@()` stages before `\| fold(...)`) |
| Slice Append | `xs += v` · `xs += ...ys` | When `xs` is a slice `[]T` (or `v` is `T{...}` / `...ys`), expands to `xs = append(xs, v)` / `append(xs, ys...)`. Numbers/strings keep normal `+=` |
| Railway | `x = fn()!` / `a, b := fn()!` / `fn()!` / `R fn()!` | Propagates error to enclosing `->?T` function (or rolls back `TX`); `fn()!` on a `->?T` F discards the value. Inside a `func(...) T {` literal, `R`/`FAIL` return from the literal |
| Fallback | `x = fn() ?? def` / `R fn() ?? def` | Call returning `(T, error)` (Dens `->?T`, `strconv.Atoi`, `db.Query`...): `def` on error. Single value (`os.Getenv(...)`, `m[k]`, `J.str`, a variable): `def` when it is empty/zero |
| Inline Catch | `x = fn() !! e => action` | On error runs `action` (`return ...`, `R ...`, `continue`, `{...}`, or fallback value) |
| ACID SQL / Mem TX | `TX in dbVar { ... }` · `TX { ... }` | `TX in dbVar`: SQL `*sql.Tx` auto-rollback/commit. `TX { ... }` (no `in`): snapshots all module `VAR`s (slices, maps, structs) and restores them on any `!`/`FAIL`/`return err` (O(state size), no concurrency lock) |
| Worker Pool | `R par(N) sliceVar \| [retry(k,d)] [timeout(d)] fn[!]` | N = literal or variable (N<1 -> 1). Results keep input order. `fn!` if fn returns `(U,error)` (enclosing F must be `->?[]U`); plain `fn` if it returns `U` (enclosing F `->[]U`). `timeout` needs `fn(ctx:context.Context,x:T)` |
| Resilient Call | `x = retry(3,10ms) timeout(1s) fn(a)!` | Backoff retry + context timeout (injects `_ctx` as 1st arg if `timeout`) |
| Safe Resource | `WITH f = open(p)! { ... }` | Railway open + guaranteed `defer f.Close()` |
| Batch / Loop | `batch(50) xs \| fn[!]` · `loop(k:=0,k<n)->k++ {` | Chunked slice / `for` loop (no spaces in `next`) |
| Goroutine / Go | `spawn { ... }` · `spawn fn(a)` · `GO { ... }` | Async goroutine / verbatim Go escape hatch |

## 4. ENTERPRISE HTTP ROUTES, AUTH, AUDIT & CRON
```text
HTTP <G|P|U|D> /api/invoices/:id handlerFn [as <mime>] [auth=Admin,Accountant|*] [audit=ACTION_NAME] [status=201] [lock]
HTTP * [lock]                    // options applied to every route of the module
CRON "every 1m" sweepFn          // or 5-field cron: CRON "0 2 * * *" nightlyFn -> StartCrons(ctx)
```
Generates `RegisterRoutes(mux *http.ServeMux)` (Go 1.22+ method+path routing, same path with different methods ok, `:id` -> `{id}`):
- Handler signatures: `()`, `(ctx:ReqCtx)`, `(param:s|T)`, `(ctx:ReqCtx, param:s|T)` returning `R` or `?R`.
- `ReqCtx{UserId, Role, TenantId, Params, Query, Headers, Body}` populated automatically (`Body` = raw request body, read it with `J.*`).
- `[auth=...]`: validates `Authorization: Bearer <token>` or `Token <token>` via `AuthResolver` (`401`/`403` automatic); `*` = any authenticated role. Optional `AuthCheck = fn` (in `F init()`) runs after a valid token.
- `[status=201]` success code (`[status=204]` = no body); `[lock]` = routes share a RW lock (GET read, others write) for module `VAR`s.
- Error body: `{"error": msg}` by default; override with `HTTPErrorBody = fn` (`fn(status:i,msg:s)->any`) in `F init()`.
- `[audit=ACTION]`: calls `AuditHook(ctx, action, method, path, status, errMsg)` on every call.
- Typed HTTP errors: `return zero, HTTPErr(404, "not found")` (or `403`, `409`, `422`).
- Frontend SDK & OpenAPI (0 AI tokens): `dens sdk <file|dir> --ts api.ts --openapi openapi.json`.

## 5. ON-DEMAND BUILT-INS (ZERO IMPORTS NEEDED)
- **JSON (`J`)**: `J.obj("k",v,...)` | `J.arr(v,...)` | `J.encode(v)` | `J.str(raw,"a.0.b"[,def])` (def returned when the key is ABSENT: `u.Bio = J.str(in,"bio",u.Bio)`) | `J.strs(raw,path[,def])` | `J.sub(raw,"user")` (sub-object as JSON text) | `J.present` (key exists, even null) | `J.has` (non-null) | `J.int` | `J.float` | `J.bool`. Parsed documents are cached, repeated calls are cheap
- **HTTP Client (`NET`)**: `NET.hdr("K","V",...)` | `NET.post(url,body,hdrs,timeoutSec)` | `NET.get(url,hdrs,timeoutSec)` -> `(NetResp{Status,Body,LatencyMs}, error)`
- **Shell (`SH`)**: `SH.has("bin")` | `SH.run(dir,timeoutSec,"cmd","a1",...)` -> `ShOut{Ok,Out,TimedOut,LatencyMs}`
- **Money (`MONEY`)**: `MONEY.fromFloat(100.50)`->`10050` | `MONEY.toFloat(c)` | `MONEY.pct(10050,22)`->`2211` | `MONEY.format(12261)`->`"122.61"`
- **Auth (`AUTH`)**: `AUTH.setSecret(s)` | `AUTH.sign(uid,role,tenant,secret)`->token | `AUTH.verify(tok,secret)`->`(ReqCtx,error)`

## 6. INLINE TESTS & HARD RULES
```text
TEST suiteName{
  expr == expected     // auto-assert (`if`/`for` lines pass through as Go)
  call()!ok            // assert err == nil (ONLY for functions returning `error`: `->?`, `.Validate()`, `.CanTransition()`)
  call()!err           // assert err != nil (ONLY for functions returning `error`)
}
```
Rules: (0) Dens operators (`!`, `??`, `!!`, `? =>`, `|`) must start their own line: inside a one-line `for ... { x()! }` they are NOT expanded, so put the body on its own lines. (1) ASCII only outside strings. (2) Go struct fields = PascalCase (`u.Email`); pipeline = `.camelCase`. (3) Common Go stdlib imports (`fmt`,`strings`,`errors`,`strconv`,`time`,`math`,`context`,`sync`,`os`,`slices`,`maps`,`sort`,`regexp`,etc.) are **auto-imported and auto-pruned** (no unused-import errors!). (4) Unique FSM state names per module. (5) Compiler errors point to exact `<file>.dens:<line>` via `//line`.


## 7. WORKED EXAMPLES (macros fitting an exact contract)
Contract: errors must start with "VALIDATION: " / "CONFLICT: "; statuses DRAFT, ISSUED, PAID, VOID.
```text
M eval
FSM St(DRAFT->ISSUED|VOID,ISSUED->PAID|VOID) err="CONFLICT"
T Line(sku:s[nonempty],qty:i[1..10000],unitCents:i64[1..10000000]) err="VALIDATION"
T Contact(email:s[email],vatPct:i[0..30]) err="VALIDATION"
F total(email:s,vatPct:i,lines:[]Line)->?i64{
Contact{Email: email, VatPct: vatPct}.Validate()!
for _, l := range lines {
l.Validate()!
}
sub := lines | @(int64(.qty)*.unitCents) | sum
R sub + (sub*int64(vatPct)+50)/100
}
F advance(cur:St,to:St)->?St{
cur.CanTransition(to)!
R to
}
```
Tiered value with guard assignments (no nested if/else):
```text
F rate(tier:s,amount:f,vip:b)->f{
r := ? tier=="GOLD"=>0.20 | tier=="SILVER"=>0.10 | _=>0.0
r = ? amount>=1000=>r+0.05 | amount>=500=>r+0.02
r = ? vip=>r+0.05
R ? r>0.35=>0.35 | _=>r
}
```
Per-item values and two results from one filtered list:
```text
T Parcel(zone:s,kg:f,paid:b)
F shipping(ps:[]Parcel)->(f,i){
ok := ps | ?(.paid && .kg>0)
cost := ok | @(? .zone=="EU"=>.kg*2.5 | .zone=="US"=>.kg*4.0 | _=>.kg*6.0) | sum(f)
R math.Round(cost*100)/100, len(ok)
}
```
Bounded parallel map with a worker-count parameter (fn returns no error):
```text
F countAll(limits:[]i,workers:i)->[]i{
R par(workers) limits | countPrimes
}
```

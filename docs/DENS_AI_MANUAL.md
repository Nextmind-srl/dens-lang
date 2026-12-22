<!-- GENERATED from docs/manual/*.md (core + http + sql + fsm + concurrency). Edit the modules, then rebuild:
     python docs/manual/build_manual.py  -->
# DENS v0.9 — CORE (always loaded)

Dens is a compact language that compiles to Go. Emit ONLY valid `.dens` (ASCII outside strings). A module is one file or a directory of `.dens` files (`dens build <file|dir>`).

## Declarations
```text
M pkg                         // package (M main + F main() = executable)
I pkg1,pkg2                   // extra Go stdlib imports (common ones are auto-imported: fmt strings strconv errors time math os sort slices maps regexp sync context ...)
USE "github.com/x/y" [as a]   // external Go module
VAR name:type[=init]          // package-level variable
T Name(f1:t1[constraint],f2:t2) [err="CODE"]   // struct (Go fields are PascalCase: x.F1) + Validate() error
[memo(5m)] F name(p:t,...)[->ret]{ ... }        // function (no methods: write F idOf(u:*User) instead of a method)
TEST name{ ... }              // inline test: each `expr == want` line is an assertion; `call()!ok` / `call()!err` check an error; do not name a variable `t`
```
Types: `s` string, `i` int, `i64`, `f` float64, `b` bool, `m` money (int64 cents), `any`, `[]T`, `*T`, `{K:V}` or `map[K]V`.
Return `->?T` = `(T, error)`, `->?` = `error`, `->(T1,T2)` = two values.
Constraints: `[>N] [>=N] [<N] [<=N] [A..B] [len>N] [nonempty] [email] [A|B|C]`; with `err="CODE"` every Validate() message starts with `"CODE: "`.

## Statements (inside F)
| Write | Meaning |
|---|---|
| `R expr` | return (adds `, nil` in a `->?T` function) |
| `FAIL cond "CODE: msg"` / `FAIL cond => expr` | if cond: return the error (`=>` for a computed message) |
| `R cond => v` | early return of v |
| `x := ? c1=>v1 \| c2=>v2 \| _=>def` / `R ? ...` | choice (`:=` needs `_=>def`; it fixes the type) |
| `x = ? cond => v` | conditional assignment (no default needed) |
| `x := f()!` / `a, b := f()!` / `f()!` | propagate f's error |
| `x := f() ?? def` | def if f fails; on a single value (`os.Getenv("P") ?? "80"`, `m[k] ?? 0`) def if it is empty/zero |
| `x := f() !! e => action` | on error run action (`return ...`, `continue`, a value) |
| `xs += v` / `xs += ...ys` | append to a slice |
| `loop(i:=0,i<n)->i++ {` | for loop (plain `for` is fine too) |

## Pipelines
`xs | ?(.paid && .kg > 0) | @(.kg * 2.5) | sum(f)` — `.field` is the item's field (camelCase as declared), a bare `.` is the whole item.
Stages: `?(cond)` filter, `@(expr)` map, `@(? c=>v | _=>d)` per-item choice. Terminal: `count`, `first` (element or zero), `sum` / `sum(i|i64|f|m)`,
`fold(init, fn)[!]` (`fn(acc, x)`), `collect` or nothing (a slice). A pipeline is an expression: `FAIL xs | ?(.id == id) | count > 0 "DUP: id"`,
`len(xs | ?(.ok))`, `(xs | count) > 0`; inside `&&` / `||` wrap it in parentheses; never use it as the value of a `? =>` branch, nor inside a literal that spans several lines (compute it first).
A line starting with `|` continues the previous pipeline.

## Style
Write as little plain Go as possible. Exits and single assignments always use the Dens form: never `if c { return ..., err }` (use `FAIL`),
never `if c { return v }` (use `R c => v`), never `if c { x = v }` (use `x = ? c => v`). Plain `if`/`else` IS fine inside algorithm bodies
(loops, scanning, multi-step branches). Use pipelines to filter/map/count lists, `fold` to carry state. Put `!`, `??`, `!!`, `? =>`, `|` at the
start of their own statement line (not inside one-line `{ ... }` bodies).

## Example
```text
M shop
T Item(sku:s[nonempty],qty:i[1..999],cents:i64[>0]) err="VALIDATION"
VAR stock:map[string]int=map[string]int{}
F reserve(items:[]Item)->?i64{
FAIL len(items) == 0 "VALIDATION: empty order"
for _, it := range items {
it.Validate()!
FAIL stock[it.Sku] < it.Qty => "OUT_OF_STOCK: " + it.Sku
}
R items | @(int64(.qty) * .cents) | sum(i64)
}
F label(total:i64)->s{
R ? total >= 10000 => "large" | total >= 1000 => "medium" | _ => "small"
}
TEST reserve{
stock["a"] = 5
total, err := reserve([]Item{{Sku: "a", Qty: 2, Cents: 150}})
total == 300
err == nil
label(total) == "small"
}
```

## CLI & Parser v2 (Default on `parser-v2`)
- `dens fmt <dir>` — normalize `.dens` files into the single canonical form (`HTTP GET/POST/...`, stdlib `I pkg`, 2-space indent; `--check` for CI, `--stdout` to preview). **AI workflow:** run `dens fmt <dir>` → `dens check <dir>` → `dens build <dir>`.
- `dens check <dir>` — fast AST check before `go build` (Nim-style `file:line:col` errors `E001–E020` + fix hints).
- `dens build <dir>` / `dens test <dir>` — compile & test using the zero-regex AST emitter by default (`--legacy` falls back to the old regex parser).
- `dens emit <dir>` — print clean `gofmt` Go without `//line` comments by default.
- **Static guards:** `E016` blocks unprotected module `VAR` mutations in `HTTP` handlers without `[lock]` (or `HTTP * [lock]` or `sync.Mutex`; `--allow-races` downgrades to warning); `E017` validates `T` field types; `E018` validates `FSM` literal states (including `FSM("STATE")` conversions); `E019` checks `F` and `STORE` call argument counts; `E020` catches uppercase `IF`/`FOR`/`SWITCH`.
- **Concurrency & pipelines:** `par { ... }`, `retry(n) { ... }`, `timeout(ms) { ... }`, `spawn { ... }`; pipeline stages `?`, `@`, `fold`, `first`, `last`, `sum`, `count`, `sort(.f [desc])`, `take(n)`, `rev`, `uniq`, `join(sep)`; typed `??` (string, numeric `0`, slice/ptr `nil`).

# MODULE: HTTP (web APIs)

```text
HTTP GET|POST|PUT|PATCH|DELETE|OPTIONS|HEAD /api/items/:id handlerFn [auth=*|Admin,Editor] [status=201] [lock] [stream] [sse] [audit=ACTION] [as text/csv]
HTTP * [lock]          // options applied to every route of the module (use /:key... for multi-segment wildcard paths)
```
Generates `RegisterRoutes(mux *http.ServeMux)`. A server: `M main` + `F main(){ mux := http.NewServeMux()` / `RegisterRoutes(mux)` / `log.Fatal(http.ListenAndServe(":"+port, mux)) }`.
- Handler: `F h(ctx:ReqCtx)->?any` (also `()`, `(body:T)`, `(ctx:ReqCtx, body:T)`; return `R` or `?R`). The result is written as JSON.
- `ReqCtx`: `UserId`, `Role`, `TenantId`, `Method`, `Path` (raw escaped path), `RawQuery`, `Body` are strings; `BodyReader` is `io.Reader` (with `[stream]`, `ctx.Body` is not buffered in RAM and `ctx.BodyReader` is the unread `r.Body`); `Params`, `Query`, `Headers` are `map[string]string` (`ctx.Params["id"]`, `ctx.Query["limit"]`). `ctx.Headers["Host"]` is the request host (`localhost:8080`), for building absolute URLs. `ctx.QueryAll` is `map[string][]string` with every value of a repeated parameter (`?tags=a&tags=b`). `ctx.Form` (first value) and `ctx.FormAll` (every value) are `map[string]string` / `map[string][]string` filled from `application/x-www-form-urlencoded` bodies and from the text fields of `multipart/form-data` (file parts are skipped; empty maps for other content types and on `[stream]` routes): `ctx.Form["user"]`, `len(ctx.FormAll["tag"])`. `ctx.Out` is a `map[string]string` of response headers: `ctx.Out["Allow"] = "GET, HEAD"` is sent with the success AND the error response (`FAIL ... 405 "..."`); lowercase `x-*` keys preserve exact casing; `ctx.Out[":status"] = "206"` overrides the success status code. With `[as application/xml]` (or any raw content type), returning `io.ReadCloser`/`io.Reader` streams directly via `io.Copy` (and closes `ReadCloser`), `[]byte` writes raw bytes, `nil` writes no body, and a `string` from `HTTPErrorBody` is written raw instead of JSON-encoded. `ctx.SSE` is a `*SSE` set only on `[sse]` routes (`nil`, with safe no-op methods, everywhere else): `ctx.SSE.Send(event, data)` writes one event (`data` JSON-encoded) and flushes immediately, `ctx.SSE.Comment(text)` writes a keep-alive comment, `ctx.SSE.Started() bool` reports whether anything has been flushed yet (once true the status is committed to 200 and the handler's return value is ignored), `ctx.SSE.Done() <-chan struct{}` closes when the client disconnects.
- `[auth=*]`: needs `Authorization: Bearer <t>` or `Token <t>` (any valid token, any role), else 401; `[auth=Admin,Editor]` checks the role (403). Without `[auth]` a valid token still fills `ctx.UserId` (optional auth).
- `AUTH.sign(uid, role, tenant, secret)` never expires (kept for compatibility). For a token that actually expires use `AUTH.signTTL(uid, role, tenant, ttlSeconds, secret)`: `AUTH.verify` rejects it with `"token expired"` once `ttlSeconds` has elapsed; `ttlSeconds<=0` behaves exactly like `sign` (no expiry).
- `[sse]`: declares a Server-Sent Events route. `dens` sets `Content-Type: text/event-stream`, `Cache-Control: no-cache`, `Connection: keep-alive` and gets an `http.Flusher` before calling the handler (500 if the underlying `ResponseWriter` cannot flush); call `ctx.SSE.Send`/`Comment` from a loop in the handler body. `[auth=...]` still runs, and still returns a normal 401/403 JSON error, before the stream starts. Do not combine `[sse]` with `[as mime]` or `[stream]` on the same route — `[sse]` owns the response body.
  `AUTH.sign(uid, role, tenant, "")` makes a token (`uid` is a STRING); `AUTH.setSecret(s)`; optional hook `AuthCheck = fn` (`fn(ctx:ReqCtx)->?`).
- `[status=201]` success code; `[status=204]` sends no body. `[lock]` = one RW lock for all routes (GET read, others write): use it with module `VAR` state.
- Errors: `FAIL cond 404 "article: not found"` (also 401/403/409/422; computed text: `FAIL cond 422 => k + ": can't be blank"`).
  Default body `{"error": msg}`; change it with `HTTPErrorBody = fn` (`fn(status:i,msg:s)->any`) inside `F init(){ }`. For access to the request, use `HTTPErrorBodyCtx = fn` (`fn(ctx:ReqCtx,status:i,msg:s)->any`) instead: it runs before the headers are written, so it can set `ctx.Out[...]` (e.g. a request id also echoed in the body). Routes with a `ReqCtx` use it when set.
- JSON input/output with `J`: `in := J.sub(ctx.Body, "user")`, `J.str(in, "name")`, `J.str(in, "bio", u.Bio)` (default when the key is ABSENT),
  `J.strs(in, "tags")` (never nil), `J.int`, `J.float`, `J.bool` (same optional default: `J.int(in, "order", t.Order)` keeps `t.Order` when the key is absent), `J.present(in, "k")` (key exists, even null), `J.has` (non-null), `J.kind(in, "k")` ("absent"|"null"|"string"|"number"|"bool"|"object"|"array"), `J.path(raw, "a.0.b")`,
  `J.obj("k", v, ...)` builds a map, `J.encode(v)`.
  `J.str/J.int/J.float` are LENIENT: `J.str` turns the number 5 into "5" and `J.int` parses "7" to 7, so `{"title": 5}` passes as a title. To reject a wrong type, check it first: `FAIL J.kind(in, "title") != "string" 422 "title: must be a string"` (use `J.kind(in, "n") != "number"` for numbers).

```text
M notesapi
T Note(id:i,title:s,tags:[]s)
VAR notes:[]Note
HTTP * [lock]
HTTP POST /api/notes addNote [auth=*] [status=201]
HTTP GET /api/notes listNotes
HTTP DELETE /api/notes/:id delNote [auth=*] [status=204]
F init(){
HTTPErrorBody = errBody
}
F errBody(status:i,msg:s)->any{
R J.obj("errors", []string{msg})
}
F addNote(ctx:ReqCtx)->?any{
in := J.sub(ctx.Body, "note")
title := J.str(in, "title")
FAIL title == "" 422 "title: can't be blank"
n := Note{Id: len(notes) + 1, Title: title, Tags: J.strs(in, "tags")}
notes += n
R J.obj("note", n)
}
F listNotes(ctx:ReqCtx)->any{
tag := ctx.Query["tag"]
xs := notes | ?(tag == "" || slices.Contains(.tags, tag))
R J.obj("notes", xs, "count", len(xs))
}
F delNote(ctx:ReqCtx)->?any{
before := len(notes)
notes = notes | ?(strconv.Itoa(.id) != ctx.Params["id"])
FAIL len(notes) == before 404 "note: not found"
R nil
}
```

- Do not combine `HTTP * [lock]` with `[stream]` routes that run concurrently: the lock serializes every request, and clients that overlap two requests (a body generator that issues another request) deadlock. Prefer a `sync.Mutex` around the critical section.

## XML (`X.*`)
The XML twin of `J.*`, for request bodies such as S3's `<Delete>` or SOAP-like APIs. A path is a list of element names separated by dots, **relative to the root element**; `@name` at the end reads an attribute; namespaces are ignored; whitespace around text is trimmed.
`X.valid(raw)` (one well-formed document), `X.str(raw, "Object.Key", def...)`, `X.strs(raw, "Object.Key")` (every match, never nil), `X.int/float/bool(raw, "Quiet", def...)`, `X.has(raw, path)`, `X.count(raw, "Object")`, `X.str(raw, "Object@versionId")`, and `X.esc(s)` to escape text before concatenating it into XML you write by hand: `"<Key>" + X.esc(k) + "</Key>"`. Documents with a DOCTYPE/entity tricks are not expanded (Go's `encoding/xml` does not resolve external entities).

```dens
HTTP POST /delete deleteMany
F deleteMany(ctx:ReqCtx)->?any{
FAIL !X.valid(ctx.Body) 400 "malformed XML"
keys := X.strs(ctx.Body, "Object.Key")
FAIL len(keys) > 1000 400 "too many keys"
R J.obj("deleted", keys)
}
```
Limits: no indexing (`Object[1]`) and no wildcard; for anything more, `I encoding/xml` and `xml.Unmarshal` into a struct still work.

# MODULE: SQL (persistence)

```text
I database/sql
USE _ "modernc.org/sqlite"   // or any Go database/sql driver, e.g. "github.com/jackc/pgx/v5/stdlib" (Postgres), "github.com/go-sql-driver/mysql" (MySQL)
VAR db:*sql.DB
STORE Order in db [as "orders"] [dialect=sqlite|postgres|mysql]
```
Any Go `database/sql` driver works via `USE _ "<driver>"` (`dens build` runs `go mod tidy` automatically for external modules).
`STORE T` (T must have `id:i`) generates: `InitOrderTable() error` (create + add missing columns), `SaveOrder(v) (Order, error)` (insert when Id==0 and sets Id, else update),
`GetOrder(id) (Order, error)`, `ListOrder(where, args...) ([]Order, error)`, `PageOrder(where, limit, offset, args...) ([]Order, total, error)`,
`CountOrder(where, args...) (int, error)`, `DeleteOrder(id) error`, plus the transaction variants `SaveOrderTx`, `GetOrderTx`, `ListOrderTx`, `CountOrderTx`, `DeleteOrderTx` (first argument `tx`). `where` may end with `ORDER BY ...`.
**Column names are the field names exactly as declared in `T`** (`customerId:i` in `T` is the column `customerId`, never `customer_id`; the table name defaults to the lower-case type name, or `as "orders"`). Use these names in every free `where` and `QUERY` (`ListOrder("customerId = ?", id)`).
Slice and map fields are stored as JSON text; bool as 0/1.

Joins and aggregates in one query (avoid one query per row):
```text
QUERY name(p1:t1,p2:t2)->[]Row in db [dialect=sqlite|postgres|mysql] "SELECT ... WHERE (:p1 = '' OR col = :p1) LIMIT :p2"
```
`:p` binds a parameter (repeat freely) as `?` (SQLite/MySQL default) or `$1, $2, ...` (`dialect=postgres`, also inherited automatically from a `STORE ... in db dialect=postgres` on the same `db`); the selected columns fill `Row`'s fields in order. `->[]Row` all rows, `->Row` first row (error if none), `->i`/`->s` one value.
Optional filters like `(:x = '' OR col = :x)` disable indexes: for a lookup by key write a dedicated QUERY with `WHERE col = :key`.

Transactions: `TX in db { ... }` gives `tx *sql.Tx`; any `!`/`FAIL` inside rolls back, otherwise it commits.
**Inside `TX in db { }` use only `tx` and the `*Tx` functions** (`GetOrderTx(tx, id)`, `ListOrderTx(tx, where, args...)`, `CountOrderTx(tx, where, args...)`, `SaveOrderTx(tx, v)`, `DeleteOrderTx(tx, id)`, `tx.Exec`, `tx.Query`). A read through the global `db` (`GetOrder(id)`) waits for a connection that the transaction already holds: with `SetMaxOpenConns(1)` (recommended for SQLite) it blocks forever and the service stops answering.
```text
F transfer(from:i,to:i,cents:i64)->?{
TX in db {
_ = tx.Exec("UPDATE accounts SET cents = cents - ? WHERE id = ?", cents, from)!
_ = tx.Exec("UPDATE accounts SET cents = cents + ? WHERE id = ?", cents, to)!
}
R nil
}
```
Open: `d := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")!` then `d.SetMaxOpenConns(1)`, `db = d`, `InitOrderTable()!`.

**Postgres (tested on a real server).** With `dialect=postgres` every generated statement uses `$1, $2, ...`, and `i`/`i64` columns map to `BIGINT` (matching 64-bit Go `int` and SQLite `INTEGER`). The free `WHERE` clause you pass to `List<T>(...)`/`Count<T>(...)`/`Page<T>(...)` is still written with `?` (`ListTodo("id=?", id)`): the generated code rewrites it to `$n` at run time and leaves `?` inside string literals alone. Verified with `lib/pq` on PostgreSQL 14 & 16 (Todo-Backend `bench/run_postgres.sh`, Order Fulfillment + Schemathesis, ERP Backend).

**MySQL / MariaDB.** `STORE ... dialect=mysql` (alias `mariadb`) creates `id BIGINT AUTO_INCREMENT`, `BIGINT`, `DOUBLE` and `LONGTEXT NOT NULL DEFAULT ('')` columns (needs MySQL >= 8.0.13 or MariaDB >= 10.2.1), reads the new id with `LastInsertId`, and quotes reserved column names with backticks. In a hand-written WHERE clause use backticks too: ``ListRec("n32 = ? ORDER BY `order`", 2)``. MySQL cannot store `NaN`/`Infinity` in a `DOUBLE`.

**Reading native columns and NULL.** A `QUERY` result column is read through a NULL-tolerant scanner: a `NULL` is the zero value (`0`, `""`, `false`) and a native `BOOLEAN` fills a `b` field. Any other column type (`uuid`, `jsonb`, `timestamptz`, `inet`, arrays, `json`, `decimal`, `enum`, ...) can be read into an `s` field as text; see `examples/db_matrix/RESULTS.md` for the formats. Raw `db.Exec`/`tx.Exec` use the driver's own placeholders (`$1` on Postgres, `?` elsewhere).

# MODULE: FSM (states and validation)

```text
FSM Ticket(Open->Assigned|Closed,Assigned->Resolved|Open,Resolved->Closed) err="CONFLICT"
```
Generates a string type: each state is a Go constant whose value is its own name (`Open == "Open"`); `t.Valid() bool`;
`from.CanTransition(to) error` with text `"CONFLICT: invalid Ticket transition: <from> -> <to>"`. A state without `->` is terminal. State names are unique per module.
A `T` field of FSM type is checked by `Validate()` (`invalid <f> value: "<v>"`).

State names are plain identifiers: lower-case and underscores are fine (`created->paid|cancelled,in_progress->closed`), and the constant's value is its own name, so a column or JSON value `"in_progress"` is the state `in_progress`.

Typical HTTP use: a transition endpoint that returns 422 for an unknown state and 409 for a move the table does not allow:
```text
FSM OrderState(created->cancelled,paid->shipped|cancelled,shipped->delivered) err="CONFLICT"
HTTP POST /orders/:id/transition transition
F transition(ctx:ReqCtx)->?any{
id, _ := strconv.Atoi(ctx.Params["id"])
o, e := GetOrder(id)
FAIL e != nil 404 "order: not found"
to := OrderState(J.str(ctx.Body, "to"))
FAIL !to.Valid() 422 "to: invalid status"
FAIL OrderState(o.Status).CanTransition(to) != nil 409 "transition not allowed"
o.Status = string(to)
R SaveOrder(o)!
}
```

Constraint messages (`<f>` = field name as written; with `err="CODE"` they start with `"CODE: "`):
`[>N]` → `<f> must be > N`; `[A..B]` → `<f> out of range [A..B]: <v>`; `[len>N]` → `<f> length must be > N`; `[nonempty]` → `<f> cannot be empty`;
`[email]` → `invalid email for <f>: "<v>"`; `[A|B|C]` → `invalid <f>: "<v>"`. Validate() returns the first failure, in field order.

Walk a list of steps with `fold` (state carried from step to step):
```text
M tickets
FSM Ticket(Open->Assigned|Closed,Assigned->Resolved|Open,Resolved->Closed) err="CONFLICT"
F step(cur:Ticket,next:s)->?Ticket{
to := Ticket(next)
FAIL !to.Valid() => "CONFLICT: unknown state " + next
cur.CanTransition(to)!
R to
}
F replay(steps:[]s)->?Ticket{
R steps | fold(Open, step)!
}
TEST replay{
tk, err := replay([]string{"Assigned", "Resolved", "Closed"})
tk == Closed
err == nil
_, e2 := replay([]string{"Resolved"})
e2 != nil
}
```

# MODULE: CONCURRENCY, RESILIENCE, STATE

| Write | Meaning |
|---|---|
| `R par(N) xs \| fn` / `R par(N) xs \| fn!` | worker pool of N (literal or variable), results keep input order; `fn!` when fn returns `(U, error)` (enclosing F `->?[]U`) |
| `R par(N) xs \| retry(3,10ms) timeout(1s) fn!` | retries with backoff; `timeout` needs `fn(ctx:context.Context, x:T)` |
| `x := retry(3,10ms) timeout(1s) fetch(a)!` | resilient single call |
| `spawn { ... }` / `spawn fn(a)` | goroutine |
| `batch(50) xs \| fn!` | process in chunks |
| `TX { ... }` | in-memory transaction: snapshots all module VARs and restores them if anything inside fails (`!`, `FAIL`) |
| `[memo(5m)] F f(...)` | caches results for 5 minutes |
| `WITH f = os.Open(p)! { ... }` | open with guaranteed `defer f.Close()` |
| `GO { ... }` | verbatim Go block |

Built-ins without imports: `NET.get(url, NET.hdr("K","V"), timeoutSec)` / `NET.post(url, body, hdrs, timeoutSec)` → `(NetResp{Status,Body,LatencyMs}, error)`;
`SH.run(dir, timeoutSec, "cmd", "arg")` → `ShOut{Ok,Out,TimedOut,LatencyMs}`; `MONEY.pct(cents, 22)`, `MONEY.format(cents)`.

```text
M jobs
VAR done:map[string]int=map[string]int{}
F weigh(word:s)->?int{
FAIL word == "" "VALIDATION: empty word"
R len(word)
}
F weighAll(words:[]s,workers:i)->?[]int{
R par(workers) words | weigh!
}
F commit(words:[]s)->?{
TX {
for _, w := range words {
FAIL w == "" "VALIDATION: empty word"
done[w]++
}
}
R nil
}
TEST jobs{
ws, err := weighAll([]string{"a", "bbb"}, 4)
err == nil
ws[1] == 3
commit([]string{"x", ""}) != nil
len(done) == 0
}
```

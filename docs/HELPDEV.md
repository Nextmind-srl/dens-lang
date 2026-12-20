# DENS HELPDEV — fix sheet (read this after a failed attempt)

Dens = Go with a few line macros. Every example below compiles and passes tests.
**Rule 0: use a Dens construct whenever one exists; plain Go ONLY for algorithm bodies (loops, arithmetic, string scanning). Do not use `if` for exits or single assignments (use the Dens form); plain `if` is fine inside algorithm bodies: error exit = `FAIL cond "CODE: msg"`, value exit = `R cond => v`, `if cond { x = v }` = `x = ? cond => v`; inside loops `if cond { continue }` and multi-step `if`/`else` are fine. If a construct is not on this page, do not invent it: build it from the constructs that exist.**
Only the constructs on this page exist. Do not invent others.

## 1. What does NOT exist (common mistakes → fix)
| Wrong | Right |
|---|---|
| `OrderSt.validate(x)`, `OrderSt.allowed(a,b)` (method on a TYPE name) | `from := OrderSt(x)` then `from.Valid()` and `from.CanTransition(to)!` |
| `'SETTLED'` | `"SETTLED"` (strings always in double quotes) |
| `c ? a : b` | `R ? c=>a \| _=>b`, `x := ? c=>a \| _=>b`, inside a pipeline `@(? c=>a \| _=>b)` |
| `seq(2,n)`, `range(n)`, `_` placeholder | `loop(i:=2,i<=n)->i++ {` (or a Go `for` if you need `range`) |
| `xs \| ... \| sum, len` | one pipeline per value: `t := xs \| ... \| sum(f)` then `n := xs \| ... \| count`, `R t, n` |
| `I counter=0` (`I` is imports only) | `VAR counter:int` |
| `VAR m:map[int]T={}`, `=[]` | `VAR m:map[int]T=map[int]T{}`, `VAR xs:[]string` |
| `F reset()store={};x=0` (one-line body) | `F reset(){` newline, statements, newline `}` |
| `return errors.New(..)` inside `->?T` | `return zero, errors.New(..)` (two values); `R v` adds the nil error |
| `if cond { return zero, errors.New("CODE: msg") }` | `FAIL cond "CODE: msg"` (zero inferred from the return type) or `FAIL cond => fmt.Sprintf(...)` for a dynamic message |
| `if cond { return val, nil }` | `R cond => val` (single-line early return; `, nil` auto on `->?T`) |
| bare `return` inside `->?` | `return nil` |
| `->(f,i)` built with `R a b` | `R a, b` |
| `FAIL x == nil => HTTPErr(404, "article: not found")` | `FAIL x == nil 404 "article: not found"` |
| `x = ? J.present(b, "bio") => J.str(b, "bio")` | `x = J.str(b, "bio", x)` (default when the key is absent) |
| `J.str(ctx.Body, "user.email")` repeated | `in := J.sub(ctx.Body, "user")` then `J.str(in, "email")` |
| `[lock]` on every route | one line `HTTP * [lock]` |
| `HTTP G /x fn`, `I "fmt"`, inconsistent indent | run `dens fmt <dir>` to normalize to canonical form (`HTTP GET /x fn`, `I fmt`, 2-space indent; `--check` for CI) |
| `E016` data-race error on `VAR` in HTTP handler | add `[lock]` on the route or `HTTP * [lock]` (or guard with `sync.Mutex`; `--allow-races` downgrades to warning for atomics/channels) |
| `E017`–`E020` pre-transpilation errors | `E017` = unknown field type in `T(...)`; `E018` = unknown `FSM` state literal (in `FSM("...")` or helpers); `E019` = wrong argument count on local `F` or `STORE` call; `E020` = uppercase `IF`/`FOR`/`SWITCH` (use lowercase) |
| noisy `//line` comments in `dens emit` | `dens emit <dir>` emits clean Go by default on `parser-v2` (`--legacy` for old regex parser); run `dens check <dir>` for fast AST diagnostics |
| huge multi-file repo context when editing one function | run `dens context <dir> <symbol> --budget 1200` (add `--edit-sig` when changing a signature so callers stay prioritized inside the budget) |
| `n := xs \| ?(...) \| count` then `FAIL n > 0 ...` | `FAIL xs \| ?(...) \| count > 0 409 "x: taken"` (a pipeline is an expression) |
| `port := os.Getenv("PORT")` + `port = ? port == "" => "8000"` | `port := os.Getenv("PORT") ?? "8000"` (`??` on a single value = default when empty) |
| a loop calling `GetUser`/`CountX` for every row (N+1 queries) | one `QUERY rows(...)->[]Row in db "SELECT ... JOIN ..."` |
| loop + `out = ? keep(a) => append(out, a)` | `out := xs \| ?(keep(.))` (bare `.` = the item) |

## 2. Types, validation, state machines
```dens
M eval
T Item(sku:s[nonempty],qty:i[1..100],cents:i64[>0]) err="VALIDATION"
FSM DoorSt(CLOSED->OPEN|LOCKED,OPEN->CLOSED,LOCKED->CLOSED) err="CONFLICT"
F newItem(sku:s,qty:i,cents:i64)->?Item{
it := Item{Sku: sku, Qty: qty, Cents: cents}
it.Validate()!
R it
}
F moveDoor(cur:s,next:s)->?s{
from := DoorSt(cur)
to := DoorSt(next)
if !from.Valid() || !to.Valid() { return "", errors.New("CONFLICT: unknown state") }
from.CanTransition(to)!
R string(to)
}
F canMove(cur:s,next:s)->b{
R DoorSt(cur).CanTransition(DoorSt(next)) == nil
}
```
`T` fields are PascalCase in Go code (`it.Sku`). `Validate()` checks fields in order; with `err="X"` messages start with `X: `.
FSM states are string constants (`CLOSED == "CLOSED"`). A state with no `->` is terminal.

## 3. Guards
```dens
F label(score:i)->s{
R ? score>=90=>"HIGH" | score>=50=>"MID" | _=>"LOW"
}
F feeCents(cents:i64,vip:b)->i64{
pct := ? vip=>int64(5) | _=>int64(10)
R cents * pct / 100
}
```
Conditions are checked left to right; `_` is the default and must be last.

## 4. Pipelines (one result each)
```dens
T Reading(kind:s,value:f,ok:b)
F okTotal(xs:[]Reading,kind:s)->(f,i){
total := xs | ?(.ok && .kind==kind) | @(.value) | sum(f)
n := xs | ?(.ok && .kind==kind) | count
R math.Round(total*100)/100, n
}
F kindsOf(xs:[]Reading)->[]s{
R xs | ?(.value>10) | @(.kind) | collect
}
```
Inside `?(...)` and `@(...)` write fields as `.camelCase` (as declared in `T`). Ends: `sum(i)` `sum(i64)` `sum(f)` `count` `collect` `first`.
No end = the filtered list: `ok := xs | ?(.ok)`. A long pipeline may continue on lines starting with `|`.
Per-item choice uses a guard inside `@(...)`:
```dens
F scaled(xs:[]Reading)->f{
R xs
  | ?(.ok)
  | @(? .kind=="t"=>.value*2 | _=>.value)
  | sum(f)
}
```

## 5. Concurrency
```dens
F square(x:i)->i{
R x * x
}
F squares(xs:[]i,workers:i)->[]i{
R par(workers) xs | square
}
```
`par` keeps input order and treats workers < 1 as 1. If the worker function returns `->?T`, write `| square!`.
Otherwise use plain Go (`sync.WaitGroup`, channels).

## 6. Errors: `!`, `!!`, `??`
```dens
F parsePct(raw:s)->?i{
n := strconv.Atoi(strings.TrimSpace(raw)) !! e => return 0, fmt.Errorf("VALIDATION: %q is not a number", raw)
if n < 0 || n > 100 { return 0, errors.New("VALIDATION: out of range") }
R n
}
F pctOr(raw:s)->i{
n := parsePct(raw) ?? 0
R n
}
```
`call()!` = return the error if any. `!! e => stmt` = custom handling. `?? v` = default value on error.
Put each operator on its own line, not inside a one-line `{ }`.

## 6b. Early fail and one-line conditional return (v0.6)
```dens
F newItem(sku:s,qty:i,cents:i64)->?Item{
FAIL qty < 1 "VALIDATION: qty must be >= 1"
FAIL cents <= 0 "VALIDATION: cents must be > 0"
FAIL len(sku) == 0 => fmt.Sprintf("VALIDATION: empty sku for qty=%d", qty)
R Item{Sku: sku, Qty: qty, Cents: cents}
}
F countPrimes(n:i)->i{
R n < 2 => 0
c := 0
for p := 2; p <= n; p++ {
	isP := true
	for d := 2; d*d <= p; d++ { if p%d == 0 { isP = false; break } }
	if isP { c++ }
}
R c
}
```
`FAIL` and `R cond => val` work ONLY inside an `F` (never in `TEST` or top-level). Use them INSTEAD of the Go `if cond { return ... }` shapes above. They save ~10 tokens per check and make the file read as Dens, not as Go.

## 7. Package state and plain Go
```dens
VAR doors:map[string]DoorSt=map[string]DoorSt{}
VAR log:[]string
F register(id:s)->?{
if _, ok := doors[id]; ok { return errors.New("DUPLICATE: " + id) }
doors[id] = CLOSED
log = append(log, "register "+id)
return nil
}
F clearAll(){
doors = map[string]DoorSt{}
log = nil
}
F countPrimes(n:i)->i{
c := 0
for p := 2; p <= n; p++ {
	isP := true
	for d := 2; d*d <= p; d++ {
		if p%d == 0 { isP = false; break }
	}
	if isP { c++ }
}
R c
}
```
Imports of the standard library are added automatically. Do not write `main()` or `TEST` unless asked.

## 6c. State accumulation & atomic module state (v0.7)
- **Sequential fold:** `R steps | fold(initial, step)!` (or `acc := xs | ?(...) | fold(init, fn)`). `fn` takes `(acc:A, x:T)->A` or `->?A` (add `!` to propagate errors).
- **Slice append:** `logs += "PAY:1"`, `items += Item{...}`, `logs += ...extra` (expands to `append`; numbers/strings keep normal `+=`).
- **In-memory atomic block:** `TX { ... }` (no `in`) snapshots all module `VAR`s (slices, maps, structs) on entry and restores them automatically if any `!`, `FAIL`, or `return err` exits the block (O(state size), no lock).

## 9. HTTP handlers (v0.8)
```dens
M main
T Note(id:i,title:s,tags:[]s)
VAR notes:[]Note
HTTP * [lock]
HTTP P /api/notes addNote [auth=*] [status=201]
HTTP G /api/notes/:id getNote
HTTP D /api/notes/:id delNote [auth=*] [status=204]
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
FAIL J.present(in, "tags") && J.path(in, "tags") == nil 422 "tags: must be an array"
n := Note{Id: len(notes) + 1, Title: title, Tags: J.strs(in, "tags")}
notes += n
R J.obj("note", n)
}
F findNote(id:s)->?Note{
xs := notes | ?(strconv.Itoa(.id) == id)
FAIL len(xs) == 0 404 "note: not found"
R xs[0]
}
F getNote(ctx:ReqCtx)->?any{
n := findNote(ctx.Params["id"])!
R J.obj("note", n)
}
F delNote(ctx:ReqCtx)->?any{
findNote(ctx.Params["id"])!
notes = slices.DeleteFunc(notes, func(n Note) bool {
R strconv.Itoa(n.Id) == ctx.Params["id"]
})
R nil
}
```

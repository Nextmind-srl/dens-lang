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
- `dens context <dir> <sym> --budget 1200 [--edit-sig]` — quantized Hop-0/Hop-1 context slice with honest LOD-1 contract cards (`fails=[...]`, `store=[...]`, `partial (raw Go)`), strict conservative token budget, and `--edit-sig` caller prioritization.
- **Static guards:** `E016` blocks unprotected module `VAR` mutations in `HTTP` handlers without `[lock]` (or `HTTP * [lock]` or `sync.Mutex`; `--allow-races` downgrades to warning); `E017` validates `T` field types; `E018` validates `FSM` literal states (including `FSM("STATE")` conversions); `E019` checks `F` and `STORE` call argument counts; `E020` catches uppercase `IF`/`FOR`/`SWITCH`.
- **Concurrency & pipelines:** `par { ... }`, `retry(n) { ... }`, `timeout(ms) { ... }`, `spawn { ... }`; pipeline stages `?`, `@`, `fold`, `first`, `last`, `sum`, `count`, `sort(.f [desc])`, `take(n)`, `rev`, `uniq`, `join(sep)`; typed `??` (string, numeric `0`, slice/ptr `nil`).

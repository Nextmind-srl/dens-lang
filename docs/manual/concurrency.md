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

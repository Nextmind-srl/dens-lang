# Dens Language Reference (Standalone)

Dens is a concise, statically compiled systems and backend language designed around flat single-line guards, data pipelines, algebraic state machines, and structured concurrency.

## 1. Module Header & Standard Library Imports

Every Dens file begins with a module declaration and optional standard-library imports (`I`):

```dens
M eval
I fmt,math,sort,strings,sync,sync/atomic,errors
```

- `M <name>`: declares the module name (always `M eval` when implementing evaluation contracts).
- `I <pkg1>,<pkg2>,...`: imports Dens standard modules (`fmt`, `math`, `sort`, `strings`, `sync`, `sync/atomic`, `errors`, `time`, `strconv`).

## 2. Types & Data Declarations

- **Primitive types:** `s` (string), `i` (signed int), `i64` (64-bit int), `f` (64-bit float), `b` (bool), `any` (dynamic value).
- **Composite types:** `[]T` (slice), `map[K]V` (hash map), `*T` (reference/pointer). Note that Dens type shorthands (`s`, `i`, `i64`, `f`, `b`) can be used in `F`, `T`, `VAR`, while `make(...)` / `map[string]int64` / `[]string` also accept full spellings.
- **Struct (`T`):**
  ```dens
  T Line(sku:s, qty:i, unitCents:i64)
  T Account(bal:i64, closed:b)
  ```
  Field names are accessed and constructed in PascalCase: `acc.Bal`, `&Account{Bal: 100, Closed: false}`.
  Optional validation tags on `T` fields: `sku:s[nonempty]`, `qty:i[1..10000]`.
- **Finite State Machine (`FSM`):**
  ```dens
  FSM OrderState(DRAFT->PAID|CANCELLED, PAID->SHIPPED|REFUNDED, SHIPPED->DELIVERED)
  ```
  Verify transitions using: `OrderState(from).CanTransition(OrderState(to)) == nil`.
- **Module-level variables (`VAR`):**
  ```dens
  VAR mu:sync.Mutex
  VAR cond:*sync.Cond
  VAR accounts:map[string]*Account
  VAR committed:i
  ```

## 3. Functions (`F`)

```dens
F calcDiscount(amount:f, tier:s, isVip:b)->?f { ... }   // fallible: returns f or error
F resetAccounts() { ... }                                // void
F dequeue()->(i64, b) { ... }                            // multiple return values
F deposit(id:s, amount:i64)->?i64 { ... }                // fallible i64
```

## 4. Guards, Returns & Error Handling (Canonical Forms)

Prefer flat Dens guards over nested conditional blocks:

- **`FAIL` guard** (only inside `->?` or `->?T` functions):
  ```dens
  FAIL amount < 0 "VALIDATION: negative amount"
  FAIL !ok || acc.Closed "CONFLICT: account unavailable"
  ```
- **Conditional early return (`R cond => val`):**
  ```dens
  R len(steps) == 0 => 0
  R inWin >= maxReq => -1
  R len(buf) == 0 => 0, false
  ```
- **Standard return (`R`):**
  ```dens
  R val
  R a, b
  R
  ```
- **Conditional value / choice expression (`? ... => ... | _ => ...`):**
  ```dens
  rate := ? tier == "GOLD" => 0.20 | tier == "SILVER" => 0.10 | tier == "BRONZE" => 0.05 | _ => 0.0
  bonus = ? amount >= 1000.0 => 0.05
  ```
- **Error propagation (`!`), fallback (`??`), inline catch (`!!`):**
  ```dens
  val := parseAmount(raw)!               // propagates error to caller
  cfg := loadConfig() ?? "default"       // fallback on error or zero value
  fi := statFile(p) !! _ => continue     // inline catch with recovery statement
  ```
- **Block transaction (`TX`):**
  `TX { ... }` groups atomic state updates inside a fallible function.

## 5. Collections & Pipelines (`|`)

- **Slice append shorthand:** `xs += item` or `xs += ...otherSlice`.
- **Allocation:** `xs := make([]int64, 0, cap)`, `m := make(map[string]int64)`.
- **Pipeline stages (`|`):** filter, transform, sort, and aggregate without manual accumulator loops:
  ```dens
  netTotal := txs | ?(.status == "SETTLED" && .amount > 0.0) | @(? .currency == "EUR" => .amount * 0.985 | _ => .amount * 0.980) | sum
  validCount := txs | ?(.status == "SETTLED") | count
  topNames := items | ?(.active) | sort(.score desc) | take(5) | @(.name) | join(", ")
  ```
  Available stages: `?(pred)` filter, `@(proj)` map, `sum`, `count`, `first`, `last`, `sort(.field asc|desc)`, `take(n)`, `rev`, `uniq`, `join(sep)`, `fold(init, (acc, x) => expr)`.

## 6. Loops & Concurrency

- **Counter loop (`loop`):**
  ```dens
  loop(i:=0, i<n)->i++ {
      total += i
  }
  ```
- **Collection & condition loops (`for`):**
  ```dens
  for _, item := range items { ... }
  for len(buf) >= cap && !closed {
      cond.Wait()
  }
  ```
- **Structured parallelism & background tasks:**
  - `par { workA(); workB() }` runs branches concurrently and waits for all to complete.
  - `spawn { backgroundTask() }` launches an asynchronous concurrent worker.
  - `retry(3) { flakyOp()! }` retries fallible operations up to `N` times.
  - `timeout(500) { slowOp()! }` fails if the block exceeds `N` milliseconds.
- **Mutexes, condition variables & bounded channels:**
  ```dens
  mu.Lock()
  defer mu.Unlock()
  ```
  - Lazy condition initialization on `VAR`: `if cond == nil { cond = sync.NewCond(&mu) }`, then `cond.Wait()` and `cond.Broadcast()`.
  - Bounded channels: `ch := make(chan int64, bufSize)`, send `ch <- v`, receive `v, ok := <-ch`, close `close(ch)`.

## 7. Quick Pure-Dens Patterns

### Pattern A: Guarded calculation
```dens
M eval
I math

F calcPrice(amount:f, tier:s, isVip:b)->?f {
    FAIL amount < 0.0 "VALIDATION: negative amount"
    rate := ? tier == "GOLD" => 0.20 | tier == "SILVER" => 0.10 | _ => 0.0
    rate += ? amount >= 1000.0 => 0.05 | amount >= 500.0 => 0.02 | _ => 0.0
    rate += ? isVip => 0.05 | _ => 0.0
    rate = ? rate > 0.35 => 0.35
    R math.Round(amount*(1.0-rate)*100.0) / 100.0
}
```

### Pattern B: Stateful ledger with mutex
```dens
M eval
I sync

T Entry(bal:i64, closed:b)
VAR mu:sync.Mutex
VAR entries:map[string]*Entry

F resetEntries() {
    mu.Lock()
    defer mu.Unlock()
    entries = map[string]*Entry{}
}

F deposit(id:s, amt:i64)->?i64 {
    FAIL amt <= 0 "VALIDATION: positive amount required"
    mu.Lock()
    defer mu.Unlock()
    e, ok := entries[id]
    FAIL !ok || e.Closed "CONFLICT: unavailable"
    e.Bal += amt
    R e.Bal
}
```

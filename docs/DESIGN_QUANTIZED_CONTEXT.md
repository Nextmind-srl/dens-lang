# Design Proposal: Quantized & Indexed Cross-Package Slicing (`dens context` v2)

> **Status:** Draft for architectural review (not yet implemented).  
> **Branch:** `parser-v2`  
> **Trigger:** Community question — *"How does `dens context` decide where a symbol's slice ends when the code crosses package lines?"*

---

## 1. Problem Statement

Today, `dens context <dir> <symbol>` (`internal/graph/graph.go`) runs an unweighted BFS across `.dens` files in a **single directory/module**:

1. **Over-pulling inside a module:** If `F handleOrder` calls 4 helpers and each calls 3 more helpers, plain BFS pulls the full transitive closure of bodies (often 40–70% of the program). `--sigs` helps, but it is binary (all callees become signatures, with no depth control or token cap).
2. **Hard stop at package boundaries:** When code crosses into another local package/module, `dens context` stops at the import line — the agent gets zero type/signature contract for local sibling packages and has to open files manually.
3. **Full re-parse on every query:** Every `dens context` or `dens callers` invocation re-parses every `.dens` file in the directory from scratch.

---

## 2. Proposed Architecture (4 Building Blocks)

All four pieces are **100% deterministic**, derived directly from the `parser2` AST — **no LLM summarization, no vector embeddings, no external database**.

### 2.1 Incremental Workspace Node Index (`.dens_index.json`)
A lightweight JSON index stored in `.dens_build/index.json` (gitignored), keyed by `pkg.Symbol`:

```json
{
  "version": 1,
  "files": {
    "orders/01_orders.dens": { "sha256": "a1b2c3...", "pkg": "orders" }
  },
  "nodes": {
    "orders.createOrder": {
      "kind": "F",
      "file": "orders/01_orders.dens",
      "span": [42, 71],
      "sig": "F createOrder(ctx:ReqCtx)->?any",
      "tokens": 185,
      "calls": ["orders.Order", "orders.SaveOrderTx", "inventory.reserveStock"],
      "called_by": ["orders.HTTP_POST_/orders"],
      "contract": {
        "can_fail": true,
        "http_errors": [400, 409, 422],
        "reads_vars": ["db"],
        "mutates_vars": [],
        "uses_stores": ["Order"],
        "locked": false
      }
    }
  }
}
```

- On any `dens context` / `dens callers` / `dens check`, only `.dens` files whose `sha256` changed are re-parsed and updated in the index.
- Cross-package edges are resolved against sibling local modules in the same workspace (`go.mod` / workspace root). External third-party Go modules (`USE "github.com/..."`) stay marked as external leaf nodes.

### 2.2 3-Level Detail Quantization (LOD — *Level of Detail*)
Instead of "full body or nothing", each node in the slice is emitted at a resolution determined by its graph distance (hop) from the target symbol:

| Distance | What is emitted | Approx. token cost |
|---|---|---|
| **Hop 0 (Target)** | Full source body of the target symbol + full definitions of `T` / `FSM` / `STORE` directly referenced by it | 100% of target |
| **Hop 1 (Direct callees — same pkg OR sibling local pkg)** | **1-line signature + static Contract Card** (no body) | ~15–25 tokens/node |
| **Hop 2+ (Transitive) & external Go modules** | **Pruned** — only a 1-line drill-down hint (`// +5 transitive helpers; run dens context <pkg.Sym>`) or the external `USE`/`I` line | ~0–10 tokens |

### 2.3 Explicit Token Budget (`--budget <N>`)
`dens context <dir> <symbol> --budget 1200`

- Nodes are prioritized: `Hop 0 target` → `Hop 0 direct T/FSM/STORE` → `Hop 1 callees` → `Hop 1 callers (optional --with-callers)`.
- As the cumulative token count approaches `--budget`, lower-priority nodes automatically degrade:
  `full body` → `signature + contract card` → `omitted with drill-down pointer`.
- Result: even a central "god handler" can never blow up a small local model's context window.

### 2.4 Static 1-Line Contract Cards (AST-Extracted, Zero LLM)
Using `parser2`'s AST + checker (already built for `E001–E019`), every function gets a deterministic 1-line behavioral summary when emitted at Hop 1 (including across package boundaries):

```dens
// [CONTRACT pkg=inventory] fails=[409,422] stores=[Product] tx=yes lock=no
F inventory.reserveStock(tx:*sql.Tx, sku:s, qty:i)->?Product
```

An agent editing `orders.createOrder` immediately knows:
- exact argument types and return type (`?Product`),
- that it expects an active `tx`,
- that it touches `STORE Product` and can fail with `409`/`422`,
— all in **~20 tokens**, without reading 120 lines of `inventory` implementation.

---

## 3. Concrete Example Output

Running `dens context . orders.createOrder --budget 1000`:

```dens
// === TARGET (hop 0, full) — orders/01_orders.dens:42-71 ===
T Order(id:i, customer_id:i, status:s, total_cents:i)
FSM OrderStatus(CREATED->PAID|CANCELLED, PAID->SHIPPED|CANCELLED, SHIPPED->DELIVERED)
STORE Order in db as "orders"

F createOrder(ctx:ReqCtx)->?any {
  ...full body...
}

// === DIRECT DEPENDENCIES (hop 1, quantized contract) ===
// [CONTRACT pkg=inventory] fails=[409,422] stores=[Product] tx=yes
F inventory.reserveStock(tx:*sql.Tx, sku:s, qty:i)->?Product

// [CONTRACT pkg=orders] fails=[404] stores=[Customer]
F orders.GetCustomer(id:i)->?Customer

// === EXTERNAL IMPORTS ===
USE "github.com/redis/go-redis/v9"

// === PRUNED (hop 2+) ===
// +4 transitive symbols omitted (budget 612/1000 tokens). Drill down: dens context . inventory.reserveStock
```

---

## 4. Pros & Cons (Honest Trade-Off Analysis)

### Pros
1. **Hard upper bound on agent context:** `--budget` eliminates surprise context explosions on large codebases, which matters most for local 7B–27B models and cost-sensitive loops.
2. **Clean, principled answer to cross-package slicing:** Cross-package boundaries naturally become **Hop-1 contract boundaries** (signature + static contract card, never body unless explicitly drilled into).
3. **100% deterministic & trustworthy:** Unlike LLM-generated summaries or RAG vector search, contract cards come directly from the AST — they can never hallucinate a parameter, return type, or HTTP error code.
4. **Sub-5ms incremental queries:** Per-file SHA256 caching in `.dens_build/index.json` scales smoothly to hundreds of `.dens` files.
5. **Reuses `parser2` investment:** `checker.go` already walks every `FAIL`, `STORE`, `VAR` mutation, `TX`, and `HTTP [lock]` — extracting contract cards requires almost no new analysis machinery.

### Cons & Risks
1. **Multi-turn drill-down latency:** If an agent *does* need to see the implementation of a Hop-1 callee (e.g., to debug a subtle side effect hidden inside `inventory.reserveStock`), quantization forces a second tool call (`dens context . inventory.reserveStock`), adding one agent turn.
2. **Incomplete contracts for raw Go interop:** Dens allows arbitrary inline Go calls (`pkg.DoSomething(...)`) and raw Go helper functions. For raw Go blocks or external Go packages, static AST extraction cannot know all side effects or error codes — contract cards could give a **false sense of completeness** unless explicitly labeled `partial (raw Go)`.
3. **Cache invalidation complexity:** An incremental index introduces state (`.dens_build/index.json`). Bugs in cache invalidation (deleted/renamed files, cross-file type changes) are notoriously subtle. *Mitigation:* keep the full-rebuild path fast enough (~40ms for 3,000 lines today) that `--no-cache` or automatic full-rebuild on structural change is cheap.
4. **Token estimator drift:** Simple `chars / 4` token estimation is approximate across tokenizers (`cl100k_base`, Qwen, Gemini). It is good enough for a soft budget cap, not exact billing.
5. **Premature optimization risk (YANGI):** Most Dens services built so far are single-module backends (150–1,700 lines). Building a multi-package workspace indexer before real multi-package Dens repos exist could add maintenance burden with low immediate payoff.

---

## 5. Alternatives Considered

| Approach | Summary | Verdict |
|---|---|---|
| **A. Current BFS + `--sigs`** | Simple, zero state, stops at package boundary | Good enough for <2k-line single-module services; weak on large/multi-package repos |
| **B. RAG / Vector Embeddings** | Semantic search over code chunks | Nondeterministic, misses exact call-graph edges & types; worse than static AST for code edits |
| **C. Go `go/packages` + LSP (`gopls`)** | Full Go type-checked cross-package graph on emitted Go | Accurate for Go interop, but heavy/slow and maps back to generated Go symbols instead of Dens constructs (`STORE`, `FSM`, `FAIL`) |
| **D. Proposed AST Index + 3-Level LOD + `--budget`** | Deterministic, fast, Dens-native contracts, clean cross-package stop rule | Best fit for Dens — **recommended as a staged rollout** |

---

## 6. Review Decisions (Locked for v1.0 Phase 1)

1. **Staged scope (Phase 1 first):** Ship **single-module Hop-1 LOD + `--budget` + `--edit-sig`** first with zero `.dens_index.json` index file (~150–250 Go lines on top of `parser2` + `internal/graph`). Defer incremental `.dens_index.json` caching and cross-package workspace resolution to v1.1 (YAGNI while real Dens services are single-module).
2. **Contract card honesty (`partial (raw Go)`):** Never silently omit `fails=[...]` on a function containing unanalyzed raw Go or external package calls — emit an explicit `partial (raw Go)` marker alongside any extracted `fails=[...]` / `store=[...]` facts so agents never mistake unanalyzed paths for "never fails".
3. **Callers vs Callees (`--edit-sig`):** `dens context --edit-sig` prioritizes Hop-1 **callers** before callees inside `--budget`, because signature edits break callers first. Under `--edit-sig`, Hop-1 callers are deliberately rendered at full body (**LOD-0**) rather than signature + contract card, so an agent modifying a signature sees every call site in full.
4. **Benchmarking the win:** Measure cold independent maintenance agent runs with vs without quantized slicing on `examples/s3_server` (~1,720 Dens / ~4,046 Go lines), comparing total agent tokens and hidden-test regressions.
5. **Conservative token counter (fixing Con #4):** Replace naive `char/4` with a conservative BPE-aligned token estimator (punctuation-aware + 10% safety margin) for Hop-0/Hop-1 budget accounting so `--budget` acts as a reliable upper bound on small models instead of undercounting punctuation-dense Dens syntax.

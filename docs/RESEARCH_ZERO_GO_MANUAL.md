# Target-Blind Language Manuals (`dens_pure`): Less Freedom, Less Overthinking, Higher Pass@1

> Empirical note from `dens-lang` (`parser-v2`) multi-language evaluation runs (`#379`–`#398`, 2026-12-18).

## Summary

When prompting LLMs to write **Dens** (which compiles to Go), telling the model *"Dens transpiles to Go, Go fallback is allowed"* — or even *"Strictly forbid Go"* — triggers **two well-known LLM failure modes**:

1. **Prior activation ("Pink Elephant" effect):** Mentioning Go activates the model's strong Go training priors. Even when Go boilerplate is explicitly forbidden (`dens_strict`), the model spends extra reasoning tokens negotiating the boundary between Dens constructs and Go syntax, lowering `Pass@1` and increasing latency.
2. **Excess degrees of freedom:** Giving the model *"you may mix two syntaxes"* increases branching factor and overthinking. In our tests, presenting Dens as a **standalone language with zero mentions of Go or Golang** (`docs/manual/pure.md`, `dens_pure` mode) reduced total tokens by **21%–68%**, cut LLM wall-clock time dramatically, and lifted `Pass@1`.

---

## Experiment Setup

We evaluated **two concurrent systems benchmarks** across 5 runtimes (`Dens`, `Go`, `Python`, `Java`, `TypeScript`), specifically designed so models cannot shortcut or cheat:

- **`H10_PRODUCER_CONSUMER` — Bounded Blocking Queue (`40,000` items, 8 producers × 8 consumers):**
  Models implement a thread-safe FIFO blocking queue (`initQueue`, `enqueue`, `dequeue`, `closeQueue`). The external hidden harness spawns all 8 producers and 8 consumers, verifies real backpressure when the queue is full (`cap = 2`), verifies idempotent close + full drain semantics, and asserts exact deterministic checksums. *(An earlier single-function version caught DeepSeek replacing concurrency with a closed-form loop; hardening the contract eliminated that reward hack.)*
- **`H11_CONCURRENT_TX_LOCK` — Concurrent Locked Transactions & Atomic Rollback (`2,000` concurrent multi-step transfers):**
  8 concurrent workers execute overlapping cross-transfers (`A->B->C` and `C->B->A`) alongside mid-transaction overdrafts (`A->D` followed by failing `D->A`), verifying mutual exclusion, deadlock freedom, exact total-balance conservation (`40,000`), and exact commit/rollback counters (`1000` committed, `1000` rolled back).

### Prompt Modes Compared

| Mode | System Prompt Style | Linter Policy |
|---|---|---|
| `dens_strict` | Explicitly mentions Go **and forbids** Go boilerplate + provides Dens examples | Rejects Go `if`/`switch`/`go func`/`WaitGroup`/`var`/`append(` |
| `dens_zero_shot` | Mentions Dens transpiles to Go; encourages Dens constructs | Permissive (must pass `dens test` + hidden harness) |
| **`dens_pure`** | **Standalone manual (`docs/manual/pure.md`) — 0 occurrences of "Go"/"Golang"** | Permissive (no Go-policing retries) |

---

## Verified Results (`#379`–`#398`)

### `H10_PRODUCER_CONSUMER` (Bounded Queue, 40k items)

| Model | Mode / Lang | Status | Pass@1 (att) | Lines | Output Tok | Total Tok | LLM Time | Runtime |
|---|---|---|---|---|---|---|---|---|
| **DeepSeek V4.1 Flash** | **`dens_pure`** | **Passed** | **True (1)** | 71 | 3,107 | **5,493** | **9.7s** | **20.0ms** |
| DeepSeek V4.1 Flash | `dens_zero_shot` | Passed | False (2) | 53 | 9,207 | 17,219 | 30.5s | 19.2ms |
| DeepSeek V4.1 Flash | `dens_strict` | Passed | False (2) | 56 | 11,198 | 19,530 | 35.8s | 16.5ms |
| DeepSeek V4.1 Flash | `go` | Passed | True (1) | 112 | 1,266 | 1,742 | 4.5s | 14.5ms |
| DeepSeek V4.1 Flash | `python` | Passed | True (1) | 58 | 1,064 | 1,541 | 3.8s | 92.7ms |
| **Gemini 4** | **`dens_pure`** | **Passed** | **True (1)** | 68 | **431** | **4,108** | **11.9s** | **22.3ms** |
| Gemini 4 | `dens_zero_shot` | Passed | True (1) | 62 | 409 | 6,269 | 17.6s | 19.6ms |
| Gemini 4 | `dens_strict` | Passed | True (1) | 59 | 394 | 6,296 | 15.6s | 20.6ms |
| Gemini 4 | `go` | Passed | True (1) | 105 | 692 | 2,717 | 13.5s | 22.9ms |
| Gemini 4 | `python` | Passed | True (1) | 59 | 441 | 1,721 | 8.5s | 116.9ms |

### `H11_CONCURRENT_TX_LOCK` (8-Worker Atomic Lock + Rollback)

| Model | Mode / Lang | Status | Pass@1 (att) | Lines | Output Tok | Total Tok | LLM Time | Runtime |
|---|---|---|---|---|---|---|---|---|
| **DeepSeek V4.1 Flash** | **`dens_pure`** | **Passed** | False (2) | 73 | 8,108 | **13,830** | **26.9s** | **2.72ms** |
| DeepSeek V4.1 Flash | `dens_zero_shot` | Passed | False (2) | 62 | 8,990 | 17,430 | 32.1s | 3.28ms |
| DeepSeek V4.1 Flash | `dens_strict` | Passed | False (2) | 81 | 20,659 | 29,985 | 229.5s *(pre-cap)* | 1.25ms |
| DeepSeek V4.1 Flash | `go` | Passed | True (1) | 100 | 1,076 | 1,729 | 10.9s | 2.82ms |
| DeepSeek V4.1 Flash | `python` | Passed | True (1) | 64 | 2,369 | 3,043 | 22.2s | 3.95ms |
| **Gemini 4** | **`dens_pure`** | **Passed** | **True (1)** | 93 | **634** | **4,940** | **16.5s** | **1.074ms** |
| Gemini 4 | `dens_zero_shot` | Passed | True (1) | 70 | 590 | 6,674 | 17.3s | 2.81ms |
| Gemini 4 | `dens_strict` | Passed | False (2) | 76 | 1,270 | 36,022 | 168.0s *(pre-cap)* | 1.90ms |
| Gemini 4 | `go` | Passed | True (1) | 121 | 956 | 4,112 | 23.2s | 1.84ms |
| Gemini 4 | `python` | Passed | True (1) | 63 | 584 | 4,832 | 25.8s | 3.59ms |

---

## Key Takeaways

1. **Removing target-language hints lowers cognitive friction:**
   - **DeepSeek `H10`**: moving from `dens_zero_shot` to `dens_pure` turned `att=2` into **`Pass@1`**, cut total tokens from `17,219` to **`5,493` (−68%)**, and cut LLM latency from `30.5s` to **`9.7s`**.
   - **Gemini 4 `H10` & `H11`**: `dens_pure` achieved **`2/2 Pass@1`** with **34% and 26% fewer total tokens** than `dens_zero_shot`, **38% and 34% fewer output tokens than Go**, and **runtime speeds matching or beating Go** (`1.074ms` vs `1.84ms` on `H11`, `22.3ms` vs `116.9ms` Python on `H10`).
2. **A target-blind manual acts as an abstraction-leak detector for the compiler:**
   Before `dens_pure`, telling models about Go masked four real compiler gaps because models silently fell back to Go types (`int64(0)`, `make([]int64, ...)`, trailing `return nil`). When DeepSeek took Dens seriously in `dens_pure`, it wrote:
   - `VAR accounts:map[string]i64`
   - `make([]i64, cap)` and `make(map[s]i64)`
   - `i64(0)`
   - `F transferAtomic(...)->?` without an explicit trailing `R`
   Fixing all four in `parser-v2` + `codegen` (`faa63f3`) immediately turned DeepSeek's `H10` into `Pass@1` and fixed the exact `#397` snippet.
3. **Beware misleading metrics on low-level primitives:**
   Our initial `isReplaceableGo` heuristic penalized `defer`, `sync.`, `make(chan`, and `<-` as "Go boilerplate", making concurrency tasks show `19%–29%` Dens usage even when following `pure.md` faithfully (until native lock/channel macros exist). We narrowed `isReplaceableGo` to constructs that genuinely have a Dens form (`if`/`else`/`switch`, `return`, `var`, `append(`, `errors.New(`).

## Honest Caveats & Next Steps

- **Confounder — manual length:** `docs/manual/pure.md` (~1.8k tokens) is also shorter than `docs/manual/core.md` + few-shot examples (~3.5k–5.5k tokens). Part of the `totTok` savings comes from a tighter prompt, while the `Pass@1` jump (`DeepSeek H10`, `Gemini H11` vs `dens_strict`) reflects reduced rule/syntax conflict.
- **Small sample so far:** These runs cover 2 concurrency benchmarks × 2 frontier/fast API models (`DeepSeek V4.1 Flash`, `Gemini 4`). Next step is running `dens_pure` vs `dens_zero_shot` across the full `H01`–`H11` suite and local `7B–30B` models.

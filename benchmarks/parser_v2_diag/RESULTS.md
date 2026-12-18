# Local-LLM Diagnostic Benchmark: `--legacy` (rc.8) vs `parser-v2`

- **Models:** `qwen2.5-coder:14b`, `qwen2.5-coder:7b` (local Ollama, `temperature=0.0`, max 4 repair cycles/task)
- **Tasks:** 5 controlled repair tasks (pre-committed before running)

## Model: `qwen2.5-coder:14b`

| Mode | Pass | Avg Repair Cycles | Total Output Tokens | Total LLM Time |
|---|---:|---:|---:|---:|
| `--legacy` (v0.9.0-rc.8 regex) | **3/5** | 2.40 | 1444 | 180.6s |
| **`parser-v2` (AST + E001–E020)** | **4/5** | **1.60** | **901** | **98.3s** |

| Task | Legacy Pass | Legacy Cycles / Tokens | `parser-v2` Pass | `parser-v2` Cycles / Tokens |
|---|---:|---:|---:|---:|
| `T1_FAIL_NON_ERR` | PASS | 1 / 118 | PASS | 1 / 118 |
| `T2_FIELD_TYPO_PIPE` | PASS | 1 / 110 | PASS | 1 / 110 |
| `T3_DIRECT_FIELD_AND_TX` | PASS | 2 / 201 | PASS | 1 / 99 |
| `T4_ARITY_AND_FSM_TYPO` | FAIL | 4 / 427 | FAIL | 4 / 427 |
| `T5_NESTED_COALESCE_PIPE_ARG` | FAIL | 4 / 588 | PASS | 1 / 147 |

- **`--legacy` failure clusters (`qwen2.5-coder:14b`):** `GO_ARITY`: 1, `GO_FIELD_OR_UNDEF`: 6, `OTHER`: 7
- **`parser-v2` failure clusters (`qwen2.5-coder:14b`):** `E001,E002`: 1, `E003`: 2, `E014,E015`: 1, `E018,E019`: 1, `OTHER`: 4

## Model: `qwen2.5-coder:7b`

| Mode | Pass | Avg Repair Cycles | Total Output Tokens | Total LLM Time |
|---|---:|---:|---:|---:|
| `--legacy` (v0.9.0-rc.8 regex) | **3/5** | 2.20 | 1321 | 46.4s |
| **`parser-v2` (AST + E001–E020)** | **4/5** | **1.60** | **954** | **22.7s** |

| Task | Legacy Pass | Legacy Cycles / Tokens | `parser-v2` Pass | `parser-v2` Cycles / Tokens |
|---|---:|---:|---:|---:|
| `T1_FAIL_NON_ERR` | PASS | 1 / 118 | PASS | 1 / 118 |
| `T2_FIELD_TYPO_PIPE` | PASS | 1 / 110 | PASS | 1 / 110 |
| `T3_DIRECT_FIELD_AND_TX` | FAIL | 4 / 405 | FAIL | 4 / 477 |
| `T4_ARITY_AND_FSM_TYPO` | PASS | 1 / 100 | PASS | 1 / 102 |
| `T5_NESTED_COALESCE_PIPE_ARG` | FAIL | 4 / 588 | PASS | 1 / 147 |

- **`--legacy` failure clusters (`qwen2.5-coder:7b`):** `GO_ARITY`: 1, `GO_FIELD_OR_UNDEF`: 6, `OTHER`: 6
- **`parser-v2` failure clusters (`qwen2.5-coder:7b`):** `E001,E002`: 1, `E003`: 2, `E014`: 1, `E014,E015`: 1, `E018,E019`: 1, `GO_FIELD_OR_UNDEF`: 3

## Honest Limits
- Small controlled repair benchmark (`n=1` per task at `temp=0.0`, 5 tasks, local models: qwen2.5-coder:14b, qwen2.5-coder:7b).
- Measures compiler-feedback repair efficiency, not from-scratch architectural capability.

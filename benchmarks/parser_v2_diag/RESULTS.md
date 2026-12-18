# Local-LLM Diagnostic Benchmark: `--legacy` (rc.8) vs `parser-v2`

- **Model:** `qwen2.5-coder:14b` (local Ollama, `temperature=0.0`, max 4 repair cycles/task)
- **Tasks:** 5 controlled repair tasks (pre-committed before running)

## Summary

| Mode | Pass | Avg Repair Cycles | Total Output Tokens | Total LLM Time |
|---|---:|---:|---:|---:|
| `--legacy` (v0.9.0-rc.8 regex) | **3/5** | 2.40 | 1416 | 163.4s |
| **`parser-v2` (AST + E001–E019)** | **3/5** | **2.20** | **1270** | **145.6s** |

## Per-Task Breakdown

| Task | Legacy Pass | Legacy Cycles / Tokens | `parser-v2` Pass | `parser-v2` Cycles / Tokens |
|---|---:|---:|---:|---:|
| `T1_FAIL_NON_ERR` | PASS | 1 / 118 | FAIL | 4 / 528 |
| `T2_FIELD_TYPO_PIPE` | PASS | 1 / 110 | PASS | 1 / 110 |
| `T3_DIRECT_FIELD_AND_TX` | PASS | 2 / 201 | PASS | 1 / 99 |
| `T4_ARITY_AND_FSM_TYPO` | FAIL | 4 / 399 | FAIL | 4 / 386 |
| `T5_NESTED_COALESCE_PIPE_ARG` | FAIL | 4 / 588 | PASS | 1 / 147 |

## Intermediate Failure Clustering

- **`--legacy` (post-transpilation Go errors):** `GO_FIELD_OR_UNDEF`: 8, `OTHER`: 6
- **`parser-v2` (pre-transpilation AST diagnostics):** `E001,E002`: 1, `E003`: 2, `E014,E015`: 1, `E018,E019`: 1, `GO_FIELD_OR_UNDEF`: 8

## Honest Limits
- Small controlled repair benchmark (`n=1` per task at `temp=0.0`, 5 tasks, single 14B local model `qwen2.5-coder:14b`).
- Measures compiler-feedback repair efficiency, not from-scratch architectural capability.

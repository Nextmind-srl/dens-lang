# Multi-App Quantized Context A/B Maintenance Benchmark

Cold-start A/B benchmark extending `benchmarks/quantized_s3_ab` across **three Dens apps of different scale and domain** (commit `0c62b16`), measuring **Arm A (`full_repo`)** vs **Arm B (`quantized` via `dens context <app> <sym> --budget 1200`)** on local Ollama models (`qwen2.5-coder:14b` and `qwen2.5-coder:7b`).

## 1. Benchmark Setup & App Sizes

- **Models:** `qwen2.5-coder:14b`, `qwen2.5-coder:7b` (`temperature = 0.0`, `max_attempts = 2`).
- **Arms:**
  - **Arm A (`full_repo`):** All `.dens` source files of the target app (`num_ctx = 28672`).
  - **Arm B (`quantized`):** `bin/dens.exe context <app_dir> <symbol> --budget 1200 [--edit-sig]` (`num_ctx = 4096`).
- **Apps & Tasks (20 total cold runs = 5 tasks × 2 arms × 2 models):**
  - `examples/s3_server` (**72,058 chars** full): `M1_CANNED_ACL` (`cannedAcl`, 1,597 chars quantized), `M2_PRECOND_MAX_SIZE` (`putPrecondErr --edit-sig`, 1,703 chars), `M3_PUTKEY_STORAGE_CLASS` (`putKey`, 4,450 chars).
  - `examples/todobackend` (**4,007 chars** full): `T1_TODO_ORDER_VALIDATION` (`patchTodo`, 1,058 chars quantized — validate negative `"order"` field returns `422`).
  - `examples/petstore` (**12,926 chars** full): `P1_FINDBYSTATUS_MULTI` (`findByStatus`, 752 chars quantized — case-insensitive comma-separated `status` filtering).

---

## 2. Aggregate Summary (by Model × Arm)

| Model | Arm | Pass@1 | Pass@2 | Sum Att-1 Prompt Tok | Total Tok (all attempts) | Att-1 Prompt Reduction | Total Wall Time | Speedup vs `full_repo` |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| `qwen2.5-coder:14b` | `full_repo` | **5/5 (100%)** | **5/5 (100%)** | 73,804 | 75,059 | — | 603.4 s | — |
| `qwen2.5-coder:14b` | `quantized` | **5/5 (100%)** | **5/5 (100%)** | **5,451** | **6,674** | **-92.6%** | **153.7 s** | **3.93x faster (-74.5%)** |
| `qwen2.5-coder:7b` | `full_repo` | **5/5 (100%)** | **5/5 (100%)** | 73,804 | 74,990 | — | 74.0 s | — |
| `qwen2.5-coder:7b` | `quantized` | **3/5 (60.0%)** | **3/5 (60.0%)** | **5,451** | 11,472 | **-92.6%** | **58.2 s** | **1.27x faster (-21.4%)** |

### By App (Pass@1 & Prompt Token Reduction)

| App | Full Chars | Tasks | 14B `full_repo` | 14B `quantized` | 7B `full_repo` | 7B `quantized` | Att-1 Prompt Tok (`full` -> `quantized`) | Reduction |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| `examples/s3_server` | 72,058 | 3 (`M1,M2,M3`) | 3/3 | 3/3 | 3/3 | 1/3 | 67,491 -> 4,042 | **-94.0%** |
| `examples/todobackend` | 4,007 | 1 (`T1`) | 1/1 | 1/1 | 1/1 | **1/1** | 1,636 -> 770 | **-52.9%** |
| `examples/petstore` | 12,926 | 1 (`P1`) | 1/1 | 1/1 | 1/1 | **1/1** | 4,677 -> 639 | **-86.3%** |

---

## 3. Per-Run Breakdown

| Model | App | Task | Arm | Pass@1 | Att-1 Prompt Tok | Total Tok | Prompt Reduction | Wall (ms) | Notes |
|---|---|---|---:|---:|---:|---:|---:|---:|---|
| `qwen2.5-coder:14b` | `s3_server` | `M1_CANNED_ACL` | `full_repo` | PASS | 22,443 | 22,548 | — | 106,123 | |
| `qwen2.5-coder:14b` | `s3_server` | `M1_CANNED_ACL` | `quantized` | PASS | 998 | 1,110 | -95.6% | 23,004 | |
| `qwen2.5-coder:14b` | `s3_server` | `M2_PRECOND_MAX_SIZE` | `full_repo` | PASS | 22,504 | 22,790 | — | 94,922 | |
| `qwen2.5-coder:14b` | `s3_server` | `M2_PRECOND_MAX_SIZE` | `quantized` | PASS | 992 | 1,272 | -95.6% | 31,859 | `--edit-sig` |
| `qwen2.5-coder:14b` | `s3_server` | `M3_PUTKEY_STORAGE_CLASS` | `full_repo` | PASS | 22,544 | 23,124 | — | 312,129 | |
| `qwen2.5-coder:14b` | `s3_server` | `M3_PUTKEY_STORAGE_CLASS` | `quantized` | PASS | 2,052 | 2,589 | -90.9% | 64,933 | |
| `qwen2.5-coder:14b` | `todobackend` | `T1_TODO_ORDER_VALIDATION` | `full_repo` | PASS | 1,636 | 1,752 | — | 34,913 | |
| `qwen2.5-coder:14b` | `todobackend` | `T1_TODO_ORDER_VALIDATION` | `quantized` | PASS | 770 | 886 | -52.9% | 13,912 | |
| `qwen2.5-coder:14b` | `petstore` | `P1_FINDBYSTATUS_MULTI` | `full_repo` | PASS | 4,677 | 4,845 | — | 55,314 | |
| `qwen2.5-coder:14b` | `petstore` | `P1_FINDBYSTATUS_MULTI` | `quantized` | PASS | 639 | 817 | -86.3% | 19,960 | |
| `qwen2.5-coder:7b` | `s3_server` | `M1_CANNED_ACL` | `full_repo` | PASS | 22,443 | 22,560 | — | 32,214 | |
| `qwen2.5-coder:7b` | `s3_server` | `M1_CANNED_ACL` | `quantized` | FAIL | 998 | 2,463 | -95.6% | 14,091 | Returned raw `h` instead of `norm` |
| `qwen2.5-coder:7b` | `s3_server` | `M2_PRECOND_MAX_SIZE` | `full_repo` | PASS | 22,504 | 22,774 | — | 10,706 | |
| `qwen2.5-coder:7b` | `s3_server` | `M2_PRECOND_MAX_SIZE` | `quantized` | PASS | 992 | 1,290 | -95.6% | 7,939 | `--edit-sig` |
| `qwen2.5-coder:7b` | `s3_server` | `M3_PUTKEY_STORAGE_CLASS` | `full_repo` | PASS | 22,544 | 23,094 | — | 20,758 | |
| `qwen2.5-coder:7b` | `s3_server` | `M3_PUTKEY_STORAGE_CLASS` | `quantized` | FAIL | 2,052 | 6,037 | -90.9% | 28,732 | Transpile/build error (`test_ms` ~195ms) |
| `qwen2.5-coder:7b` | `todobackend` | `T1_TODO_ORDER_VALIDATION` | `full_repo` | PASS | 1,636 | 1,752 | — | 4,099 | |
| `qwen2.5-coder:7b` | `todobackend` | `T1_TODO_ORDER_VALIDATION` | `quantized` | PASS | 770 | 886 | -52.9% | 3,163 | |
| `qwen2.5-coder:7b` | `petstore` | `P1_FINDBYSTATUS_MULTI` | `full_repo` | PASS | 4,677 | 4,810 | — | 6,215 | |
| `qwen2.5-coder:7b` | `petstore` | `P1_FINDBYSTATUS_MULTI` | `quantized` | PASS | 639 | 796 | -86.3% | 4,264 | |

---

## 4. Key Findings

1. **Direct answer on `qwen2.5-coder:7b` generalization:** The `7b` quantized drop **did NOT generalize** to small/medium REST/CRUD apps:
   - `7b quantized` solved **both new tasks on Attempt 1** (`T1_TODO_ORDER_VALIDATION` on `todobackend` with `-52.9%` prompt tokens, and `P1_FINDBYSTATUS_MULTI` on `petstore` with `-86.3%` prompt tokens even without `findByTags` in Hop-1).
   - `7b quantized` failed exclusively on the two `s3_server` tasks (`M1_CANNED_ACL`: logic slip returning `h` instead of `norm`; `M3_PUTKEY_STORAGE_CLASS`: dense 37-line `putKey` build error + truncated compiler feedback).
2. **`qwen2.5-coder:14b` achieves 5/5 Pass@1 on both arms at 3.93x lower latency:** With clean quantized context (`5,451` vs `73,804` prompt tokens, **-92.6%**), `14b` scored **5/5 Pass@1** across all three apps while cutting end-to-end runtime from **10.1 minutes (`603.4 s`) down to 2.6 minutes (`153.7 s`)**.

---

## 5. Reproducibility

```bash
python benchmarks/quantized_multiapp_ab/run_ab.py
```

Raw per-attempt metrics and exact error logs are saved in [`raw_results.json`](./raw_results.json).

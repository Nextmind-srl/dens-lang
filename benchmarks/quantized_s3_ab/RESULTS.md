# Quantized Context A/B Maintenance Benchmark (`examples/s3_server`)

Cold-start A/B benchmark measuring **Arm A (`full_repo`)** vs **Arm B (`quantized` via `dens context`)** on real single-symbol maintenance tasks inside `examples/s3_server` (`72,058` chars across 7 `.dens` files, commit `bfcde39`).

## 1. Benchmark Setup

- **Target codebase:** `examples/s3_server` (`01_model.dens` .. `07_post_object.dens`, 72,058 chars raw source).
- **Arms:**
  - **Arm A (`full_repo`):** All 7 `.dens` files supplied verbatim in the prompt (`num_ctx = 28672`, `temperature = 0.0`, `max_attempts = 2`).
  - **Arm B (`quantized`):** Output of `bin/dens.exe context ./examples/s3_server <symbol> --budget 1200 [--edit-sig]` (`num_ctx = 4096`, `temperature = 0.0`, `max_attempts = 2`).
- **Models (local Ollama):**
  - `qwen2.5-coder:14b`
  - `qwen2.5-coder:7b`
- **Verification:** Each candidate patch is spliced (brace-balanced replacement of the target `F <symbol>(...){...}`) into a clean temp copy of `examples/s3_server`, combined with hidden regression assertions appended to `06_test.dens`, and verified with `bin/dens.exe test .` (running the entire baseline S3 + multipart test suite plus the hidden task assertions). Baseline and reference patches are verified 100% passing before model execution.
- **Tasks:**
  1. `M1_CANNED_ACL` (`01_model.dens` / `cannedAcl`, `quantized` size: `1,597` chars): normalize input with `strings.TrimSpace(strings.ToLower(h))` and add `"log-delivery-write"` to allowed canned ACLs.
  2. `M2_PRECOND_MAX_SIZE` (`04_objects.dens` / `putPrecondErr`, flags: `--edit-sig`, `quantized` size: `1,703` chars): add optional `x-amz-if-max-size` precondition check using `strconv.ParseInt` while keeping caller compatibility (`commitObject`).
  3. `M3_PUTKEY_STORAGE_CLASS` (`04_objects.dens` / `putKey`, `quantized` size: `4,450` chars): validate optional `x-amz-storage-class` before blob streaming (`400 InvalidStorageClass`) and echo `ctx.Out["x-amz-storage-class"]` when non-empty and not `"STANDARD"`.

---

## 2. Aggregate Summary

| Model | Arm | Pass@1 | Pass@2 | Avg Att-1 Prompt Tok | Sum Att-1 Prompt Tok | Total Tok (all attempts) | Att-1 Prompt Reduction | Total Wall Time |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| `qwen2.5-coder:14b` | `full_repo` | **3/3 (100%)** | **3/3 (100%)** | 22,502 | 67,506 | 68,434 | — | 338.0 s |
| `qwen2.5-coder:14b` | `quantized` | **3/3 (100%)** | **3/3 (100%)** | **1,352** | **4,057** | **4,986** | **-94.0%** | 649.0 s* |
| `qwen2.5-coder:7b` | `full_repo` | **3/3 (100%)** | **3/3 (100%)** | 22,502 | 67,506 | 68,445 | — | 92.2 s |
| `qwen2.5-coder:7b` | `quantized` | **1/3 (33.3%)** | **1/3 (33.3%)** | **1,352** | **4,057** | 9,815 | **-94.0%** | **52.5 s** |

\* *Hardware note:* On the test host, `qwen2.5-coder:14b` splits across CPU/GPU (`34%/66%` at `4096` ctx; `48%/52%` at `28672` ctx). In `full_repo`, consecutive tasks shared the identical 22k-token repo prefix in Ollama's KV cache (M2 prompt eval completed in 81.5s), whereas `quantized` started immediately after a cold model reload (`Stopping...`). `qwen2.5-coder:7b` fits cleanly in GPU memory and ran 1.8x faster end-to-end on `quantized` (`52.5 s` vs `92.2 s`).

---

## 3. Per-Run Breakdown

| Model | Task | Arm | Pass@1 | Pass@2 | Att-1 Prompt Tok | Total Tok | Prompt Tok Reduction | Wall (ms) | Notes |
|---|---|---|---:|---:|---:|---:|---:|---:|---|
| `qwen2.5-coder:14b` | `M1_CANNED_ACL` | `full_repo` | PASS | PASS | 22,448 | 22,553 | — | 98,543 | |
| `qwen2.5-coder:14b` | `M1_CANNED_ACL` | `quantized` | PASS | PASS | 1,003 | 1,115 | **-95.5%** | 114,750 | |
| `qwen2.5-coder:14b` | `M2_PRECOND_MAX_SIZE` | `full_repo` | PASS | PASS | 22,509 | 22,795 | — | 81,539 | |
| `qwen2.5-coder:14b` | `M2_PRECOND_MAX_SIZE` | `quantized` | PASS | PASS | 997 | 1,277 | **-95.6%** | 233,255 | `--edit-sig` |
| `qwen2.5-coder:14b` | `M3_PUTKEY_STORAGE_CLASS` | `full_repo` | PASS | PASS | 22,549 | 23,086 | — | 157,956 | |
| `qwen2.5-coder:14b` | `M3_PUTKEY_STORAGE_CLASS` | `quantized` | PASS | PASS | 2,057 | 2,594 | **-90.9%** | 301,013 | |
| `qwen2.5-coder:7b` | `M1_CANNED_ACL` | `full_repo` | PASS | PASS | 22,448 | 22,565 | — | 33,529 | |
| `qwen2.5-coder:7b` | `M1_CANNED_ACL` | `quantized` | FAIL | FAIL | 1,003 | 2,473 | **-95.5%** | 15,827 | Returned raw `h` instead of `norm` |
| `qwen2.5-coder:7b` | `M2_PRECOND_MAX_SIZE` | `full_repo` | PASS | PASS | 22,509 | 22,779 | — | 10,730 | |
| `qwen2.5-coder:7b` | `M2_PRECOND_MAX_SIZE` | `quantized` | PASS | PASS | 997 | 1,295 | **-95.6%** | 7,989 | `--edit-sig` |
| `qwen2.5-coder:7b` | `M3_PUTKEY_STORAGE_CLASS` | `full_repo` | PASS | PASS | 22,549 | 23,101 | — | 47,916 | |
| `qwen2.5-coder:7b` | `M3_PUTKEY_STORAGE_CLASS` | `quantized` | FAIL | FAIL | 2,057 | 6,047 | **-90.9%** | 28,675 | Transpile/build error (`test_ms` ~247ms) |

---

## 4. Key Findings & Honest Takeaways

1. **Zero accuracy loss on 14B with -94.0% prompt tokens:** `qwen2.5-coder:14b` solved **3/3 tasks on Attempt 1** under both arms while cutting prompt tokens from `67,506` (`full_repo`) down to `4,057` (`quantized`, **-94.0%**, or **-92.7%** including completion tokens: `68,434` vs `4,986`).
2. **Smaller 7B model loses robustness when repo examples are absent:** `qwen2.5-coder:7b` scored **3/3 Pass@1** with `full_repo` (where surrounding Dens idioms act as implicit few-shot examples) but dropped to **1/3 Pass@1** with `quantized`:
   - In `M1_CANNED_ACL`, it failed the hidden assertion (`aclNorm: got "  Log-Delivery-Write ", want "log-delivery-write"`) — a logic slip returning `h` instead of `norm` — and repeated the same output at `temperature = 0` on attempt 2.
   - In `M3_PUTKEY_STORAGE_CLASS`, `dens test .` failed quickly in the build stage (`~247 ms`). Additionally, because `run_ab.py` passed only the last 25 lines of `dens test` output as feedback while `dens` appended the transpiled Go function tail below the compiler diagnostic, attempt 2 received insufficient diagnostic context and emitted an identical 539-token retry.
3. **Empirical validation of `char/4` estimator drift:** In `M3_PUTKEY_STORAGE_CLASS`, `dens context ... putKey --budget 1200` emitted `4,450 chars` (`~1,112` estimated tokens at `char/4`), yet Ollama's Qwen BPE tokenizer counted `2,057` total prompt tokens (~`1,837` context tokens after subtracting ~220 system/task tokens — **~1.65x higher than `char/4`** on syntax-dense Dens/Go code). Replacing `char/4` with a real tokenizer count (`cl100k_base` / tiktoken) for Hop-0/Hop-1 budget enforcement is therefore justified if strict model context ceilings must hold empirically.

---

## 5. Reproducibility

From the repository root (with Ollama running `qwen2.5-coder:14b` and `qwen2.5-coder:7b`):

```bash
python benchmarks/quantized_s3_ab/run_ab.py
```

Raw per-attempt metrics and exact error outputs are stored in [`raw_results.json`](./raw_results.json).

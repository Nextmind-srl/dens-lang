# Dens v0.3 — Multi-Language LLM Benchmark Report (6 Models, Full Run)

- **Generated:** 2026-12-14 07:53:07
- **Total Completed Runs:** 250 (excl. `API_ERROR` quota/timeout runs: 30)
- **`API_ERROR` Excluded from Quality Averages:** `Ollama Local Qwen2.5-Coder 7B` (2), `qwen2.5-coder:14b` (28)

---

## 1. Comparative Matrix (Model × Language — Valid Runs)

| Model | Language | Valid Runs | Pass@1 | Pass@3 | Avg Prompt | Avg Cached | Avg Out (Billed) | **Avg Code Tok** | Avg Thinking | Avg Lines | Avg Latency |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Gemini 3.8 Flash | `dens_few_shot` | 8/8 | **62%** | **100%** | 4398 | 85 | 897 | **354** | 543 | 51 | 48.2s |
| Gemini 3.8 Flash | `dens_zero_shot` | 8/8 | **25%** | **100%** | 5923 | 0 | 1540 | **438** | 1102 | 67 | 57.9s |
| Gemini 3.8 Flash | `go` | 8/8 | **75%** | **100%** | 1352 | 0 | 4048 | **2021** | 2027 | 319 | 35.8s |
| Gemini 3.8 Flash | `java` | 8/8 | **100%** | **100%** | 201 | 0 | 2871 | **2783** | 88 | 277 | 27.6s |
| Gemini 3.8 Flash | `python` | 8/8 | **75%** | **100%** | 1449 | 0 | 3474 | **1984** | 1490 | 223 | 34.1s |
| Gemini 3.8 Flash | `typescript` | 8/8 | **88%** | **100%** | 402 | 0 | 2243 | **1662** | 581 | 210 | 24.0s |
| Ollama Dens-Coder 7B (Fine-Tuned) | `dens_few_shot` | 8/8 | **12%** | **25%** | 1457 | 1092 | 831 | **207** | 624 | 26 | 21.3s |
| Ollama Dens-Coder 7B (Fine-Tuned) | `dens_zero_shot` | 8/8 | **12%** | **25%** | 1520 | 273 | 855 | **212** | 644 | 26 | 21.6s |
| Ollama Dens-Coder 7B (Fine-Tuned) | `go` | 8/8 | **12%** | **25%** | 1505 | 335 | 1331 | **392** | 939 | 64 | 31.3s |
| Ollama Dens-Coder 7B (Fine-Tuned) | `java` | 8/8 | **0%** | **0%** | 2168 | 443 | 1356 | **438** | 918 | 44 | 33.4s |
| Ollama Dens-Coder 7B (Fine-Tuned) | `python` | 8/8 | **38%** | **50%** | 1025 | 228 | 844 | **333** | 511 | 40 | 19.9s |
| Ollama Dens-Coder 7B (Fine-Tuned) | `typescript` | 8/8 | **0%** | **12%** | 1990 | 417 | 1072 | **306** | 765 | 36 | 25.5s |
| Ollama Local Qwen2.5-Coder 7B | `dens_few_shot` | 8/8 | **0%** | **0%** | 8789 | 6618 | 1142 | **264** | 879 | 39 | 30.1s |
| Ollama Local Qwen2.5-Coder 7B | `dens_zero_shot` | 7/8 | **0%** | **0%** | 7956 | 5099 | 1821 | **369** | 1453 | 44 | 47.0s |
| Ollama Local Qwen2.5-Coder 7B | `go` | 8/8 | **25%** | **25%** | 2253 | 304 | 2142 | **618** | 1524 | 101 | 50.2s |
| Ollama Local Qwen2.5-Coder 7B | `java` | 8/8 | **50%** | **50%** | 1245 | 217 | 1242 | **582** | 660 | 68 | 28.8s |
| Ollama Local Qwen2.5-Coder 7B | `python` | 8/8 | **38%** | **50%** | 1306 | 221 | 1082 | **512** | 570 | 67 | 25.2s |
| Ollama Local Qwen2.5-Coder 7B | `typescript` | 7/8 | **57%** | **71%** | 953 | 159 | 889 | **499** | 390 | 69 | 20.6s |
| OpenCode DeepSeek V4.1 Flash (Go) | `dens_few_shot` | 4/8 | **75%** | **100%** | 3480 | 0 | 2517 | **205** | 2311 | 31 | 18.8s |
| OpenCode DeepSeek V4.1 Flash (Go) | `dens_zero_shot` | 4/8 | **50%** | **100%** | 3996 | 0 | 9863 | **218** | 9644 | 32 | 72.7s |
| OpenCode DeepSeek V4.1 Flash (Go) | `go` | 4/8 | **100%** | **100%** | 209 | 0 | 8041 | **1437** | 6603 | 231 | 48.1s |
| OpenCode DeepSeek V4.1 Flash (Go) | `java` | 4/8 | **100%** | **100%** | 221 | 0 | 5010 | **1304** | 3706 | 136 | 38.9s |
| OpenCode DeepSeek V4.1 Flash (Go) | `python` | 4/8 | **100%** | **100%** | 209 | 0 | 6088 | **1103** | 4984 | 148 | 41.5s |
| OpenCode DeepSeek V4.1 Flash (Go) | `typescript` | 4/8 | **100%** | **100%** | 223 | 0 | 6858 | **852** | 6006 | 132 | 58.0s |
| OpenCode Kimi K3 (Go) | `dens_few_shot` | 6/8 | **83%** | **100%** | 3036 | 1067 | 3661 | **218** | 3442 | 27 | 33.9s |
| OpenCode Kimi K3 (Go) | `dens_zero_shot` | 6/8 | **83%** | **100%** | 3130 | 1280 | 4852 | **318** | 4533 | 51 | 45.5s |
| OpenCode Kimi K3 (Go) | `go` | 6/8 | **100%** | **100%** | 271 | 0 | 7475 | **1822** | 5653 | 293 | 64.1s |
| OpenCode Kimi K3 (Go) | `java` | 5/8 | **100%** | **100%** | 280 | 0 | 6213 | **1391** | 4822 | 150 | 54.9s |
| OpenCode Kimi K3 (Go) | `python` | 6/8 | **100%** | **100%** | 272 | 0 | 6862 | **1692** | 5169 | 212 | 66.0s |
| OpenCode Kimi K3 (Go) | `typescript` | 5/8 | **100%** | **100%** | 278 | 0 | 3716 | **674** | 3042 | 99 | 32.7s |
| qwen2.5-coder:14b | `dens_few_shot` | 4/8 | **0%** | **25%** | 7708 | 6930 | 776 | **208** | 567 | 30 | 226.2s |
| qwen2.5-coder:14b | `dens_zero_shot` | 4/8 | **0%** | **0%** | 8288 | 5610 | 850 | **196** | 653 | 30 | 206.6s |
| qwen2.5-coder:14b | `go` | 3/8 | **67%** | **67%** | 1054 | 202 | 1310 | **532** | 779 | 82 | 155.0s |
| qwen2.5-coder:14b | `java` | 3/8 | **67%** | **67%** | 707 | 134 | 862 | **568** | 295 | 69 | 96.8s |
| qwen2.5-coder:14b | `python` | 3/8 | **100%** | **100%** | 200 | 9 | 458 | **416** | 42 | 48 | 49.8s |
| qwen2.5-coder:14b | `typescript` | 3/8 | **33%** | **33%** | 1525 | 261 | 1218 | **504** | 714 | 66 | 140.6s |

## 2. Dens Code Compression (Frontier Models — `dens_few_shot` vs Others)

| Model | Dens Code Tok | Go Code Tok (**Saving**) | Java Code Tok (**Saving**) | Python Code Tok (**Saving**) | TS Code Tok (**Saving**) |
|---|---:|---:|---:|---:|---:|
| Gemini 3.8 Flash | **354** | 2021 (**-83%**) | 2783 (**-87%**) | 1984 (**-82%**) | 1662 (**-79%**) |
| OpenCode Kimi K3 (Go) | **218** | 1822 (**-88%**) | 1391 (**-84%**) | 1692 (**-87%**) | 674 (**-68%**) |
| OpenCode DeepSeek V4.1 Flash (Go) | **205** | 1437 (**-86%**) | 1304 (**-84%**) | 1103 (**-81%**) | 852 (**-76%**) |

## 3. Error Category Breakdown (All Completed Runs)

| Model | Language | SYNTAX | TYPE | COMPILE | TEST_FAIL | TIMEOUT | API_ERR |
|---|---|---:|---:|---:|---:|---:|---:|
| Ollama Dens-Coder 7B (Fine-Tuned) | `dens_few_shot` | 5 | 0 | 0 | 1 | 0 | 0 |
| Ollama Dens-Coder 7B (Fine-Tuned) | `dens_zero_shot` | 4 | 0 | 0 | 2 | 0 | 0 |
| Ollama Dens-Coder 7B (Fine-Tuned) | `go` | 0 | 1 | 5 | 0 | 0 | 0 |
| Ollama Dens-Coder 7B (Fine-Tuned) | `java` | 0 | 1 | 3 | 4 | 0 | 0 |
| Ollama Dens-Coder 7B (Fine-Tuned) | `python` | 0 | 0 | 1 | 2 | 1 | 0 |
| Ollama Dens-Coder 7B (Fine-Tuned) | `typescript` | 2 | 0 | 1 | 4 | 0 | 0 |
| Ollama Local Qwen2.5-Coder 7B | `dens_few_shot` | 2 | 0 | 1 | 5 | 0 | 0 |
| Ollama Local Qwen2.5-Coder 7B | `dens_zero_shot` | 5 | 0 | 0 | 2 | 0 | 1 |
| Ollama Local Qwen2.5-Coder 7B | `go` | 0 | 0 | 2 | 3 | 1 | 0 |
| Ollama Local Qwen2.5-Coder 7B | `java` | 0 | 0 | 1 | 2 | 1 | 0 |
| Ollama Local Qwen2.5-Coder 7B | `python` | 0 | 0 | 1 | 2 | 1 | 0 |
| Ollama Local Qwen2.5-Coder 7B | `typescript` | 1 | 0 | 0 | 1 | 0 | 1 |
| qwen2.5-coder:14b | `dens_few_shot` | 1 | 0 | 0 | 2 | 0 | 4 |
| qwen2.5-coder:14b | `dens_zero_shot` | 4 | 0 | 0 | 0 | 0 | 4 |
| qwen2.5-coder:14b | `go` | 0 | 0 | 0 | 1 | 0 | 5 |
| qwen2.5-coder:14b | `java` | 0 | 0 | 0 | 1 | 0 | 5 |
| qwen2.5-coder:14b | `python` | 0 | 0 | 0 | 0 | 0 | 5 |
| qwen2.5-coder:14b | `typescript` | 0 | 0 | 0 | 2 | 0 | 5 |

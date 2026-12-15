# WORKLOG — RealWorld in Dens (14/12/2026, Claude Opus 5.5)

Ambiente: sandbox cloud (Go 1.24, Node 22, Python 3.13), transpiler compilato dai sorgenti del repo.
Sul PC di Marco la VM di `device_bash` non ha Go, quindi build e test sono stati fatti nel sandbox e i file copiati in `demo/`.

| Tappa | Cosa | Tentativi | Note |
|---|---|---|---|
| 0 | Lettura specifica | – | La collection Postman è "legacy": la fonte di verità è Hurl, con collection Bruno generata. Uso Bruno (`@usebruno/cli`); il binario Hurl scaricato non era eseguibile nel sandbox. |
| 1 | Estensioni transpiler 1–5 (status, error hook, schema Token, ReqCtx.Body + J.present/strs, [lock]) | 1 | `go test ./internal/...` verde |
| 2 | App Dens (5 file, 372 righe) | 4 build | Errori: parametro di tipo funzione (gap aperto), `any{}`, `HTTPErrorBody :=`, `R` nelle closure, `me(ctx)!` su `->?T`, `FAIL => pwErr` → estensioni 6–11 |
| 3 | Suite ufficiale sull'app Dens | **1** | 157/157 al primo giro |
| 4 | Test inline Dens (`06_test.dens`: helpers + flusso API con httptest) | 1 | PASS |
| 5 | Regressione | 1 | 13 test codegen, 32/32 vecchie soluzioni, harness e bench_arena compilano |
| 6 | Baseline Go puro (stdlib, 616 righe) | 1 | 157/157 |
| 7 | FastAPI stesso design (316 righe) | 1 | 157/157 |
| 8 | Benchmark (`bench/run_benchmark.py`) | 2 | tiktoken non scarica i dati (host bloccato): fallback a `gpt-tokenizer` (npm, stessa codifica cl100k_base) |

| 9 | v0.8b: chiusi 7 gap (tabella in GAPS.md), app Dens riscritta con i nuovi costrutti | 3 build | 4.027 → 3.425 token; suite 157/157 |
| 10 | Stessi refactoring di stile su Go e FastAPI | 1 | Go 5.642 → 5.470, FastAPI 3.776 → 3.702; 157/157 |
| 11 | Benchmark: trovato costo di parsing ripetuto in `J.*` | 1 | cache in `builtins.go`; POST Dens 14.700 → 27.400 req/s |

| 12 | SQLite sul PC: Go 1.27.4 ricompilato per la VM Linux, moduli dalla cache di Windows (accesso in sola lettura), `dens` compilato lì | 3 build | STORE: colonne JSON, railway multi-valore, `R f()` inoltrato; 157/157 |
| 13 | Ripetizioni: `J.sub`, `J.str(..., default)`; /tags deduplica in un passaggio | 1 | 3.426 token, 157/157 |
| 14 | Manuale, HELPDEV (sezione 9 HTTP, verificata con `dens test`), dataset v0.7 con famiglia `http`, harness e Modelfile.v07 allineati | 1 | |

Tempo totale: circa 2 ore e 30 minuti.
| 15 | `QUERY` tipizzata (join/aggregati, parametri per nome); app SQLite senza N+1; prova sul PC | 3 | GET /articles 407 → 1.937 req/s; 157/157 |
| 16 | FINAL_REPORT.md (tabelle, stime di costo, limiti) | 1 | |

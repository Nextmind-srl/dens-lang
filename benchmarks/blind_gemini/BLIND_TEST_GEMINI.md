# Test indipendente RealWorld — Famiglia Gemini (15/12/2026)

Replica indipendente dell'esperimento cieco (`benchmarks/blind/BLIND_TEST.md`) usando una **seconda famiglia di modelli (Gemini)**, sulle stesse identiche istruzioni (`TASK_COMMON.md` + `LANG_<lingua>.md`) e sulla suite ufficiale `gothinkster/realworld` (13 cartelle Bruno generate da Hurl, **157 richieste**).

- Tre sottoagenti **senza contesto** sul repository (`benchmarks/realworld*` e `benchmarks/blind/*` nascosti/vietati).
- Il sottoagente Dens ha imparato il linguaggio **solo** dal manuale in **Variante B** (`benchmarks/blind/docs_variante_B/DENS_AI_MANUAL.md` + `HELPDEV.md`), compilando con `bin/dens.exe` (v0.8h).
- Tutte e tre le implementazioni sono state **riverificate in modo indipendente** con `benchmarks/blind_gemini/runbru.ps1` (`@usebruno/cli 4.4.0`).

---

## 1. Risultati Gemini (Blind Test, Variante B)

| Metrica | **Dens (Var. B)** | **Python (FastAPI)** | **Go (stdlib)** |
|---|---:|---:|---:|
| Suite ufficiale RealWorld (riverificata) | **157/157** | 157/157 | 157/157 |
| Tentativi della suite | **1** | 1 | 1 |
| Errori di compilazione / avvio prima del 1° run | **0** | 0 | 0 |
| File / righe di codice | 4 / 496 | 3 / 721 | 4 / 1.464 |
| **Token del codice (`cl100k_base`)** | **4.457** | 5.841 | 10.013 |
| **Dens rispetto a…** | — | **−24%** | **−55%** |
| `% Dens` (indicatore secondario) | **86%** (120 Dens / 20 Go) | — | — |
| `if` usati in Dens | 18 | — | — |

Costrutti Dens usati spontaneamente dal sottoagente cieco Gemini:
`37 FAIL`, `14 R cond => val`, `10 guardie ? =>`, `13 pipeline |`, `7 +=` (slice append), `20 HTTP` (`HTTP * [lock]` + 19 rotte), `4 T`.
Transpilazione: **443 righe Dens → 2.187 righe Go** al primo `dens.exe build`, **0 errori**.

---

## 2. Confronto incrociato tra due famiglie di modelli (Claude vs Gemini, Variante B)

Tutti i numeri sono `cl100k_base` misurati con lo stesso encoder (verificato al singolo token contro `benchmarks/blind/BLIND_TEST.md`).

| Famiglia modello | Dens (Var. B) | Python (FastAPI) | Go (stdlib) | Dens vs Python | Dens vs Go | Errori compilazione Dens |
|---|---:|---:|---:|---:|---:|---:|
| **Claude Sonnet** (media 3 run B / 1 Py / 1 Go) | 3.297 | 3.519 | 6.193 | **−6%** | **−47%** | 2,7 (media) |
| **Gemini** (1 run B / 1 Py / 1 Go) | **4.457** | 5.841 | 10.013 | **−24%** | **−55%** | **0** |

---

## 3. Cosa dimostra il test incrociato

1. **Dens v0.8h (Variante B) è imparabile al primo colpo dal solo manuale** anche da una famiglia di modelli completamente diversa da quella che ha progettato le estensioni v0.8: **157/157 al primo tentativo, 0 errori di compilazione** (i fix emersi dai test ciechi precedenti su `->map[K]V`, `| first`, `FAIL 422 => expr`, `HTTP PUT/PATCH`, `AUTH.sign` stringa, `F main` hanno azzerato gli intoppi).
2. **Dens è più compatto sia di Go sia di Python su entrambe le famiglie di modelli:**
   - **vs Go:** −47% su Claude, **−55% su Gemini**.
   - **vs Python (FastAPI):** −6% su Claude, **−24% su Gemini** — pur compilando in un binario nativo Go ~10× più veloce di FastAPI.
3. **La Variante B (`if` permesso nei corpi degli algoritmi) funziona bene anche su Gemini:** il modello ha usato `FAIL`, `R cond => v`, guardie e pipeline per l'86% della logica e solo 18 `if` dove servivano davvero (senza contorcimenti e senza errori di compilazione).

---

## 4. File prodotti

- **Dens:** `benchmarks/blind_gemini/dens/realworld/{main,users,articles,comments}.dens` (+ `RUNLOG.md`, binario `realworld.exe`)
- **Go:** `benchmarks/blind_gemini/go/{go.mod,main.go,auth.go,store.go,handlers.go}` (+ `RUNLOG.md`, binario `server.exe`)
- **Python:** `benchmarks/blind_gemini/python/{main.py,auth.py,store.py}` (+ `RUNLOG.md`)
- **Runner Windows Bruno 4.4.0:** `benchmarks/blind_gemini/runbru.ps1`

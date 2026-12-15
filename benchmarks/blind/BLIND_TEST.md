# Test indipendente RealWorld (15/12/2026)

Tre sottoagenti **senza contesto** (stesso modello: Claude Sonnet 5.5), istruzioni identiche (`TASK_COMMON.md` + `LANG_<lingua>.md`):
scrivere da zero il backend RealWorld in memoria e farlo passare la suite ufficiale. Le implementazioni di Claude erano nascoste.
Il sottoagente Dens ha imparato il linguaggio **solo** da `DENS_AI_MANUAL.md` + `HELPDEV.md`.
Risultati riverificati da Claude ricompilando e rilanciando la suite su tutte e tre.

| | Dens | Go (stdlib) | Python (FastAPI) |
|---|---|---|---|
| Suite ufficiale | **157/157** | 157/157 | 157/157 |
| Tentativi della suite | 1 | 1 | 1 |
| Errori di compilazione prima del primo run | 3 | 0 | 0 |
| File / righe | 4 / 344 | 4 / 750 | 1 / 357 |
| **Token del codice** (cl100k) | **3.757** | 6.193 | **3.519** |
| Dens rispetto a… | — | **−39%** | **+7%** |
| `if`/`else`/`switch`/`var`/`return` in Dens | 0 | | |
| Token totali consumati dal sottoagente (lettura spec + manuale + lavoro) | 105.0k | 87.8k | 80.9k |
| Chiamate a strumenti / tempo | 15 / 162 s | 8 / 120 s | 6 / 98 s |

## Cosa dice
- **Dens si impara dal manuale**: un modello che non l'ha mai visto scrive un backend reale corretto al primo run della suite.
- **Contro Go** il risultato indipendente conferma quello di Claude (−39% contro −37%).
- **Contro Python** no: il Python cieco è più compatto del Dens cieco (+7%). Il −7% di Claude veniva da un Dens scritto da chi conosce
  il linguaggio a fondo (estensioni v0.8 appena fatte: `J.sub`, default di `J.str`, `.` nelle pipeline) e da un FastAPI scritto con lo stesso design.
- **Costo totale della generazione**: il sottoagente Dens ha consumato il 19% di token in più di Go e il 30% in più di Python
  (manuale da leggere + 3 cicli di errori di compilazione). È il costo da abbattere con manuale modulare e fine-tuning.

## Errori di compilazione incontrati dal sottoagente Dens (candidati per la v1)
1. `??` usato su una chiamata che non restituisce errore (`os.Getenv(...) ?? "8000"`): il modello si aspetta "default se vuoto".
2. Pipeline dentro una condizione di `FAIL` o di una guard: non supportata (la pipeline non è un'espressione).
3. `maps` non importato automaticamente.

## Run 2 (Dens, manuale aggiornato con i 3 fix)

| | Dens run 1 | Dens run 2 | Python | Go |
|---|---|---|---|---|
| Suite | 157/157 | 157/157 | 157/157 | 157/157 |
| Run della suite | 1 | 2 | 1 | 1 |
| Errori di compilazione | 3 | 2 | 0 | 0 |
| Token del codice | 3.757 | **3.637** | 3.519 | 6.193 |
| Token consumati dal sottoagente | 105.0k | 107.8k | 80.9k | 87.8k |

I tre errori del run 1 non si sono ripetuti. Il run 2 ha trovato:
- **un bug vero del transpiler**: `xs = xs | ?(...)` svuotava `xs` prima di filtrarlo (ogni delete cancellava tutto) → corretto (`TestV08fSelfPipeline`);
- pipeline come valore di una guard: lasciata non supportata di proposito (verrebbe eseguita anche a condizione falsa), ora il messaggio d'errore dice come fare;
- id utente: `AUTH.sign` vuole una stringa, il modello usava `int` (da chiarire nel manuale).

Conclusione: contro Go −41%; contro Python il divario si è ridotto da +7% a **+3%**. Il costo totale di generazione resta ~30% sopra Python:
è dominato dal manuale da leggere e dai giri di compilazione, non dal codice.

## Variante A (mai `if`) contro variante B (`if` permesso nei corpi degli algoritmi) — 3 sottoagenti ciechi per variante

Stesso modello, stesse istruzioni; l'unica differenza è la regola di stile nel manuale (`docs_variante_B/`). Suite riverificata da Claude: tutti 157/157.

| Run | Token codice | Righe | `if` usati | Errori di compilazione | Run della suite per il 157/157 | Token consumati |
|---|---|---|---|---|---|---|
| A · dens2 | 3.637 | 321 | 0 | 2 | 2 (bug del transpiler) | 107.8k |
| A · A3 | 3.500 | 337 | 0 | 4 | 1 | 95.4k |
| A · A4 | 3.601 | 342 | 2 | 1 | 1 (+2 a vuoto: server non avviato) | 102.9k |
| **A media** | **3.579** | 333 | 0,7 | 2,3 | | **102.0k** |
| B · B1 | 3.289 | 336 | 2 | 3 | 1 | 100.1k |
| B · B2 | 3.271 | 314 | 0 | 3 | 4 (main mancante, `tagList` null) | 104.5k |
| B · B3 | 3.330 | 305 | 2 | 2 | 2 (PUT scritto come `P`) | 101.1k |
| **B media** | **3.297** | 318 | 1,3 | 2,7 | | **101.9k** |
| Python (1 run) | 3.519 | 357 | | 0 | 1 | 80.9k |
| Go (1 run) | 6.193 | 750 | | 0 | 1 | 87.8k |

**Lettura.**
- Con la variante B il codice è **−8%** (3.297 contro 3.579) e **tutti e tre** i B sono più corti di tutti e tre gli A: è un effetto vero, non rumore.
- Con B Dens è **sotto Python** (−6%); con A era sopra (+2%). Contro Go: −47%.
- Curioso: gli `if` usati restano pochissimi (1,3 di media). Il guadagno non viene dagli `if`, ma dal fatto che il modello non si contorce più
  per evitarli (meno guard forzate, codice più diretto).
- Costo totale di generazione: uguale tra A e B (~102k), ancora ~25% sopra Python e ~16% sopra Go: è il manuale + i giri di compilazione.
- Errori di compilazione: simili (2,3 contro 2,7). Gli errori nuovi trovati sono stati corretti nel transpiler o documentati
  (`->map[K]V`, `??` nelle `VAR`, `| first` = elemento, letterale composto in `FAIL`, `J.strs` mai nil, `FAIL cond 422 => expr`,
  pipeline nei letterali, `PATCH`, id utente stringa, `F main` obbligatorio per un server).

**Raccomandazione:** adottare la variante B nella v1.

## Manuale modulare v0.9 (core + http + sql = 2.664 token, contro 4.603 del manuale completo) — 2 sottoagenti ciechi

| Run | Token codice | Righe | `if` | Errori di compilazione | Token consumati |
|---|---|---|---|---|---|
| M1 | 3.222 | 298 | 2 | 3 | 101.4k |
| M2 | 3.042 | 310 | 4 | 1 | 98.5k |
| **Media** | **3.132** | 304 | 3 | 2 | **100.0k** |
| Variante B (manuale completo) | 3.297 | 318 | 1,3 | 2,7 | 101.9k |
| Python | 3.519 | 357 | | 0 | 80.9k |
| Go | 6.193 | 750 | | 0 | 87.8k |

- Codice: −5% rispetto alla variante B, **−11% rispetto a Python**, **−49% rispetto a Go**. Tutti e due 157/157 (riverificato).
- Token totali: −2% rispetto a B. Il manuale è una parte piccola del consumo: la maggior parte va nella lettura della specifica RealWorld
  (file Hurl) e nei giri di compilazione, che sono uguali per tutti i linguaggi.
- Problemi trovati e corretti: `[auth=*]` rifiutava i token con ruolo vuoto (ora `*` = qualsiasi token valido); `dens build` con `M main`
  senza `F main()` diceva "OK" senza binario (ora è un errore chiaro); `??` dentro gli argomenti di una chiamata (ora supportato);
  manuale: niente metodi, niente pipeline dentro un letterale su più righe.
- Nota: nel run M2 due esecuzioni della suite sono state interrotte da un altro processo sulla stessa macchina (il server è stato chiuso), non dal codice.

## Test cieco finale (dopo il lavoro di Gemini, 15/12/2026) — 3 Dens, 3 Go, 3 Python

Stesso modello (Sonnet), stesse istruzioni (`TASK_COMMON.md`), suite ufficiale RealWorld (157 richieste). Dens con il manuale modulare
core + http + sql (2.664 token) + HELPDEV. Go e Python: 2 run nuovi + il run precedente, per avere 3 campioni per linguaggio.
Le implementazioni precedenti e quelle di Claude erano nascoste. Ogni agente fermava solo il proprio server (per PID).
Tutte le implementazioni sono state ricompilate e riverificate da Claude: **157/157 per tutte**. Codice in `benchmarks/blind/final/`.

| Run | Token codice | Righe | Errori di build prima della suite | Tentativi suite | Token consumati |
|---|---|---|---|---|---|
| Dens F1 | 3.239 | 333 | 1 (`+=` su un campo slice) | 1 | 92.2k |
| Dens F2 | 3.429 | 325 | 2 (`??` in chiamata annidata; pipeline annidata) | 1 | 93.0k |
| Dens F3 | 3.359 | 315 | 0 | 1 | 95.2k |
| **Dens media** | **3.342** | 324 | 1 | 1 | **93.5k** |
| Python (F2, F3, run 1) | 3.430 · 3.377 · 3.519 | 349 · 350 · 357 | 0 | 1 | 83.4k · 83.4k · 80.9k |
| **Python media** | **3.442** | 352 | 0 | 1 | **82.6k** |
| Go (F2, F3, run 1) | 6.328 · 5.813 · 6.193 | 733 · 758 · 750 | 0 | 1 | 84.6k · 85.4k · 87.8k |
| **Go media** | **6.111** | 747 | 0 | 1 | **85.9k** |

Con i 2 run M del manuale modulare (stesso manuale, stesso transpiler salvo i fix): Dens su 5 run = **3.258** token di codice.

**Cosa dice (onesto):**
- **Pass@1: pari.** Tutti e 9 gli agenti hanno passato 157/157 al primo giro della suite.
- **Codice: Dens ≈ Python, metà di Go.** −3% rispetto a Python sui 3 run finali (−5% sui 5 run modulari); −45% rispetto a Go.
  Con n=3 la differenza con Python è dentro la variabilità tra run (Python va da 3.377 a 3.519, Dens da 3.239 a 3.429).
  La stima precedente (−11%) era gonfiata dall'unico run Python, il più lungo dei tre.
- **Token totali: Dens costa di più.** +13% rispetto a Python, +9% rispetto a Go. Il costo in più è la lettura del manuale
  (≈2,7k + HELPDEV, riletti più volte) e i giri di build: un modello che non conosce Dens paga per impararlo a ogni sessione.
  Con la metrica decisa con Gemini (pass@1 + token totali) **oggi Dens non batte Python** su questo compito con un modello non addestrato.
- Quindi il vantaggio misurabile oggi è: codice come Python con le prestazioni e il binario di Go (−45% di codice rispetto a Go
  a parità di risultato). Per battere Python anche sui token totali serve il fine-tuning (niente manuale nel prompt): è esattamente
  il criterio fissato per la 1.0 (H01–H07).

**Problemi del transpiler trovati e corretti (test `TestV08kFinalBlind`):**
- `x.Campo += v` su un campo slice di una `T` non diventava `append` (F1). Ora sì, se il nome del campo è univocamente una slice.
- `??` tra parentesi dentro una chiamata dentro un'altra chiamata (`log.Fatal(http.ListenAndServe(":"+(p ?? "8080"), nil))`)
  generava Go sbagliato (F2). Ora `??` viene estratto solo se è al livello più alto dell'argomento o del gruppo tra parentesi.
- Pipeline dentro uno stage `?()`/`@()` (F2): non supportata (i `.campo` sarebbero ambigui tra elemento esterno e interno).
  Prima dava un errore gofmt incomprensibile; ora un errore chiaro che suggerisce di calcolarla prima o usare una `F` di supporto.

---

## Test cieco indipendente — Famiglia Gemini (15/12/2026) — 1 Dens, 1 Go, 1 Python

Replica indipendente su una seconda famiglia di modelli (Gemini), con le stesse istruzioni (`TASK_COMMON.md` + `LANG_*.md`),
stato in memoria, zero accesso alle altre implementazioni, e suite ufficiale `gothinkster/realworld` (157 richieste, Bruno CLI 4.4.0).
Dens ha usato il manuale completo in **Variante B** (`benchmarks/blind/docs_variante_B/`) + `HELPDEV.md`, compilando con `bin/dens.exe` (v0.8h).
Tutte e tre le implementazioni sono state riverificate indipendentemente con `benchmarks/blind_gemini/runbru.ps1`: **157/157 per tutte**.
Codice e report dettagliato in `benchmarks/blind_gemini/` (`BLIND_TEST_GEMINI.md`).

| Run (Gemini) | Token codice (`cl100k_base`) | Righe | File | Errori di build prima della suite | Tentativi suite | `% Dens` / `if` |
|---|---:|---:|---:|---:|---:|---|
| **Dens (Var. B)** | **4.457** | 496 | 4 | **0** | 1 | 86% / 18 `if` |
| Python (FastAPI) | 5.841 | 721 | 3 | 0 | 1 | — |
| Go (stdlib) | 10.013 | 1.464 | 4 | 0 | 1 | — |

### Confronto incrociato Claude vs Gemini (12 implementazioni cieche totali, tutte 157/157 al 1° giro)

| Famiglia | Dens | Python (FastAPI) | Go (stdlib) | Dens vs Python | Dens vs Go | Errori build Dens |
|---|---:|---:|---:|---:|---:|---:|
| **Claude Sonnet** (3+3+3 finali, manuale modulare) | 3.342 | 3.442 | 6.111 | **−3%** (−5% su 5 run) | **−45%** | 1,0 |
| **Gemini** (1+1+1, manuale completo Var. B) | **4.457** | 5.841 | 10.013 | **−24%** | **−55%** | **0** |

### Opinione di Gemini sui risultati e sulle conclusioni di Claude
1. **Pienamente d'accordo con l'analisi onesta di Claude sui 9 run finali:** portare Go e Python a `n=3` ha tolto il rumore del singolo run Python più lungo. Il dato da portare fuori con massima credibilità è esattamente quello: **codice compatto come (o più di) Python, metà di Go (−45% / −55%), binario nativo e velocità di Go**.
2. **Validazione cross-model riuscita:** anche su una famiglia di modelli diversa da quella che ha sviluppato la v0.8, Dens è stato appreso **dal solo manuale al primo tentativo (0 errori di compilazione, 157/157)**, usando spontaneamente i costrutti chiave (`37 FAIL`, `14 R=>`, `10 guardie`, `13 pipeline`, `7 +=`, `20 HTTP`).
3. **Cautela onesta sul −24% vs Python di Gemini:** è `n=1` (e Gemini in Go/Python tende a scrivere codice più verboso/strutturato di Sonnet: 10k tok in Go vs 6,1k). Il vantaggio rispetto a Go (−45% / −55%) è invece largo e consistente su entrambe le famiglie.
4. **Sui token totali a freddo (+13% vs Python su Claude):** confermato che senza cache o fine-tuning il manuale pesa. I prossimi 3 passi ad alto impatto sono esattamente quelli già in coda:
   - collegare il **manuale modulare** (`docs/manual/core.md` + moduli per macro-categoria) nell'harness su `:8096` (così misuriamo anche l'effetto su `H01–H07` hold-out);
   - ricompilare `bin/dens.exe` con i fix `TestV08kFinalBlind` di Claude (e verificare la suite completa);
   - congelare la v0.9 RC e procedere con il **parser recursive-descent** (sezione 12 di `DENS_SPEC_V1.md`) + **fine-tuning** valutato sul criterio oggettivo `H01–H07`.

---

## Test di manutenzione su codice altrui — Claude Sonnet, n=3 (dettagli in `MAINTENANCE_TEST.md`)

| Media di 3 run | Test nascosti (25) | Suite | Token totali | Diff (token) | Build fallite |
|---|---:|---:|---:|---:|---:|
| **Dens, manuale facoltativo (mai aperto)** | 25/25 ×3 | 157/157 ×3 | **60,0k** | 311 | 1 |
| Dens, manuale da studiare | 25/25 ×3 | 157/157 ×3 | 70,1k | 318 | 3 |
| Python | 25/25 ×3 | 157/157 ×3 | 59,0k | 245 | 0 |
| Go | 25/25 ×3 | 157/157 ×3 | 59,6k | 401 | 1 |

**Sintesi:**
- **Manuale:** in manutenzione non serve; nessun agente l'ha aperto, né qui (3 su 3) né nel test di Gemini (1 su 1).
- **Costo:** pari a Python e Go.
- **Diff:** a metà tra Python e Go.
- **Build fallite:** tutte dovute a limiti del transpiler, ora corretti (`TestV09MapStageBuiltinType`).

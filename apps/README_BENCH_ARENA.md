# Dens Bench Arena (`apps/dens_bench_arena.dens`)

Piattaforma scientifica multi-linguaggio per misurare e confrontare LLM sulla generazione di codice **Dens** (`dens_zero_shot`, `dens_few_shot`) rispetto a **Go**, **Python**, **Java** e **TypeScript** a parità di task, **scritta essa stessa in Dens nativo** (`apps/dens_bench_arena.dens`) e compilata con `dens build`.

---

## Architettura (Zero Codice Specifico nel Compilatore)

- Il compilatore `dens` (`cmd/dens`, `internal/*`) resta **100% generico**: nessuna logica di benchmark, provider LLM o sandbox è presente in `internal/`.
- Tutta l'applicazione vive in [`apps/dens_bench_arena.dens`](dens_bench_arena.dens) (~99% costrutti Dens nativi: `VAR`, `FSM RunState`, 23 struct `T`, guardie `?`, pipeline `|`, railway `!`, 12 route `HTTP` con supporto `as text/html|text/markdown|text/csv`, test E2E `TEST benchArenaE2E` su Mock LLM locale).
- L'unico blocco `GO { ... }` presente nel file sono 5 righe per lanciare la goroutine del batch asincrono.
- La dashboard statica è in [`apps/dens_bench_arena.html`](dens_bench_arena.html).

---

## 1. Compilazione e Test E2E (Mock LLM)

Dalla root del repository (`dens-lang`):

```powershell
# Compila il transpiler (se non già compilato)
go build -ldflags="-s -w" -o bin\dens.exe ./cmd/dens

# Compila apps/dens_bench_arena.dens ed esegue automaticamente TEST benchArenaE2E
# (Mock LLM locale + ciclo Pass@k retry su Python + sandbox reale `dens build` + export MD/CSV)
.\bin\dens.exe build apps\dens_bench_arena.dens -o bin\dens_bench_arena.exe
```

---

## 2. Configurazione API Key (Sicura)

1. Copia `.env.example` come riferimento e imposta le variabili d'ambiente nel terminale (oppure usa la UI con `ENV:NOME_VARIABILE`):

```powershell
$env:GEMINI_API_KEY="AIza..."
$env:OPENCODE_API_KEY="sk-..."
$env:OPENAI_API_KEY="sk-..."
$env:ANTHROPIC_API_KEY="sk-ant-..."
```

2. Nel pannello **1. Configurazione AI** della UI puoi inserire direttamente `ENV:GEMINI_API_KEY` (o `ENV:OPENCODE_API_KEY`) nel campo API Key: in questo modo il DB SQLite locale (`dens_bench_arena.db`, comunque escluso da `.gitignore`) non salva mai chiavi in chiaro. Le chiavi salvate nel DB vengono comunque sempre mascherate in lettura (`****...`).

---

## 3. Avvio della Piattaforma

```powershell
.\bin\dens_bench_arena.exe --port=8095 --db=dens_bench_arena.db --root=.
```

Apri il browser su **`http://localhost:8095`**.

---

## 4. Lancio del Primo Batch di Benchmark

1. **Tab 1 — Configurazione AI & Runtime Check**:
   - Verifica i badge verdi dei toolchain locali rilevati (`dens`, `go`, `python`, `java`, `node/ts`).
   - Aggiungi uno o più modelli (es. `Gemini 2.5 Pro` con `google_gemini`, `OpenCode / DeepSeek / Ollama` con `openai_compat`, `Claude` con `anthropic`) e clicca **Test** per verificare latenza e token `usage`.
2. **Tab 2 — Lancio Benchmark**:
   - Seleziona i modelli, gli 8 task precaricati (`T01_GUARD_SCORING` … `T08_ALGO_NEUTRAL`), le modalità/linguaggi (`dens_zero_shot`, `dens_few_shot`, `go`, `python`, `java`, `typescript`) e `max_retries` (1–3).
   - Clicca **Avvia Benchmark**: monitora in tempo reale la macchina a stati `FSM RunState` (`Queued -> Running -> Verifying -> Retrying -> Passed | Failed`).
3. **Tab 3 — Risultati, Ispettore & Export Paper**:
   - Filtra per `batch_id`, modello o linguaggio.
   - Ispeziona codice generato e `stderr` reale del compilatore/test cliccando **Ispeziona**.
   - Scarica il report pronto per paper/arXiv con **Export Markdown** (`GET /api/bench/export/md?batch_id=...`, completo di tabella **Modello × Linguaggio**, **Breakdown Errori** e calcolo automatico del **Break-Even** sul system prompt) oppure i dati grezzi con **Export CSV** (`GET /api/bench/export/csv?batch_id=...`).

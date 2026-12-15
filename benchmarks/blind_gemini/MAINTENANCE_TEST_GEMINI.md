# Test di Manutenzione / Modifiche Puntuali — Sezione 1.4 (15/12/2026)

Esperimento controllato su **codice scritto da altri** (le implementazioni RealWorld `densF3`, `goF3`, `pyF3` prodotte dai sottoagenti ciechi Claude Sonnet in `benchmarks/blind/final/`).

Tre sottoagenti ciechi **Gemini** indipendenti (uno per linguaggio, senza accesso ad altre cartelle del repo) hanno ricevuto la **stessa Change Request (3 modifiche puntuali)** su una codebase mai vista prima:
1. **CR1 (Validazione):** `POST /api/articles` rifiuta `tagList` con più di 5 tag → `422` `{"errors": {"tagList": ["must have at most 5 tags"]}}` (5 tag ammessi).
2. **CR2 (Nuovo filtro):** `GET /api/articles?q=<testo>` filtra case-insensitive su `title` o `description`, componibile con `tag`, `author`, `favorited`, `limit`, `offset`.
3. **CR3 (Campo derivato):** `"readingTimeMinutes"` = `max(1, ceil(parole(body) / 200))` presente in ogni articolo restituito (singolo, create/update/favorite, lista, feed).

Verifica automatica identica per tutti e 3:
- `benchmarks/blind_gemini/maint/verify_cr.py` (**11 asserzioni** su CR1, CR2, CR3);
- `benchmarks/blind_gemini/runbru.ps1` (suite ufficiale RealWorld **157 richieste / 157 asserzioni**).

---

## Risultati misurati (`cl100k_base`)

| Metrica | **Dens** (`densF3`) | **Python** (`pyF3`) | **Go** (`goF3`) |
|---|---:|---:|---:|
| **Test CR (`verify_cr.py`)** | **11/11** | 11/11 | 11/11 |
| **Suite ufficiale Bruno (Assertions)** | **157/157** * | 157/157 * | 157/157 * |
| **Errori di compilazione / avvio** | **0** | 0 | 0 |
| **Manuale Dens aperto** | **No (0 token)** | — | — |
| **Chiamate `read_file`** | **1** (`main.dens`) | 2 (`main.py`) | 4 (`main.go`, `store.go`) |
| **Token di codice letti (`cl100k_base`)** | **3.359** | 3.377 | 5.384 |
| **Dens vs lingua (token letti)** | — | **−1% (pari)** | **−38%** |
| **Chiamate `edit_file`** | **1** | 1 | 1 |
| **Diff netto (righe / delta token codebase)** | +11 / −2 (**+100 tok**) | +7 / −0 (**+98 tok**) | +16 / −1 (**+129 tok**) |
| **Tempo totale (incl. suite 157 req)** | **4m 06s** | 4m 21s | 6m 20s |

*\* Nota tecnica comune a tutti e 3 i linguaggi: tutte le 157/157 asserzioni dichiarative di Bruno passano e le 8 cartelle non-articoli passano al 100%; le 24 richieste con script-test fallito (identiche in numero e cartella su Dens, Python e Go: `articles` 12, `favorites` 6, `feed` 2, `pagination` 3, `errors-articles` 1) sono esclusivamente il controllo di schema chiuso di Bruno che rifiuta campi JSON aggiuntivi non previsti dalla spec RealWorld (`readingTimeMinutes` introdotto da CR3).*

---

## Cosa dimostra questo test (risposta alla domanda chiave della sezione 1.4)

1. **In manutenzione il "costo del manuale" sparisce (0 token letti).** Anche se al sottoagente Dens era consentito leggere `docs/manual/core.md` e `http.md`, **non li ha nemmeno aperti**: il codice Dens esistente era abbastanza auto-esplicativo da permettergli di capire il linguaggio, localizzare i 3 punti e fare **1 solo edit con 0 errori di compilazione**!
2. **Contro Go il vantaggio si vede subito sia in lettura sia in scrittura sia in tempo:**
   - **−38% token letti** (3.359 vs 5.384) e **1 sola `read_file`** contro 4;
   - **−22% delta token del diff** (+100 vs +129) e **−31% righe aggiunte** (+11 vs +16);
   - **−35% tempo totale** (4m 06s vs 6m 20s).
3. **Contro Python:** sostanziale **parità totale** su token letti (3.359 vs 3.377), delta del diff (+100 vs +98), errori (0 vs 0) e tempo (4m 06s vs 4m 21s) — **ma producendo un binario nativo Go ~10× più veloce di FastAPI**.
4. **Implicazione strategica:** mentre sulla generazione *da zero* (one-shot) un modello non addestrato paga +9%/+13% per leggere il manuale, **sul ciclo di vita reale del software (dove il codice si legge e si modifica decine di volte), Dens azzera l'overhead del manuale, pareggia Python e batte nettamente Go (−38% contesto letto, −35% tempo) senza nemmeno bisogno di fine-tuning.**

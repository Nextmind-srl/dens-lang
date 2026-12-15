# Test di manutenzione su codice altrui — Claude Sonnet, n=3 per linguaggio (15/12/2026)

**Domanda:** un agente che non ha scritto il codice riesce a modificarlo in modo puntuale, e quanto gli costa, in Dens rispetto a Python e Go?

## Impostazione
- **Codice di partenza:** le 9 implementazioni RealWorld del test cieco finale (`benchmarks/blind/final/`, più il run 1 di Go e Python),
  ognuna scritta da un altro agente. Ogni agente di manutenzione ha ricevuto una copia mai vista prima.
- **Istruzioni identiche per tutti:** `edit/EDIT_TASK.md`. Tre richieste di modifica, da fare con l'intervento più piccolo possibile, tenendo la suite ufficiale a 157/157:
  - **C1:** tetto alla paginazione, `limit` massimo 50; valori mancanti, non numerici o minori di 1 diventano 20.
  - **C2:** nuovo endpoint `GET /api/tags/popular`, con conteggio, ordinamento e `n`.
  - **C3:** limiti di lunghezza su titolo (120) e corpo (10000) in creazione e modifica, con risposta 422.
- **Verifica fatta da Claude, non dagli agenti:** 25 test nascosti (`edit/hidden_test.py`: C1 12, C2 5, C3 8) e la suite ufficiale, su server nuovi.
- **Due varianti per Dens:**
  - (A) le istruzioni dicevano «impara Dens da questi due file», cioè manuale + HELPDEV, ≈5,5k token;
  - (B) le istruzioni dicevano «se ti serve, c'è un manuale».
- **Modello:** Sonnet, sottoagenti senza contesto. Le altre implementazioni erano nascoste.

## Risultati

| Media di 3 run | Test nascosti | Suite ufficiale | Token totali dell'agente | Chiamate a strumenti | Diff (righe) | Diff (token) | Build fallite | Manuale aperto |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| **Dens (B), manuale facoltativo** | **25/25 ×3** | 157/157 ×3 | **60,0k** (60,0 · 60,0 · 59,9) | 8,7 | +33/−0 | 311 | 1 | **0 su 3** |
| Dens (A), manuale da studiare | 25/25 ×3 | 157/157 ×3 | 70,1k (68,8 · 69,9 · 71,6) | 10,3 | +26/−1 | 318 | 3 | sì |
| Python | 25/25 ×3 | 157/157 ×3 | 59,0k (58,1 · 58,4 · 60,4) | 7,3 | +21/−1 | 245 | 0 | — |
| Go | 25/25 ×3 | 157/157 ×3 | 59,6k (58,3 · 60,1 · 60,5) | 8,3 | +44/−0 | 401 | 1 (import mancante) | — |

I tempi (circa 5 minuti per tutti) sono dominati dalla suite ufficiale, che richiede 2–3 minuti, e non sono un confronto utile.

## Cosa dice
1. **Correttezza: pari.** 12 agenti su 12 hanno applicato tutte e tre le modifiche (25/25) senza rompere la suite.
2. **Il manuale in manutenzione non serve.** Con il manuale facoltativo, nessuno dei 3 agenti Dens l'ha aperto: hanno imparato il linguaggio leggendo il codice esistente. Lo stesso è successo nel test di Gemini (1 su 1). In tutto, 4 agenti su 4.
3. **Costo: pari, non più basso.** 60,0k token contro 59,0k di Python e 59,6k di Go, cioè una differenza dentro la variabilità tra run.
   Il codice Dens è circa metà di quello Go (≈3,3k contro ≈6,1k token), ma la lettura del codice è una parte piccola di una sessione di manutenzione: la maggior parte dei token va al compito, al ciclo degli strumenti e all'output dei test.
4. **Dire all'agente di studiare il manuale costa il 17% in più** (70,1k) e non migliora il risultato. Per la manutenzione il prompt non deve imporre il manuale.
5. **Diff:** 22% più piccolo di Go, 27% più grande di Python.
6. **Tutte le build Dens fallite erano limiti del transpiler, ora corretti con test:**
   - `@(J.obj(...))` in una pipeline non deduceva il tipo dell'elemento (3 run su 3 della variante A);
   - `xs += v` dentro un `if` scritto su una riga (1 run della variante B).
   Nota: la variante B è stata eseguita dopo il primo fix, quindi non poteva incontrarlo.

## Confronto con il test di Gemini (`benchmarks/blind_gemini/MAINTENANCE_TEST_GEMINI.md`, n=1)
- **Confermato:** il manuale non serve (0 token), le modifiche sono corrette, non ci sono errori di build.
- **Da ridimensionare:**
  - «−38% di token letti rispetto a Go» è vero, ma corrisponde semplicemente alla dimensione del file e pesa poco sul totale della sessione;
  - «−35% di tempo» viene da un solo run per linguaggio e il tempo è dominato dalla suite: con n=3 non si vede.

## File
`benchmarks/blind/edit/`: `EDIT_TASK.md`, `hidden_test.py`, i file `LANG_*.md` e le 12 implementazioni modificate, con il rispettivo `EDITLOG.md`.

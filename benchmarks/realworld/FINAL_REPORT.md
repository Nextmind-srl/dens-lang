# RealWorld in Dens — risultato finale (15/12/2026)

## In una riga
Un backend reale e completo (specifica RealWorld/Conduit, 19 rotte) scritto in Dens passa la **suite ufficiale 157/157**
sia in memoria sia su **SQLite**. A pari test, il codice Dens ha **il 37% di token in meno di Go** e **il 7% in meno di FastAPI**,
la stessa velocità di Go e circa **10 volte** quella di FastAPI. Per arrivarci il linguaggio ha avuto **25 estensioni generiche**
(nessuna specifica di Conduit), tutte con test.

## 1. Correttezza (suite ufficiale `gothinkster/realworld`, Bruno generata da Hurl)

| Implementazione | Persistenza | Richieste passate | Dove |
|---|---|---|---|
| Dens | memoria | **157/157** | sandbox |
| Dens | **SQLite** (`modernc.org/sqlite` v1.64.0) | **157/157** | **PC di Marco** (VM Linux, Go 1.27.4) |
| Go (stdlib) | memoria | 157/157 | sandbox |
| FastAPI | memoria | 157/157 | sandbox |

## 2. Dimensione del codice (solo codice applicativo, token `cl100k_base`)

| Implementazione | Righe | Token | vs Go | vs FastAPI |
|---|---|---|---|---|
| **Dens (memoria)** | 311 | **3.426** | **−37%** | **−7%** |
| Dens (SQLite, con 3 `QUERY`) | 321 | 4.200 | −23% | +13% |
| Go (stdlib) | 586 | 5.470 | — | +48% |
| FastAPI (stesso design) | 307 | 3.702 | −32% | — |
| FastAPI di riferimento (nsidnev, Postgres, 75 file) | 1.987 | 15.293 | +180% | +313% |

Evoluzione di Dens sulla stessa app: **4.027** (prima versione) → **3.425** (forme corte, `HTTP *`, `AuthCheck`, `.`) → **3.426** (con `J.sub` e default, più dedup inline in `/tags`).
La versione SQLite costa di più soprattutto per le query SQL scritte a mano (520 token nelle 3 `QUERY`): sarebbero uguali in Go o Python.

## 3. Contesto per modificare `createArticle` (stessa regola per tutti: funzione + dichiarazioni raggiunte)

| Dens | Go | FastAPI |
|---|---|---|
| **965** | 1.130 (+17%) | 1.085 (+12%) |

## 4. Prestazioni

In memoria (sandbox, 2 CPU, 10.000 richieste × 50 concorrenti, mediana di 3 giri):

| Scenario | Dens | Go | FastAPI |
|---|---|---|---|
| GET /api/articles (req/s) | 11.561 | 10.941 | 1.167 |
| GET /api/tags | 38.537 | 41.919 | 3.240 |
| POST /api/articles | 20.705 | 21.306 | 2.323 |
| p99 GET /articles (ms) | 14,4 | 16,8 | 61,6 |
| Avvio / RAM di picco | 15 ms / 47 MB | 8 ms / 46 MB | 411 ms / 85 MB |

SQLite (PC di Marco, VM 4 CPU, 100 articoli, 50 concorrenti, mediana di 3 giri):

| Scenario | prima (N+1, `synchronous=FULL`) | dopo (`QUERY` + `synchronous=NORMAL`) | guadagno |
|---|---|---|---|
| GET /api/articles | 407 req/s, p99 189 ms | **1.937 req/s, p99 79 ms** | ×4,8 |
| GET /api/tags | 3.674 | 4.169 | ×1,1 |
| POST /api/articles | 375 | **3.853** | ×10 |
| RAM di picco | 23 MB | 25 MB | |

Commento: Dens compila in Go, quindi pareggiare Go è atteso: il numero che conta è che **non c'è costo di runtime** per la sintassi
più compatta. Le due volte in cui Dens era più lento (parsing JSON ripetuto, N+1) il benchmark ha trovato un difetto reale
che è stato corretto nel linguaggio, non nell'app.

## 5. Stima del costo reale per chi genera codice con un LLM

Ipotesi (dichiarate): prezzo dei token in output = 5 × input (rapporto dei listini Claude attuali); lettura da cache = 10% del prezzo di input;
manuale Dens = 3.940 token di input per chiamata; contano solo i token per scrivere l'app una volta.
Unità: "token equivalenti di output" (input ÷ 5).

| Scenario | Dens | Go | FastAPI | Dens vs Go | Dens vs FastAPI |
|---|---|---|---|---|---|
| Manuale nel prompt, senza cache | 3.426 + 788 = **4.214** | 5.470 | 3.702 | **−23%** | +14% |
| Manuale in cache (prompt caching) | 3.426 + 79 = **3.505** | 5.470 | 3.702 | **−36%** | **−5%** |
| Modello addestrato su Dens (manuale 0) | **3.426** | 5.470 | 3.702 | **−37%** | **−7%** |

Lettura: **contro Go Dens conviene sempre**; contro Python conviene **solo con prompt caching o con un modello addestrato**
(il dataset v0.7 serve a questo). Su un ciclo di modifica il vantaggio di contesto è −12/−17% a ogni chiamata.

Proiezione per un'app 10 volte più grande (stima, non misurata: il manuale resta fisso e il risparmio sul codice scala):
contro Go ~−36% anche senza cache; contro FastAPI ~−5% senza cache, −7% con cache.

## 6. Cosa è cambiato nel linguaggio (25 estensioni, tutte generiche, con test)
HTTP `[status=N]`, `[lock]`, `HTTP * [opts]`, `HTTPErrorBody`, `AuthCheck`, schema `Token`, `ReqCtx.Body`;
`FAIL cond 404 "campo: msg"`, `FAIL => HTTPErr(...)`; `R`/`FAIL` dentro le closure; `f()!` e `a, b := f()!` su più valori; `R f()` inoltrato;
`.` come elemento nelle pipeline e tipo dedotto dalla F chiamata; parametri di tipo funzione; `*T`, `any`, `slices`;
`J.sub`, `J.present`, `J.strs`, `J.str(..., default)`, cache del parsing JSON; `STORE` con colonne JSON; **`QUERY`** tipizzata.
Dettaglio in `GAPS.md`, cronologia in `WORKLOG.md`.

Verifiche: 16 test del codegen (sandbox e PC), 32/32 vecchie soluzioni Dens, harness e arena compilano, `grep` su `internal/` senza riferimenti a Conduit.

## 7. Limiti onesti
- Il confronto di velocità SQLite è solo Dens prima/dopo: **non** ho scritto Go+SQLite e FastAPI+SQLite.
- Il FastAPI "stesso design" l'ho scritto io; il repo di riferimento (Postgres) è contato solo come dimensione.
- I token sono `cl100k_base` (tokenizer OpenAI); il tokenizer di Claude dà numeri diversi, ma i rapporti sono simili.
- Il dataset v0.7 non contiene ancora esempi di `QUERY`.

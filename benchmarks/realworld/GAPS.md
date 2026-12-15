# GAPS — cosa mancava a Dens per RealWorld

Ogni riga: problema → soluzione **generica** nel transpiler (nessun riferimento a Conduit in `internal/`) → test.
Tutte le estensioni sono coperte da `TestV08HTTPExtensions` (`internal/codegen/codegen_macros_test.go`).

## Estensioni fatte (v0.8)

| # | Problema | Soluzione | File |
|---|---|---|---|
| 1 | Codice di successo fisso a 200 (RealWorld vuole 201 e 204) | Opzione di rotta `[status=201]`; `[status=204]` non scrive il corpo | parser.go (opzioni `HTTP`), ast.go `HTTPDecl.Status`, codegen.go |
| 2 | Formato errori fisso `{"error": msg}` | Hook `HTTPErrorBody func(status, msg) any`, usato da auth, 401/403, JSON non valido e handler; il default resta `{"error": msg}` | builtins.go, codegen.go |
| 3 | Solo `Authorization: Bearer` | Schemi accettati `Bearer` e `Token` (configurabili con `AUTH.setSchemes(...)`); messaggio `missing token` | builtins.go |
| 4 | Body grezzo non accessibile: impossibile distinguere campo assente / `null` / `""` (PUT /user parziale) | `ReqCtx.Body` (corpo grezzo, poi riletto per il decode tipizzato) + `J.present(raw, path)` (chiave presente anche se null) + `J.strs(raw, path)` (array di stringhe) | builtins.go, codegen.go |
| 5 | Nessuna sincronizzazione: `VAR` di modulo + `net/http` concorrente = data race | Opzione `[lock]`: un `sync.RWMutex` condiviso, lock in lettura per GET, esclusivo per gli altri metodi | codegen.go |
| 6 | `FAIL cond => HTTPErr(...)` incapsulava l'errore in `errors.New` (non compilava) | `FAIL` restituisce così com'è un'espressione che è già un errore (`HTTPErr(`, `errors.New(`, `fmt.Errorf(`, `errors.Join(`) | codegen.go `isErrorExpr` |
| 7 | `R` dentro una func literal (`slices.DeleteFunc(xs, func(x T) bool { R ... })`) restituiva dalla F esterna (tipi sbagliati) | Stack delle closure: `R`/`FAIL` dentro una func literal usano il tipo di ritorno della literal | codegen.go `closureRet` |
| 8 | `me(ctx)!` come istruzione su una F `->?T` (due valori) non compilava | Se la chiamata è a una F Dens nota con `->?T`, scarta il valore: `if _, _err := f(); ...` | codegen.go `currentFuncSet` |
| 9 | Tipi puntatore `*T` nei campi `T` / nei parametri | `goType("*T")` → `*<tipo Go>` | codegen.go |
| 10 | `->?any` generava `any{}` come valore zero | `zeroVal("any")` = `nil` | codegen.go |
| 11 | `HTTPErrorBody = fn` in `F init()` veniva dichiarato come variabile locale | Aggiunto ai globali noti (come `AuthResolver`, `AuditHook`) | codegen.go |
| 12 | `slices` non auto-importato | Aggiunto alla mappa degli import automatici | builtins.go |

Regressione: `go test ./internal/...` verde (13 test codegen + graph), 32/32 vecchie soluzioni Dens ok,
`apps/dens_eval_harness.dens` e `apps/dens_bench_arena.dens` transpilano e compilano.

## Seconda tornata (v0.8b) — chiusi dopo la prima misura

| # | Problema (misurato) | Soluzione | Effetto |
|---|---|---|---|
| 13 | `FAIL cond => HTTPErr(422, "...")`: 20 token, ripetuto 29 volte | Forma corta `FAIL cond 422 "campo: msg"` (codice 4xx/5xx dopo la condizione; un numero dopo un operatore, es. `x > 404`, resta parte della condizione) | ~−6 token a riga |
| 14 | `[lock]` ripetuto su 19 rotte | Default di modulo `HTTP * [lock]` (opzioni additive per tutte le rotte; `parser.ApplyHTTPOptions/ApplyHTTPDefaults`) | −57 token |
| 15 | `me(ctx)!` ripetuto in 11 handler per verificare che l'utente del token esista | Hook `AuthCheck func(ReqCtx) error`, chiamato dopo un token valido | −11 righe |
| 16 | Nessun riferimento all'elemento intero in una pipeline | `.` da solo è l'elemento: `xs \| ?(keep(.))`, `\| @(view(., uid))` | filtri e mappe su una riga |
| 17 | `@(f(.))` non deduceva il tipo del risultato | Il tipo viene dal `->T` della F Dens chiamata | |
| 18 | Parametri di tipo funzione non accettati in `F` | Regex di `F` con un livello di parentesi annidate: `F page(keep:func(*Article)bool,ctx:ReqCtx)` | |
| 19 | **Runtime**: `J.str/J.present` rifacevano il parsing del body a ogni chiamata (~10 per richiesta): POST 14.700 req/s contro 23.700 di Go | Cache dell'ultimo documento analizzato (`_densJCache`, protetta da mutex, solo lettura) | POST 27.400 req/s (Go 23.900) |

Stessi refactoring di stile (regex per slug/email, validazione utente condivisa) applicati anche a Go e FastAPI, perché il confronto resti alla pari.
Test: `TestV08bShortFormsAndDefaults`.

## Terza tornata (v0.8c) — SQLite sul PC di Marco, ripetizioni, /tags

**SQLite provato sul PC** (VM Linux del PC, Go 1.27.4 compilato dagli stessi sorgenti del Go di Windows, `modernc.org/sqlite` v1.64.0 preso dalla cache moduli di Windows):
`benchmarks/realworld_sql/` (STORE su 5 tabelle) passa la suite ufficiale **157/157**. 3.724 token (la versione in memoria 3.426).

| # | Problema | Soluzione | Effetto |
|---|---|---|---|
| 20 | `STORE` non sapeva salvare campi lista/mappa (`tags:[]s`) | Colonne JSON per `[]T` e `map`: `json.Marshal` in scrittura, `json.Unmarshal` in lettura | `tagList` persistito |
| 21 | `xs, total := PageArticle(...)!` (3 valori) non compilava | Railway multi-valore: `a, b := f()!` | |
| 22 | `R page(...)` dentro una F `->?T` aggiungeva `, nil` a una chiamata che restituisce già `(T, error)` | `R f(...)` di una F Dens `?T` inoltra i due valori | |
| 23 | Ripetizione `x = ? J.present(b, "k") => J.str(b, "k")` e prefissi `"user."` | `J.str(raw, key, default)` / `J.strs(..., default)` (default se la chiave manca) e `J.sub(raw, "user")` | −27 token, codice più leggibile |
| 24 | `GET /api/tags` ~15% più lento di Go | Non era il linguaggio: l'app concatenava tutti i tag e poi deduplicava; ora deduplica mentre scorre come Go | 38.500 contro 41.900 req/s (nel rumore tra giri) |

Load test SQLite (VM del PC, 4 CPU, 100 articoli, 50 concorrenti):

| Scenario | req/s | p99 ms |
|---|---|---|
| POST /api/articles | 4.042 (375 prima di `synchronous=NORMAL`) | 27 |
| GET /api/tags | 3.674 | 65 |
| GET /api/articles | 407 | 189 |

`GET /articles` è lento per le **N+1 query**: per ogni articolo della pagina 4 query (autore, follow, preferito, conteggio) = ~80 query per richiesta.
È un limite di `STORE`, che genera solo CRUD su una tabella: manca un modo di fare join e conteggi in una query (vedi sotto).

## Quarta tornata (v0.8d) — query aggregate

| # | Problema | Soluzione | Effetto (VM del PC, SQLite) |
|---|---|---|---|
| 25 | `STORE` solo CRUD su una tabella: `GET /articles` faceva ~80 query per pagina (N+1) | Nuovo costrutto `QUERY nome(p:t,...)->[]T\|T\|scalare in db "SQL con :p"`: funzione Go tipizzata, parametri per nome, colonne nei campi di `T` (bool, liste JSON, FSM gestiti) | GET /articles 407 → **1.937** req/s (×4,8), p99 189 → 79 ms; POST invariato (3.853) |

Nota: una query con filtri opzionali `(:x = '' OR col = :x)` non usa gli indici; per il singolo articolo serve una `QUERY` dedicata con `WHERE slug = :slug` (verificato: con la query unica i POST scendevano a 2.346 req/s).
Test: `TestV08dQuery`.

## Gap aperti (non fatti, con il costo misurato)

| Gap | Effetto su questo progetto | Proposta |
|---|---|---|
| `zeroVal` e la deduzione dei tipi delle variabili locali (`gr := m[k]; gr += r` non riconosciuto come slice) | Non toccato qui (visto nell'harness) | Dedurre il tipo da `map[K][]T` |

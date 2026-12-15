# Dens (`.dens`) — Catalogo Ufficiale Super-Operatori & Macro-Costrutti

> **Stato: v0.9 RC.** Per la sintassi esatta fa fede `docs/DENS_SPEC_V1.md`. Le percentuali della colonna «Righe sostituite» sono stime di righe di Go, **non** misure di token: i numeri misurati (blind test su RealWorld, token di codice e di sessione) sono nel `README.md` e in `docs/RISULTATI_E_OPINIONI.md`. Le righe 23–30 sono i costrutti introdotti dalla v0.6 alla v0.9.

> Ogni super-operatore di **Dens** comprime un pattern Go/Web ripetitivo e soggetto a bug in una singola riga dichiarativa, deterministica e verificata automaticamente.

---

## Parte A — Super-Operatori Dens Core (Transpilati in Go Nativo `gofmt`)

| # | Super-Operatore | Sintassi `.dens` | Codice Go Generato | Righe sostituite (stima, non misurata) | Verifica |
|---|---|---|---|---|---|
| 1 | **Struct + Validazione Inline (`T`)** | `T User(id:i[>0],email:s[email],age:i[18..120])` | `type User struct` con tag JSON + `func (v User) Validate() error` | **~75% righe / ~70% token** | `codegen_test.go`, `02_order_fsm.dens` |
| 2 | **Macchina a Stati (`FSM`)** | `FSM OrderState(Nuovo->Pagato\|Annullato,Pagato->Spedito)` | Tipo `string` + costanti + mappa transizioni + `Valid()` + `CanTransition(to) error` | **~88% righe / ~82% token** | `billing.dens`, `02_order_fsm.dens` |
| 3 | **Guardie Piatte (`?`)** | `R ? a>=500=>0.20 \| a>=100=>0.10 \| _=>0.0` | `switch { case ...: return ... default: return ... }` | **~65% righe / ~55% token** | `billing.dens`, `02_order_fsm.dens` |
| 4 | **Pipeline Collezioni (`\|`)** | `R orders \| ?(.status==Pagato) \| @(.amount*0.9) \| sum` | Ciclo `for _, _it := range` tipizzato con `continue`, mapping e accumulatore (`sum`/`count`/`first`/`collect`) | **~78% righe / ~68% token** | `billing.dens`, `02_order_fsm.dens` |
| 5 | **Railway Error (`!` e `??`)** | `x=fn()!` oppure `x=fn() ?? def` | `x, _err := fn(); if _err != nil { return zero, _err }` (o fallback `def`) | **~75% righe / ~65% token** | `02_order_fsm.dens`, `03_rest_service.dens` |
| 6 | **Parallel Worker Pool (`par`)** | `R par(8) urls \| retry(3,10ms) timeout(2s) fetch!` | Pool limitato a `N` goroutine + `chan int` + `sync.WaitGroup` + `sync.Mutex` + `context.WithTimeout` + loop backoff retry + raccolta errori thread-safe | **~95% righe / ~85% token** | `01_worker_pool.dens` |
| 7 | **Resilienza (`retry` + `timeout`)** | `x=retry(3,500ms) timeout(2s) call(a)!` | `context.WithTimeout`, `defer cancel()`, ciclo retry con `time.Sleep(backoff)` | **~90% righe / ~82% token** | `01_worker_pool.dens` |
| 8 | **Memoizzazione TTL (`memo`)** | `memo(5m) F calcQuote(r:QuoteReq)->?QuoteRes` | Cache thread-safe `sync.RWMutex` + mappa scadenze `time.Time` + wrapper trasparente | **~92% righe / ~84% token** | `03_rest_service.dens` |
| 9 | **Risorse Sicure (`WITH`)** | `WITH f=open(p)! { ... }` | Apertura risorsa + railway error check + `defer f.Close()` garantito | **~70% righe / ~60% token** | `codegen.go` |
| 10 | **Batch Chunking (`batch`)** | `batch(50) items \| send!` | Ciclo slice chunked `for _bi := 0; _bi < len(items); _bi += 50` con boundary check | **~80% righe / ~72% token** | `codegen.go` |
| 11 | **Valvola Iterativa (`loop`)** | `loop(k:=0,k<n)->k++ { ... }` | Ciclo `for k := 0; k < n; k++ { ... }` (Turing-complete) | **~30% righe** | `codegen.go` |
| 12 | **Endpoint JSON / Raw HTTP (`HTTP`)** *(Estensione Sez. 6)* | `HTTP P /api/quote calcQuote` oppure `HTTP G /export fn as text/csv` | `RegisterRoutes(mux)`: check metodo HTTP, decode JSON o query params (`G`/`D`), `req.Validate()`, risposta JSON o MIME custom (`text/html`, `text/markdown`, `text/csv`) | **~94% righe / ~86% token** | `03_rest_service.dens`, `apps/dens_bench_arena.dens` |
| 13 | **Import Esterni & Alias (`I` / `USE`)** | `USE "github.com/google/uuid" as uid` | `import ( uid "github.com/google/uuid" )` + `go mod tidy` automatico in `dens build` | **Zero wrapper** | `tests/interop_smoke.dens` |
| 14 | **Escape Hatch Go Puro (`GO` / `@go`)** | `GO { if x > 0 { ... } }` (modulo o funzione) | Emissione verbatim nel file `.go` con bilanciamento graffe annidate (copertura 100% Go: `unsafe`, `reflect`, `select`) | **100% copertura Go** | `tests/interop_smoke.dens`, `codegen_test.go` |
| 15 | **Variabili di Modulo (`VAR`)** | `VAR db:*sql.DB` oppure `VAR mu:sync.Mutex` | Dichiarazione package-level `var ( db *sql.DB )` + tracking automatico riassegnazioni (`x = val` vs `x := val`) | **Zero `GO {}` per stato globale** | `apps/dens_bench_arena.dens` |
| 16 | **SQLite Dichiarativo (`STORE`)** *(v0.2)* | `STORE User in db as "users"` | Auto-genera `Init<T>Table`, `Save<T>`, `Get<T>`, `List<T>`, `Delete<T>`, `Count<T>` senza `rows.Scan` | **~92% righe SQL** | `codegen_test.go`, `apps/dens_bench_arena.dens` |
| 17 | **Built-in I/O On-Demand (`J`, `NET`, `SH`)** *(v0.2)* | `J.obj`/`J.str`, `NET.post`/`NET.hdr`, `SH.run`/`SH.has` | JSON dinamico dot-path, HTTP client con timeout+latenza, subprocess con timeout (emessi solo se usati) | **~80% boilerplate I/O** | `codegen_test.go`, `apps/dens_bench_arena.dens` |
| 18 | **Inline Catch (`!!`) & Goroutine (`spawn`)** *(v0.2)* | `x := fn() !! e => return ...` · `spawn { ... }` | Gestione errori inline senza `if err != nil` + goroutine nativa senza `GO {}` | **Zero `if err != nil` manuali** | `codegen_test.go`, `apps/dens_bench_arena.dens` |
| 19 | **Source Map (`//line`)** *(v0.2)* | Automatico su `T`, `FSM`, `F`, `TEST` (anche multi-file) | Ogni errore Go punta al **file e riga esatti `.dens`** per autocorrezione AI (`Pass@k`) | **Debug diretto su `.dens`** | `codegen_test.go`, `examples/erp_backend/` |
| 20 | **Transazioni ACID (`TX`) & `STORE` Enterprise** *(v0.3)* | `TX in db { ... }` · `STORE T in db dialect=postgres` | Auto-migrazione `ALTER TABLE ADD COLUMN`, `SaveTx`/`DeleteTx`, `Page<T>`, rollback automatico su errore | Rollback automatico su errore | `examples/erp_backend/` |
| 21 | **HTTP Enterprise (`auth`, `audit`, `:id`, `ReqCtx`, `AUTH`, `HTTPErr`)** *(v0.3)* | `HTTP P /api/inv/:id fn [auth=Admin] [audit=INV_NEW]` | Routing Go 1.22+ metodo+path, HMAC Bearer token, RBAC `401`/`403`, multi-tenancy, Audit ISO | **~90% boilerplate Security** | `examples/erp_backend/` |
| 22 | **Tipo `money`, `CRON` & SDK TypeScript/OpenAPI (`dens sdk`)** *(v0.3)* | `total:money` · `CRON "0 2 * * *" fn` · `dens sdk --ts --openapi` | Centesimi `int64` esatti (`MONEY.*`), job schedulati, client TypeScript + OpenAPI 3.0.3 a **0 token AI** | **Contratto FE/BE gratis** | `examples/erp_backend/generated/` |
| 23 | **Errori con codice e stato (`FAIL`)** *(v0.6–v0.8)* | `FAIL len(xs) == 0 422 "lines: must not be empty"` · `FAIL c "CODE: msg"` · `FAIL c => e` | `if c { return zero, ... }` con `errors.New` o `HTTPErr(stato, msg)`; con `HTTPErrorBody` si formatta il corpo della risposta | ~3–5 righe per controllo | `TestV06FailAndConditionalReturn`, `TestV08HTTPExtensions` |
| 24 | **Ritorno e guardie condizionali** *(v0.6)* | `R c => v` · `x := ? c1=>a \| _=>b` | `if c { return v }` · `switch` che assegna `x` | ~3–6 righe | `TestV06FailAndConditionalReturn`, H01–H07 |
| 25 | **SQL tipizzato (`QUERY`)** *(v0.8)* | `QUERY listRows(lim:i)->[]Row in db "SELECT id, name FROM rows LIMIT :lim"` | Funzione tipizzata: parametri nominati legati per posizione, righe lette in struct (`[]T`, `T` o scalare) | ~10–25 righe | `TestV08dQuery`, RealWorld su SQLite |
| 26 | **Opzioni HTTP e `HTTP *`** *(v0.8)* | `HTTP * [lock]` · `HTTP P /api/x fn [auth=*] [status=201]` · `HTTP PATCH ...` | Opzioni applicate a tutte le rotte (lock di lettura/scrittura, stato di default, autenticazione con qualsiasi ruolo valido); body e header in `ReqCtx` | ~5–15 righe per rotta | `TestV08HTTPExtensions`, `TestV08jCallArgFallback` |
| 27 | **Accodamento e tipi di ritorno** *(v0.8)* | `xs += v` · `x.Campo += v` · `->map[string]any` · `xs \| first` | `append` (anche su un campo slice di una `T` e dentro un `if` su una riga); `first` restituisce l'elemento | ~1–3 righe | `TestV08gBlindB`, `TestV08kFinalBlind`, `TestV09MapStageBuiltinType` |
| 28 | **JSON dinamico (`J.*`)** *(v0.8)* | `J.sub(raw,k)` · `J.str(raw,k,def)` · `J.strs(raw,k)` · `J.present/has/obj/encode` | Estrazione per percorso da JSON grezzo (mai `nil` per `strs`, valore di default), costruzione di oggetti | ~5–10 righe per accesso | `TestV08cJSONDefaultsAndMultiRail` |
| 29 | **Valore di riserva (`??`)** *(v0.8)* | `n := strconv.Atoi(q) ?? 20` · `f(x ?? "anon")` · `VAR p = os.Getenv("PORT") ?? "8080"` | `_densOr(...)`: per `(T, error)` il default scatta sull'errore, per un valore singolo quando è zero; ammesso anche negli argomenti di chiamata | ~3 righe | `TestV08jCallArgFallback`, `TestV08kFinalBlind` |
| 30 | **Hook HTTP (`HTTPErrorBody`, `AuthCheck`)** *(v0.8)* | `HTTPErrorBody = fn` · `AuthCheck = fn` | Formato personalizzato del corpo d'errore e verifica del token; schemi `Bearer` e `Token` | ~10–20 righe | `TestV08HTTPExtensions`, RealWorld |

---

## Parte B — Macro-Costrutti Web (`dens serve`)

| # | Macro-Costrutto | Sintassi `.dens` | Espansione Runtime su `dens serve` | Risparmio vs Full-Stack Classico |
|---|---|---|---|---|
| W1 | **Shell WebApp (`APP`)** | `APP "Titolo" sub="..." theme=dark accent=#8b5cf6` | SPA responsive dark/light con navbar, tab, selettore ruolo (DEV) o auth Cookie HMAC (PROD) | **~96% token** |
| W2 | **CRUD Full-Stack (`CRUD`)** | `CRUD /matches Match [R:* W:C,A] view=kanban:res+table` | Storage SQLite + 5 API REST (`GET/POST/PUT/DELETE`) + RBAC + Validazione `T` & transizioni `FSM` + Audit Trail + UI Tabella/Kanban/Card + Upload File | **~97% token** |
| W3 | **Azione + Tool UI (`ROUTE`)** | `ROUTE P /pdf/summarize [*] tool="Riassumi" in(doc:file,mode:Rapido\|AI_Gemini) => { ... }` | Endpoint REST autenticato + form UI con Drag&Drop file (20 MB) + sandbox `I`/`S` (`S.ft`, `S.ai`, `S.p`, `S.db`, `S.rnd`) + download PDF/CSV | **~95% token** |
| W4 | **Security Gate (`VERIFY`)** | `VERIFY{ P /docs @C {...} -> 201 }` | Esecuzione automatica in SQLite `:memory:` isolata prima dell'attivazione live (rifiuto `422` se fallisce anche 1 solo test) | **Zero regressioni** |

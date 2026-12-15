# Progetto: RealWorld ("Conduit") backend in Dens, con benchmark contro Python/FastAPI e Go puro

Lavori nel repo Dens. Rispondi e scrivi i report in italiano; codice e commenti in inglese.

## 0. Regole di ingaggio (leggile prima di toccare qualsiasi cosa)

1. **Branch separato.** Lavora in un branch/worktree git dedicato (`realworld-dens`). Non fare commit sul branch principale e non fare push. Altri (Gemini, Marco) modificano in parallelo `internal/`, `apps/` e `docs/`.
2. **Dens puro.** Scrivi tutto in Dens (`docs/DENS_AI_MANUAL.md`, `docs/HELPDEV.md`, `SYNTAX_CATALOG.md`). Plain Go solo dentro corpi di algoritmo dove non esiste un costrutto Dens. Mai `if`/`else`/`switch`: usa `FAIL`, `R cond => v`, `x = ? cond => v`, pipeline, `fold`, `+=`, `TX { }`, `loop(`.
3. **Zero logica Conduit nel compilatore.** Se manca una feature, estendi `internal/` in modo **generico** (es. schema di autenticazione configurabile `Token` oltre a `Bearer`), mai con nomi o regole RealWorld. A fine lavoro: `grep -ri "conduit\|realworld\|favorit\|slug" internal/` non deve trovare nulla di specifico.
4. **Non rompere nulla.** Prima di ogni modifica a `internal/` esegui `go test ./...`; deve restare verde (inclusi i test di codegen). Aggiungi test per ogni estensione.
5. **Tieni un log.** Mantieni `benchmarks/realworld_dens/WORKLOG.md` (per ogni tappa: tentativi, errori del transpiler incontrati, correzioni, tempo) e `benchmarks/realworld_dens/GAPS.md` (una riga per ogni feature mancante al linguaggio: problema, soluzione generica, file e righe toccati, test aggiunto). Il GAPS.md è il risultato più prezioso: sii onesto, non nascondere i punti in cui hai dovuto aggirare Dens con Go.
6. **Non leggere né pubblicare segreti** (`ai_config.json`, DB dell'harness).
7. Il lavoro si fa sul PC di Marco (Go, Node/npx, Python): usa `device_bash` sulla cartella del progetto. Se manca un tool (Go, Node, Python, tiktoken), dillo subito con la richiesta precisa.

## 1. Specifica da implementare

Specifica ufficiale **RealWorld / Conduit** (`gothinkster/realworld`, API v1) in `benchmarks/realworld_dens/`, compilabile con `dens build` in un singolo binario. Usa i costrutti nativi: `T` con vincoli (`[email]`, `[nonempty]`), `STORE` su SQLite con auto-migrazione e paginazione, `HTTP` con `[auth=...]`, `TX`, `dens sdk` per OpenAPI. **Verifica prima che ciascun costrutto esista davvero** (manuale e catalogo): quello che manca finisce in GAPS.md ed è un lavoro di estensione generica.

- **Auth & Users:** `POST /api/users`, `POST /api/users/login`, `GET /api/user`, `PUT /api/user`. JWT con prefisso `Authorization: Token <jwt>`.
- **Profiles:** `GET /api/profiles/:username`, `POST` e `DELETE /api/profiles/:username/follow`.
- **Articles:** `GET /api/articles` (filtri `tag`, `author`, `favorited`, `limit`, `offset`), `GET /api/articles/feed`, `GET /api/articles/:slug`, `POST`, `PUT`, `DELETE /api/articles/:slug`.
- **Favorites:** `POST` e `DELETE /api/articles/:slug/favorite`.
- **Comments:** `POST` e `GET /api/articles/:slug/comments`, `DELETE /api/articles/:slug/comments/:id`.
- **Tags:** `GET /api/tags`.
- **Errori:** `{"errors": {"body": ["..."]}}` con status 401, 403, 404, 422.

## 2. Tappe (una alla volta, con checkpoint)

Non scrivere tutto in un colpo. Per ogni tappa: implementa, `dens build`, avvia il server, esegui **solo la cartella corrispondente** della collection Postman con newman, correggi finché passa al 100%, poi aggiorna WORKLOG.md e fai un commit nel branch.

1. Auth e Users
2. Profiles (follow/unfollow)
3. Articles (CRUD, filtri, paginazione, feed)
4. Favorites, Comments, Tags
5. Suite completa newman (tutte le cartelle, tutte le asserzioni al 100%) e suite `TEST` inline in Dens per la logica core (slug, validazioni, follow/favorite, TX)
6. Benchmark e report (sezione 4)

## 3. Verifica ufficiale

Scarica la collection ufficiale (`Conduit.postman_collection.json`, nel repo `gothinkster/realworld`, cartella `api/`) e il suo environment. Eseguila con `npx newman run ... --env-var APIURL=http://localhost:<porta>/api` (e le variabili `USERNAME`, `EMAIL`, `PASSWORD` richieste dalla collection). Non modificare la collection né le asserzioni: salva il comando esatto e l'output (riassunto newman) in `benchmarks/realworld_dens/NEWMAN_RESULT.md`. Ogni asserzione fallita si risolve nel codice, non nel test.

## 4. Benchmark comparativo (`run_benchmark.py` → `REALWORLD_BENCHMARK_REPORT.md`)

Tre implementazioni della stessa API, stessa collection newman al 100% per tutte, **stesso database SQLite** per tutte:
- **Dens** (`benchmarks/realworld_dens/`).
- **Python/FastAPI**: usa un repo di riferimento fissato (consigliato `nsidnev/fastapi-realworld-example-app`, commit fissato). Se usa Postgres, adattalo a SQLite oppure dichiara la differenza nel report. Se non riesce a passare newman al 100%, dichiaralo.
- **Go puro**: scrivi tu la stessa app in Go idiomatico (stdlib + driver SQLite) in `benchmarks/realworld_go/`, con le stesse regole e newman al 100%. Serve come baseline onesta, perché Dens genera Go: confrontarsi solo con Python gonfia il risultato.

Misure (nel report, con metodo e comandi riproducibili):
1. **Codice e token.** Solo codice applicativo: esclusi test, Docker, migrazioni, CI, lockfile, README. Per ogni implementazione: file, righe non vuote, caratteri, token reali `tiktoken` `cl100k_base`. Riporta separatamente il costo del manuale Dens (token) che un modello deve avere in contesto.
2. **Contesto AI.** Per un compito fisso ("aggiungi un campo `readingTime` a `createArticle`"), misura i token da leggere per poterlo fare in Dens (`dens context` sulla funzione) e in FastAPI/Go, con la stessa regola di selezione dei file per tutti (dichiarala nel report).
3. **Load test HTTP.** Stesso carico per tutti: 10.000 richieste, 50 concorrenti, su `GET /api/articles` e `GET /api/tags` (lettura) e su `POST /api/articles` (scrittura, con utente autenticato). Registra RPS, latenza p50/p95/p99, RAM di picco (MB) e cold-start. Stessa macchina, stessi dati iniziali, un server alla volta, 1 giro di warm-up scartato, 3 ripetizioni (riporta la mediana). Dens e Go puro avranno numeri simili: è atteso e va scritto nel report.
4. **Conclusioni oneste.** Cosa Dens fa risparmiare davvero (token, righe), cosa no, e quante estensioni al compilatore sono servite (rimanda a GAPS.md). Nessuna conclusione non supportata dai numeri.

## 5. Consegna

- `benchmarks/realworld_dens/` (app, suite `TEST`, run_benchmark.py, report, WORKLOG.md, GAPS.md, NEWMAN_RESULT.md), `benchmarks/realworld_go/`, riferimento FastAPI fissato (submodule o istruzioni di clone al commit esatto).
- Elenco delle modifiche a `internal/` (file, motivo, test) e conferma che `go test ./...` è verde.
- Un riepilogo finale breve: newman X/Y asserzioni, tabella token/righe, tabella load test, numero di gap.

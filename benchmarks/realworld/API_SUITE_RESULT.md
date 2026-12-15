# Suite API ufficiale RealWorld — risultati

La collection Postman (`Conduit.postman_collection.json`) non è più nel repo ufficiale: `gothinkster/realworld`
ora usa **Hurl** come fonte di verità (`specs/api/hurl/*.hurl`) e ne genera automaticamente una collection **Bruno**
(`specs/api/bruno`, tenuta allineata in CI). Ho usato la collection Bruno con la CLI ufficiale (`@usebruno/cli` 4.4.0,
`--sandbox safe`), perché nel sandbox non era consentito eseguire il binario Hurl scaricato. Nessun file della suite è stato modificato.

Comando (per ogni cartella della collection):

```
bru run <cartella> --env local --env-var "host=http://localhost:8000" --sandbox safe
```

oppure `HOST=http://localhost:8000 benchmarks/realworld/bench/run_api_suite.sh`.

Le asserzioni `expect(...)` negli script post-risposta sono applicate davvero: ho verificato con una copia alterata
di `auth/01-register.bru` (atteso `bio == "NOPE"`) che la richiesta risulta **Failed**.

| Cartella | Dens | Go (stdlib) | FastAPI |
|---|---|---|---|
| auth | 20/20 | 20/20 | 20/20 |
| profiles | 7/7 | 7/7 | 7/7 |
| articles | 17/17 | 17/17 | 17/17 |
| favorites | 9/9 | 9/9 | 9/9 |
| comments | 13/13 | 13/13 | 13/13 |
| tags | 4/4 | 4/4 | 4/4 |
| feed | 12/12 | 12/12 | 12/12 |
| pagination | 7/7 | 7/7 | 7/7 |
| errors-auth | 23/23 | 23/23 | 23/23 |
| errors-articles | 20/20 | 20/20 | 20/20 |
| errors-authorization | 9/9 | 9/9 | 9/9 |
| errors-comments | 10/10 | 10/10 | 10/10 |
| errors-profiles | 6/6 | 6/6 | 6/6 |
| **Totale** | **157/157** | **157/157** | **157/157** |

(richieste passate; le asserzioni `assert {}` sono 157/157 in tutti e tre i casi, più gli `expect` negli script.)
La versione Dens è passata al **primo** giro completo, dopo le estensioni al transpiler descritte in GAPS.md.

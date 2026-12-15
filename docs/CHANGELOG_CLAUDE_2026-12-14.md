# Modifiche fatte da Claude il 2026-12-14 (da leggere prima di toccare questi file)

## Transpiler / linguaggio
- `internal/codegen/codegen.go`
  - vincolo `[A|B|C]` su campi stringa (prima ignorato): ora `switch` con errore `invalid <campo>: "<valore>"`.
  - guard dentro la mappa: `@(? c=>v | _=>d)` (`emitMapStage`, `inferMapType`, `fieldGoType`, `lastMapIndex`).
  - pipeline senza terminale = collect; collect in `make([]T, …)` tipizzato (`mapTypeHint`); `_ = _it` se non ci sono stadi.
  - TEST: `isAutoAssertLine` (righe di controllo, `{`, `}`, `else`, `:=` NON sono auto-assert; bug che rendeva H03 impossibile) e `stripStringLits` (gli import nei test si cercano fuori dalle stringhe).
  - `inferSumType` gestisce anche le guard.
- `internal/lexer/lexer.go`: pipeline su più righe (riga che inizia con `|`, o `@(`/`?(` ancora aperto) + `openParenDepth`.
- `internal/parser/parser.go`: `err="X"` e `[err="X"]` accettati; stati FSM senza `->` (terminali).
- `cmd/dens/main.go`: suggerimenti diagnostici (`undefined: pkg.Func`, import mancante solo per nome di package, `has no field or method`), applicati anche ai fallimenti di `go build` e `go test -c`.
- Test aggiunti in `codegen_macros_test.go`: `TestEnumConstraintInBrackets`, `TestMapGuardAndMultilinePipeline`, `TestAutoAssertSkipsControlFlowAndStringImports`.

## Prompt, manuale, HELPDEV (oggi)
- `apps/dens_eval_harness.dens`
  - `densRules` e `nativeRules`: «usa il meno Go possibile; Go solo nei corpi di algoritmo; mai `if cond { return …, errors.New(…) }` né `if cond { return v }`».
  - `fewShotDens` ora usa `FAIL` (prima mostrava `if/return errors.New`).
  - prompt `dens_strict`: aggiunto `loop(...)` al posto del `for` e «Go al minimo».
  - `calcDensLinePct` riscritta + nuova `densLineKind`: % = righe con costrutti Dens ÷ (Dens + Go di logica); struttura (`M`,`T`,`F`,`FSM`,`VAR`) e `R x` semplici sono neutre; riconosce `loop(`, `batch(`, righe che iniziano con `|`. Tutta Go = 0 %. Si ricalcola a ogni caricamento: cambia anche i valori dei run vecchi.
  - `densHints` / `hintUseFail` / `hintUseCondRet` nei retry.
- `docs/DENS_AI_MANUAL.md`: «Style rule» (poco Go), righe Per-item guard / Filtered list / Multi-line pipeline, esempio `shipping()`, nota su `loop(`.
- `docs/HELPDEV.md`: nuova Rule 0 («costrutto Dens se esiste; Go solo negli algoritmi»), sezione 6b (FAIL / `R cond => val`), `loop(` al posto di `seq`/`range`.
- `training/`: `gen_dens_dataset_v05.py`, dataset v0.5 (893 esempi), `Modelfile.v05` con lo stesso prompt di sistema. Le risposte del dataset usano ancora `if … errors.New`: da rigenerare con `FAIL` / `R cond => val`.

## Da non rompere
- `isAutoAssertLine` e `stripStringLits` (H03).
- La metrica `% Dens` (vedi sopra).

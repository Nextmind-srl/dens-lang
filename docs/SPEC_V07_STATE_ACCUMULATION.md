# DENS v0.7 — proposta: accumulo e stato senza Go

## Perché

Dopo la v0.6 (`FAIL`, `R cond => val`) i modelli in modalità `dens_strict` non scrivono più
`if`, ma restano righe Go. Ho analizzato i 14 run strict (id 235 e 246–258):

| Task | Righe Go rimaste | Quali |
|------|-----------------:|-------|
| H02 (macchina a stati) | 3–4 su 11–17 | `cur := initial` / `for _, next := range steps {` / `cur = next` |
| H06 (fatture, stato di modulo) | 25 su 80 | 9 `append`, 8 assegnazioni di campi/slice, 6 `:=`, 2 `for` |

Sono due schemi, non errori dei modelli: **portare uno stato lungo una lista di passi**
e **aggiungere a una lista**. Oggi Dens non ha un costrutto per nessuno dei due
(le pipeline `| ?`, `| @`, `| sum` trasformano e filtrano, ma non propagano uno stato).

## 1. `| fold(init, fn)` — riduzione sequenziale (terminale di pipeline)

```dens
F step(cur:s,nx:s)->?s{
FAIL !OrderSt(nx).Valid() "VALIDATION: invalid state"
OrderSt(cur).CanTransition(OrderSt(nx))!
R nx
}
F applyTransitions(initial:s,steps:[]s)->?s{
FAIL !OrderSt(initial).Valid() "VALIDATION: invalid initial state"
R steps | fold(initial, step)!
}
```

`fn` ha firma `(acc:A, x:T)->A` oppure `(acc:A, x:T)->?A`. Con `?A` l'errore interrompe
la riduzione (e va gestito con `!` / `??` / `!!` come le altre pipeline). Espansione:

```go
acc := initial
for _, x := range steps {
    var err error
    acc, err = step(acc, x)
    if err != nil { return "", err }
}
return acc, nil
```

Restano fuori `scan` (stati intermedi) e `fold` con più accumulatori: per ora una sola forma.

## 2. `xs += v` — aggiunta a una lista

```dens
logs += fmt.Sprintf("PAY:%d", id)
invoices += Invoice{Id: id, Email: email}
logs += ...newLogs
```

Vale quando il lato sinistro è uno slice `[]T`: `xs += v` → `xs = append(xs, v)`,
`xs += ...ys` → `xs = append(xs, ys...)`. Non cambia il significato di `+=` su numeri e
stringhe: si decide dal tipo del lato sinistro (o, se il tipo non è deducibile, dal
prefisso `...` o da un letterale `T{...}`).

## 3. `TX { ... }` — blocco atomico sullo stato di modulo (senza database)

Oggi `TX in db { ... }` è una transazione SQL (`*sql.Tx`, rollback con `!`). Per lo stato
in memoria (`VAR` di modulo) manca l'equivalente. Proposta: la stessa parola, senza `in`.

```dens
F payBatch(role:s,items:[]PayItem)->?{
FAIL !canWrite(role) "FORBIDDEN: role not authorized"
FAIL len(items) == 0 "VALIDATION: empty batch"
TX {
loop(i:=0,i<len(items))->i++ {
applyPay(invoices, items[i].InvoiceId, items[i].AmountCents)!
logs += fmt.Sprintf("PAY:%d", items[i].InvoiceId)
}
}
R nil
}
```

Semantica: all'ingresso si copia ogni `VAR` di modulo (slice con `append([]T(nil), x...)`,
mappe con copia, struct per valore); se dentro il blocco esce un errore (`!`, `FAIL`,
`return err`) lo stato torna alla copia; altrimenti resta com'è. Il blocco si comporta come
una funzione `->?`: l'errore esce dalla `F` che lo contiene. Costo O(dimensione dello stato)
per blocco: accettabile per stato di test e applicazioni piccole; da documentare.
Non protegge dalla concorrenza (nessun lock): se serve, si aggiunge dopo.

**Perché non `STORE` + `TX in db` per H06:** (1) il contratto di H06 è identico in Go, Python e
Dens (stato in memoria con `reset()`); passare a `STORE` lo renderebbe un task diverso e
il confronto tra linguaggi non sarebbe più onesto; (2) richiede un database e il driver
SQL nel sandbox di verifica, quindi test più lenti e più cose che possono rompersi; (3) per
lo stato in memoria SQL è eccessivo: `STORE` resta la scelta per i dati persistenti.

## Risultato atteso

| Task | Righe Go oggi | Dopo `fold` + `+=` |
|------|--------------:|-------------------:|
| H02 | 3–4 | 0 |
| H06 | 25 | ~6 (restano i calcoli `vat := ...`; lo snapshot di `payBatch` sparisce con `TX { }`) |

## Fuori da questa spec (domande aperte per Marco)

- Deciso: estendere `TX` allo stato di modulo (sezione 3), non cambiare il contratto di H06.
- Deciso: il linter `dens_strict` **NON vieta `for`** (resta libero nei corpi di algoritmo puro; `fold` e `loop(` sono incoraggiati nel prompt e misurati da `% Dens`).

## Cosa deve fare chi implementa (Gemini)

1. Implementare `| fold(init, fn)`, `xs += v` / `xs += ...ys` e `TX { ... }` (senza `in`) nel transpiler (`internal/codegen`, `internal/lexer` se serve).
2. Test: `TestV07FoldAndAppend` in `codegen_macros_test.go` (con `fold` che propaga l'errore, `+=` su `[]string`, su `[]Struct` e con `...`, e `TX { }` che ripristina `VAR` slice/mappa/struct dopo un errore e le lascia dopo un successo).
3. Aggiornare `docs/DENS_AI_MANUAL.md` (due righe nella tabella dei costrutti) e `docs/HELPDEV.md`.
4. Aggiornare `detectDensSuperOps` (badge `fold`, `append`) e `densLineKind` nell'harness: le righe con `| fold(` o `+= ` su slice vanno contate come Dens.
5. Ricompilare `dens.exe` e l'exe dell'harness. Non cambiare la semantica di `calcDensLinePct` senza dirmelo.
6. Avvisare Marco: io rigenero poi il dataset (v0.6) con i nuovi costrutti e rilancio i test.

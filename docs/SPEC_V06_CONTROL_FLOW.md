# DENS v0.6 — proposta: controllo di flusso in Dens

## Perché

Analisi di 33 soluzioni Dens passate nel benchmark (Claude, Gemini, dens-coder):
solo il 20 % delle righe è Dens, l'80 % è Go. Le righe Go più frequenti sono
312 `if ...`, quasi tutte nella forma «se condizione, esci».

Spaccatura dei 312 `if`:

| Ricorrenze | Forma                                            | Costrutto Dens oggi |
|-----------:|--------------------------------------------------|---------------------|
|        131 | esce con un errore                               | manca               |
|        108 | esce con un valore                               | manca               |
|         71 | esegue qualche istruzione (accumula, logga, …)   | manca               |
|          2 | `continue` / `break` in un ciclo                 | manca               |

Oggi Dens ha solo `R ? c=>v | _=>d` e `x := ? c=>v | _=>d`, che *scelgono un
valore*. Manca un condizionale istruzione. Di seguito tre aggiunte piccole,
una per riga ciascuna, che tolgono il grosso delle 312 righe Go.

## 1. `FAIL cond "CODICE: messaggio"` — uscita con errore

Il pattern più copiato (131 righe). Sintassi:

```dens
FAIL amount < 0 "VALIDATION: negative amount"
FAIL len(sku) == 0 "VALIDATION: empty sku"
```

Vale solo dentro una `F ... ->?T` o `F ... ->?`. Il transpiler espande in:

```go
if amount < 0 { return <zero di T>, errors.New("VALIDATION: negative amount") }
if len(sku) == 0 { return "", errors.New("VALIDATION: empty sku") }
```

Il valore zero lo deduce dal tipo di ritorno. Il messaggio accetta una stringa
letterale o un'espressione (`fmt.Sprintf` ok). Se la `F` restituisce `->?`
senza valore, emette solo `return errors.New(...)`.

Opzionale: `FAIL cond` senza messaggio → errore generico
`"<nome F>: <cond testuale>"`.

## 2. `R cond => valore` — ritorno condizionato in una riga

Il secondo pattern per frequenza (108 righe). È la guard di oggi senza il `?`
e senza il ramo default: se la condizione è vera, esce, altrimenti prosegue.

```dens
R n < 2 => false
R err != nil => "", err
```

Transpiler:

```go
if n < 2 { return false, nil }
if err != nil { return "", err }
```

Per le funzioni `->?T` il `, nil` finale è automatico, come nelle `R` normali.

Vincolo: una condizione, un ramo, su una riga. Per più rami si usa la guard
multi-ramo di oggi (`R ? ... | _=>...`). Così le due forme restano distinte e
leggibili.

## 3. `? cond { ... }` — blocco condizionale

Copre i 71 casi rimasti. Sintassi mutuata dalla guard:

```dens
? ok { total += amount
       n++ }

? !found { log = append(log, "miss: "+id)
           return }
```

Transpiler: `if cond { ... }` identico. Niente `else`: se serve la scelta,
esiste già `x := ? ...`. Niente `else if`: si scrivono due `? cond { }` di
seguito.

Risparmio marginale rispetto a Go (una parola). Si potrebbe anche NON
aggiungerlo e lasciare a Go questi 71 casi: la decisione è tua. Io lo
aggiungerei solo per coerenza stilistica, così un file Dens finito può non
contenere la parola `if`.

## Interazione con il resto del linguaggio

- `FAIL` e `R cond => v` NON sono espressioni, sono istruzioni di una riga:
  non vanno dentro `@(...)` né `?(...)` di una pipeline.
- Dentro un `TEST` queste forme passano come-sono a Go (il test deve poter
  usare `if ... { t.Fatalf }` come oggi).
- Le stringhe di `FAIL` seguono le stesse regole degli altri costrutti: ASCII
  fuori dai literal, `%` raddoppiato solo se finisce in `t.Fatalf`.
- Nessun impatto su `!`, `!!`, `??`, `par`, `FSM`, `T`: restano invariati.

## Priorità di implementazione

1. `FAIL` da solo — massimo impatto, parser locale, 1–2 ore di lavoro.
2. `R cond => v` — stesso parser della guard, riuso al 90 %.
3. `? cond { }` — da valutare dopo aver misurato 1 e 2.

## Come misurare che sia servito

Aggiungere all'harness due numeri per run Dens:

- **% di righe Dens** = righe che iniziano con `M|I|USE|VAR|T|FSM|STORE|HTTP|
  F|memo|TEST|R|FAIL|?` o che contengono `|`, `!`, `??`, `!!`, `:= ?`, ` = ?`.
- **% di righe Go pure** = il resto.

Obiettivo: un task Dens "ben scritto" deve stare sopra 60 % di righe Dens.
Oggi siamo al 20 %. Con le tre aggiunte proposte conto ~55 %.

## Costo in token del prompt

Spiegare `FAIL` a un modello: ~30 token. Lo risparmia già dopo 2–3 usi,
perché ogni `if cond { return zero, errors.New("...") }` costa ~15 token in
più della forma `FAIL cond "..."`.

## Alternative valutate e scartate

- **Macro di libreria tipo `fail(cond, msg)`**: ogni chiamata resta una
  funzione Go, non risparmia righe, e non deduce il valore zero.
- **Operatore postfisso `cond !! "msg"`**: confonde con `!!` che esiste già
  (inline catch su errori).
- **`guard cond else { ... }`** (stile Swift): due parole invece di una,
  nessun vantaggio sulla forma `FAIL`.

---

Firma: proposta scritta sulla base di dati misurati nel DB del benchmark il
2026-12-14. Nessuna aggiunta sintattica entra senza aver misurato prima.

---

## Decisione implementativa (v0.6 — approvata & implementata)

- **#1 `FAIL` → APPROVATO & IMPLEMENTATO** (131/312 casi, massimo risparmio token):
  - `FAIL cond "CODICE: msg"` (stringa letterale; gestisce stringhe anche dentro `cond`, es. `FAIL role != "ADMIN" "FORBIDDEN: admin only"`)
  - `FAIL cond => expr` (per espressioni dinamiche come `fmt.Sprintf(...)`)
  - `FAIL cond` (messaggio automatico `"<fn>: <cond>"`)
- **#2 `R cond => valore` → APPROVATO & IMPLEMENTATO** (108/312 casi):
  - Riusa `emitReturn` (aggiunge `, nil` su `->?T` per 1 valore; supporta `R err != nil => "", err` per 2 valori).
- **#3 `? cond { ... }` → SCARTATO PER ORA:** `?` e `if` costano entrambi 1 token BPE (0 token risparmiati), e tenere due modi per lo stesso blocco crea attrito sui 14B. `#1 + #2` coprono già il **77% (239/312)** di tutti gli `if` con vero risparmio di token e leggibilità.
- **Metrica `% righe Dens` → IMPLEMENTATA** nell'harness (`densLinePct` + export MD/CSV).

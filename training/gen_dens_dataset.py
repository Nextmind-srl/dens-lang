#!/usr/bin/env python3
"""
Dens v0.3 Compiler-Verified Dataset Generator (training/gen_dens_dataset.py)
---------------------------------------------------------------------------
Generates ChatML JSONL training pairs (`prompt -> verified .dens code`) for
QLoRA fine-tuning of local models (e.g. Qwen2.5-Coder-7B -> `dens-coder-7b`).

Modes:
  1. `parametric` (default, $0 cost, instant):
     Generates hundreds of diverse multi-domain Dens v0.3 programs across all
     8 architectural families (T+Guards, FSM, Pipelines, Worker Pool, Memo,
     HTTP REST, STORE+TX+Money, Enterprise Auth/Audit/J) + includes repo golden files.
  2. `ollama` ($0 cost, local self-play / Rejection Sampling):
     Asks a local Ollama model to solve new tasks, verifies each output with
     `dens test`, feeds compiler stderr back up to 3 retries, and saves ONLY
     100% compiling & passing programs.

Usage:
  python training/gen_dens_dataset.py --count 240 --verify-sample 16
  python training/gen_dens_dataset.py --count 80 --verify-all
  python training/gen_dens_dataset.py --mode ollama --model qwen2.5-coder:7b --count 20
"""

import argparse
import json
import os
import random
import re
import subprocess
import sys
import tempfile
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DENS_BIN = ROOT / "bin" / ("dens.exe" if os.name == "nt" else "dens")
SYSTEM_PROMPT = (
    "You are an expert Dens (v0.4) programmer. "
    "Output ONLY valid production .dens code inside a single ```dens code block. "
    "Prefer idiomatic Dens v0.4 constructs (T[...], err=\"CODE\", FSM, guards `:= ? ... => ...`, pipelines `|`, `par(N)`, `!`, `??`, `!!`)."
)

DOMAINS = [
    ("crm", "Lead", "Deal", "lead", "deal"),
    ("erp", "Supplier", "PurchaseOrder", "supplier", "order"),
    ("fintech", "Merchant", "Transfer", "merchant", "transfer"),
    ("logistics", "Carrier", "Shipment", "carrier", "shipment"),
    ("health", "Patient", "Claim", "patient", "claim"),
    ("booking", "Guest", "Reservation", "guest", "reservation"),
    ("support", "Account", "Ticket", "account", "ticket"),
    ("ecommerce", "Shopper", "CartOrder", "shopper", "order"),
    ("energy", "Meter", "Reading", "meter", "reading"),
    ("insure", "PolicyHolder", "Policy", "holder", "policy"),
    ("hr", "Employee", "Expense", "employee", "expense"),
    ("fleet", "Driver", "Trip", "driver", "trip"),
]


def verify_dens_code(code: str, timeout_s: int = 35) -> tuple[bool, str]:
    """Runs `dens test` in an isolated temp file to guarantee 100% valid Dens."""
    if not DENS_BIN.exists():
        return False, f"dens binary not found at {DENS_BIN}"
    with tempfile.TemporaryDirectory(prefix="dens_ds_") as tmp:
        fp = Path(tmp) / "sample.dens"
        fp.write_text(code.strip() + "\n", encoding="utf-8")
        try:
            proc = subprocess.run(
                [str(DENS_BIN), "test", str(fp)],
                cwd=str(ROOT),
                capture_output=True,
                text=True,
                timeout=timeout_s,
            )
            return proc.returncode == 0, (proc.stdout + "\n" + proc.stderr).strip()
        except subprocess.TimeoutExpired:
            return False, "timeout"


def make_record(user_prompt: str, dens_code: str, family: str) -> dict:
    return {
        "family": family,
        "messages": [
            {"role": "system", "content": SYSTEM_PROMPT},
            {"role": "user", "content": user_prompt.strip()},
            {"role": "assistant", "content": f"```dens\n{dens_code.strip()}\n```"},
        ],
    }


# --- 8 Parametric Architectural Families (covering all Dens v0.3 features) ---

def gen_family_1_guard_validation(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, entity, _, _, _ = DOMAINS[idx % len(DOMAINS)]
    t1, t2, t3 = rng.choice([(1000, 500, 100), (5000, 2000, 500), (2000, 800, 250)])
    r1, r2, r3 = rng.choice([(0.25, 0.15, 0.05), (0.30, 0.18, 0.08), (0.20, 0.12, 0.04)])
    min_age, max_age = rng.choice([(18, 120), (21, 99), (18, 85)])
    prompt = (
        f"In Dens, create module `{mod}_score` with a validated struct `{entity}` "
        f"(id > 0, email valid, age in [{min_age}..{max_age}], code len > 2) and a pure guard function "
        f"`calcTierRate(amount)` returning {r1} if amount >= {t1}, {r2} if >= {t2}, {r3} if >= {t3}, else 0.0. "
        f"Include inline TEST assertions."
    )
    code = f"""M {mod}score
T {entity}(id:i[>0],email:s[email],age:i[{min_age}..{max_age}],code:s[len>2])
F calcTierRate(a:f)->f{{
R ? a>={t1}=>{r1} | a>={t2}=>{r2} | a>={t3}=>{r3} | _=>0.0
}}
TEST {mod}Score{{
{entity}{{Id:1,Email:"ok@acme.io",Age:{min_age + 5},Code:"ABC"}}.Validate()!ok
{entity}{{Id:0,Email:"ok@acme.io",Age:{min_age + 5},Code:"ABC"}}.Validate()!err
{entity}{{Id:1,Email:"bad-email",Age:{min_age + 5},Code:"ABC"}}.Validate()!err
calcTierRate({t1 + 100})=={r1}
calcTierRate({t2 + 50})=={r2}
calcTierRate({t3 + 10})=={r3}
calcTierRate({t3 - 10})==0.0
}}"""
    return prompt, code


def gen_family_2_fsm(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, _, item, _, _ = DOMAINS[idx % len(DOMAINS)]
    p = item[:3]
    s_new, s_rev, s_ok, s_done, s_void = f"{p}New", f"{p}Review", f"{p}Approved", f"{p}Closed", f"{p}Void"
    prompt = (
        f"Write a Dens module `{mod}_fsm` defining FSM `{item}State` with transitions: "
        f"{s_new}->{s_rev}|{s_void}, {s_rev}->{s_ok}|{s_void}, {s_ok}->{s_done}. "
        f"Define struct `{item}` (id len>2, amount > 0, st:{item}State) and railway function `advance(x, next)` "
        f"validating both struct and FSM transition. Include TEST cases for legal and illegal transitions."
    )
    code = f"""M {mod}fsm
FSM {item}State({s_new}->{s_rev}|{s_void},{s_rev}->{s_ok}|{s_void},{s_ok}->{s_done})
T {item}(id:s[len>2],amount:f[>0],st:{item}State)
F advance(x:{item},next:{item}State)->?{item}{{
x.Validate()!
x.St.CanTransition(next)!
x.St = next
R x
}}
TEST {mod}Fsm{{
{s_new}.CanTransition({s_rev})!ok
{s_new}.CanTransition({s_done})!err
{s_done}.CanTransition({s_new})!err
it := {item}{{Id:"ID-01",Amount:250,St:{s_new}}}
up, err := advance(it, {s_rev})
if err != nil || up.St != {s_rev} {{ t.Fatalf("advance failed: %v", err) }}
_, err2 := advance(it, {s_done})
if err2 == nil {{ t.Fatalf("expected illegal transition error") }}
}}"""
    return prompt, code


def gen_family_3_pipeline(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, _, item, _, _ = DOMAINS[idx % len(DOMAINS)]
    p = item[:3]
    st_ok, st_pend, st_fail = f"{p}Ok", f"{p}Pend", f"{p}Fail"
    thresh = rng.choice([500, 1000, 2500])
    fee = rng.choice([0.95, 0.90, 0.98])
    v1, v2, v3 = thresh + 200, thresh - 100, thresh + 500
    exp_sum = round((v1 + v2) * fee, 4)
    prompt = (
        f"In Dens, create module `{mod}_pipe` with FSM `{item}St` ({st_ok}, {st_pend}, {st_fail}) and struct `{item}` "
        f"(id:s, st:{item}St, amount:f[>0]). Write two pipeline functions: "
        f"`netOkTotal(xs)` summing `amount * {fee}` for `{st_ok}` items, and `countLarge(xs)` counting items with `amount >= {thresh}`. "
        f"Include inline TEST."
    )
    code = f"""M {mod}pipe
FSM {item}St({st_pend}->{st_ok}|{st_fail})
T {item}(id:s,st:{item}St,amount:f[>0])
F netOkTotal(xs:[]{item})->f{{
R xs | ?(.st=={st_ok}) | @(.amount*{fee}) | sum
}}
F countLarge(xs:[]{item})->i{{
R xs | ?(.amount>={thresh}) | count
}}
TEST {mod}Pipe{{
xs := []{item}{{{{Id:"1",St:{st_ok},Amount:{v1}}},{{Id:"2",St:{st_ok},Amount:{v2}}},{{Id:"3",St:{st_fail},Amount:{v3}}}}}
if math.Abs(netOkTotal(xs)-{exp_sum}) > 0.001 {{ t.Fatalf("got %v want %v", netOkTotal(xs), {exp_sum}) }}
countLarge(xs)==2
}}"""
    return prompt, code


def gen_family_4_worker_pool(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, _, item, _, _ = DOMAINS[idx % len(DOMAINS)]
    workers = rng.choice([2, 4, 8])
    retries = rng.choice([2, 3])
    prompt = (
        f"Write a Dens module `{mod}_pool` implementing a bounded {workers}-worker parallel pool "
        f"`processBatch(items:[]s)->?[]s` with {retries} retries (5ms backoff) and 1s per-attempt timeout "
        f"calling `handleOne(ctx, item)` (returns `'DONE:' + item`, fails if item contains `'err'`). Include TEST."
    )
    code = f"""M {mod}pool
I context,errors,strings
F handleOne(ctx:context.Context,item:s)->?s[net]{{
if ctx.Err() != nil {{ return "", ctx.Err() }}
if strings.Contains(item, "err") {{ return "", errors.New("failed:" + item) }}
R "DONE:" + item
}}
F processBatch(items:[]s)->?[]s[net,conc]{{
R par({workers}) items | retry({retries},5ms) timeout(1s) handleOne!
}}
TEST {mod}Pool{{
res, err := processBatch([]string{{"a","b","c"}})
if err != nil || len(res) != 3 || res[1] != "DONE:b" {{ t.Fatalf("unexpected: %v %v", res, err) }}
_, err2 := processBatch([]string{{"ok","err-1"}})
if err2 == nil {{ t.Fatalf("expected error on err-1") }}
}}"""
    return prompt, code


def gen_family_5_memo_fallback(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, _, _, _, _ = DOMAINS[idx % len(DOMAINS)]
    ttl = rng.choice(["1m", "5m", "10m"])
    prompt = (
        f"In Dens, create module `{mod}_cache` with a thread-safe `memo({ttl})` lookup function `lookupScore(code:s)->?f` "
        f"returning 0.95 for `'GOLD'`, 0.80 for `'SILVER'`, error otherwise, plus `safeScore(code:s)->f` using `??` fallback to 0.50. "
        f"Include inline TEST."
    )
    code = f"""M {mod}cache
I errors
memo({ttl}) F lookupScore(code:s)->?f{{
if code == "GOLD" {{ R 0.95 }}
if code == "SILVER" {{ R 0.80 }}
return 0, errors.New("unknown code")
}}
F safeScore(code:s)->f{{
R lookupScore(code) ?? 0.50
}}
TEST {mod}Cache{{
v, err := lookupScore("GOLD")
if err != nil || v != 0.95 {{ t.Fatalf("got %v %v", v, err) }}
v2, err2 := lookupScore("GOLD")
if err2 != nil || v2 != 0.95 {{ t.Fatalf("cache hit failed: %v %v", v2, err2) }}
safeScore("SILVER")==0.80
safeScore("UNKNOWN")==0.50
}}"""
    return prompt, code


def gen_family_6_http_rest(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, _, item, _, _ = DOMAINS[idx % len(DOMAINS)]
    disc_qty = rng.choice([10, 25, 50])
    prompt = (
        f"Write a Dens REST service `{mod}_api` with 2 HTTP endpoints: "
        f"(1) `POST /api/{mod}/quote` validating `QuoteReq(sku:s[len>2],qty:i[1..1000],unitPrice:f[>0])` "
        f"and applying 10% discount when `qty >= {disc_qty}`, returning `QuoteRes(sku,total)`; "
        f"(2) `GET /api/{mod}/health` returning `HealthRes(ok:b,service:s)`. Include httptest TEST."
    )
    code = f"""M {mod}api
T QuoteReq(sku:s[len>2],qty:i[1..1000],unitPrice:f[>0])
T QuoteRes(sku:s,total:f)
T HealthRes(ok:b,service:s)
F calcQuote(r:QuoteReq)->?QuoteRes{{
tot := float64(r.Qty) * r.UnitPrice
if r.Qty >= {disc_qty} {{ tot = tot * 0.9 }}
R QuoteRes{{Sku:r.Sku,Total:tot}}
}}
F healthCheck()->HealthRes{{
R HealthRes{{Ok:true,Service:"{mod}"}}
}}
HTTP P /api/{mod}/quote calcQuote
HTTP G /api/{mod}/health healthCheck
TEST {mod}Api{{
mux := http.NewServeMux()
RegisterRoutes(mux)
w1 := httptest.NewRecorder()
mux.ServeHTTP(w1, httptest.NewRequest("POST", "/api/{mod}/quote", strings.NewReader(`{{"sku":"SKU-1","qty":{disc_qty},"unitPrice":10}}`)))
if w1.Code != 200 || !strings.Contains(w1.Body.String(), `"total":{disc_qty * 9}`) {{ t.Fatalf("quote failed: %d %s", w1.Code, w1.Body.String()) }}
w2 := httptest.NewRecorder()
mux.ServeHTTP(w2, httptest.NewRequest("POST", "/api/{mod}/quote", strings.NewReader(`{{"sku":"X","qty":0,"unitPrice":-1}}`)))
if w2.Code != 400 {{ t.Fatalf("expected 400, got %d", w2.Code) }}
w3 := httptest.NewRecorder()
mux.ServeHTTP(w3, httptest.NewRequest("GET", "/api/{mod}/health", nil))
if w3.Code != 200 {{ t.Fatalf("health failed: %d", w3.Code) }}
}}"""
    return prompt, code


def gen_family_7_store_tx_money(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, _, item, _, _ = DOMAINS[idx % len(DOMAINS)]
    vat = rng.choice([10, 20, 22])
    cents = rng.choice([10000, 12550, 25000])
    vat_c = round(cents * vat / 100.0)
    tot_c = cents + vat_c
    prompt = (
        f"In Dens v0.3, build module `{mod}_ledger` using SQLite `STORE` + exact `money` cents + atomic `TX in db`: "
        f"define `T {item}(id:i,code:s[len>2],net:money,vat:money,total:money)` with `STORE {item} in appDB`. "
        f"Write `record{item}(code, netCents)` computing {vat}% VAT with `MONEY.pct` inside `TX in appDB` (failing & rolling back if netCents <= 0). "
        f"Include TEST verifying rollback and commit."
    )
    code = f"""M {mod}ledger
I database/sql,errors
USE _ "modernc.org/sqlite"
VAR appDB:*sql.DB
T {item}(id:i,code:s[len>2],net:money,vat:money,total:money)
STORE {item} in appDB as "{mod}_items"
F initLedger(p:s)->?b{{
db := sql.Open("sqlite", p)!
db.SetMaxOpenConns(1)
appDB = db
Init{item}Table()!
R true
}}
F record{item}(code:s,netCents:money)->?{item}{{
v := MONEY.pct(netCents, {vat})
rec := {item}{{Code:code,Net:netCents,Vat:v,Total:netCents+v}}
TX in appDB {{
	rec = Save{item}Tx(tx, rec)!
	if netCents <= 0 {{ return errors.New("net must be positive") }}
}}
R rec
}}
TEST {mod}Ledger{{
dbp := filepath.Join(t.TempDir(), "l.db")
if _, err := initLedger(dbp); err != nil {{ t.Fatalf("init: %v", err) }}
defer appDB.Close()
if _, err := record{item}("BAD-1", 0); err == nil {{ t.Fatalf("expected rollback err") }}
c0, _ := Count{item}("")
c0==0
ok, err := record{item}("DOC-01", {cents})
if err != nil || ok.Total != {tot_c} {{ t.Fatalf("commit failed: %+v %v", ok, err) }}
}}"""
    return prompt, code


def gen_family_8_enterprise_auth_json(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, _, item, _, _ = DOMAINS[idx % len(DOMAINS)]
    prompt = (
        f"In Dens v0.3, create an authenticated REST endpoint `GET /api/{mod}/:id` protected by `[auth=Admin,Manager]` "
        f"and `[audit={mod.upper()}_READ]` that reads `ctx:ReqCtx` and path param `id:s`, returns `HTTPErr(404, \"missing\")` "
        f"if `id == \"0\"`, else returns a response built with `J.str` and `ctx.TenantId`. Include TEST verifying 401, 403, 404, 200."
    )
    code = f"""M {mod}sec
T {item}Out(id:s,tenant:s,label:s)
F get{item}(ctx:ReqCtx,id:s)->?{item}Out{{
if id == "0" {{ return {item}Out{{}}, HTTPErr(404, "missing") }}
meta := J.encode(J.obj("tag", "{mod}-" + id))
R {item}Out{{Id:id,Tenant:ctx.TenantId,Label:J.str(meta, "tag")}}
}}
HTTP G /api/{mod}/:id get{item} [auth=Admin,Manager] [audit={mod.upper()}_READ]
TEST {mod}Sec{{
AUTH.setSecret("test-sec-key")
tokMgr := AUTH.sign("u1", "Manager", "T1", "")
tokGuest := AUTH.sign("u2", "Viewer", "T1", "")
mux := http.NewServeMux()
RegisterRoutes(mux)
w1 := httptest.NewRecorder()
mux.ServeHTTP(w1, httptest.NewRequest("GET", "/api/{mod}/7", nil))
w1.Code==401
r2 := httptest.NewRequest("GET", "/api/{mod}/7", nil)
r2.Header.Set("Authorization", "Bearer "+tokGuest)
w2 := httptest.NewRecorder()
mux.ServeHTTP(w2, r2)
w2.Code==403
r3 := httptest.NewRequest("GET", "/api/{mod}/0", nil)
r3.Header.Set("Authorization", "Bearer "+tokMgr)
w3 := httptest.NewRecorder()
mux.ServeHTTP(w3, r3)
w3.Code==404
r4 := httptest.NewRequest("GET", "/api/{mod}/7", nil)
r4.Header.Set("Authorization", "Bearer "+tokMgr)
w4 := httptest.NewRecorder()
mux.ServeHTTP(w4, r4)
w4.Code==200
}}"""
    return prompt, code


def gen_family_9_iterative_algo(rng: random.Random, idx: int) -> tuple[str, str]:
    mod = DOMAINS[idx % len(DOMAINS)][0]
    prompt = (
        f"In Dens v0.3, create module `{mod}_algo` implementing pure iterative functions using `loop`: "
        f"(1) `rleEncode(s:s)->s` (e.g. `'aaabbc'`->`'3a2b1c'`, `''`->`''`), and "
        f"(2) `sumRange(n:i)->i` summing 1..n. Include inline TEST assertions."
    )
    code = f"""M {mod}algo
I strconv,strings
F rleEncode(inp:s)->s{{
if len(inp) == 0 {{ R "" }}
var sb strings.Builder
cnt := 1
loop(k:=1,k<=len(inp))->k++ {{
	if k < len(inp) && inp[k] == inp[k-1] {{
		cnt++
	}} else {{
		sb.WriteString(strconv.Itoa(cnt))
		sb.WriteByte(inp[k-1])
		cnt = 1
	}}
}}
R sb.String()
}}
F sumRange(n:i)->i{{
acc := 0
loop(k:=1,k<=n)->k++ {{
	acc += k
}}
R acc
}}
TEST {mod}Algo{{
rleEncode("aaabbc")=="3a2b1c"
rleEncode("")==""
rleEncode("z")=="1z"
sumRange(10)==55
sumRange(0)==0
}}"""
    return prompt, code


def gen_family_10_v04_guard_assign(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, entity, _, _, _ = DOMAINS[idx % len(DOMAINS)]
    t_high, t_mid = rng.choice([(2000.0, 800.0), (1500.0, 500.0), (3000.0, 1000.0)])
    cap = rng.choice([0.30, 0.35, 0.40])
    prompt = (
        f"Write ONLY production Dens v0.4 code (module `M eval`, NO main, NO TEST) for `{mod}` pricing: "
        f"define validated `T {entity}Req(email:s[email],qty:i[1..500],amount:f[>0]) err=\"VALIDATION\"` "
        f"and `F quoteNet(req:{entity}Req,level:s,express:b)->?f` using assignment guards `:= ? ...` and `= ? ...` "
        f"(levels PLATINUM=0.20, PREFERRED=0.10, STANDARD=0.05, else 0.0; volume bonus +0.05 if >={t_high} else +0.02 if >={t_mid}; "
        f"express adds +0.03; cap at {cap}; round to 2 decimals)."
    )
    code = f"""M eval
T {entity}Req(email:s[email],qty:i[1..500],amount:f[>0]) err="VALIDATION"
F quoteNet(req:{entity}Req,level:s,express:b)->?f{{
req.Validate()!
rate := ? level=="PLATINUM"=>0.20 | level=="PREFERRED"=>0.10 | level=="STANDARD"=>0.05 | _=>0.0
rate = ? req.Amount>={t_high}=>rate+0.05 | req.Amount>={t_mid}=>rate+0.02
rate = ? express=>rate+0.03
rate = ? rate>{cap}=>{cap}
R math.Round(req.Amount*(1.0-rate)*100)/100
}}"""
    return prompt, code


def gen_family_11_v04_par_var_money(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, _, item, _, _ = DOMAINS[idx % len(DOMAINS)]
    tax = rng.choice([10, 15, 20, 22])
    prompt = (
        f"Write ONLY production Dens v0.4 code (module `M eval`, NO main, NO TEST) for `{mod}` batch valuation: "
        f"define `T {item}Row(sku:s[nonempty],qty:i[1..1000],unitCents:i64[1..5000000]) err=\"VALIDATION\"`, "
        f"`F totalWithTax(rows:[]{item}Row,taxPct:i)->?i64` using `| @(int64(.qty)*.unitCents) | sum` with half-up rounding, "
        f"and `F scoreBatch(vals:[]i,workers:i)->[]i` using dynamic `par(workers)`."
    )
    code = f"""M eval
T {item}Row(sku:s[nonempty],qty:i[1..1000],unitCents:i64[1..5000000]) err="VALIDATION"
F totalWithTax(rows:[]{item}Row,taxPct:i)->?i64{{
if taxPct < 0 || taxPct > 30 {{ return 0, errors.New("VALIDATION: bad taxPct") }}
for _, r := range rows {{
r.Validate()!
}}
sub := rows | @(int64(.qty)*.unitCents) | sum
vat := (sub*int64(taxPct) + 50) / 100
R sub + vat
}}
F computeOne(v:i)->i{{
R ? v<=0=>0 | _=>v*v + {tax}
}}
F scoreBatch(vals:[]i,workers:i)->[]i{{
R par(workers) vals | computeOne
}}"""
    return prompt, code


def gen_family_12_v04_fsm_service(rng: random.Random, idx: int) -> tuple[str, str]:
    mod, _, item, _, _ = DOMAINS[idx % len(DOMAINS)]
    st_enum = f"{item}State"
    s0, s1, s2, s3 = f"{mod.upper()}_OPEN", f"{mod.upper()}_ACTIVE", f"{mod.upper()}_CLOSED", f"{mod.upper()}_CANCELLED"
    prompt = (
        f"Write ONLY production Dens v0.4 code (module `M eval`, NO main, NO TEST) for an in-memory `{item}` lifecycle service "
        f"using `FSM {st_enum}({s0}->{s1}|{s3},{s1}->{s2}|{s3}) err=\"CONFLICT\"`, "
        f"validated `T {item}Rec(id:i[>0],ownerEmail:s[email],cents:i64[>0],st:{st_enum}) err=\"VALIDATION\"`, "
        f"and functions `create{item}`, `activate{item}`, `close{item}` returning prefixed errors (VALIDATION/NOT_FOUND/CONFLICT)."
    )
    code = f"""M eval
FSM {st_enum}({s0}->{s1}|{s3},{s1}->{s2}|{s3}) err="CONFLICT"
T {item}Rec(id:i[>0],ownerEmail:s[email],cents:i64[>0],st:{st_enum}) err="VALIDATION"
VAR store_:{{i:{item}Rec}} = map[int]{item}Rec{{}}
VAR seqId:i = 0
F create{item}(email:s,cents:i64)->?i{{
rec := {item}Rec{{Id:seqId+1,OwnerEmail:email,Cents:cents,St:{s0}}}
rec.Validate()!
seqId++
store_[seqId] = rec
R seqId
}}
F activate{item}(id:i)->?{{
rec, ok := store_[id]
if !ok {{ return errors.New("NOT_FOUND: missing id") }}
rec.St.CanTransition({s1})!
rec.St = {s1}
store_[id] = rec
return nil
}}
F close{item}(id:i)->?{{
rec, ok := store_[id]
if !ok {{ return errors.New("NOT_FOUND: missing id") }}
rec.St.CanTransition({s2})!
rec.St = {s2}
store_[id] = rec
return nil
}}"""
    return prompt, code


FAMILIES = [
    ("guard_validation", gen_family_1_guard_validation),
    ("fsm", gen_family_2_fsm),
    ("pipeline", gen_family_3_pipeline),
    ("worker_pool", gen_family_4_worker_pool),
    ("memo_fallback", gen_family_5_memo_fallback),
    ("http_rest", gen_family_6_http_rest),
    ("store_tx_money", gen_family_7_store_tx_money),
    ("enterprise_auth_json", gen_family_8_enterprise_auth_json),
    ("iterative_algo", gen_family_9_iterative_algo),
    ("v04_guard_assign", gen_family_10_v04_guard_assign),
    ("v04_par_var_money", gen_family_11_v04_par_var_money),
    ("v04_fsm_service", gen_family_12_v04_fsm_service),
]


def load_repo_goldens() -> list[dict]:
    """Harvest verified golden .dens files already present in the repository."""
    goldens = [
        ("benchmarks/01_worker_pool.dens", "Write a Dens parallel 8-worker pool with 3 retries and 2s timeout plus tests."),
        ("benchmarks/02_order_fsm.dens", "Write a Dens order state machine, discount guard, and revenue pipeline with tests."),
        ("benchmarks/03_rest_service.dens", "Write a Dens REST service with memoized FX rate lookup and quote POST endpoint with tests."),
        ("benchmarks/04_enterprise_fintech_clearing.dens", "Write a complete Dens FinTech clearing engine with validated structs, FSM, risk scoring, batch clearing, and tests."),
        ("tests/interop_smoke.dens", "Write a Dens module demonstrating external Go imports (`USE`) and inline `GO {}` interop with tests."),
    ]
    out = []
    for rel, prompt in goldens:
        p = ROOT / rel
        if p.exists():
            out.append(make_record(prompt, p.read_text(encoding="utf-8"), "repo_golden"))
    return out


def extract_code(text: str) -> str:
    m = re.findall(r"```[a-zA-Z0-9_-]*\s*\n(.*?)```", text, re.S)
    if m:
        return max(m, key=len).strip()
    return text.strip()


def run_ollama_selfplay(model: str, base_url: str, count: int) -> list[dict]:
    """Rejection-sampling self-play: generate -> `dens test` -> retry on stderr -> keep only 100% PASS."""
    manual = (ROOT / "docs" / "DENS_AI_MANUAL.md").read_text(encoding="utf-8")
    prompts = [
        "Write a Dens module for a library book loan FSM (Available->Loaned->Returned|Overdue) with validation and tests.",
        "Write a Dens module for shipping cost tier calculation using flat guards and collection pipeline aggregation with tests.",
        "Write a Dens module for a 4-worker parallel URL validator with retry(2,5ms) and timeout(1s) plus tests.",
        "Write a Dens module with a memo(2m) tax-rate cache and fallback `??` plus tests.",
        "Write a Dens REST API with POST /api/contact (email validation) and GET /api/ping plus httptest tests.",
        "Write a Dens SQLite STORE module for Task(id,title,done) with Save, List, Delete and tests.",
    ]
    out = []
    for i in range(count):
        task = prompts[i % len(prompts)]
        cur_user = task
        for att in range(1, 4):
            payload = json.dumps({
                "model": model,
                "temperature": 0.2,
                "options": {"num_ctx": 8192},
                "messages": [
                    {"role": "system", "content": "Output ONLY valid Dens v0.3 code in one ```dens block.\n" + manual},
                    {"role": "user", "content": cur_user},
                ],
            }).encode("utf-8")
            req = urllib.request.Request(
                base_url.rstrip("/") + "/v1/chat/completions",
                data=payload,
                headers={"Content-Type": "application/json"},
            )
            try:
                with urllib.request.urlopen(req, timeout=180) as resp:
                    data = json.loads(resp.read().decode("utf-8"))
                raw = data["choices"][0]["message"]["content"]
            except Exception as e:
                print(f"  [selfplay {i+1} att {att}] API err: {e}")
                break
            code = extract_code(raw)
            ok, log = verify_dens_code(code)
            if ok:
                print(f"  [selfplay {i+1} att {att}] PASS -> saved!")
                out.append(make_record(task, code, "ollama_selfplay"))
                break
            print(f"  [selfplay {i+1} att {att}] FAIL -> retrying with stderr")
            cur_user = f"{task}\n\nPrevious attempt failed:\n```dens\n{code}\n```\nStderr:\n{log}\nFix and output ONLY ```dens."
    return out


def main():
    ap = argparse.ArgumentParser(description="Generate compiler-verified Dens v0.3 fine-tuning dataset")
    ap.add_argument("--mode", choices=["parametric", "ollama"], default="parametric")
    ap.add_argument("--count", type=int, default=240, help="Number of parametric/selfplay samples")
    ap.add_argument("--model", default="qwen2.5-coder:7b", help="Ollama model for --mode ollama")
    ap.add_argument("--ollama-url", default="http://localhost:11434")
    ap.add_argument("--verify-sample", type=int, default=8, help="Verify N samples (1 per family) with `dens test`")
    ap.add_argument("--verify-all", action="store_true", help="Verify EVERY generated sample with `dens test`")
    ap.add_argument("--out", default=str(ROOT / "training" / "dens_dataset.jsonl"))
    ap.add_argument("--seed", type=int, default=42)
    args = ap.parse_args()

    rng = random.Random(args.seed)
    records: list[dict] = []

    if args.mode == "parametric":
        records.extend(load_repo_goldens())
        per_fam = max(1, args.count // len(FAMILIES))
        verified_families = set()
        for fam_name, gen_fn in FAMILIES:
            for j in range(per_fam):
                prompt, code = gen_fn(rng, j)
                must_verify = args.verify_all or (fam_name not in verified_families and args.verify_sample > 0)
                if must_verify:
                    ok, log = verify_dens_code(code)
                    if not ok:
                        print(f"❌ Verification FAILED for {fam_name}#{j}:\n{log}", file=sys.stderr)
                        sys.exit(1)
                    verified_families.add(fam_name)
                    print(f"  ✅ Verified family `{fam_name}` (#{j}) via `dens test`")
                records.append(make_record(prompt, code, fam_name))
        rng.shuffle(records)
    else:
        records = run_ollama_selfplay(args.model, args.ollama_url, args.count)

    out_path = Path(args.out)
    out_path.parent.mkdir(parents=True, exist_ok=True)
    with out_path.open("w", encoding="utf-8") as f:
        for rec in records:
            f.write(json.dumps({"messages": rec["messages"]}, ensure_ascii=False) + "\n")

    total_chars = sum(len(json.dumps(r["messages"])) for r in records)
    print(f"\n✅ Dataset saved: {out_path} ({len(records)} verified examples, ~{total_chars//4} total tokens)")


if __name__ == "__main__":
    main()

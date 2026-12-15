#!/usr/bin/env python3
"""
Dens v0.5 training-set generator.

What changed from v0.4 (and why):
  * Real variety: every family varies rules, fields, states, thresholds and wording,
    not just the domain name. Near-duplicates are removed.
  * Every example is verified with `dens test` against a HIDDEN test that checks
    behaviour (expected values are computed independently in Python).
  * No benchmark contamination: task names, function names and specification text of
    the hidden-test harness (benchmarks/harnesses/H0*) are excluded automatically.
  * One consistent system prompt; TEST blocks appear in answers only when the
    prompt asks for them.
  * Repair examples: a deliberately broken solution, the real error log produced by
    the transpiler/tests, and the fixed solution (same format as the harness retries).

Usage:
  python gen_dens_dataset_v05.py --dens ../bin/dens.exe --harnesses ../benchmarks/harnesses \
      --out dens_dataset_v05.jsonl --seed 7 --workers 4
"""
from __future__ import annotations

import argparse
import concurrent.futures as cf
import hashlib
import json
import os
import random
import re
import shutil
import subprocess
import tempfile
from dataclasses import dataclass, field
from pathlib import Path

SYSTEM_PROMPT = (
    "You are an expert Dens (v0.6) programmer. Output ONLY valid production .dens code inside a single ```dens code block. Write as little plain Go as possible: use Dens constructs for everything they cover (T[...] constraints with err=\"CODE\", FSM, FAIL cond \"CODE: msg\", R cond => val, guards `R ? ... => ...` and `x := ? ... => ...`, pipelines `|`, `par(N)`, `!`, `??`, `!!`, `memo`) and plain Go only inside algorithm bodies (loops, arithmetic, string scanning) where no construct exists. Do NOT write main() or TEST blocks unless the user asks for tests."
)

RETRY_TAIL = ("Fix the exact bug above while strictly following the contract. "
              "Output ONLY the complete corrected production code inside a single code block.")


@dataclass
class Example:
    family: str
    title: str
    description: str
    rules: str
    contract: str
    solution: str               # production code, module `M eval`
    hidden_test: str            # TEST block body lines (no header), module `M eval`
    test_prompt: str = ""       # free-form prompt for the "with tests" variant
    test_module: str = ""       # module name for the "with tests" variant
    tags: list = field(default_factory=list)


# ----------------------------------------------------------------------------- helpers

def go_lit(v, t):
    if t == "s":
        return json.dumps(v)
    if t == "b":
        return "true" if v else "false"
    if t == "f":
        s = repr(float(v))
        return s
    return str(v)


def pascal(name: str) -> str:
    return name[0].upper() + name[1:]


def half_up_div(num: int, den: int) -> int:
    return (num + den // 2) // den


def harness_prompt(ex: Example, code: str) -> str:
    return (f"Task [{code} - {ex.title}]:\n{ex.description}\n\nSpecification:\n{ex.rules}\n"
            f"Return ONLY production code. Do NOT write main() or any tests.\n\n"
            f"EXACT LANGUAGE CONTRACT (MANDATORY):\nModule MUST be `M eval`.\n{ex.contract}")


ENTITIES = ["Sensor", "Parcel", "Vehicle", "Course", "Booking", "Asset", "Contract", "Supplier",
            "Recipe", "Device", "Room", "Member", "Policy", "Campaign", "Lead", "Claim", "Loan",
            "Exam", "Article", "Project", "Warehouse", "Route", "Flight", "Visit", "Subscription",
            "License", "Vendor", "Store", "Meter", "Repair", "Lesson", "Event", "Venue", "Donation",
            "Grant", "Trainer", "Pallet", "Locker", "Kiosk", "Badge"]

ERR_CODES_VALIDATION = ["VALIDATION", "INVALID_INPUT", "BAD_REQUEST", "REJECTED", "INVALID"]


# ----------------------------------------------------------------------------- F1: validated constructor

FIELD_KINDS = [
    dict(kind="code", names=["code", "sku", "ref", "serial", "tagId"], t="s", c="[len>2]",
         ok=["AB-12", "X9Z", "REF-7781"], bad=["A", "ab"], rule="text longer than 2 characters"),
    dict(kind="email", names=["email", "contactEmail", "ownerEmail"], t="s", c="[email]",
         ok=["ops@example.com", "a.b@mail.example.org"], bad=["ops@example", "a b@x.io", "@x.io", "x@@y.io"],
         rule="a valid e-mail address: exactly one '@', a non-empty part before it, a '.' inside the domain that is not its first or last character, no whitespace"),
    dict(kind="range", names=["qty", "units", "seats", "pieces", "rooms"], t="i", c=None, rule=None),
    dict(kind="posf", names=["weightKg", "lengthM", "volumeL", "areaM2"], t="f", c="[>0]",
         ok=[2.5, 0.1, 12.0], bad=[0.0, -3.5], rule="a number greater than 0"),
    dict(kind="label", names=["label", "name", "headline"], t="s", c="[nonempty]",
         ok=["Main", "North wing", "Alpha"], bad=["", "   "], rule="not empty and not only whitespace"),
    dict(kind="enum", names=["level", "priority", "channel", "band"], t="s", c=None, rule=None),
    dict(kind="cents", names=["priceCents", "feeCents", "budgetCents", "depositCents"], t="i64", c=None, rule=None),
    dict(kind="minlen", names=["country", "region", "locale"], t="s", c="[len>=2]",
         ok=["IT", "DE", "FRA"], bad=["I", ""], rule="at least 2 characters"),
    dict(kind="geq", names=["capacity", "floors", "slots", "lanes"], t="i", c="[>=1]",
         ok=[1, 3, 40], bad=[0, -2], rule="an integer greater than or equal to 1"),
    dict(kind="free", names=["note", "comment", "memo"], t="s", c="", ok=["any text", ""], bad=None,
         rule="free text, no constraint"),
]
ENUM_SETS = [["LOW", "MID", "HIGH"], ["WEB", "STORE", "PHONE"], ["P1", "P2", "P3"], ["RED", "AMBER", "GREEN"],
             ["NORTH", "SOUTH", "EAST", "WEST"], ["DAILY", "WEEKLY", "MONTHLY"]]


def materialize_field(rng, kind):
    k = dict(kind)
    name = rng.choice(k["names"])
    if k["kind"] == "range":
        a = rng.choice([0, 1, 1, 5, 10])
        b = a + rng.choice([9, 49, 99, 499, 999])
        k.update(c=f"[{a}..{b}]", ok=[a, b, (a + b) // 2], bad=[a - 1, b + 1],
                 rule=f"an integer from {a} to {b} inclusive")
    elif k["kind"] == "enum":
        vals = rng.choice(ENUM_SETS)
        k.update(c="[" + "|".join(vals) + "]", ok=vals[:], bad=[vals[0].lower(), "OTHER"],
                 rule="one of " + ", ".join(f"'{v}'" for v in vals))
    elif k["kind"] == "cents":
        a = rng.choice([1, 100, 500])
        b = rng.choice([100000, 2500000, 10000000])
        k.update(c=f"[{a}..{b}]", ok=[a, b, a * 3], bad=[a - 1, b + 1],
                 rule=f"integer cents from {a} to {b} inclusive")
    k["name"] = name
    return k


def fam_validated_constructor(rng: random.Random) -> Example:
    ent = rng.choice(ENTITIES)
    code = rng.choice(ERR_CODES_VALIDATION)
    n = rng.randint(2, 5)
    kinds = rng.sample([k for k in FIELD_KINDS if k["kind"] != "free"], n)
    if rng.random() < 0.3:
        kinds.append(FIELD_KINDS[-1])
    fields, used = [], set()
    for k in kinds:
        f = materialize_field(rng, k)
        if any(f["name"] in u or u in f["name"] for u in used):
            continue
        used.add(f["name"])
        fields.append(f)
    params = ",".join(f"{f['name']}:{f['t']}" for f in fields)
    tdecl = ",".join(f"{f['name']}:{f['t']}{f['c']}" for f in fields)
    fn = f"new{ent}"
    sol = (f"M eval\nT {ent}({tdecl}) err=\"{code}\"\n"
           f"F {fn}({params})->?{ent}{{\n"
           f"v := {ent}{{{', '.join(f'{pascal(f['name'])}: {f['name']}' for f in fields)}}}\n"
           f"v.Validate()!\nR v\n}}")
    good = [rng.choice(f["ok"]) for f in fields]
    args = lambda vals: ", ".join(go_lit(v, f["t"]) for v, f in zip(vals, fields))
    t = [f"v, err := {fn}({args(good)})",
         f"if err != nil {{ t.Fatalf(\"valid input rejected: %v\", err) }}"]
    for v, f in zip(good, fields):
        t.append(f"if v.{pascal(f['name'])} != {go_lit(v, f['t'])} {{ t.Fatalf(\"field {f['name']} not kept\") }}")
    checked = [i for i, f in enumerate(fields) if f["bad"]]
    for i in checked:
        for bad in f_bad_values(fields[i]):
            vals = good[:]
            vals[i] = bad
            t.append(f"if _, err := {fn}({args(vals)}); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") || "
                     f"!strings.Contains(err.Error(), \"{fields[i]['name']}\") {{ t.Fatalf(\"{fields[i]['name']}={str(bad)!r}: %v\", err) }}")
    if len(checked) >= 2:
        i, j = checked[0], checked[1]
        vals = good[:]
        vals[i] = fields[i]["bad"][0]
        vals[j] = fields[j]["bad"][0]
        t.append(f"if _, err := {fn}({args(vals)}); err == nil || !strings.Contains(err.Error(), \"{fields[i]['name']}\") "
                 f"{{ t.Fatalf(\"first failing field must win: %v\", err) }}")
    rules = "\n".join(f"- {f['name']}: {f['rule']}" for f in fields)
    rules += (f"\nValidate the fields in the order listed; the first failing field decides the error. "
              f"Every error message MUST start with '{code}: ' and mention the field name.")
    contract = (f"Define type (exact field names): `T {ent}({params})`\n"
                f"Define function: `F {fn}({params})->?{ent}` returning the validated {ent}.")
    tp = (f"Write a Dens module `{ent.lower()}reg` with a validated `{ent}` record and a constructor `{fn}`. "
          f"Rules:\n{rules}\nInclude a TEST block that checks one valid record and one invalid value per constrained field.")
    return Example("validated_constructor", f"Validated {ent} Constructor",
                   f"Create {ent} records only when every field satisfies its rule.", rules, contract,
                   sol, "\n".join(t), tp, f"{ent.lower()}reg", ["T", "constraint", "errcode", "rail"])


def f_bad_values(f):
    return f["bad"][:2]


# ----------------------------------------------------------------------------- F2: event-driven FSM

STATE_SETS = {
    "Ticket": ["NEW", "ASSIGNED", "IN_PROGRESS", "BLOCKED", "RESOLVED", "CLOSED"],
    "Parcel": ["LABELED", "PICKED_UP", "IN_TRANSIT", "AT_HUB", "OUT_FOR_DELIVERY", "HANDED_OVER"],
    "Leave": ["REQUESTED", "APPROVED", "REJECTED", "TAKEN", "WITHDRAWN"],
    "Build": ["QUEUED", "BUILDING", "TESTING", "FAILED", "PASSED", "RELEASED"],
    "Review": ["SUBMITTED", "IN_REVIEW", "CHANGES_REQUESTED", "ACCEPTED", "PUBLISHED"],
    "Candidate": ["APPLIED", "SCREENING", "INTERVIEW", "OFFER", "HIRED", "DECLINED"],
    "WorkOrder": ["REPORTED", "TRIAGED", "SCHEDULED", "FIXING", "VERIFIED", "ARCHIVED"],
    "Copy": ["ON_SHELF", "RESERVED", "ON_LOAN", "OVERDUE", "BACK", "LOST"],
    "Deploy": ["PLANNED", "STAGING", "CANARY", "LIVE", "ROLLED_BACK"],
    "Lab": ["COLLECTED", "RECEIVED", "ANALYZING", "REPORTED_OUT", "REJECTED_SAMPLE"],
}
EVENT_VERB = {"ASSIGNED": "assign", "IN_PROGRESS": "start", "BLOCKED": "block", "RESOLVED": "resolve",
              "CLOSED": "close", "NEW": "reopen", "PICKED_UP": "pickup", "IN_TRANSIT": "depart",
              "AT_HUB": "arrive_hub", "OUT_FOR_DELIVERY": "dispatch", "HANDED_OVER": "handover",
              "APPROVED": "approve", "REJECTED": "reject", "TAKEN": "take", "WITHDRAWN": "withdraw",
              "BUILDING": "build", "TESTING": "test", "FAILED": "fail", "PASSED": "pass", "RELEASED": "release",
              "IN_REVIEW": "review", "CHANGES_REQUESTED": "request_changes", "ACCEPTED": "accept",
              "PUBLISHED": "publish", "SCREENING": "screen", "INTERVIEW": "interview", "OFFER": "offer",
              "HIRED": "hire", "DECLINED": "decline", "TRIAGED": "triage", "SCHEDULED": "schedule",
              "FIXING": "fix", "VERIFIED": "verify", "ARCHIVED": "archive", "RESERVED": "reserve",
              "ON_LOAN": "lend", "OVERDUE": "mark_overdue", "BACK": "give_back", "LOST": "mark_lost",
              "STAGING": "stage", "CANARY": "canary", "LIVE": "go_live", "ROLLED_BACK": "rollback",
              "RECEIVED": "receive", "ANALYZING": "analyze", "REPORTED_OUT": "report",
              "REJECTED_SAMPLE": "discard", "QUEUED": "requeue", "SUBMITTED": "resubmit",
              "LABELED": "relabel", "REQUESTED": "rerequest", "APPLIED": "reapply", "REPORTED": "rereport",
              "ON_SHELF": "shelve", "PLANNED": "replan", "COLLECTED": "recollect"}
FSM_CODES = ["INVALID_STATE", "CONFLICT", "ILLEGAL_TRANSITION", "STATE_ERROR"]


def random_graph(rng, states):
    k = rng.randint(4, len(states))
    chosen = states[:k]
    edges = {s: set() for s in chosen}
    for i in range(k - 1):
        edges[chosen[i]].add(chosen[i + 1])
        if i + 2 < k and rng.random() < 0.35:
            edges[chosen[i]].add(chosen[i + 2])
        if i >= 2 and rng.random() < 0.25:
            edges[chosen[i]].add(chosen[rng.randint(1, i - 1)])
    return chosen, edges


def fam_event_fsm(rng: random.Random) -> Example:
    ent, states = rng.choice(list(STATE_SETS.items()))
    chosen, edges = random_graph(rng, states)
    code = rng.choice(FSM_CODES)
    fsm = f"{ent}St"
    targets = sorted({t for ts in edges.values() for t in ts}, key=chosen.index)
    ev = {t: EVENT_VERB.get(t, "to_" + t.lower()) for t in targets}
    trans = ",".join(f"{s}->{'|'.join(sorted(edges[s], key=chosen.index))}" for s in chosen if edges[s])
    fn = f"next{ent}State"
    guard = " | ".join(f'event=="{ev[t]}"=>{t}' for t in targets) + f' | _=>{fsm}("")'
    sol = (f"M eval\nFSM {fsm}({trans}) err=\"{code}\"\n"
           f"F {fn}(current:s,event:s)->?s{{\n"
           f"from := {fsm}(current)\n"
           f"if !from.Valid() {{ return \"\", errors.New(\"{code}: unknown state \" + current) }}\n"
           f"to := ? {guard}\n"
           f"if to == \"\" {{ return \"\", errors.New(\"{code}: unknown event \" + event) }}\n"
           f"from.CanTransition(to)!\nR string(to)\n}}")
    t = []
    for s in chosen:
        for d in sorted(edges[s], key=chosen.index):
            t.append(f"if got, err := {fn}(\"{s}\", \"{ev[d]}\"); err != nil || got != \"{d}\" {{ t.Fatalf(\"{s} --{ev[d]}--> {d}: %v %v\", got, err) }}")
    illegal = [(s, d) for s in chosen for d in targets if d not in edges[s]]
    for s, d in rng.sample(illegal, min(4, len(illegal))):
        t.append(f"if _, err := {fn}(\"{s}\", \"{ev[d]}\"); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") {{ t.Fatalf(\"{s} --{ev[d]}--> must fail: %v\", err) }}")
    t.append(f"if _, err := {fn}(\"NOT_A_STATE\", \"{ev[targets[0]]}\"); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") {{ t.Fatalf(\"unknown state: %v\", err) }}")
    t.append(f"if _, err := {fn}(\"{chosen[0]}\", \"teleport\"); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") {{ t.Fatalf(\"unknown event: %v\", err) }}")
    lines = [f"- {s} -> {', '.join(sorted(edges[s], key=chosen.index)) if edges[s] else '(terminal)'}" for s in chosen]
    rules = (f"States (uppercase strings): {', '.join(chosen)}.\nAllowed transitions:\n" + "\n".join(lines) +
             "\nEvents and the state they lead to:\n" + "\n".join(f"- '{ev[t]}' -> {t}" for t in targets) +
             f"\n{fn}(current, event) returns the new state. Return an error starting with '{code}: ' when the "
             f"current state is unknown, the event is unknown, or the transition is not allowed.")
    contract = f"Define function: `F {fn}(current:s,event:s)->?s`"
    tp = (f"Write a Dens module `{ent.lower()}flow` for the {ent} lifecycle.\n{rules}\n"
          f"Include a TEST block with legal and illegal transitions.")
    return Example("event_fsm", f"{ent} Lifecycle Events", f"Drive a {ent} through its lifecycle with named events.",
                   rules, contract, sol, "\n".join(t), tp, f"{ent.lower()}flow", ["fsm", "errcode", "guard", "rail"])


# ----------------------------------------------------------------------------- F3: guard computations (tiers / classification)

GUARD_TOPICS = [
    ("shippingFeeCents", "weightGrams", "i", "i64", "shipping fee in cents for a parcel weight in grams"),
    ("fanSpeed", "tempC", "f", "i", "fan speed level for a temperature in Celsius"),
    ("riskLevel", "score", "i", "s", "risk level label for a credit score"),
    ("tollCents", "axles", "i", "i64", "road toll in cents for a vehicle with N axles"),
    ("gradeLetter", "points", "i", "s", "exam grade letter for a points total"),
    ("bmiClass", "bmi", "f", "s", "BMI class label"),
    ("parkingCents", "minutes", "i", "i64", "parking price in cents for a stay in minutes"),
    ("alertLevel", "latencyMs", "i", "s", "alert level for an API latency in milliseconds"),
    ("taxBandPct", "incomeK", "i", "i", "tax band percentage for an income in thousands"),
    ("batteryIcon", "pct", "i", "s", "battery icon name for a charge percentage"),
    ("windWarning", "kmh", "f", "s", "wind warning label for a wind speed in km/h"),
    ("lateFeeCents", "daysLate", "i", "i64", "library late fee in cents"),
]
LABELS = [["LOW", "MEDIUM", "HIGH", "CRITICAL"], ["A", "B", "C", "D", "F"], ["green", "yellow", "orange", "red"],
          ["NONE", "WATCH", "WARNING", "SEVERE"], ["empty", "low", "half", "full"], ["CALM", "BREEZY", "WINDY", "STORM"]]


def fam_guard(rng: random.Random) -> Example:
    fn, arg, at, rt, desc = rng.choice(GUARD_TOPICS)
    k = rng.randint(3, 5)
    if at == "f":
        th = sorted(rng.sample([x / 2 for x in range(2, 120)], k - 1))
    else:
        th = sorted(rng.sample(range(1, 400), k - 1))
    ascending = rng.random() < 0.5
    if rt == "s":
        labs = rng.choice([l for l in LABELS if len(l) >= k])[:k]
        outs = labs
    elif rt == "i64":
        base = rng.choice([0, 150, 300, 500])
        step = rng.choice([100, 250, 400, 750])
        outs = [base + step * i for i in range(k)]
    else:
        outs = sorted(rng.sample(range(0, 60), k))
    neg = rng.random() < 0.5
    code = rng.choice(["INVALID_INPUT", "OUT_OF_RANGE", "VALIDATION"])
    # rule: value < th[0] -> outs[0]; th[i-1] <= v < th[i] -> outs[i]; v >= th[-1] -> outs[-1]
    if ascending:
        conds = [(f"{arg} < {go_lit(th[i], at)}", outs[i]) for i in range(k - 1)]
    else:
        conds = [(f"{arg} >= {go_lit(th[i - 1], at)}", outs[i]) for i in range(k - 1, 0, -1)]
    default = outs[-1] if ascending else outs[0]
    body = " | ".join(f"{c}=>{go_lit(o, 's' if rt == 's' else 'i')}" for c, o in conds) + f" | _=>{go_lit(default, 's' if rt == 's' else 'i')}"
    ret = {"s": "s", "i": "i", "i64": "i64"}[rt]
    if neg:
        sol = (f"M eval\nF {fn}({arg}:{at})->?{ret}{{\n"
               f"if {arg} < 0 {{ return {'\"\"' if rt == 's' else '0'}, errors.New(\"{code}: {arg} must not be negative\") }}\n"
               f"R ? {body}\n}}")
    else:
        sol = f"M eval\nF {fn}({arg}:{at})->{ret}{{\nR ? {body}\n}}"

    def expect(v):
        for i, t in enumerate(th):
            if v < t:
                return outs[i]
        return outs[-1]
    probes = set()
    for t in th:
        probes.add(t)
        probes.add(t - (0.5 if at == "f" else 1))
    probes.add(0)
    probes.add(th[-1] + (10.5 if at == "f" else 37))
    probes = sorted(p for p in probes if p >= 0)
    t = []
    for p in probes:
        e = go_lit(expect(p), "s" if rt == "s" else "i")
        if neg:
            t.append(f"if got, err := {fn}({go_lit(p, at)}); err != nil || got != {e} {{ t.Fatalf(\"{arg}={p}: got %v %v want {expect(p)}\", got, err) }}")
        else:
            t.append(f"if got := {fn}({go_lit(p, at)}); got != {e} {{ t.Fatalf(\"{arg}={p}: got %v want {expect(p)}\", got) }}")
    if neg:
        t.append(f"if _, err := {fn}({go_lit(-1, at)}); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") {{ t.Fatalf(\"negative: %v\", err) }}")
    lines = []
    for i in range(k):
        lo = th[i - 1] if i > 0 else None
        hi = th[i] if i < k - 1 else None
        rng_txt = (f"below {hi}" if lo is None else f"{lo} or more" if hi is None else f"from {lo} up to (not including) {hi}")
        lines.append(f"- {rng_txt} -> {outs[i]!r}" if rt == "s" else f"- {rng_txt} -> {outs[i]}")
    rules = f"Compute the {desc}.\n" + "\n".join(lines)
    if neg:
        rules += f"\nA negative {arg} is an error whose message starts with '{code}: '."
    sig = f"F {fn}({arg}:{at})->{'?' if neg else ''}{ret}"
    tp = f"Write a Dens module `{fn.lower()}` with `{sig}`.\n{rules}\nInclude a TEST block that checks every boundary."
    return Example("guard", f"{pascal(fn)} Rules", f"Return the {desc}.", rules,
                   f"Define function: `{sig}`", sol, "\n".join(t), tp, fn.lower(), ["guard"])


# ----------------------------------------------------------------------------- F4: pipelines

PIPE_DOMAINS = [
    ("Shipment", [("carrier", "s", ["DHL", "UPS", "GLS"]), ("kg", "f", None), ("delivered", "b", None), ("costCents", "i64", None)]),
    ("Reading", [("sensor", "s", ["t1", "t2", "h7"]), ("value", "f", None), ("valid", "b", None), ("seq", "i", None)]),
    ("Enrollment", [("course", "s", ["math", "art", "bio"]), ("hours", "i", None), ("active", "b", None), ("feeCents", "i64", None)]),
    ("Expense", [("category", "s", ["travel", "food", "office"]), ("amountCents", "i64", None), ("approved", "b", None), ("days", "i", None)]),
    ("Shift", [("team", "s", ["red", "blue", "green"]), ("hours", "f", None), ("night", "b", None), ("staff", "i", None)]),
    ("Listing", [("city", "s", ["Rome", "Turin", "Bari"]), ("priceCents", "i64", None), ("available", "b", None), ("rooms", "i", None)]),
]


def rand_val(rng, t, choices):
    if choices:
        return rng.choice(choices)
    if t == "f":
        return round(rng.uniform(0.5, 90), 1)
    if t == "b":
        return rng.random() < 0.6
    if t == "i64":
        return rng.randint(1, 900) * 10
    return rng.randint(0, 40)


def fam_pipeline(rng: random.Random) -> Example:
    ent, fields = rng.choice(PIPE_DOMAINS)
    sfield, sv = fields[0][0], fields[0][2]
    num = [f for f in fields if f[1] in ("i", "i64", "f")]
    bfield = fields[2][0]
    tdecl = ",".join(f"{n}:{t}" for n, t, _ in fields)
    items = [{n: rand_val(rng, t, c) for n, t, c in fields} for _ in range(rng.randint(6, 9))]
    lit = lambda it: "{" + ", ".join(f"{pascal(n)}: {go_lit(it[n], t)}" for n, t, _ in fields) + "}"
    xs = f"[]{ent}{{" + ", ".join(lit(i) for i in items) + "}"
    funcs, tests, rules = [], [], []
    ops = rng.sample(["sum", "count", "collect", "first", "sumflag"], rng.randint(2, 4))
    key = rng.choice(sv)
    for op in ops:
        if op == "sum" or op == "sumflag":
            nf, nt, _ = rng.choice(num)
            fn = f"total{pascal(nf)}" + ("Flagged" if op == "sumflag" else "For")
            sumk = {"i": "sum(i)", "i64": "sum(i64)", "f": "sum(f)"}[nt]
            if op == "sum":
                funcs.append(f"F {fn}(xs:[]{ent},{sfield}:s)->{nt}{{\nR xs | ?(.{sfield}=={sfield}) | @(.{nf}) | {sumk}\n}}")
                exp = sum(i[nf] for i in items if i[sfield] == key)
                call = f"{fn}(xs, {go_lit(key, 's')})"
                rules.append(f"- {fn}(xs, {sfield}): sum of {nf} over items whose {sfield} equals the argument")
            else:
                funcs.append(f"F {fn}(xs:[]{ent})->{nt}{{\nR xs | ?(.{bfield}) | @(.{nf}) | {sumk}\n}}")
                exp = sum(i[nf] for i in items if i[bfield])
                call = f"{fn}(xs)"
                rules.append(f"- {fn}(xs): sum of {nf} over items where {bfield} is true")
            if nt == "f":
                tests.append(f"if got := {call}; math.Abs(got-{float(exp)!r}) > 1e-9 {{ t.Fatalf(\"{fn}: %v want {exp}\", got) }}")
            else:
                tests.append(f"if got := {call}; got != {exp} {{ t.Fatalf(\"{fn}: %v want {exp}\", got) }}")
        elif op == "count":
            nf, nt, _ = rng.choice(num)
            lim = rng.choice([5, 10, 20, 30]) if nt != "i64" else rng.choice([1000, 3000, 5000])
            fn = f"count{pascal(nf)}Above"
            funcs.append(f"F {fn}(xs:[]{ent},min:{nt})->i{{\nR xs | ?(.{nf}>min) | count\n}}")
            exp = sum(1 for i in items if i[nf] > lim)
            tests.append(f"if got := {fn}(xs, {go_lit(lim, nt)}); got != {exp} {{ t.Fatalf(\"{fn}: %v want {exp}\", got) }}")
            rules.append(f"- {fn}(xs, min): number of items whose {nf} is strictly greater than min")
        elif op == "collect":
            nf = rng.choice([f for f in fields if f[1] in ("i", "i64")])[0]
            fn = f"{nf}Of{pascal(key) if False else ''}Active".replace("Active", pascal(bfield))
            funcs.append(f"F {fn}(xs:[]{ent})->[]{dict((n,t) for n,t,_ in fields)[nf]}{{\nR xs | ?(.{bfield}) | @(.{nf}) | collect\n}}")
            exp = [i[nf] for i in items if i[bfield]]
            tests.append(f"if got := {fn}(xs); fmt.Sprint(got) != {json.dumps(str(exp).replace(',', ''))} {{ t.Fatalf(\"{fn}: %v\", got) }}")
            rules.append(f"- {fn}(xs): the {nf} values of items where {bfield} is true, in input order")
        else:
            fn = f"first{pascal(sfield)}Match"
            funcs.append(f"F {fn}(xs:[]{ent},{sfield}:s)->?{ent}{{\nR xs | ?(.{sfield}=={sfield}) | first\n}}")
            m = [i for i in items if i[sfield] == key]
            idf = fields[3][0]
            if m:
                tests.append(f"if got, err := {fn}(xs, {go_lit(key, 's')}); err != nil || got.{pascal(idf)} != {go_lit(m[0][idf], fields[3][1])} {{ t.Fatalf(\"{fn}: %v %v\", got, err) }}")
            tests.append(f"if got, _ := {fn}(xs, \"zzz\"); got != ({ent}{{}}) {{ t.Fatalf(\"{fn} no match must return the zero value: %v\", got) }}")
            rules.append(f"- {fn}(xs, {sfield}): the first item whose {sfield} equals the argument; the zero value and no error when none matches")
    sol = f"M eval\nT {ent}({tdecl})\n" + "\n".join(funcs)
    test = f"xs := {xs}\n" + "\n".join(tests)
    contract = f"Define type (exact field names): `T {ent}({tdecl})`\n" + "\n".join(
        f"Define function: `{f.splitlines()[0][:-1]}`" for f in funcs)
    rules_t = "Implement these queries over a slice of " + ent + ":\n" + "\n".join(rules)
    tp = f"Write a Dens module `{ent.lower()}stats` with type `{ent}({tdecl})` and these functions:\n" + "\n".join(rules) + "\nInclude a TEST block with a small sample slice."
    return Example("pipeline", f"{ent} Queries", f"Answer simple aggregate questions over {ent} records.",
                   rules_t, contract, sol, test, tp, f"{ent.lower()}stats", ["pipe"])


# ----------------------------------------------------------------------------- F5: par (+ failing variant)

PAR_JOBS = [
    ("checksum", "i", "s", "the sum of the byte values of the string", lambda s: sum(s.encode()),
     "n := 0\nfor _, b := range []byte(x) { n += int(b) }\nR n"),
    ("vowelCount", "i", "s", "the number of vowels (aeiou, case-insensitive)", lambda s: sum(c in "aeiou" for c in s.lower()),
     "n := 0\nfor _, c := range strings.ToLower(x) { if strings.ContainsRune(\"aeiou\", c) { n++ } }\nR n"),
    ("digitSum", "i", "i", "the sum of the decimal digits of the absolute value", lambda v: sum(int(c) for c in str(abs(v))),
     "if x < 0 { x = -x }\ns := 0\nfor x > 0 { s += x % 10\nx /= 10 }\nR s"),
    ("collatzSteps", "i", "i", "the number of Collatz steps to reach 1 (0 for 1)", None,
     "n := 0\nfor x > 1 { if x%2 == 0 { x /= 2 } else { x = 3*x + 1 }\nn++ }\nR n"),
    ("upperWords", "s", "s", "the string with every word upper-cased and single spaces between words",
     lambda s: " ".join(w.upper() for w in s.split()), "R strings.ToUpper(strings.Join(strings.Fields(x), \" \"))"),
]


def collatz(v):
    n = 0
    while v > 1:
        v = v // 2 if v % 2 == 0 else 3 * v + 1
        n += 1
    return n


def fam_par(rng: random.Random) -> Example:
    name, rt, at, desc, py, body = rng.choice(PAR_JOBS)
    py = py or collatz
    fail = rng.random() < 0.5
    batch = f"{name}All"
    code = rng.choice(["INVALID_INPUT", "BAD_ITEM", "VALIDATION"])
    if at == "s":
        data = rng.sample(["alpha", "Go fast", " dens  rocks ", "queue", "OK", "zeta  eta", "Hello World", "x"], 5)
    else:
        data = rng.sample(list(range(1, 60)) + [97, 123, 1000], 5)
    if fail:
        cond = 'x == ""' if at == "s" else "x <= 0"
        bad = '""' if at == "s" else "0"
        bodyf = f"if {cond} {{ return {'\"\"' if rt == 's' else '0'}, errors.New(\"{code}: empty or non-positive item\") }}\n" + body
        sol = (f"M eval\nF {name}(x:{at})->?{rt}{{\n{bodyf}\n}}\n"
               f"F {batch}(xs:[]{at},workers:i)->?[]{rt}{{\nR par(workers) xs | {name}!\n}}")
    else:
        sol = (f"M eval\nF {name}(x:{at})->{rt}{{\n{body}\n}}\n"
               f"F {batch}(xs:[]{at},workers:i)->[]{rt}{{\nR par(workers) xs | {name}\n}}")
    exp = [py(v) for v in data]
    arr = f"[]{ 'string' if at == 's' else 'int'}{{" + ", ".join(go_lit(v, at) for v in data) + "}"
    want = "[" + " ".join(str(e) for e in exp) + "]" if rt == "i" else None
    t = []
    for w in [1, 3, 0]:
        call = f"{batch}({arr}, {w})"
        if fail:
            t.append(f"got, err := {call}\nif err != nil {{ t.Fatalf(\"workers={w}: %v\", err) }}")
        else:
            t.append(f"got := {call}")
        if rt == "i":
            t.append(f"if fmt.Sprint(got) != {json.dumps(want)} {{ t.Fatalf(\"workers={w}: %v\", got) }}")
        else:
            t.append(f"if strings.Join(got, \"|\") != {json.dumps('|'.join(exp))} {{ t.Fatalf(\"workers={w}: %q\", got) }}")
        t[-2:] = ["{\n" + "\n".join(t[-2:]) + "\n}"]
    if fail:
        badarr = arr[:-1] + ", " + ('""' if at == "s" else "0") + "}"
        t.append(f"if _, err := {batch}({badarr}, 2); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") {{ t.Fatalf(\"bad item: %v\", err) }}")
    rules = (f"{name}(x) returns {desc}.\n{batch}(xs, workers) applies {name} to every element using at most `workers` "
             f"goroutines (values below 1 mean 1) and returns the results in input order.")
    if fail:
        rules += f"\nAn {'empty string' if at == 's' else 'item <= 0'} is invalid: {name} returns an error starting with '{code}: ' and {batch} returns that error."
    q = "?" if fail else ""
    contract = (f"Define function: `F {name}(x:{at})->{q}{rt}`\nDefine function: `F {batch}(xs:[]{at},workers:i)->{q}[]{rt}`")
    tp = f"Write a Dens module `{name.lower()}batch`.\n{rules}\nInclude a TEST block."
    return Example("par", f"Parallel {pascal(name)}", f"Process a batch concurrently and keep the input order.",
                   rules, contract, sol, "\n".join(t), tp, f"{name.lower()}batch", ["par"] + (["rail"] if fail else []))


# ----------------------------------------------------------------------------- F6: railway ?? / !! parsing

PARSE_TOPICS = [
    ("parsePort", "port", 1, 65535, "PORT"),
    ("parseRetries", "retries", 0, 10, "RETRIES"),
    ("parsePercent", "percent", 0, 100, "PERCENT"),
    ("parseTimeoutSec", "timeout", 1, 3600, "TIMEOUT"),
    ("parseWorkers", "workers", 1, 64, "WORKERS"),
    ("parsePageSize", "page size", 1, 500, "PAGE_SIZE"),
]


def fam_railway(rng: random.Random) -> Example:
    fn, what, lo, hi, env = rng.choice(PARSE_TOPICS)
    code = rng.choice(["CONFIG", "INVALID_INPUT", "BAD_VALUE"])
    dflt = rng.randint(lo, min(hi, lo + 30))
    orfn = fn.replace("parse", "") + "OrDefault"
    orfn = orfn[0].lower() + orfn[1:]
    sol = (f"M eval\nF {fn}(raw:s)->?i{{\n"
           f"n := strconv.Atoi(strings.TrimSpace(raw)) !! e => return 0, fmt.Errorf(\"{code}: {what} %q is not a number\", raw)\n"
           f"if n < {lo} || n > {hi} {{ return 0, fmt.Errorf(\"{code}: {what} %d out of range\", n) }}\n"
           f"R n\n}}\n"
           f"F {orfn}(raw:s)->i{{\nn := {fn}(raw) ?? {dflt}\nR n\n}}")
    t = []
    oks = sorted({lo, hi, (lo + hi) // 2})
    for v in oks:
        t.append(f"if n, err := {fn}({json.dumps(' ' + str(v) + ' ')}); err != nil || n != {v} {{ t.Fatalf(\"{v}: %v %v\", n, err) }}")
    bads = ["abc", "", str(hi + 1), str(lo - 1), "12x"]
    for b in bads:
        t.append(f"if _, err := {fn}({json.dumps(b)}); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") {{ t.Fatalf(\"{b!s}: %v\", err) }}")
        t.append(f"if n := {orfn}({json.dumps(b)}); n != {dflt} {{ t.Fatalf(\"default for {b!s}: %v\", n) }}")
    t.append(f"if n := {orfn}(\"{hi}\"); n != {hi} {{ t.Fatalf(\"orDefault keeps valid values: %v\", n) }}")
    rules = (f"{fn}(raw) trims spaces and parses an integer {what} that must be between {lo} and {hi} inclusive. "
             f"Non-numeric input and out-of-range values return an error whose message starts with '{code}: '.\n"
             f"{orfn}(raw) returns the parsed value, or {dflt} when {fn} fails.")
    contract = f"Define function: `F {fn}(raw:s)->?i`\nDefine function: `F {orfn}(raw:s)->i`"
    tp = f"Write a Dens module `config{env.lower().replace('_', '')}` for reading the {env} setting.\n{rules}\nInclude a TEST block."
    return Example("railway", f"{pascal(what.replace(' ', ''))} Setting", f"Parse the {what} setting safely.",
                   rules, contract, sol, "\n".join(t), tp, f"config{env.lower().replace('_', '')}", ["rail"])


# ----------------------------------------------------------------------------- F7: small in-memory service (FSM + map + T)

SERVICE_SETS = [
    ("Room", "room", ["FREE", "HELD", "BOOKED", "CANCELLED"], {"FREE": ["HELD"], "HELD": ["BOOKED", "FREE"], "BOOKED": ["CANCELLED"]},
     {"hold": "HELD", "confirm": "BOOKED", "release": "FREE", "cancel": "CANCELLED"}),
    ("Locker", "locker", ["EMPTY", "LOADED", "OPENED", "EXPIRED"], {"EMPTY": ["LOADED"], "LOADED": ["OPENED", "EXPIRED"], "EXPIRED": ["EMPTY"], "OPENED": ["EMPTY"]},
     {"load": "LOADED", "open": "OPENED", "expire": "EXPIRED", "clear": "EMPTY"}),
    ("Seat", "seat", ["OPEN", "LOCKED", "SOLD", "VOID"], {"OPEN": ["LOCKED"], "LOCKED": ["SOLD", "OPEN"], "SOLD": ["VOID"]},
     {"lock": "LOCKED", "sell": "SOLD", "unlock": "OPEN", "void": "VOID"}),
    ("Job", "job", ["PENDING", "RUNNING", "SUCCEEDED", "ABORTED"], {"PENDING": ["RUNNING", "ABORTED"], "RUNNING": ["SUCCEEDED", "ABORTED"]},
     {"run": "RUNNING", "succeed": "SUCCEEDED", "abort": "ABORTED"}),
    ("Coupon", "coupon", ["DRAFT", "ACTIVE", "REDEEMED", "REVOKED"], {"DRAFT": ["ACTIVE"], "ACTIVE": ["REDEEMED", "REVOKED"]},
     {"activate": "ACTIVE", "redeem": "REDEEMED", "revoke": "REVOKED"}),
]


def fam_service(rng: random.Random) -> Example:
    ent, low, states, edges, events = rng.choice(SERVICE_SETS)
    nf = rng.choice(["NOT_FOUND", "UNKNOWN_ID", "MISSING"])
    cf_ = rng.choice(["CONFLICT", "INVALID_STATE"])
    vc = rng.choice(["VALIDATION", "INVALID_INPUT"])
    dup = rng.choice(["DUPLICATE", "ALREADY_EXISTS"])
    fsm = f"{ent}St"
    trans = ",".join(f"{s}->{'|'.join(d)}" for s, d in edges.items())
    store = f"{low}s"
    funcs = [f"M eval\nFSM {fsm}({trans}) err=\"{cf_}\"",
             f"T {ent}(id:s[nonempty],owner:s[nonempty],st:{fsm}) err=\"{vc}\"",
             f"VAR {store}:map[string]*{ent}=map[string]*{ent}{{}}",
             f"F add{ent}(id:s,owner:s)->?{ent}{{\n"
             f"if _, ok := {store}[id]; ok {{ return {ent}{{}}, errors.New(\"{dup}: \" + id) }}\n"
             f"v := {ent}{{Id: id, Owner: owner, St: {states[0]}}}\nv.Validate()!\n{store}[id] = &v\nR v\n}}",
             f"F apply{ent}Event(id:s,event:s)->?{ent}{{\n"
             f"v, ok := {store}[id]\nif !ok {{ return {ent}{{}}, errors.New(\"{nf}: \" + id) }}\n"
             f"to := ? " + " | ".join(f'event=="{e}"=>{s}' for e, s in events.items()) + f" | _=>{fsm}(\"\")\n"
             f"if to == \"\" {{ return {ent}{{}}, errors.New(\"{vc}: unknown event \" + event) }}\n"
             f"v.St.CanTransition(to)!\nv.St = to\nR *v\n}}",
             f"F count{ent}sIn(st:s)->i{{\nn := 0\nfor _, v := range {store} {{ if string(v.St) == st {{ n++ }} }}\nR n\n}}",
             f"F reset{ent}s(){{\n{store} = map[string]*{ent}{{}}\n}}"]
    sol = "\n".join(funcs)
    # simulate in python
    ids = [f"{low[:1].upper()}{rng.randint(10, 99)}" for _ in range(3)]
    ids = list(dict.fromkeys(ids))
    t = [f"reset{ent}s()"]
    st = {}
    for i in ids:
        t.append(f"if v, err := add{ent}({json.dumps(i)}, \"ann\"); err != nil || string(v.St) != \"{states[0]}\" {{ t.Fatalf(\"add {i}: %v %v\", v, err) }}")
        st[i] = states[0]
    t.append(f"if _, err := add{ent}({json.dumps(ids[0])}, \"bob\"); err == nil || !strings.HasPrefix(err.Error(), \"{dup}: \") {{ t.Fatalf(\"duplicate: %v\", err) }}")
    t.append(f"if _, err := add{ent}(\"X1\", \"\"); err == nil || !strings.HasPrefix(err.Error(), \"{vc}: \") {{ t.Fatalf(\"empty owner: %v\", err) }}")
    evlist = list(events.items())
    for _ in range(8):
        i = rng.choice(ids)
        e, target = rng.choice(evlist)
        cur = st[i]
        if target in edges.get(cur, []):
            st[i] = target
            t.append(f"if v, err := apply{ent}Event({json.dumps(i)}, \"{e}\"); err != nil || string(v.St) != \"{target}\" {{ t.Fatalf(\"{i} {e}: %v %v\", v, err) }}")
        else:
            t.append(f"if _, err := apply{ent}Event({json.dumps(i)}, \"{e}\"); err == nil || !strings.HasPrefix(err.Error(), \"{cf_}: \") {{ t.Fatalf(\"{i} {e} from {cur} must fail: %v\", err) }}")
    t.append(f"if _, err := apply{ent}Event(\"NOPE\", \"{evlist[0][0]}\"); err == nil || !strings.HasPrefix(err.Error(), \"{nf}: \") {{ t.Fatalf(\"missing: %v\", err) }}")
    t.append(f"if _, err := apply{ent}Event({json.dumps(ids[0])}, \"explode\"); err == nil || !strings.HasPrefix(err.Error(), \"{vc}: \") {{ t.Fatalf(\"unknown event: %v\", err) }}")
    for s in states:
        t.append(f"if n := count{ent}sIn(\"{s}\"); n != {sum(1 for v in st.values() if v == s)} {{ t.Fatalf(\"count {s}: %v\", n) }}")
    rules = (f"Keep {ent} records in memory, keyed by id. A new {ent} starts in state {states[0]}.\n"
             f"- add{ent}(id, owner): id and owner must be non-empty (error '{vc}: ...'); an existing id gives '{dup}: <id>'.\n"
             f"- apply{ent}Event(id, event): events " + ", ".join(f"'{e}' -> {s}" for e, s in events.items()) +
             f". Allowed transitions: " + "; ".join(f"{s} -> {', '.join(d)}" for s, d in edges.items()) +
             f". Unknown id: '{nf}: <id>'. Unknown event: '{vc}: ...'. Illegal transition: '{cf_}: ...'. Returns the updated record.\n"
             f"- count{ent}sIn(state): how many records are currently in that state.\n- reset{ent}s(): clear everything.")
    contract = (f"Define type (exact field names): `T {ent}(id:s,owner:s,st:{fsm})` where `{fsm}` is a string-based state type.\n"
                f"Define functions: `F add{ent}(id:s,owner:s)->?{ent}`, `F apply{ent}Event(id:s,event:s)->?{ent}`, "
                f"`F count{ent}sIn(st:s)->i`, `F reset{ent}s()`")
    tp = f"Write a Dens module `{low}desk`, a small in-memory {low} service.\n{rules}\nInclude a TEST block."
    return Example("service", f"{ent} Desk", f"A small in-memory {low} service with a state machine.",
                   rules, contract, sol, "\n".join(t), tp, f"{low}desk", ["fsm", "T", "constraint", "errcode", "guard", "rail"])


# ----------------------------------------------------------------------------- F8: string / algorithm (plain Go inside Dens)

def fam_algo(rng: random.Random) -> Example:
    pick = rng.choice(["caesar", "palindrome", "wordfreq", "camel", "luhn", "brackets", "dedupe", "mask"])
    if pick == "caesar":
        k = rng.randint(1, 25)
        sol = ("M eval\nF shiftLetters(s:s,k:i)->s{\nk = ((k % 26) + 26) % 26\nb := []rune(s)\n"
               "for i, c := range b {\nswitch {\ncase c >= 'a' && c <= 'z':\nb[i] = 'a' + (c-'a'+rune(k))%26\n"
               "case c >= 'A' && c <= 'Z':\nb[i] = 'A' + (c-'A'+rune(k))%26\n}\n}\nR string(b)\n}")
        def sh(s, k):
            k %= 26
            return "".join(chr((ord(c) - 97 + k) % 26 + 97) if c.islower() and c.isascii() else
                           chr((ord(c) - 65 + k) % 26 + 65) if c.isupper() and c.isascii() else c for c in s)
        ws = ["Hello, World!", "zebra", "Dens 0.4", "", "XYZ abc"]
        t = [f"if got := shiftLetters({json.dumps(w)}, {kk}); got != {json.dumps(sh(w, kk))} {{ t.Fatalf(\"%q\", got) }}"
             for w in ws for kk in (k, -k, 26 + k)]
        rules = "shiftLetters(s, k) shifts ASCII letters by k positions in the alphabet (wrapping, k may be negative or > 26), keeping case; other characters are unchanged."
        sig = "F shiftLetters(s:s,k:i)->s"
    elif pick == "palindrome":
        sol = ("M eval\nF isPalindromeText(s:s)->b{\nr := []rune{}\nfor _, c := range strings.ToLower(s) {\n"
               "if unicode.IsLetter(c) || unicode.IsDigit(c) { r = append(r, c) }\n}\n"
               "for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {\nif r[i] != r[j] { R false }\n}\nR true\n}")
        cases = {"A man, a plan, a canal: Panama": True, "Dens": False, "": True, "No lemon, no melon": True, "ab1ba": True, "ab12": False}
        t = [f"if got := isPalindromeText({json.dumps(k)}); got != {go_lit(v, 'b')} {{ t.Fatalf(\"%q\", {json.dumps(k)}) }}" for k, v in cases.items()]
        rules = "isPalindromeText(s) reports whether s reads the same backwards, considering only letters and digits and ignoring case."
        sig = "F isPalindromeText(s:s)->b"
    elif pick == "wordfreq":
        n = rng.randint(1, 3)
        sol = ("M eval\nF topWords(text:s,n:i)->[]s{\ncounts := map[string]int{}\n"
               "for _, w := range strings.Fields(strings.ToLower(text)) {\nw = strings.Trim(w, \".,;:!?\\\"'()\")\nif w != \"\" { counts[w]++ }\n}\n"
               "keys := make([]string, 0, len(counts))\nfor k := range counts { keys = append(keys, k) }\n"
               "sort.Slice(keys, func(i, j int) bool {\nif counts[keys[i]] != counts[keys[j]] { return counts[keys[i]] > counts[keys[j]] }\nreturn keys[i] < keys[j]\n})\n"
               "if n < len(keys) { keys = keys[:n] }\nR keys\n}")
        texts = ["the cat and the hat. The end!", "b a c b a b", "", "Go go GO dens, dens."]
        def tw(s, n):
            import collections
            c = collections.Counter(w.strip(".,;:!?\"'()") for w in s.lower().split())
            c.pop("", None)
            return sorted(c, key=lambda k: (-c[k], k))[:n]
        t = [f"if got := strings.Join(topWords({json.dumps(s)}, {n}), \",\"); got != {json.dumps(','.join(tw(s, n)))} {{ t.Fatalf(\"%q\", got) }}" for s in texts]
        rules = ("topWords(text, n) returns the n most frequent words (lower-cased, surrounding punctuation .,;:!?\"'() removed), "
                 "ordered by count descending then alphabetically; fewer if there are fewer distinct words.")
        sig = "F topWords(text:s,n:i)->[]s"
    elif pick == "camel":
        sol = ("M eval\nF toSnake(s:s)->s{\nvar b strings.Builder\nfor i, c := range s {\n"
               "if unicode.IsUpper(c) {\nif i > 0 { b.WriteByte('_') }\nb.WriteRune(unicode.ToLower(c))\n} else { b.WriteRune(c) }\n}\nR b.String()\n}")
        cases = {"userId": "user_id", "HTTPServer": "h_t_t_p_server", "simple": "simple", "": "", "OrderLineItem": "order_line_item"}
        t = [f"if got := toSnake({json.dumps(k)}); got != {json.dumps(v)} {{ t.Fatalf(\"%q\", got) }}" for k, v in cases.items()]
        rules = "toSnake(s) converts camelCase/PascalCase to snake_case: every upper-case letter becomes '_' plus its lower-case form, except at position 0 where no '_' is added."
        sig = "F toSnake(s:s)->s"
    elif pick == "luhn":
        sol = ("M eval\nF luhnValid(num:s)->b{\nsum, dbl, n := 0, false, 0\n"
               "for i := len(num) - 1; i >= 0; i-- {\nc := num[i]\nif c == ' ' { continue }\nif c < '0' || c > '9' { R false }\n"
               "d := int(c - '0')\nif dbl { d *= 2\nif d > 9 { d -= 9 } }\nsum += d\ndbl = !dbl\nn++\n}\nR n > 1 && sum%10 == 0\n}")
        cases = {"4539 3195 0343 6467": True, "8273 1232 7352 0569": False, "0": False, "059": True, "12a4": False, "79927398713": True}
        t = [f"if got := luhnValid({json.dumps(k)}); got != {go_lit(v, 'b')} {{ t.Fatalf(\"%q\", {json.dumps(k)}) }}" for k, v in cases.items()]
        rules = "luhnValid(num) applies the Luhn checksum. Spaces are ignored; any other non-digit makes it invalid; fewer than 2 digits is invalid."
        sig = "F luhnValid(num:s)->b"
    elif pick == "brackets":
        sol = ("M eval\nF balanced(s:s)->b{\npairs := map[rune]rune{')': '(', ']': '[', '}': '{'}\nstack := []rune{}\n"
               "for _, c := range s {\nswitch c {\ncase '(', '[', '{':\nstack = append(stack, c)\ncase ')', ']', '}':\n"
               "if len(stack) == 0 || stack[len(stack)-1] != pairs[c] { R false }\nstack = stack[:len(stack)-1]\n}\n}\nR len(stack) == 0\n}")
        cases = {"([]{})": True, "(]": False, "": True, "a(b[c]d)e": True, "((": False, "}{": False}
        t = [f"if got := balanced({json.dumps(k)}); got != {go_lit(v, 'b')} {{ t.Fatalf(\"%q\", {json.dumps(k)}) }}" for k, v in cases.items()]
        rules = "balanced(s) reports whether the brackets (), [] and {} in s are correctly nested; other characters are ignored."
        sig = "F balanced(s:s)->b"
    elif pick == "dedupe":
        sol = ("M eval\nF uniqueKeepOrder(xs:[]s)->[]s{\nseen := map[string]bool{}\nout := []string{}\n"
               "for _, x := range xs {\nk := strings.ToLower(strings.TrimSpace(x))\nif k == \"\" || seen[k] { continue }\nseen[k] = true\nout = append(out, strings.TrimSpace(x))\n}\nR out\n}")
        cases = [(["a", "A ", "b", "", " b", "c"], ["a", "b", "c"]), ([], []), (["  Go", "go", "Dens"], ["Go", "Dens"])]
        t = [f"if got := strings.Join(uniqueKeepOrder([]string{{{', '.join(json.dumps(x) for x in i)}}}), \"|\"); got != {json.dumps('|'.join(o))} {{ t.Fatalf(\"%q\", got) }}" for i, o in cases]
        rules = "uniqueKeepOrder(xs) trims each item, drops empty ones and case-insensitive duplicates, keeping the first occurrence (trimmed) in input order."
        sig = "F uniqueKeepOrder(xs:[]s)->[]s"
    else:
        keep = rng.randint(2, 4)
        sol = (f"M eval\nF maskTail(s:s)->s{{\nr := []rune(s)\nif len(r) <= {keep} {{ R s }}\n"
               f"R strings.Repeat(\"*\", len(r)-{keep}) + string(r[len(r)-{keep}:])\n}}")
        cases = ["4111222233334444", "abc", "", "IT60X0542811101000000123456", "àèìòù"]
        t = [f"if got := maskTail({json.dumps(c)}); got != {json.dumps(c if len(c) <= keep else '*' * (len(c) - keep) + c[-keep:])} {{ t.Fatalf(\"%q\", got) }}" for c in cases]
        rules = f"maskTail(s) replaces every character except the last {keep} with '*' (count characters, not bytes); strings of {keep} characters or fewer are returned unchanged."
        sig = "F maskTail(s:s)->s"
    title = sig.split()[1].split("(")[0]
    tp = f"Write a Dens module `textutil{rng.randint(1, 99)}` with `{sig}`.\n{rules}\nInclude a TEST block."
    return Example("algo", pascal(title), "Small text/number utility.", rules, f"Define function: `{sig}`",
                   sol, "\n".join(t), tp, "textutil", [])


# ----------------------------------------------------------------------------- F9: money in cents

def fam_money(rng: random.Random) -> Example:
    pick = rng.choice(["split", "vat", "installments"])
    code = rng.choice(["VALIDATION", "INVALID_AMOUNT"])
    if pick == "split":
        sol = (f"M eval\nF splitCents(total:i64,parts:i)->?[]i64{{\n"
               f"if total < 0 || parts < 1 {{ return nil, errors.New(\"{code}: total must be >= 0 and parts >= 1\") }}\n"
               f"base, rest := total/int64(parts), total%int64(parts)\nout := make([]int64, parts)\n"
               f"for i := range out {{\nout[i] = base\nif int64(i) < rest {{ out[i]++ }}\n}}\nR out\n}}")
        cases = [(1000, 3), (1, 4), (0, 2), (999, 1), (10001, 7)]
        def sp(t, p):
            b, r = divmod(t, p)
            return [b + (1 if i < r else 0) for i in range(p)]
        t = [f"if got, err := splitCents({a}, {b}); err != nil || fmt.Sprint(got) != {json.dumps(str(sp(a, b)).replace(',', ''))} {{ t.Fatalf(\"%v %v\", got, err) }}" for a, b in cases]
        t += [f"if _, err := splitCents({a}, {b}); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") {{ t.Fatalf(\"%v\", err) }}" for a, b in [(-1, 2), (100, 0)]]
        rules = (f"splitCents(total, parts) splits an amount in cents into `parts` integer shares that sum exactly to total; "
                 f"the first (total mod parts) shares get one extra cent. total < 0 or parts < 1 -> error starting with '{code}: '.")
        sig = "F splitCents(total:i64,parts:i)->?[]i64"
    elif pick == "vat":
        sol = ("M eval\nF grossCents(net:i64,ratePct:i)->i64{\nR (net*int64(100+ratePct) + 50) / 100\n}\n"
               "F vatCents(net:i64,ratePct:i)->i64{\nR grossCents(net, ratePct) - net\n}")
        cases = [(1000, 22), (199, 10), (1, 4), (0, 22), (12345, 5)]
        t = []
        for n, r in cases:
            g = half_up_div(n * (100 + r), 100)
            t.append(f"if g := grossCents({n}, {r}); g != {g} {{ t.Fatalf(\"gross %v\", g) }}")
            t.append(f"if v := vatCents({n}, {r}); v != {g - n} {{ t.Fatalf(\"vat %v\", v) }}")
        rules = ("grossCents(net, ratePct) = net * (100 + ratePct) / 100 rounded half-up to the cent (amounts are non-negative). "
                 "vatCents(net, ratePct) = grossCents - net.")
        sig = "F grossCents(net:i64,ratePct:i)->i64` and `F vatCents(net:i64,ratePct:i)->i64"
    else:
        sol = (f"M eval\nT Plan(totalCents:i64[>0],months:i[1..60]) err=\"{code}\"\n"
               f"F monthlyCents(p:Plan)->?[]i64{{\np.Validate()!\nbase := p.TotalCents / int64(p.Months)\nout := make([]int64, p.Months)\n"
               f"for i := range out {{ out[i] = base }}\nout[p.Months-1] += p.TotalCents - base*int64(p.Months)\nR out\n}}")
        cases = [(1000, 3), (120000, 12), (7, 5), (500, 1)]
        def ms(t, m):
            b = t // m
            o = [b] * m
            o[-1] += t - b * m
            return o
        t = [f"if got, err := monthlyCents(Plan{{TotalCents: {a}, Months: {b}}}); err != nil || fmt.Sprint(got) != {json.dumps(str(ms(a, b)).replace(',', ''))} {{ t.Fatalf(\"%v %v\", got, err) }}" for a, b in cases]
        t += [f"if _, err := monthlyCents(Plan{{TotalCents: {a}, Months: {b}}}); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") {{ t.Fatalf(\"%v\", err) }}" for a, b in [(0, 3), (100, 0), (100, 61)]]
        rules = (f"A Plan has totalCents (> 0) and months (1..60). monthlyCents(p) validates the plan (errors start with '{code}: ') "
                 f"and returns one amount per month: total / months (integer division) each, with the remainder added to the last month.")
        sig = "T Plan(totalCents:i64,months:i)` and `F monthlyCents(p:Plan)->?[]i64"
    tp = f"Write a Dens module `billing{rng.randint(1, 99)}`.\n{rules}\nWork in integer cents. Include a TEST block."
    return Example("money", "Cents " + pick.title(), "Exact money arithmetic in integer cents.", rules,
                   f"Define: `{sig}`", sol, "\n".join(t), tp, "billing", ["money"] + (["T", "constraint", "errcode"] if pick == "installments" else []))


# ----------------------------------------------------------------------------- F10: memo (cache) + aggregation

def fam_memo(rng: random.Random) -> Example:
    ttl = rng.choice(["30s", "1m", "5m", "10m"])
    code = rng.choice(["NOT_FOUND", "UNKNOWN"])
    table = {k: rng.randint(1, 50) * 5 for k in rng.sample(["EUR", "USD", "GBP", "CHF", "JPY", "SEK"], 4)}
    lit = ", ".join(f"{json.dumps(k)}: {v}" for k, v in table.items())
    sol = (f"M eval\nVAR feeTable:map[string]int=map[string]int{{{lit}}}\nVAR lookups:int\n"
           f"memo({ttl}) F feeBps(cur:s)->?i{{\nlookups++\nv, ok := feeTable[cur]\nif !ok {{ return 0, errors.New(\"{code}: \" + cur) }}\nR v\n}}\n"
           f"F feeCents(amount:i64,cur:s)->?i64{{\nbps := feeBps(cur)!\nR amount * int64(bps) / 10000\n}}")
    k0 = list(table)[0]
    t = [f"lookups = 0"]
    for amt in [10000, 2500, 999999]:
        t.append(f"if v, err := feeCents({amt}, {json.dumps(k0)}); err != nil || v != {amt * table[k0] // 10000} {{ t.Fatalf(\"%v %v\", v, err) }}")
    t.append(f"if lookups != 1 {{ t.Fatalf(\"cache not used: %d lookups\", lookups) }}")
    t.append(f"if _, err := feeCents(100, \"XXX\"); err == nil || !strings.HasPrefix(err.Error(), \"{code}: \") {{ t.Fatalf(\"%v\", err) }}")
    rules = (f"feeBps(cur) looks the fee (basis points) up in a fixed table {table} and is cached for {ttl}; it increments the package "
             f"counter `lookups` each time the table is really read. Unknown currency: error starting with '{code}: '.\n"
             f"feeCents(amount, cur) = amount * bps / 10000 (integer division), propagating feeBps errors.")
    contract = f"Define: `VAR lookups` (int counter), `F feeBps(cur:s)->?i` (cached), `F feeCents(amount:i64,cur:s)->?i64`"
    tp = f"Write a Dens module `fees{rng.randint(1, 99)}`.\n{rules}\nInclude a TEST block that proves the cache is used."
    return Example("memo", "Cached Fee Lookup", "Compute fees with a cached lookup table.", rules, contract,
                   sol, "\n".join(t), tp, "fees", ["memo", "rail"])



# ----------------------------------------------------------------------------- F11: per-item guard inside a pipeline (@(? ...)), filtered lists, multi-line

GM_DOMAINS = [
    ("Booking", "room", ["STD", "DLX", "STE"], "nights", "i", "guests", "confirmed"),
    ("Delivery", "zone", ["CITY", "SUBURB", "RURAL"], "km", "i", "stops", "signed"),
    ("Ticket", "level", ["LOW", "MID", "HIGH"], "hours", "i", "agents", "closed"),
    ("Rental", "kind", ["BIKE", "SCOOTER", "CAR"], "days", "i", "riders", "returned"),
    ("Lesson", "track", ["BASIC", "PRO", "EXPERT"], "minutes", "i", "students", "held"),
]


def fam_pipeline_guard(rng: random.Random) -> Example:
    ent, cat, cats, qty, qt, other, flag = rng.choice(GM_DOMAINS)
    tdecl = f"{cat}:s,{qty}:i,{other}:i,{flag}:b"
    k = rng.randint(2, 3)
    used = rng.sample(cats, k)
    rates = {c: rng.choice([150, 200, 250, 400, 550, 900]) for c in used}
    dflt = rng.choice([0, 100, 120])
    items = [{cat: rng.choice(cats), qty: rng.randint(0, 12), other: rng.randint(1, 5), flag: rng.random() < 0.7}
             for _ in range(rng.randint(6, 9))]
    lit = lambda it: f"{{{pascal(cat)}: {json.dumps(it[cat])}, {pascal(qty)}: {it[qty]}, {pascal(other)}: {it[other]}, {pascal(flag)}: {go_lit(it[flag], 'b')}}}"
    xs = f"[]{ent}{{" + ", ".join(lit(i) for i in items) + "}"
    mode = rng.choice(["cents", "labels", "filtered"])
    multiline = rng.random() < 0.4
    guard = " | ".join(f'.{cat}=="{c}"=>int64(.{qty})*{rates[c]}' for c in used) + f" | _=>int64(.{qty})*{dflt}"
    if mode == "cents":
        fn = f"{ent.lower()}TotalCents"
        if multiline:
            body = f"R xs\n  | ?(.{flag})\n  | @(? {guard})\n  | sum(i64)"
        else:
            body = f"R xs | ?(.{flag}) | @(? {guard}) | sum(i64)"
        sol = f"M eval\nT {ent}({tdecl})\nF {fn}(xs:[]{ent})->i64{{\n{body}\n}}"
        exp = sum(i[qty] * rates.get(i[cat], dflt) for i in items if i[flag])
        test = f"xs := {xs}\nif got := {fn}(xs); got != {exp} {{ t.Fatalf(\"got %v want {exp}\", got) }}\nif got := {fn}(nil); got != 0 {{ t.Fatalf(\"empty: %v\", got) }}"
        rules = (f"{fn}(xs) returns the total price in cents of the items where {flag} is true. Price per {qty[:-1] if qty.endswith('s') else qty}: "
                 + ", ".join(f"{c} {rates[c]}" for c in used) + f", any other {cat} {dflt} (cents). Price = {qty} * rate.")
        sig = f"F {fn}(xs:[]{ent})->i64"
    elif mode == "labels":
        fn = f"{ent.lower()}Sizes"
        a, b = sorted(rng.sample(range(2, 10), 2))
        sol = (f"M eval\nT {ent}({tdecl})\nF {fn}(xs:[]{ent})->[]s{{\n"
               f"R xs | @(? .{qty}>={b}=>\"LARGE\" | .{qty}>={a}=>\"MEDIUM\" | _=>\"SMALL\") | collect\n}}")
        exp = ["LARGE" if i[qty] >= b else "MEDIUM" if i[qty] >= a else "SMALL" for i in items]
        test = f"xs := {xs}\nif got := strings.Join({fn}(xs), \",\"); got != {json.dumps(','.join(exp))} {{ t.Fatalf(\"%s\", got) }}"
        rules = f"{fn}(xs) returns one label per item, in order: LARGE when {qty} >= {b}, MEDIUM when {qty} >= {a}, otherwise SMALL."
        sig = f"F {fn}(xs:[]{ent})->[]s"
    else:
        fn = f"{flag}{ent}s"
        fn2 = f"{flag}{pascal(other)}"
        sol = (f"M eval\nT {ent}({tdecl})\nF {fn}(xs:[]{ent})->[]{ent}{{\nok := xs | ?(.{flag} && .{qty}>0)\nR ok\n}}\n"
               f"F {fn2}(xs:[]{ent})->i{{\nok := {fn}(xs)\nR ok | @(.{other}) | sum(i)\n}}")
        sel = [i for i in items if i[flag] and i[qty] > 0]
        test = (f"xs := {xs}\nif got := {fn}(xs); len(got) != {len(sel)} {{ t.Fatalf(\"len %v\", len(got)) }}\n"
                f"if got := {fn2}(xs); got != {sum(i[other] for i in sel)} {{ t.Fatalf(\"sum %v\", got) }}")
        rules = (f"{fn}(xs) returns the items where {flag} is true and {qty} > 0, in input order. "
                 f"{fn2}(xs) returns the sum of {other} over those items.")
        sig = f"F {fn}(xs:[]{ent})->[]{ent}` and `F {fn2}(xs:[]{ent})->i"
    contract = f"Define type (exact field names): `T {ent}({tdecl})`\nDefine: `{sig}`"
    tp = f"Write a Dens module `{ent.lower()}calc` with type `{ent}({tdecl})`.\n{rules}\nInclude a TEST block."
    return Example("pipeline_guard", f"{ent} Calculations", f"Per-item rules over {ent} records.", rules, contract,
                   sol, test, tp, f"{ent.lower()}calc", ["pipe", "guard"])

FAMILIES = [(fam_validated_constructor, 14), (fam_event_fsm, 13), (fam_guard, 11), (fam_pipeline, 14),
            (fam_par, 10), (fam_railway, 8), (fam_service, 13), (fam_algo, 9), (fam_money, 6), (fam_memo, 4), (fam_pipeline_guard, 10)]


# ----------------------------------------------------------------------------- decontamination

def load_blacklist(harness_dir: Path):
    names, texts = set(), []
    for spec in sorted(harness_dir.glob("*/spec.json")):
        d = json.loads(spec.read_text(encoding="utf-8"))
        texts.append(" ".join([d.get("title", ""), d.get("description", ""), d.get("common_rules", "")]))
        dens = d.get("contracts", {}).get("dens", "")
        names |= set(re.findall(r"\b(?:F|T|FSM)\s+(\w+)", dens))
        names |= {n[0].lower() + n[1:] for n in re.findall(r"(?:func|def|static \w+(?:\[\])?)\s+(\w+)\(", json.dumps(d["contracts"]))}
        texts.append(dens)
    grams = set()
    for t in texts:
        grams |= ngrams(t, 6)
    return {n.lower() for n in names}, grams


def ngrams(text: str, n: int):
    w = re.findall(r"[a-z0-9]+", text.lower())
    return {" ".join(w[i:i + n]) for i in range(len(w) - n + 1)}


def contaminated(ex: Example, names, grams) -> str:
    own = {n.lower() for n in re.findall(r"\b(?:F|T|FSM)\s+(\w+)", ex.solution)}
    hit = own & names
    if hit:
        return "name:" + ",".join(sorted(hit))
    g = ngrams(ex.rules + " " + ex.description, 6)
    if g:
        overlap = len(g & grams) / len(g)
        if overlap > 0.08:
            return f"text-overlap:{overlap:.2f}"
    return ""


# ----------------------------------------------------------------------------- verification

def run_dens_test(dens: str, files: dict, timeout=180):
    d = Path(tempfile.mkdtemp(prefix="dens_ds_"))
    try:
        for name, body in files.items():
            (d / name).write_text(body, encoding="utf-8")
        env = dict(os.environ, GOTOOLCHAIN=os.environ.get("GOTOOLCHAIN", "local"))
        p = subprocess.run([dens, "test", str(d)], capture_output=True, text=True, timeout=timeout, env=env)
        out = (p.stdout + p.stderr).replace(str(d), "eval")
        return p.returncode == 0 and "FAIL" not in out, out
    except subprocess.TimeoutExpired:
        return False, "TIMEOUT"
    finally:
        shutil.rmtree(d, ignore_errors=True)


def hidden_files(code: str, test: str):
    return {"solution.dens": code, "zz_hidden_test.dens": "M eval\nTEST hidden{\n" + test + "\n}\n"}


def with_tests_answer(ex: Example) -> str:
    lines = ex.hidden_test.splitlines()
    stateful = ex.family in ("service", "par", "memo") or any(l == "{" or l.startswith("{\n") for l in lines)
    if stateful or len(lines) <= 8:
        body = ex.solution.replace("M eval", f"M {ex.test_module}", 1)
        return body + "\nTEST " + ex.test_module + "Works{\n" + ex.hidden_test + "\n}"
    setup = [l for l in lines if not l.startswith("if ") and not l.startswith("{")]
    checks = [l for l in lines if l.startswith("if ") or l.startswith("{")]
    keep = checks[:3] + checks[-3:] if len(checks) > 6 else checks
    body = ex.solution.replace("M eval", f"M {ex.test_module}", 1)
    return body + "\nTEST " + ex.test_module + "Works{\n" + "\n".join(setup + keep) + "\n}"


# ----------------------------------------------------------------------------- repair (broken attempt + real log)

MUTATIONS = [
    ("errprefix", lambda s: re.sub(r'err="(\w+)"', 'err="ERR"', s, count=1)),
    ("lt_to_le", lambda s: s.replace(" < ", " <= ", 1)),
    ("ge_to_gt", lambda s: s.replace(" >= ", " > ", 1)),
    ("drop_bang", lambda s: s.replace("Validate()!", "Validate()", 1)),
    ("wrong_sum", lambda s: s.replace("| sum(i64)", "| count", 1)),
    ("drop_branch", lambda s: re.sub(r' \| event=="\w+"=>\w+', "", s, count=1)),
    ("bad_syntax", lambda s: s.replace("R ? ", "R ?? ", 1)),
    ("go_return_style", lambda s: re.sub(r"^R (.+)$", r"return \1", s, count=1, flags=re.M)),
    ("off_by_one", lambda s: s.replace("+ 50) / 100", ") / 100", 1)),
    ("wrong_default", lambda s: re.sub(r"\?\? (\d+)", lambda m: f"?? {int(m.group(1)) + 1}", s, count=1)),
]


def clean_log(out: str) -> str:
    keep = [l for l in out.splitlines() if l.strip() and not l.startswith(("ok ", "PASS", "=== RUN", "?"))]
    return "\n".join(keep[:14])



# ----------------------------------------------------------------------------- retry extras (mirror of apps/dens_eval_harness.dens)
# On a failed attempt the harness sends: system = SYSTEM_PROMPT + docs/HELPDEV.md, and appends
# "TARGETED DENS FIXES" to the error log. Repair examples reproduce exactly that.

HINTS = {
    "typeMethod": "FSM/T methods are called on a VALUE, never on the type name: from := OrderSt(cur); from.Valid(); from.CanTransition(to)! ; for a T value: v.Validate()!",
    "singleQuote": "Strings use double quotes: \"SETTLED\", not 'SETTLED'.",
    "ternary": "There is no c ? a : b ternary. Use a guard: R ? c=>a | _=>b  or  x := ? c=>a | _=>b  or, inside a pipeline, @(? c=>a | _=>b).",
    "seq": "seq(), range(n) and the _ placeholder do not exist. Write a plain Go for loop.",
    "multiPipe": "A pipeline returns ONE value. Write one pipeline per value: t := xs | ... | sum(f), then n := xs | ... | count, then R t, n.",
    "impVar": "I is only for imports. Package variables: VAR counter:int  or  VAR m:map[int]T=map[int]T{}.",
    "varLit": "Package variables need a Go type and a typed literal: VAR m:map[int]T=map[int]T{}  /  VAR xs:[]string.",
    "oneLineF": "An F body must be written as F name(args){ then one statement per line, then } on its own line.",
    "returns": "In ->?T functions every plain return needs two values: return zero, err (R v adds the nil error). In ->? functions write return nil.",
    "directive": "Top-level lines can only be M, I, USE, VAR, T, FSM, STORE, HTTP, F, memo(...) F, TEST. Statements go inside an F body.",
    "undefined": "You used a function, method or field that does not exist. Use only constructs from the reference or plain Go.",
    "strayQ": "A ? reached Go code: guards start a line (R ? ... or x := ? ...) and ?(...) is only valid right after | in a pipeline.",
}
RE_TYPE_METHOD = re.compile(r"\b[A-Z]\w*\.(?:validate|valid|allowed|canTransition|can_transition|transition|isValid)\(")
RE_SQ = re.compile(r"'[A-Za-z_][\w.-]*[A-Za-z0-9_]'")
RE_TERN = re.compile(r"\)\s*:\s*\(|[\w'\"\])]\s*\?\s*[\w'\"(.-][^\n]*?\s:\s")
RE_SEQ = re.compile(r"\bseq\(|\brange\(\s*\d|[(,&|!]\s*_\s*(?:[!%<>*+-]|==)|%\s*_\b")
RE_MULTI = re.compile(r"\|\s*(?:sum|count|collect|first)\w*(?:\([^)]*\))?\s*,")
RE_IMPVAR = re.compile(r"(?m)^I\s+\w+\s*=")
RE_VARLIT = re.compile(r"(?m)^VAR\s+\w+\s*(?::[^=\n]*)?=\s*(?:\{\}|\[\])\s*$")


def dens_hints(code: str, log: str) -> str:
    out = []
    add = lambda k: out.append("- " + HINTS[k]) if "- " + HINTS[k] not in out else None
    if RE_TYPE_METHOD.search(code) or ("has no field or method" in log and "St" in log):
        add("typeMethod")
    if RE_SQ.search(code) or "U+0027" in log or "more than one character in rune literal" in log:
        add("singleQuote")
    for ln in code.split("\n"):
        t = ln.strip()
        if "=>" not in t and RE_TERN.search(t):
            add("ternary")
        if t.startswith("F ") and not t.endswith("{"):
            add("oneLineF")
    if RE_SEQ.search(code): add("seq")
    if RE_MULTI.search(code): add("multiPipe")
    if RE_IMPVAR.search(code): add("impVar")
    if RE_VARLIT.search(code): add("varLit")
    if "not enough return values" in log or "too many return values" in log: add("returns")
    if "unrecognized Dens directive" in log: add("directive")
    if "U+003F" in log: add("strayQ")
    if "undefined" in log or "has no field or method" in log: add("undefined")
    return ("\n\n=== TARGETED DENS FIXES (detected in your code) ===\n" + "\n".join(out)) if out else ""


HELPDEV_TEXT = ""  # set in main() from docs/HELPDEV.md

# ----------------------------------------------------------------------------- records

def rec(system, user, assistant, meta):
    return {"messages": [{"role": "system", "content": system}, {"role": "user", "content": user},
                         {"role": "assistant", "content": "```dens\n" + assistant.strip() + "\n```"}], "meta": meta}


def norm_key(code: str) -> str:
    c = re.sub(r'"[^"]*"', '"S"', code)
    c = re.sub(r"\b\d+(\.\d+)?\b", "N", c)
    return hashlib.sha1(re.sub(r"\s+", " ", c).encode()).hexdigest()


def build_one(args):
    i, seed, dens = args
    rng = random.Random(seed)
    fams, weights = zip(*FAMILIES)
    fam = rng.choices(fams, weights)[0]
    ex = fam(rng)
    ok, out = run_dens_test(dens, hidden_files(ex.solution, ex.hidden_test))
    if not ok:
        return {"status": "invalid", "family": ex.family, "log": out[-1500:], "code": ex.solution, "test": ex.hidden_test}
    task_code = f"T{rng.randint(100, 999)}_{ex.family.upper()}"
    meta = {"family": ex.family, "tags": ex.tags, "seed": seed}
    r = rng.random()
    if r < 0.6:
        return {"status": "ok", "ex": ex, "rec": rec(SYSTEM_PROMPT, harness_prompt(ex, task_code), ex.solution, {**meta, "mode": "production"})}
    if r < 0.8:
        ans = with_tests_answer(ex)
        ok2, out2 = run_dens_test(dens, {"m.dens": ans})
        if not ok2:
            return {"status": "invalid", "family": ex.family, "log": "with-tests: " + out2[-1200:], "code": ans, "test": ""}
        return {"status": "ok", "ex": ex, "rec": rec(SYSTEM_PROMPT, ex.test_prompt, ans, {**meta, "mode": "with_tests"})}
    muts = MUTATIONS[:]
    rng.shuffle(muts)
    for name, mut in muts:
        bad = mut(ex.solution)
        if bad == ex.solution:
            continue
        ok3, out3 = run_dens_test(dens, hidden_files(bad, ex.hidden_test))
        if ok3:
            continue
        cat = "COMPILE" if ("syntax" in out3 or "undefined" in out3 or "transpile" in out3.lower() or "cannot" in out3) else "TEST"
        user = (harness_prompt(ex, task_code) + f"\n\n=== PREVIOUS ATTEMPT 1 FAILED HIDDEN HARNESS ({cat}) ===\nYour Code:\n```\n"
                + bad + "\n```\nHidden Test Harness Output:\n" + clean_log(out3) + dens_hints(bad, out3) + "\n\n" + RETRY_TAIL)
        sysp = SYSTEM_PROMPT + ("\n\n" + HELPDEV_TEXT if HELPDEV_TEXT else "")
        return {"status": "ok", "ex": ex, "rec": rec(sysp, user, ex.solution, {**meta, "mode": "repair", "mutation": name})}
    return {"status": "ok", "ex": ex, "rec": rec(SYSTEM_PROMPT, harness_prompt(ex, task_code), ex.solution, {**meta, "mode": "production"})}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--dens", default="dens")
    ap.add_argument("--harnesses", default="../benchmarks/harnesses")
    ap.add_argument("--out", default="dens_dataset_v05.jsonl")
    ap.add_argument("--n", type=int, default=900, help="candidates to generate (duplicates/invalid are dropped)")
    ap.add_argument("--seed", type=int, default=7)
    ap.add_argument("--workers", type=int, default=4)
    ap.add_argument("--max-per-shape", type=int, default=3, help="max examples with the same code shape (numbers/strings ignored)")
    ap.add_argument("--eval-frac", type=float, default=0.05)
    ap.add_argument("--helpdev", default="../docs/HELPDEV.md")
    a = ap.parse_args()
    global HELPDEV_TEXT
    if Path(a.helpdev).exists():
        HELPDEV_TEXT = Path(a.helpdev).read_text(encoding="utf-8")
    names, grams = load_blacklist(Path(a.harnesses))
    jobs = [(i, a.seed * 100003 + i, a.dens) for i in range(a.n)]
    seen, kept, struct_count, stats = set(), [], {}, {"invalid": 0, "dup": 0, "contaminated": 0}
    bad_log = open(a.out + ".rejected.txt", "w", encoding="utf-8")
    with cf.ThreadPoolExecutor(a.workers) as pool:
        for res in pool.map(build_one, jobs):
            if res["status"] != "ok":
                stats["invalid"] += 1
                bad_log.write(f"### {res['family']}\n{res['code']}\n--- test\n{res['test']}\n--- log\n{res['log']}\n\n")
                continue
            ex = res["ex"]
            why = contaminated(ex, names, grams)
            if why:
                stats["contaminated"] += 1
                bad_log.write(f"### CONTAMINATED {why}\n{ex.solution}\n\n")
                continue
            mode = res["rec"]["meta"]["mode"]
            exact = hashlib.sha1((ex.solution + mode).encode()).hexdigest()
            skey = norm_key(ex.solution) + mode
            if exact in seen or struct_count.get(skey, 0) >= a.max_per_shape:
                stats["dup"] += 1
                continue
            seen.add(exact)
            struct_count[skey] = struct_count.get(skey, 0) + 1
            kept.append(res["rec"])
    rng = random.Random(a.seed)
    rng.shuffle(kept)
    n_eval = max(1, int(len(kept) * a.eval_frac))
    out = Path(a.out)
    with open(out, "w", encoding="utf-8") as f:
        for r in kept[n_eval:]:
            f.write(json.dumps(r, ensure_ascii=False) + "\n")
    with open(out.with_name(out.stem + "_eval.jsonl"), "w", encoding="utf-8") as f:
        for r in kept[:n_eval]:
            f.write(json.dumps(r, ensure_ascii=False) + "\n")
    from collections import Counter
    print(json.dumps({"kept": len(kept), "train": len(kept) - n_eval, "eval": n_eval, **stats,
                      "by_family": Counter(r["meta"]["family"] for r in kept),
                      "by_mode": Counter(r["meta"]["mode"] for r in kept)}, indent=1))


if __name__ == "__main__":
    main()

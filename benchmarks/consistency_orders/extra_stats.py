#!/usr/bin/env python3
import difflib, itertools, json, pathlib, re

ROOT = pathlib.Path(r"C:\altro-sviluppo\dens-lang\benchmarks\consistency_orders")
OUT = ROOT / "analysis_raw"
m = json.loads((OUT / "metrics.json").read_text(encoding="utf-8"))

print("=== SQLITE SCHEMAS PER SAMPLE ===")
for g in ["go", "dens"]:
    print(f"[{g.upper()}]")
    for tbl in ["customers", "products", "orders", "payments"]:
        ps = m["schema_consistency"][g][tbl]["per_sample"]
        uniq = {tuple(v) for v in ps.values()}
        print(f"  {tbl} (exact={len(uniq)==1}):")
        for k, v in ps.items():
            print(f"    {k}: {v}")

print("\n=== PAIRWISE SIMILARITIES ===")
TOK_RE = re.compile(r'"(?:\\.|[^"\\])*"|`[^`]*`|[A-Za-z_][A-Za-z0-9_]*|[0-9]+(?:\.[0-9]+)?|==|!=|<=|>=|:=|&&|\|\||[^\s]')
GO_KW = {
    "break","default","func","interface","select","case","defer","go","map","struct",
    "chan","else","goto","package","switch","const","fallthrough","if","range","type",
    "continue","for","import","return","var","int","int64","string","bool","float64",
    "byte","any","error","nil","true","false","append","len","make","new","delete","cap",
}

def toks(s, norm=False):
    lines = [l for l in s.splitlines() if not l.lstrip().startswith("//")]
    ts = TOK_RE.findall("\n".join(lines))
    if not norm:
        return ts
    return [t if (t in GO_KW or not (t[0].isalpha() or t[0] == "_")) else "ID" for t in ts]

def strip_builtins(go_src):
    for marker in ["type _densJSON struct", "type ReqCtx struct"]:
        idx = go_src.find(marker)
        if idx > 0:
            return go_src[:idx]
    return go_src

dens_no_bi_raw, dens_no_bi_norm = {}, {}
dens_src_raw, go_src_raw = {}, {}
for i in range(1, 6):
    nb = strip_builtins((OUT / f"dens_{i}_emitted.go.txt").read_text(encoding="utf-8"))
    dens_no_bi_raw[f"dens_{i}"] = toks(nb, False)
    dens_no_bi_norm[f"dens_{i}"] = toks(nb, True)
    dens_src_raw[f"dens_{i}"] = toks((ROOT / "samples" / f"dens_{i}" / "main.dens").read_text(encoding="utf-8"), False)
    go_files = sorted((ROOT / "samples" / f"go_{i}").glob("*.go"))
    go_src_raw[f"go_{i}"] = toks("\n".join(f.read_text(encoding="utf-8") for f in go_files), False)

for label, d in [
    ("Dens emitted Go (NO runtime builtins) RAW", dens_no_bi_raw),
    ("Dens emitted Go (NO runtime builtins) NORM", dens_no_bi_norm),
    ("Dens source (.dens) RAW", dens_src_raw),
    ("Go source (.go) RAW", go_src_raw),
]:
    vals = [difflib.SequenceMatcher(None, d[a], d[b]).ratio() for a, b in itertools.combinations(d.keys(), 2)]
    print(f"  {label:46s}: mean={sum(vals)/len(vals):.4f} min={min(vals):.4f} max={max(vals):.4f}")

print("\n=== ALL 10 PAIRS (FINAL GO RAW / NORM) ===")
for g in ["go", "dens"]:
    print(f"[{g.upper()}] RAW:  {m['code_similarity'][g]['raw']['pairs']}")
    print(f"[{g.upper()}] NORM: {m['code_similarity'][g]['normalized']['pairs']}")

print("\n=== SUBAGENT TRANSCRIPT STATS (TOOL CALLS / BYTES) ===")
cids = {
    "go_1": "78d14f29-8eb3-43ff-9cff-d096b759a118",
    "go_2": "11715616-53fa-4f77-9e89-1ec3feb41c2c",
    "go_3": "9b285454-99f1-4105-98ee-d5dd1bc63b36",
    "go_4": "92c8067f-aa34-4a5f-8755-94a4c43ad75a",
    "go_5": "5f1387c7-10b5-4bae-984f-73cb3ad0ebcc",
    "dens_1": "ec9d0158-8fe4-46f9-be26-36b2957a40c2",
    "dens_2": "3b2d5bac-29de-4c98-9096-35778666c548",
    "dens_3": "5d4969af-141d-4439-a6ff-200b382668e9",
    "dens_4": "9bc961a6-035b-42fb-aabe-bf35fb9a0bab",
    "dens_5": "414fff22-a8ec-4895-b8c9-90e8854d5581",
}
brain = pathlib.Path(r"C:\Users\marco\.gemini\antigravity\brain")
for name, cid in cids.items():
    tf = brain / cid / ".system_generated" / "logs" / "transcript.jsonl"
    if tf.exists():
        lines = tf.read_text(encoding="utf-8").splitlines()
        print(f"  {name:6s}: transcript_events={len(lines):3d}, transcript_kb={tf.stat().st_size/1024:.1f}")

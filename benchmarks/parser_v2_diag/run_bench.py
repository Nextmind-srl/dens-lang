#!/usr/bin/env python3
"""
Controlled local-LLM diagnostic benchmark: Dens --legacy (v0.9.0-rc.8 regex) vs parser-v2 (AST + Nim-style E001-E019).
Uses local Ollama (default: qwen2.5-coder:14b, temperature=0.0) with identical prompts and max 4 build cycles per task.
Exports raw_results.json and RESULTS.md including intermediate failure clustering.
"""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import time
import urllib.request

OLLAMA_URL = os.environ.get("OLLAMA_URL", "http://127.0.0.1:11434")
MODELS = [m.strip() for m in os.environ.get("BENCH_MODELS", "qwen2.5-coder:14b,qwen2.5-coder:7b").split(",") if m.strip()]
DENS_BIN = os.environ.get("DENS_BIN", os.path.join(tempfile.gettempdir(), "dens_v1.exe"))
MAX_ATTEMPTS = 4

TASKS = [
    {
        "id": "T1_FAIL_NON_ERR",
        "desc": "Fix FAIL and ! inside non-error function (must compile & pass TEST)",
        "src": """M main
T Item(id:i, name:s, qty:i)

F loadItem(name:s)->?Item {
  FAIL name == "" "EMPTY: name required"
  R Item{Id: 1, Name: name, Qty: 3}
}

F process(name:s)->i {
  it := loadItem(name)!
  FAIL it.Qty <= 0 "BAD: qty"
  R it.Qty
}

TEST process_ok {
  q, err := process("bolt")
  err == nil
  q == 3
}
""",
    },
    {
        "id": "T2_FIELD_TYPO_PIPE",
        "desc": "Fix struct field typos inside pipeline ?(.complted) and @(.titl)",
        "src": """M main
T Todo(id:i, title:s, completed:b)

F doneTitles(xs:[]Todo)->[]s {
  R xs | ?(.complted == true) | @(.titl)
}

TEST done_titles {
  xs := []Todo{{Id: 1, Title: "a", Completed: true}, {Id: 2, Title: "b", Completed: false}}
  out := doneTitles(xs)
  len(out) == 1
  out[0] == "a"
}
""",
    },
    {
        "id": "T3_DIRECT_FIELD_AND_TX",
        "desc": "Fix direct struct field typo and unknown DB var in TX",
        "src": """M main
T Order(id:i, customer_email:s, total_cents:i)

F summary(o:Order)->?s {
  TX in ghostDB {
    _ = o.Id
  }
  R o.CustmerEmail
}

TEST summary_ok {
  s, err := summary(Order{Id: 1, CustomerEmail: "a@b.com", TotalCents: 100})
  err == nil
  s == "a@b.com"
}
""",
    },
    {
        "id": "T4_ARITY_AND_FSM_TYPO",
        "desc": "Fix wrong local F arity and typo in FSM state literal",
        "src": """M main
FSM OrderStatus(CREATED->PAID|CANCELLED, PAID->SHIPPED)

F formatTag(prefix:s, code:i)->s {
  R prefix
}

F checkMove(cur:s)->b {
  _ = formatTag("ORD")
  R OrderStatus("PAID").CanTransition(OrderStatus("SHIPED")) == nil
}

TEST check_move_ok {
  checkMove("PAID") == true
}
""",
    },
    {
        "id": "T5_NESTED_COALESCE_PIPE_ARG",
        "desc": "Fix/compile nested ?? coalesce and pipeline inside fmt.Sprintf call",
        "src": """M main
I fmt
T Item(id:i, price:i, active:b)

F report(a:s, b:s, xs:[]Item)->?s {
  lbl := a ?? b ?? "default"
  msg := fmt.Sprintf("%s:%d", lbl, xs | ?(.activ == true) | @(.pric) | sum)
  R msg
}

TEST report_ok {
  xs := []Item{{Id: 1, Price: 10, Active: true}, {Id: 2, Price: 99, Active: false}}
  out, err := report("", "", xs)
  err == nil
  out == "default:10"
}
""",
    },
]


def call_ollama(model: str, prompt: str):
    body = json.dumps({
        "model": model,
        "prompt": prompt,
        "stream": False,
        "options": {"temperature": 0.0, "num_predict": 1024},
    }).encode("utf-8")
    req = urllib.request.Request(
        f"{OLLAMA_URL}/api/generate",
        data=body,
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    t0 = time.time()
    with urllib.request.urlopen(req, timeout=180) as resp:
        data = json.loads(resp.read().decode("utf-8"))
    dt = time.time() - t0
    txt = data.get("response", "").strip()
    m = re.search(r"```(?:dens|go)?\s*\n(.*?)```", txt, re.S)
    if m:
        txt = m.group(1).strip()
    return txt, int(data.get("eval_count", 0)), dt


def run_dens_test(src: str, legacy: bool):
    d = tempfile.mkdtemp(prefix="dens_diag_bench_")
    try:
        fp = os.path.join(d, "01_app.dens")
        with open(fp, "w", encoding="utf-8") as f:
            f.write(src)
        cmd = [DENS_BIN, "test", d]
        if legacy:
            cmd.append("--legacy")
        p = subprocess.run(cmd, capture_output=True, text=True, timeout=60)
        out = (p.stdout + "\n" + p.stderr).strip()
        return p.returncode == 0, out
    finally:
        shutil.rmtree(d, ignore_errors=True)


def classify_error(err_text: str, legacy: bool) -> str:
    if not legacy:
        codes = sorted(set(re.findall(r"error\[(E\d+)\]", err_text)))
        if codes:
            return ",".join(codes)
    if "undefined:" in err_text or "has no field or method" in err_text:
        return "GO_FIELD_OR_UNDEF"
    if "not enough arguments" in err_text or "too many arguments" in err_text:
        return "GO_ARITY"
    if "wrong number of return values" in err_text or "assignment mismatch" in err_text:
        return "GO_RETURN_MISMATCH"
    if "syntax error" in err_text or "expected" in err_text:
        return "GO_SYNTAX_TRANSPILER"
    if "FAIL" in err_text and "Test" in err_text:
        return "TEST_ASSERTION_FAIL"
    return "OTHER"


def run_one(model: str, task: dict, legacy: bool):
    src = task["src"]
    mode = "legacy" if legacy else "parser-v2"
    total_tokens = 0
    total_sec = 0.0
    error_clusters = []

    ok, err_out = run_dens_test(src, legacy)
    if ok:
        return {
            "task": task["id"], "mode": mode, "passed": True,
            "cycles": 0, "tokens": 0, "seconds": 0.0, "clusters": [],
        }

    for cycle in range(1, MAX_ATTEMPTS + 1):
        cluster = classify_error(err_out, legacy)
        error_clusters.append({"cycle": cycle, "cluster": cluster, "snippet": err_out[:400]})
        prompt = (
            "You are fixing a small Dens (.dens) file that failed `dens test`.\n"
            "Rules:\n"
            "- Dens types: s (string), i (int), b (bool). Error return: `->?T`.\n"
            "- Struct fields in Dens T(...) become PascalCase in Go expressions (`o.CustomerEmail`), "
            "and `.snake_case` inside pipelines (`?(.completed == true)`).\n"
            "- `TX { ... }` without `in db` works in-memory; `TX in db` requires a declared `db`.\n"
            "- Fix ALL compiler/test errors while keeping the TEST block assertions intact.\n"
            "- Output ONLY the complete fixed `.dens` file (no commentary).\n\n"
            f"CURRENT FILE:\n```dens\n{src}\n```\n\n"
            f"COMPILER OUTPUT:\n```\n{err_out[:1800]}\n```\n"
        )
        new_src, tok, dt = call_ollama(model, prompt)
        total_tokens += tok
        total_sec += dt
        src = new_src
        ok, err_out = run_dens_test(src, legacy)
        if ok:
            return {
                "task": task["id"], "mode": mode, "passed": True,
                "cycles": cycle, "tokens": total_tokens, "seconds": round(total_sec, 2),
                "clusters": error_clusters,
            }

    error_clusters.append({"cycle": MAX_ATTEMPTS + 1, "cluster": classify_error(err_out, legacy), "snippet": err_out[:400]})
    return {
        "task": task["id"], "mode": mode, "passed": False,
        "cycles": MAX_ATTEMPTS, "tokens": total_tokens, "seconds": round(total_sec, 2),
        "clusters": error_clusters,
    }


def main():
    out_dir = os.path.dirname(os.path.abspath(__file__))
    all_runs = {}
    for model in MODELS:
        results = []
        for t in TASKS:
            for legacy in (True, False):
                mode = "legacy (rc.8)" if legacy else "parser-v2"
                print(f"Running {t['id']} [{mode}] on {model}...", flush=True)
                r = run_one(model, t, legacy)
                r["model"] = model
                results.append(r)
                print(f"  -> passed={r['passed']} cycles={r['cycles']} tokens={r['tokens']} ({r['seconds']}s) clusters={[c['cluster'] for c in r['clusters']]}", flush=True)
        all_runs[model] = results

    raw_path = os.path.join(out_dir, "raw_results.json")
    with open(raw_path, "w", encoding="utf-8") as f:
        json.dump({"models": MODELS, "max_attempts": MAX_ATTEMPTS, "runs": all_runs}, f, indent=2)

    def agg(rows):
        n_pass = sum(1 for r in rows if r["passed"])
        avg_cyc = sum(r["cycles"] for r in rows) / len(rows)
        tot_tok = sum(r["tokens"] for r in rows)
        tot_sec = sum(r["seconds"] for r in rows)
        return n_pass, len(rows), avg_cyc, tot_tok, tot_sec

    md = [
        "# Local-LLM Diagnostic Benchmark: `--legacy` (rc.8) vs `parser-v2`",
        "",
        f"- **Models:** {', '.join(f'`{m}`' for m in MODELS)} (local Ollama, `temperature=0.0`, max {MAX_ATTEMPTS} repair cycles/task)",
        f"- **Tasks:** {len(TASKS)} controlled repair tasks (pre-committed before running)",
        "",
    ]

    for model in MODELS:
        results = all_runs[model]
        leg = [r for r in results if r["mode"] == "legacy"]
        v2 = [r for r in results if r["mode"] == "parser-v2"]
        lp, ln, lc, lt, ls = agg(leg)
        vp, vn, vc, vt, vs = agg(v2)
        clusters_leg, clusters_v2 = {}, {}
        for r in leg:
            for c in r["clusters"]:
                clusters_leg[c["cluster"]] = clusters_leg.get(c["cluster"], 0) + 1
        for r in v2:
            for c in r["clusters"]:
                clusters_v2[c["cluster"]] = clusters_v2.get(c["cluster"], 0) + 1

        md += [
            f"## Model: `{model}`",
            "",
            "| Mode | Pass | Avg Repair Cycles | Total Output Tokens | Total LLM Time |",
            "|---|---:|---:|---:|---:|",
            f"| `--legacy` (v0.9.0-rc.8 regex) | **{lp}/{ln}** | {lc:.2f} | {lt} | {ls:.1f}s |",
            f"| **`parser-v2` (AST + E001–E020)** | **{vp}/{vn}** | **{vc:.2f}** | **{vt}** | **{vs:.1f}s** |",
            "",
            "| Task | Legacy Pass | Legacy Cycles / Tokens | `parser-v2` Pass | `parser-v2` Cycles / Tokens |",
            "|---|---:|---:|---:|---:|",
        ]
        for t in TASKS:
            rl = next(r for r in leg if r["task"] == t["id"])
            rv = next(r for r in v2 if r["task"] == t["id"])
            md.append(
                f"| `{t['id']}` | {'PASS' if rl['passed'] else 'FAIL'} | {rl['cycles']} / {rl['tokens']} | "
                f"{'PASS' if rv['passed'] else 'FAIL'} | {rv['cycles']} / {rv['tokens']} |"
            )
        md += [
            "",
            f"- **`--legacy` failure clusters (`{model}`):** " + ", ".join(f"`{k}`: {v}" for k, v in sorted(clusters_leg.items())),
            f"- **`parser-v2` failure clusters (`{model}`):** " + ", ".join(f"`{k}`: {v}" for k, v in sorted(clusters_v2.items())),
            "",
        ]

    md += [
        "## Honest Limits",
        f"- Small controlled repair benchmark (`n=1` per task at `temp=0.0`, {len(TASKS)} tasks, local models: {', '.join(MODELS)}).",
        "- Measures compiler-feedback repair efficiency, not from-scratch architectural capability.",
    ]
    res_path = os.path.join(out_dir, "RESULTS.md")
    with open(res_path, "w", encoding="utf-8") as f:
        f.write("\n".join(md) + "\n")
    print(f"\nSaved {res_path} and {raw_path}")


if __name__ == "__main__":
    main()

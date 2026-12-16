#!/usr/bin/env python3
"""Runs hidden_tests.py (125 checks) against all 5 Go and 5 Dens samples,
captures SQLite schemas & emitted Go code, and computes metrics (a)-(g).
"""
import difflib, itertools, json, os, pathlib, re, sqlite3, subprocess, sys, time
import tiktoken

ROOT = pathlib.Path(r"C:\altro-sviluppo\dens-lang\benchmarks\consistency_orders")
SAMPLES = ROOT / "samples"
OUT = ROOT / "analysis_raw"
OUT.mkdir(exist_ok=True)
DENS_EXE = pathlib.Path(os.environ["TEMP"]) / "dens_exp.exe"

GO_SAMPLES = [f"go_{i}" for i in range(1, 6)]
DENS_SAMPLES = [f"dens_{i}" for i in range(1, 6)]
BUILD_CYCLES = {
    "go_1": 2, "go_2": 1, "go_3": 1, "go_4": 1, "go_5": 1,
    "dens_1": 3, "dens_2": 5, "dens_3": 3, "dens_4": 3, "dens_5": 4,
}

GO_KEYWORDS = {
    "break","default","func","interface","select","case","defer","go","map","struct",
    "chan","else","goto","package","switch","const","fallthrough","if","range","type",
    "continue","for","import","return","var","int","int64","string","bool","float64",
    "byte","any","error","nil","true","false","append","len","make","new","delete","cap",
}

TOK_RE = re.compile(r'"(?:\\.|[^"\\])*"|`[^`]*`|[A-Za-z_][A-Za-z0-9_]*|[0-9]+(?:\.[0-9]+)?|==|!=|<=|>=|:=|&&|\|\||[^\s]')

def go_tokens(src, normalize_ids=False):
    # strip // comments and //line directives for fair token comparison
    lines = [l for l in src.splitlines() if not l.lstrip().startswith("//")]
    toks = TOK_RE.findall("\n".join(lines))
    if not normalize_ids:
        return toks
    out = []
    for t in toks:
        if t[0].isalpha() or t[0] == "_":
            out.append(t if t in GO_KEYWORDS else "ID")
        else:
            out.append(t)
    return out

def run_hidden_on_sample(name, port):
    res_json = OUT / f"{name}_hidden.json"
    db = OUT / f"{name}.db"
    if not res_json.exists():
        sdir = SAMPLES / name
        exe = sdir / "server.exe"
        for p in OUT.glob(f"{name}.db*"):
            p.unlink(missing_ok=True)
        env = os.environ.copy()
        env["PORT"] = str(port)
        env["DB_PATH"] = str(db)
        proc = subprocess.Popen([str(exe)], cwd=str(sdir), env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        time.sleep(1.8)
        try:
            subprocess.run(
                [sys.executable, str(ROOT / "hidden_tests.py"), f"http://127.0.0.1:{port}", str(db), str(res_json)],
                capture_output=True, text=True, timeout=60
            )
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=3)
            except Exception:
                proc.kill()
    data = json.loads(res_json.read_text(encoding="utf-8"))
    # Capture SQLite schema (PRAGMA table_info)
    schema = {}
    if db.exists():
        con = sqlite3.connect(str(db))
        for tbl in ["customers", "products", "orders", "payments"]:
            cols = [r[1] for r in con.execute(f"PRAGMA table_info({tbl})").fetchall()]
            schema[tbl] = cols
        con.close()
    return data, schema

def main():
    enc = tiktoken.get_encoding("cl100k_base")
    summary = {"go": {}, "dens": {}}

    # 1. Run hidden tests & collect schemas + code + constructs
    for group, names, base_port in [("go", GO_SAMPLES, 19301), ("dens", DENS_SAMPLES, 19401)]:
        for idx, name in enumerate(names):
            print(f"Running hidden tests on {name} (port {base_port+idx})...", flush=True)
            data, schema = run_hidden_on_sample(name, base_port + idx)
            sdir = SAMPLES / name
            if group == "go":
                src_files = sorted(sdir.glob("*.go"))
                src_text = "\n".join(f.read_text(encoding="utf-8") for f in src_files)
                final_go = src_text
                constructs = "n/a"
            else:
                src_files = sorted(sdir.glob("*.dens"))
                src_text = "\n".join(f.read_text(encoding="utf-8") for f in src_files)
                em = subprocess.run([str(DENS_EXE), "emit", str(sdir)], capture_output=True, text=True)
                final_go = em.stdout
                (OUT / f"{name}_emitted.go.txt").write_text(final_go, encoding="utf-8")
                constructs = {
                    "STORE": len(re.findall(r"(?m)^STORE\s+", src_text)),
                    "FSM": len(re.findall(r"(?m)^FSM\s+", src_text)),
                    "T_validated": len(re.findall(r"(?m)^T\s+\w+\([^)]*\[[^\]]+\]", src_text)),
                    "TX": len(re.findall(r"\bTX\s+in\s+", src_text)),
                    "HTTP_auth": len(re.findall(r"(?m)^HTTP\s+.*\[auth=", src_text)),
                    "QUERY": len(re.findall(r"(?m)^QUERY\s+", src_text)),
                    "FAIL": len(re.findall(r"\bFAIL\s+", src_text)),
                }

            src_nb = sum(1 for l in src_text.splitlines() if l.strip())
            src_tok = len(enc.encode(src_text))
            go_nb = sum(1 for l in final_go.splitlines() if l.strip())
            summary[group][name] = {
                "passed": data["passed"],
                "total": data["total"],
                "failed_ids": [r["id"] for r in data["results"] if not r["pass"]],
                "failed_details": {r["id"]: r["detail"] for r in data["results"] if not r["pass"]},
                "results": {r["id"]: r["pass"] for r in data["results"]},
                "build_cycles": BUILD_CYCLES[name],
                "src_files": [f.name for f in src_files],
                "src_non_blank_lines": src_nb,
                "src_tokens": src_tok,
                "final_go_non_blank_lines": go_nb,
                "constructs": constructs,
                "sqlite_schema": schema,
                "final_go_text": final_go,
            }

    # 2. Pairwise final Go token similarity (raw & normalized identifiers)
    sim_report = {}
    for group, names in [("go", GO_SAMPLES), ("dens", DENS_SAMPLES)]:
        raw_pairs, norm_pairs = {}, {}
        raw_toks = {n: go_tokens(summary[group][n]["final_go_text"], False) for n in names}
        norm_toks = {n: go_tokens(summary[group][n]["final_go_text"], True) for n in names}
        for a, b in itertools.combinations(names, 2):
            r_sim = difflib.SequenceMatcher(None, raw_toks[a], raw_toks[b]).ratio()
            n_sim = difflib.SequenceMatcher(None, norm_toks[a], norm_toks[b]).ratio()
            raw_pairs[f"{a}-{b}"] = round(r_sim, 4)
            norm_pairs[f"{a}-{b}"] = round(n_sim, 4)
        rv, nv = list(raw_pairs.values()), list(norm_pairs.values())
        sim_report[group] = {
            "raw": {"mean": round(sum(rv)/len(rv), 4), "min": min(rv), "max": max(rv), "pairs": raw_pairs},
            "normalized": {"mean": round(sum(nv)/len(nv), 4), "min": min(nv), "max": max(nv), "pairs": norm_pairs},
        }

    # 3. Behavioral consistency per hidden test
    beh_report = {}
    for group, names in [("go", GO_SAMPLES), ("dens", DENS_SAMPLES)]:
        all_tids = list(summary[group][names[0]]["results"].keys())
        unanimous_pass = 0
        unanimous_fail = 0
        divergent = {}
        for tid in all_tids:
            votes = {n: summary[group][n]["results"][tid] for n in names}
            p_cnt = sum(1 for v in votes.values() if v)
            if p_cnt == len(names):
                unanimous_pass += 1
            elif p_cnt == 0:
                unanimous_fail += 1
            else:
                divergent[tid] = {
                    "pass_count": p_cnt,
                    "failing_samples": [n for n, v in votes.items() if not v],
                    "details": {n: summary[group][n]["failed_details"].get(tid, "") for n, v in votes.items() if not v},
                }
        beh_report[group] = {
            "unanimous_pass": unanimous_pass,
            "unanimous_fail": unanimous_fail,
            "unanimous_total": unanimous_pass + unanimous_fail,
            "divergent_count": len(divergent),
            "divergent": divergent,
        }

    # 4. Schema consistency (SQLite table columns)
    schema_report = {}
    for group, names in [("go", GO_SAMPLES), ("dens", DENS_SAMPLES)]:
        tbl_rep = {}
        for tbl in ["customers", "products", "orders", "payments"]:
            per_sample = {n: summary[group][n]["sqlite_schema"].get(tbl, []) for n in names}
            sets = [set(v) for v in per_sample.values()]
            common = sorted(set.intersection(*sets)) if sets else []
            union = sorted(set.union(*sets)) if sets else []
            exact_match = len({tuple(sorted(v)) for v in per_sample.values()}) == 1
            tbl_rep[tbl] = {
                "exact_same_columns_all_5": exact_match,
                "common_columns": common,
                "union_columns": union,
                "per_sample": per_sample,
            }
        schema_report[group] = tbl_rep

    # Strip large final_go_text before saving JSON
    for g in ["go", "dens"]:
        for n in summary[g]:
            del summary[g][n]["final_go_text"]

    full = {
        "samples": summary,
        "code_similarity": sim_report,
        "behavioral_consistency": beh_report,
        "schema_consistency": schema_report,
    }
    (OUT / "metrics.json").write_text(json.dumps(full, indent=2), encoding="utf-8")

    # Print crisp console summary
    print("\n=== SUMMARY ===")
    for g in ["go", "dens"]:
        scores = [summary[g][n]["passed"] for n in summary[g]]
        cycles = [summary[g][n]["build_cycles"] for n in summary[g]]
        src_l = [summary[g][n]["src_non_blank_lines"] for n in summary[g]]
        src_t = [summary[g][n]["src_tokens"] for n in summary[g]]
        go_l = [summary[g][n]["final_go_non_blank_lines"] for n in summary[g]]
        print(f"\n[{g.upper()}]")
        print(f"  Hidden tests (x/125): {scores} (mean {sum(scores)/5:.1f}, 125/125={sum(1 for s in scores if s==125)}/5)")
        print(f"  Build cycles:         {cycles} (mean {sum(cycles)/5:.2f})")
        print(f"  Src non-blank lines:  {src_l} (mean {sum(src_l)/5:.1f})")
        print(f"  Src tokens (cl100k):  {src_t} (mean {sum(src_t)/5:.1f})")
        print(f"  Final Go lines:       {go_l} (mean {sum(go_l)/5:.1f})")
        print(f"  Final Go sim RAW:     mean={sim_report[g]['raw']['mean']:.4f} min={sim_report[g]['raw']['min']:.4f} max={sim_report[g]['raw']['max']:.4f}")
        print(f"  Final Go sim NORM:    mean={sim_report[g]['normalized']['mean']:.4f} min={sim_report[g]['normalized']['min']:.4f} max={sim_report[g]['normalized']['max']:.4f}")
        print(f"  Behavior unanimous:   {beh_report[g]['unanimous_total']}/125 (pass={beh_report[g]['unanimous_pass']}, fail={beh_report[g]['unanimous_fail']}, divergent={beh_report[g]['divergent_count']})")
        print(f"  SQLite exact schemas: " + ", ".join(f"{t}={schema_report[g][t]['exact_same_columns_all_5']}" for t in ["customers","products","orders","payments"]))
        if g == "dens":
            for n in DENS_SAMPLES:
                print(f"  Constructs {n}: {summary[g][n]['constructs']}")

if __name__ == "__main__":
    main()

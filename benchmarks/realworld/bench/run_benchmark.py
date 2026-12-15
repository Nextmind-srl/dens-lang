#!/usr/bin/env python3
"""RealWorld (Conduit) benchmark: Dens vs Go (stdlib) vs Python/FastAPI.

Measures, for implementations that all pass the official RealWorld API suite:
  1. code size: files, non-empty lines, characters, real tokens (tiktoken cl100k_base);
  2. AI context: tokens needed to edit `createArticle` (same rule for every language:
     the function plus the transitive closure of top-level declarations it references);
  3. HTTP load: RPS and latency p50/p95/p99, peak RSS (VmHWM) and cold start, same load for all.

Writes REALWORLD_BENCHMARK_REPORT.md (and bench_results.json) next to this script.

Usage (from the repo root):
  python benchmarks/realworld/bench/run_benchmark.py --dens bin/dens --manual docs/DENS_AI_MANUAL.md \
      [--fastapi-ref path/to/fastapi-realworld-example-app] [--requests 10000] [--concurrency 50] [--reps 3]
Needs: go, python3 with fastapi + uvicorn + tiktoken.
"""
from __future__ import annotations

import argparse
import json
import os
import shutil
import signal
import statistics
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]                        # repo root
DENS_DIR = ROOT / "examples" / "realworld"    # the Dens sources
DEMO = ROOT / "benchmarks"                    # realworld_go / realworld_fastapi live here
GO_DIR = DEMO / "realworld_go"
PY_DIR = DEMO / "realworld_fastapi"


# ----------------------------------------------------------------------------- 1. code & tokens
class _NodeCl100k:
    """Fallback when tiktoken cannot download its data: gpt-tokenizer (npm) bundles the same cl100k_base table."""
    def encode(self, text: str) -> list:
        n = int(subprocess.run(["node", str(HERE / "count_tokens.mjs")], input=text, capture_output=True,
                               text=True, check=True).stdout.strip())
        return [0] * n


_ENC = None


def enc():
    global _ENC
    if _ENC is None:
        try:
            import tiktoken
            _ENC = tiktoken.get_encoding("cl100k_base")
        except Exception:
            _ENC = _NodeCl100k()
    return _ENC


def code_stats(files: list[Path]) -> dict:
    e = enc()
    text = "\n".join(f.read_text(encoding="utf-8") for f in files)
    return {"files": len(files), "lines": sum(1 for l in text.splitlines() if l.strip()),
            "chars": len(text), "tokens": len(e.encode(text))}


def implementations(ref: Path | None) -> dict[str, list[Path]]:
    impl = {
        "Dens": sorted(p for p in DENS_DIR.glob("*.dens") if "test" not in p.name),
        "Go (stdlib)": [GO_DIR / "main.go"],
        "FastAPI (same design)": [PY_DIR / "main.py"],
    }
    if ref and ref.exists():
        impl["FastAPI reference (nsidnev, Postgres)"] = sorted(
            p for p in list((ref / "app").rglob("*.py")) + list((ref / "app").rglob("*.sql"))
            if "migrations" not in p.parts)
    return impl


# ----------------------------------------------------------------------------- 2. AI context
def context_tokens(dens: str) -> dict:
    e = enc()
    out = {}
    d = subprocess.run([dens, "context", str(DENS_DIR), "createArticle"], capture_output=True, text=True, check=True).stdout
    out["Dens"] = {"tokens": len(e.encode(d)), "how": "dens context examples/realworld createArticle"}
    g = subprocess.run(["go", "run", str(HERE / "ctxgo.go"), str(GO_DIR), "createArticle"],
                       capture_output=True, text=True, check=True).stdout
    out["Go (stdlib)"] = {"tokens": len(e.encode(g)), "how": "ctxgo.go (go/ast transitive closure)"}
    p = subprocess.run([sys.executable, str(HERE / "ctxpy.py"), str(PY_DIR / "main.py"), "create_article"],
                       capture_output=True, text=True, check=True).stdout
    out["FastAPI (same design)"] = {"tokens": len(e.encode(p)), "how": "ctxpy.py (ast transitive closure)"}
    return out


# ----------------------------------------------------------------------------- 3. load test
def http(method: str, url: str, body: dict | None = None, tok: str = "") -> tuple[int, dict]:
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method, headers={"Content-Type": "application/json"})
    if tok:
        req.add_header("Authorization", "Token " + tok)
    try:
        with urllib.request.urlopen(req, timeout=10) as r:
            raw = r.read()
            return r.status, (json.loads(raw) if raw else {})
    except urllib.error.HTTPError as e:
        return e.code, {}


def peak_rss_mb(pid: int) -> float:
    if os.name == "nt":  # Windows: peak working set via psutil if installed
        try:
            import psutil
            return psutil.Process(pid).memory_info().peak_wset / 2**20
        except Exception:
            return float("nan")
    try:
        for line in Path(f"/proc/{pid}/status").read_text().splitlines():
            if line.startswith("VmHWM:"):
                return int(line.split()[1]) / 1024
    except OSError:
        pass
    return float("nan")


def build_servers(dens: str, work: Path) -> dict[str, list[str]]:
    subprocess.run([dens, "build", str(DENS_DIR)], check=True, cwd=work, capture_output=True)
    exe = ".exe" if os.name == "nt" else ""
    dens_bin = work / ".dens_build" / DENS_DIR.name / (DENS_DIR.name + exe)
    go_bin = work / ("conduit-go" + exe)
    subprocess.run(["go", "build", "-o", str(go_bin), "."], check=True, cwd=GO_DIR)
    return {
        "Dens": [str(dens_bin)],
        "Go (stdlib)": [str(go_bin)],
        "FastAPI (same design)": [sys.executable, "-m", "uvicorn", "main:app", "--port", "{port}",
                                  "--log-level", "warning", "--app-dir", str(PY_DIR)],
    }


def run_load(loadgen: Path, url: str, n: int, c: int, method="GET", body="", tok="") -> dict:
    cmd = [str(loadgen), "-url", url, "-method", method, "-n", str(n), "-c", str(c)]
    if body:
        cmd += ["-body", body]
    if tok:
        cmd += ["-auth", "Token " + tok]
    return json.loads(subprocess.run(cmd, capture_output=True, text=True, check=True).stdout)


def bench_server(name: str, cmd: list[str], port: int, loadgen: Path, n: int, c: int, reps: int) -> dict:
    base = f"http://127.0.0.1:{port}/api"
    env = dict(os.environ, PORT=str(port), JWT_SECRET="bench-secret")
    t0 = time.perf_counter()
    proc = subprocess.Popen([a.replace("{port}", str(port)) for a in cmd], env=env,
                            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        while True:
            try:
                if http("GET", base + "/tags")[0] == 200:
                    break
            except OSError:
                pass
            if time.perf_counter() - t0 > 30:
                raise RuntimeError(f"{name} did not start")
            time.sleep(0.005)
        cold_ms = (time.perf_counter() - t0) * 1000
        # same seed data for every server: 1 user, 100 articles with tags
        _, u = http("POST", base + "/users", {"user": {"username": "bench", "email": "bench@x.io", "password": "password123"}})
        tok = u["user"]["token"]
        for i in range(100):
            http("POST", base + "/articles", {"article": {"title": f"Seed {i}", "description": "d", "body": "b" * 200,
                                                          "tagList": [f"t{i % 10}", "bench"]}}, tok)
        post_body = json.dumps({"article": {"title": "Load %d", "description": "d", "body": "b" * 200, "tagList": ["load"]}})
        scenarios = {
            "GET /api/articles": dict(),
            "GET /api/tags": dict(),
            "POST /api/articles": dict(method="POST", body=post_body, tok=tok),
        }
        urls = {"GET /api/articles": base + "/articles", "GET /api/tags": base + "/tags", "POST /api/articles": base + "/articles"}
        res = {"cold_start_ms": round(cold_ms, 1), "scenarios": {}}
        for sc, kw in scenarios.items():
            run_load(loadgen, urls[sc], max(n // 10, 100), c, **kw)          # warm-up, discarded
            runs = [run_load(loadgen, urls[sc], n, c, **kw) for _ in range(reps)]
            med = lambda k: round(statistics.median(r[k] for r in runs), 2)
            res["scenarios"][sc] = {"rps": med("rps"), "p50_ms": med("p50_ms"), "p95_ms": med("p95_ms"),
                                    "p99_ms": med("p99_ms"), "errors": sum(r["errors"] for r in runs)}
        res["peak_rss_mb"] = round(peak_rss_mb(proc.pid), 1)
        return res
    finally:
        proc.send_signal(signal.SIGTERM)
        try:
            proc.wait(5)
        except subprocess.TimeoutExpired:
            proc.kill()


# ----------------------------------------------------------------------------- report
def fmt_table(head: list[str], rows: list[list]) -> str:
    out = ["| " + " | ".join(head) + " |", "|" + "|".join("---" for _ in head) + "|"]
    out += ["| " + " | ".join(str(x) for x in r) + " |" for r in rows]
    return "\n".join(out)


def write_report(r: dict, args) -> str:
    code, ctx, load = r["code"], r["context"], r["load"]
    go_tok = code["Go (stdlib)"]["tokens"]
    rows = [[k, v["files"], v["lines"], v["chars"], v["tokens"], f"{100 * v['tokens'] / go_tok:.0f}%"] for k, v in code.items()]
    md = [f"# RealWorld (Conduit) — Dens vs Go vs FastAPI\n",
          f"Generated {time.strftime('%Y-%m-%d %H:%M')} · machine: {os.cpu_count()} CPU · "
          f"load: {args.requests} requests × {args.concurrency} concurrent, {args.reps} reps (median), 1 warm-up discarded.\n",
          "All three implementations pass the official RealWorld API suite (Bruno collection generated from the Hurl source of truth, "
          "`gothinkster/realworld` specs/api): **157/157 requests, 157/157 assertions** each (see API_SUITE_RESULT.md).\n",
          "## 1. Code size (application code only, no tests)\n",
          fmt_table(["Implementation", "Files", "Lines", "Chars", "Tokens (cl100k)", "vs Go"], rows),
          f"\nDens manual a model needs in context to write Dens: **{r['manual_tokens']} tokens** "
          f"(docs/DENS_AI_MANUAL.md); the Go/Python models need none.\n",
          "## 2. AI context to edit `createArticle`\n",
          "Rule (same for all): the function plus the transitive closure of the top-level declarations it references.\n",
          fmt_table(["Implementation", "Tokens", "How"], [[k, v["tokens"], v["how"]] for k, v in ctx.items()]),
          "\n## 3. HTTP load (in-memory state, single process)\n"]
    for sc in ["GET /api/articles", "GET /api/tags", "POST /api/articles"]:
        md.append(f"### {sc}\n")
        md.append(fmt_table(["Implementation", "RPS", "p50 ms", "p95 ms", "p99 ms", "errors"],
                            [[k, v["scenarios"][sc]["rps"], v["scenarios"][sc]["p50_ms"], v["scenarios"][sc]["p95_ms"],
                              v["scenarios"][sc]["p99_ms"], v["scenarios"][sc]["errors"]] for k, v in load.items()]) + "\n")
    md.append(fmt_table(["Implementation", "Cold start ms", "Peak RSS MB"],
                        [[k, v["cold_start_ms"], v["peak_rss_mb"]] for k, v in load.items()]))
    md.append("\n## Notes\n")
    md.append("- Dens compiles to Go, so Dens and Go runtime numbers are expected to be close: the runtime comparison "
              "says nothing about Dens itself, only about Go vs Python. The Dens-specific result is size and context.\n"
              "- State is in memory for all three (no SQLite Go driver was reachable in the build sandbox, see GAPS.md). "
              "FastAPI runs one uvicorn worker (in-memory state cannot be shared between workers); Go/Dens use all cores.\n"
              "- The load generator runs on the same machine as the server and competes for the same CPUs.\n"
              "- The FastAPI reference repo (nsidnev) is counted for size only: it targets Postgres and the 2021 API, "
              "so it is not load-tested here.\n")
    return "\n".join(md)


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--dens", default="dens")
    ap.add_argument("--manual", default=str(DEMO.parent / "docs" / "DENS_AI_MANUAL.md"))
    ap.add_argument("--fastapi-ref", default="")
    ap.add_argument("--requests", type=int, default=10000)
    ap.add_argument("--concurrency", type=int, default=50)
    ap.add_argument("--reps", type=int, default=3)
    ap.add_argument("--skip-load", action="store_true")
    args = ap.parse_args()
    dens = shutil.which(args.dens) or str(Path(args.dens).resolve())

    r = {"code": {k: code_stats(v) for k, v in implementations(Path(args.fastapi_ref) if args.fastapi_ref else None).items()}}
    r["manual_tokens"] = len(enc().encode(Path(args.manual).read_text(encoding="utf-8"))) if Path(args.manual).exists() else "n/a"
    r["context"] = context_tokens(dens)
    r["load"] = {}
    if not args.skip_load:
        work = Path(tempfile.mkdtemp(prefix="rwbench_"))
        loadgen = work / ("loadgen" + (".exe" if os.name == "nt" else ""))
        subprocess.run(["go", "build", "-o", str(loadgen), str(HERE / "loadgen.go")], check=True)
        servers = build_servers(dens, work)
        for i, (name, cmd) in enumerate(servers.items()):
            print(f"load test: {name} ...", flush=True)
            r["load"][name] = bench_server(name, cmd, 18080 + i, loadgen, args.requests, args.concurrency, args.reps)
    (HERE / "bench_results.json").write_text(json.dumps(r, indent=1), encoding="utf-8")
    (HERE / "REALWORLD_BENCHMARK_REPORT.md").write_text(write_report(r, args), encoding="utf-8")
    print(json.dumps(r, indent=1))


if __name__ == "__main__":
    main()

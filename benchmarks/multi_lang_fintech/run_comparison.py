import json
import os
import re
import shutil
import subprocess
import time
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import numpy as np

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
MULTI = os.path.join(ROOT, "benchmarks", "multi_lang_fintech")
ASSETS = os.path.join(ROOT, "docs", "assets")

def count_metrics(paths):
    lines, chars = 0, 0
    for p in paths:
        txt = open(p, encoding="utf-8").read()
        chars += len(txt)
        lines += sum(1 for ln in txt.splitlines() if ln.strip())
    return lines, chars, round(chars / 4)

# 1. Measure Source Size & Tokens (Code + Tests ONLY, excluding bench runners!)
dens_src = os.path.join(ROOT, "benchmarks", "04_enterprise_fintech_clearing.dens")
go_gen_dir = os.path.join(ROOT, ".dens_build", "04_enterprise_fintech_clearing")
go_src_files = [
    os.path.join(go_gen_dir, "04_enterprise_fintech_clearing.go"),
    os.path.join(go_gen_dir, "04_enterprise_fintech_clearing_test.go"),
]
py_src = os.path.join(MULTI, "python", "clearing_engine.py")
java_src = os.path.join(MULTI, "java", "ClearingEngine.java")

# Copy Go reference into multi_lang_fintech/go/ so it's inspectable right alongside Java & Python
shutil.copy2(go_src_files[0], os.path.join(MULTI, "go", "clearing.go"))
shutil.copy2(go_src_files[1], os.path.join(MULTI, "go", "clearing_test.go"))

m_dens = count_metrics([dens_src])
m_go   = count_metrics(go_src_files)
m_py   = count_metrics([py_src])
m_java = count_metrics([java_src])

# 2. Build Dens -> Native Go benchmark binary (exporting the 3 functions via thin wrapper in pkg)
pkg_dir = os.path.join(MULTI, "dens", "pkg")
os.makedirs(pkg_dir, exist_ok=True)
shutil.copy2(go_src_files[0], os.path.join(pkg_dir, "clearing.go"))
shutil.copy2(go_src_files[1], os.path.join(pkg_dir, "clearing_test.go"))
open(os.path.join(pkg_dir, "export.go"), "w", encoding="utf-8").write(
"""package clearing
func EvaluatePayment(tx PaymentTx) (FraudResult, error) { return evaluatePayment(tx) }
func BuildReconciliation(req ReconcileReq) (ReconcileReport, error) { return buildReconciliation(req) }
func ClearPaymentsParallel(txs []PaymentTx) ([]string, error) { return clearPaymentsParallel(txs) }
"""
)
open(os.path.join(MULTI, "dens", "go.mod"), "w", encoding="utf-8").write("module dens_bench_clearing\n\ngo 1.27\n")

# Compile Go test binary & stress binary
t_go_build0 = time.perf_counter()
subprocess.check_call(["go", "test", "-c", "-o", "clearing_tests.exe", "./pkg"], cwd=os.path.join(MULTI, "dens"))
subprocess.check_call(["go", "build", "-ldflags=-s -w", "-o", "bench_go.exe", "bench_main.go"], cwd=os.path.join(MULTI, "dens"))
go_compile_ms = round((time.perf_counter() - t_go_build0) * 1000, 1)

# Run Go native test binary (true runtime test time without go toolchain overhead)
t_gt0 = time.perf_counter()
out_gt = subprocess.check_output([os.path.join(MULTI, "dens", "clearing_tests.exe")], text=True)
go_test_ms = round((time.perf_counter() - t_gt0) * 1000, 2)
assert "PASS" in out_gt

# Run Go native stress binary
go_stress = json.loads(subprocess.check_output([os.path.join(MULTI, "dens", "bench_go.exe")], text=True))
go_stress["test_ms"] = go_test_ms
go_stress["compile_ms"] = go_compile_ms

# 3. Compile & Run Java 25 LTS
java_dir = os.path.join(MULTI, "java")
t_jc0 = time.perf_counter()
subprocess.check_call(["javac", "ClearingEngine.java", "BenchRunner.java"], cwd=java_dir)
java_compile_ms = round((time.perf_counter() - t_jc0) * 1000, 1)

t_jt0 = time.perf_counter()
out_jt = subprocess.check_output(["java", "ClearingEngine"], cwd=java_dir, text=True)
java_cold_test_ms = round((time.perf_counter() - t_jt0) * 1000, 2)
assert "JAVA TESTS PASS" in out_jt

java_stress = json.loads(subprocess.check_output(["java", "BenchRunner"], cwd=java_dir, text=True))
java_stress["cold_test_ms"] = java_cold_test_ms
java_stress["compile_ms"] = java_compile_ms

# 4. Run Python 3.13
py_dir = os.path.join(MULTI, "python")
t_pt0 = time.perf_counter()
out_pt = subprocess.check_output(["python", "clearing_engine.py"], cwd=py_dir, text=True)
py_cold_test_ms = round((time.perf_counter() - t_pt0) * 1000, 2)
assert "PYTHON TESTS PASS" in out_pt

py_stress = json.loads(subprocess.check_output(["python", "bench_runner.py"], cwd=py_dir, text=True))
py_stress["cold_test_ms"] = py_cold_test_ms
py_stress["compile_ms"] = 0.0

summary = {
    "metrics": {
        "Dens":   {"lines": m_dens[0], "chars": m_dens[1], "tokens": m_dens[2]},
        "Go":     {"lines": m_go[0],   "chars": m_go[1],   "tokens": m_go[2]},
        "Python": {"lines": m_py[0],   "chars": m_py[1],   "tokens": m_py[2]},
        "Java":   {"lines": m_java[0], "chars": m_java[1], "tokens": m_java[2]},
    },
    "perf": {
        "Dens/Go": go_stress,
        "Java":    java_stress,
        "Python":  py_stress,
    }
}
print(json.dumps(summary, indent=2))

# 5. Generate High-Res 2-Panel Comparison Chart
NAVY, CYAN, EMERALD, AMBER, PURPLE = "#0F294A", "#0284C7", "#059669", "#D97706", "#7C3AED"
fig, (ax1, ax2) = plt.subplots(1, 2, figsize=(10.2, 4.4), dpi=220)

langs_tok = ["Dens\n(.dens)", "Python 3.13\n(.py)", "Java 25\n(.java)", "Go 1.27\n(.go+_test)"]
tok_vals = [m_dens[2], m_py[2], m_java[2], m_go[2]]
cols1 = [EMERALD, AMBER, PURPLE, "#64748B"]
b1 = ax1.bar(langs_tok, tok_vals, width=0.52, color=cols1)
ax1.set_ylabel("Token stimati (chars / 4)", fontsize=10, fontweight="bold", color=NAVY)
ax1.set_title("Peso & Token AI (Identico Motore FinTech)", fontsize=11.5, fontweight="bold", color=NAVY, pad=12)
ax1.set_ylim(0, max(tok_vals) * 1.22)
ax1.grid(axis="y", linestyle="--", alpha=0.35)
ax1.spines["top"].set_visible(False)
ax1.spines["right"].set_visible(False)
for rect, v in zip(b1, tok_vals):
    diff = "" if v == m_dens[2] else f"\n(+{round((v/m_dens[2]-1)*100)}%)"
    ax1.text(rect.get_x() + rect.get_width()/2, v + 120, f"{v:,}{diff}", ha="center", va="bottom", fontsize=8.8, fontweight="bold", color=NAVY)

langs_perf = ["Dens → Go\n(Nativo)", "Java 25\n(JVM JIT)", "Python 3.13\n(CPython)"]
perf_vals = [go_stress["total_stress_ms"], java_stress["total_stress_ms"], py_stress["total_stress_ms"]]
cols2 = [EMERALD, PURPLE, AMBER]
b2 = ax2.bar(langs_perf, perf_vals, width=0.48, color=cols2)
ax2.set_ylabel("Tempo Stress Totale (ms — più basso = meglio)", fontsize=9.5, fontweight="bold", color=NAVY)
ax2.set_title("Prestazioni Reali (50k Eval + 70k Reconcile + 4k Par)", fontsize=11, fontweight="bold", color=NAVY, pad=12)
ax2.set_ylim(0, max(perf_vals) * 1.24)
ax2.grid(axis="y", linestyle="--", alpha=0.35)
ax2.spines["top"].set_visible(False)
ax2.spines["right"].set_visible(False)
for rect, v in zip(b2, perf_vals):
    ratio = v / max(0.01, go_stress["total_stress_ms"])
    lbl = f"{v:.1f} ms" if ratio <= 1.05 else f"{v:.1f} ms\n({ratio:.1f}x più lento)"
    ax2.text(rect.get_x() + rect.get_width()/2, v + max(perf_vals)*0.025, lbl, ha="center", va="bottom", fontsize=8.8, fontweight="bold", color=NAVY)

plt.tight_layout()
chart_path = os.path.join(ASSETS, "dens_vs_go_java_python.png")
plt.savefig(chart_path, dpi=220)
plt.close()

# 6. Write Markdown Comparison Report
def pct_vs_dens(val):
    return f"-{(1.0 - m_dens[2]/val)*100:.1f}%"

md = f"""# Confronto Reale: Dens vs Go vs Java 25 vs Python 3.13
## Caso d'uso: Motore Enterprise FinTech Clearing, Antifrode, FX Cache & Riconciliazione

Tutti e 4 i programmi implementano la **stessa identica logica** (3 FSM, 10 modelli con `Validate()`, cache TTL 5m thread-safe, scoring antifrode, riconciliazione, worker pool 8 thread con retry/timeout, batching audit, 4 endpoint HTTP, 5 suite di test) e hanno superato il **100% dei test**.

### 1. Confronto Codice & Consumo Token AI

| Linguaggio | File | Righe | Caratteri | Token stimati | Risparmio Dens |
|---|---|---:|---:|---:|---:|
| **Dens (`.dens`)** | `04_enterprise_fintech_clearing.dens` | **{m_dens[0]}** | **{m_dens[1]:,}** | **{m_dens[2]:,}** | **Baseline** |
| **Python 3.13** | `clearing_engine.py` | {m_py[0]} | {m_py[1]:,} | {m_py[2]:,} | **{pct_vs_dens(m_py[2])}** |
| **Java 25 LTS** | `ClearingEngine.java` | {m_java[0]} | {m_java[1]:,} | {m_java[2]:,} | **{pct_vs_dens(m_java[2])}** |
| **Go 1.27 (nativo)** | `clearing.go` + `clearing_test.go` | {m_go[0]} | {m_go[1]:,} | {m_go[2]:,} | **{pct_vs_dens(m_go[2])}** |

### 2. Confronto Prestazioni Reali (Test Suite + Stress Benchmark)

Carico di stress identico su tutti e 4:
1. **50.000** valutazioni antifrode complete (`evaluatePayment` con validazione + FX cache + scoring + fee)
2. **Riconciliazione** su **50.000 transazioni + 20.000 fatture** (70.000 record)
3. **4.000** operazioni di clearing in parallelo su **8 worker concorrenti** con retry/timeout

| Linguaggio / Runtime | Test Suite (ms) | 50k Antifrode (ms) | 70k Riconciliazione (ms) | 4k Parallelo 8W (ms) | **Totale Stress (ms)** | Velocità vs Dens/Go |
|---|---:|---:|---:|---:|---:|---:|
| **Dens → Go 1.27 Nativo** | **{go_stress['test_ms']:.2f}** | **{go_stress['eval50k_ms']:.2f}** | **{go_stress['reconcile70k_ms']:.2f}** | **{go_stress['parallel4k_ms']:.2f}** | **{go_stress['total_stress_ms']:.2f} ms** | **1,0× (Nativo)** |
| **Java 25 LTS (JVM)** | {java_stress['test_ms']:.2f} *(cold: {java_stress['cold_test_ms']:.0f})* | {java_stress['eval50k_ms']:.2f} | {java_stress['reconcile70k_ms']:.2f} | {java_stress['parallel4k_ms']:.2f} | **{java_stress['total_stress_ms']:.2f} ms** | **{java_stress['total_stress_ms']/max(0.01,go_stress['total_stress_ms']):.2f}×** |
| **Python 3.13 (CPython)** | {py_stress['test_ms']:.2f} *(cold: {py_stress['cold_test_ms']:.0f})* | {py_stress['eval50k_ms']:.2f} | {py_stress['reconcile70k_ms']:.2f} | {py_stress['parallel4k_ms']:.2f} | **{py_stress['total_stress_ms']:.2f} ms** | **{py_stress['total_stress_ms']/max(0.01,go_stress['total_stress_ms']):.1f}× più lento** |

![Confronto Dens vs Go vs Java vs Python](../../docs/assets/dens_vs_go_java_python.png)
"""
rep_path = os.path.join(MULTI, "CONFRONTO_MULTI_LINGUAGGIO.md")
open(rep_path, "w", encoding="utf-8").write(md)
print("WROTE REPORT & CHART:", rep_path, chart_path)

import json, time
from clearing_engine import (
    PaymentState, InvoiceState, PaymentTx, Invoice, ReconcileReq,
    run_all_tests, evaluate_payment, build_reconciliation, clear_payments_parallel
)

t0 = time.perf_counter()
run_all_tests()
test_ms = (time.perf_counter() - t0) * 1000.0

# Stress 1: 50,000 fraud evaluations
sample_tx = PaymentTx("TX-STRESS", "MRC-01", "USD", 18500.0, "DE", 2, 15, PaymentState.PENDING_KYC)
t1 = time.perf_counter()
acc = 0.0
for _ in range(50000):
    r = evaluate_payment(sample_tx)
    acc += r.feeEur
eval_ms = (time.perf_counter() - t1) * 1000.0

# Stress 2: Reconciliation over 50,000 txs + 20,000 invoices
big_txs = [PaymentTx(f"TX-{i:06d}", "MRC-01", "EUR" if i % 2 == 0 else "USD", 1000.0 + (i % 40000), "IT", 3, 12, PaymentState.SETTLED if i % 3 != 0 else PaymentState.CANCELLED) for i in range(50000)]
big_invs = [Invoice(f"INV-{i:06d}", "MRC-01", 5000.0, 1000.0, 20, InvoiceState.OVERDUE if i % 2 == 0 else InvoiceState.DISPUTED) for i in range(20000)]
t2 = time.perf_counter()
rep = build_reconciliation(ReconcileReq("MRC-01", big_txs, big_invs))
rec_ms = (time.perf_counter() - t2) * 1000.0

# Stress 3: 4,000 parallel clearing tasks across 8 workers
par_txs = big_txs[:4000]
t3 = time.perf_counter()
pres = clear_payments_parallel(par_txs)
par_ms = (time.perf_counter() - t3) * 1000.0

print(json.dumps({
    "lang": "Python 3.13",
    "test_ms": round(test_ms, 2),
    "eval50k_ms": round(eval_ms, 2),
    "reconcile70k_ms": round(rec_ms, 2),
    "parallel4k_ms": round(par_ms, 2),
    "total_stress_ms": round(eval_ms + rec_ms + par_ms, 2),
    "check": len(pres) + rep.settledCount + int(acc > 0)
}))

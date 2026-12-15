import time
import solution

txs = [
    {"id": "1", "currency": "EUR", "amount": 100.0, "status": "SETTLED"},
    {"id": "2", "currency": "USD", "amount": 200.0, "status": "SETTLED"},
    {"id": "3", "currency": "EUR", "amount": 500.0, "status": "PENDING"},
    {"id": "4", "currency": "GBP", "amount": 300.0, "status": "SETTLED"},
    {"id": "5", "currency": "EUR", "amount": -50.0, "status": "SETTLED"},
    {"id": "6", "currency": "USD", "amount": 0.0, "status": "SETTLED"},
    {"id": "7", "currency": "EUR", "amount": 33.33, "status": "SETTLED"},
]
tot, cnt = solution.summarize_ledger(txs)
assert cnt == 3 and abs(tot - 327.33) < 0.01, f"got {(tot, cnt)}"
assert solution.summarize_ledger([]) == (0.0, 0)

big = []
for i in range(5000):
    if i % 3 == 0:
        big.append({"id": "e", "currency": "EUR", "amount": 100.0, "status": "SETTLED"})
    elif i % 3 == 1:
        big.append({"id": "u", "currency": "USD", "amount": 50.0, "status": "SETTLED"})
    else:
        big.append({"id": "x", "currency": "EUR", "amount": 999.0, "status": "FAILED"})

t0 = time.perf_counter()
acc = 0.0
for _ in range(200):
    s, c = solution.summarize_ledger(big)
    acc += s + c
ms = (time.perf_counter() - t0) * 1000.0
assert acc > 0
print(f"RUNTIME_MS={ms:.3f}")

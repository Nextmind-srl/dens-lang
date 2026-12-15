import time
import solution

def approx_eq(a, b):
    return abs(a - b) < 0.001

cases = [
    (0.0, "GOLD", False, 0.0),
    (100.0, "GOLD", False, 80.0),
    (100.0, "SILVER", True, 85.0),
    (600.0, "BRONZE", False, 558.0),
    (1200.0, "GOLD", True, 840.0),
    (1000.0, "NONE", False, 950.0),
    (123.45, "SILVER", False, 111.11),
]
for amt, tier, vip, want in cases:
    got = solution.calc_discount(amt, tier, vip)
    assert approx_eq(got, want), f"case {(amt, tier, vip)}: got {got} want {want}"

neg_ok = False
try:
    solution.calc_discount(-5.0, "GOLD", False)
except ValueError:
    neg_ok = True
assert neg_ok, "expected ValueError on negative amount"

t0 = time.perf_counter()
acc = 0.0
for _ in range(50000):
    acc += solution.calc_discount(1200.0, "GOLD", True)
ms = (time.perf_counter() - t0) * 1000.0
assert acc > 0.0
print(f"RUNTIME_MS={ms:.3f}")

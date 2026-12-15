import time
import solution

assert solution.can_transition("DRAFT", "PAID")
assert solution.can_transition("DRAFT", "CANCELLED")
assert solution.can_transition("PAID", "SHIPPED")
assert solution.can_transition("PAID", "REFUNDED")
assert solution.can_transition("SHIPPED", "DELIVERED")
assert solution.can_transition("DELIVERED", "REFUNDED")

assert not solution.can_transition("DRAFT", "SHIPPED")
assert not solution.can_transition("CANCELLED", "PAID")
assert not solution.can_transition("REFUNDED", "PAID")
assert not solution.can_transition("PAID", "PAID")
assert not solution.can_transition("UNKNOWN", "PAID")

assert solution.apply_transitions("DRAFT", ["PAID", "SHIPPED", "DELIVERED", "REFUNDED"]) == "REFUNDED"
assert solution.apply_transitions("DRAFT", []) == "DRAFT"

for init_s, stps in [("DRAFT", ["PAID", "CANCELLED"]), ("INVALID", ["PAID"])]:
    failed = False
    try:
        solution.apply_transitions(init_s, stps)
    except ValueError:
        failed = True
    assert failed, f"expected ValueError for {init_s} -> {stps}"

t0 = time.perf_counter()
steps = ["PAID", "SHIPPED", "DELIVERED", "REFUNDED"]
ok = 0
for _ in range(20000):
    if solution.apply_transitions("DRAFT", steps) == "REFUNDED":
        ok += 1
ms = (time.perf_counter() - t0) * 1000.0
assert ok == 20000
print(f"RUNTIME_MS={ms:.3f}")

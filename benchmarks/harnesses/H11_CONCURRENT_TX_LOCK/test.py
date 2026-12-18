import threading
import time
import solution

def expect_err(fn, label):
    try:
        fn()
    except ValueError:
        return
    raise AssertionError(f"expected ValueError: {label}")

solution.reset_ledger({"A": 1000, "B": 500, "C": 200})
solution.transfer_atomic([("A", "B", 300), ("B", "C", 400)])
assert (solution.get_balance("A"), solution.get_balance("B"), solution.get_balance("C")) == (700, 400, 600)

expect_err(lambda: solution.transfer_atomic([("A", "B", 500), ("B", "C", 2000)]), "step 2 overdraft")
assert (solution.get_balance("A"), solution.get_balance("B"), solution.get_balance("C")) == (700, 400, 600)

expect_err(lambda: solution.transfer_atomic([("C", "A", 100), ("A", "GHOST", 10)]), "step 2 missing")
assert (solution.get_balance("A"), solution.get_balance("C")) == (700, 600)

expect_err(lambda: solution.transfer_atomic([]), "empty steps")
expect_err(lambda: solution.get_balance("GHOST"), "missing account")
assert solution.get_stats() == (1700, 1, 3), f"stats got {solution.get_stats()}"

solution.reset_ledger({"A": 10000, "B": 10000, "C": 10000, "D": 10000})
errors = []

def worker(wid: int):
    for _ in range(125):
        if wid % 2 == 0:
            solution.transfer_atomic([("A", "B", 10), ("B", "C", 5)])
        else:
            solution.transfer_atomic([("C", "B", 5), ("B", "A", 10)])
        try:
            solution.transfer_atomic([("A", "D", 50), ("D", "A", 999999)])
            errors.append(f"worker {wid}: expected rollback error")
        except ValueError:
            pass

threads = [threading.Thread(target=worker, args=(w,)) for w in range(8)]
t0 = time.perf_counter()
for th in threads:
    th.start()
for th in threads:
    th.join()
ms = (time.perf_counter() - t0) * 1000.0

assert not errors, f"worker errors: {errors}"
for k in ("A", "B", "C", "D"):
    assert solution.get_balance(k) == 10000, f"{k} = {solution.get_balance(k)}"
assert solution.get_stats() == (40000, 1000, 1000), f"final stats got {solution.get_stats()}"
print(f"RUNTIME_MS={ms:.3f}")
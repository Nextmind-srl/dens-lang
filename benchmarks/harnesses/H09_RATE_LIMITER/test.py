import time
import solution

def expect_err(fn, label):
    try:
        fn()
    except ValueError:
        return
    raise AssertionError(f"expected ValueError: {label}")

assert solution.check_rate_limit([], 1000, 60, 3) == 2
assert solution.check_rate_limit([999, 945, 1005, 940, 1000, 900], 1000, 60, 5) == 1
assert solution.check_rate_limit([980, 990], 1000, 60, 3) == 0
assert solution.check_rate_limit([980, 990, 995], 1000, 60, 3) == -1
assert solution.check_rate_limit([980, 990, 995, 999], 1000, 60, 3) == -1

expect_err(lambda: solution.check_rate_limit([100], 1000, 0, 3), "window=0")
expect_err(lambda: solution.check_rate_limit([100], 1000, -5, 3), "window<0")
expect_err(lambda: solution.check_rate_limit([100], 1000, 60, 0), "max_req=0")

sample = [900, 940, 950, 960, 975, 990, 1000, 1010]
t0 = time.perf_counter()
acc = 0
for _ in range(20000):
    acc += solution.check_rate_limit(sample, 1000, 60, 10)
ms = (time.perf_counter() - t0) * 1000.0
assert acc > 0
print(f"RUNTIME_MS={ms:.3f}")
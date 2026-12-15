import time
import solution

res = solution.count_primes_batch([-5, 0, 1, 2, 10, 100, 1000], 4)
assert res == [0, 0, 0, 1, 4, 25, 168], f"got {res}"
assert solution.count_primes_batch([], 2) == []
assert solution.count_primes_batch([10, 20], 0) == [4, 8]

bench_in = [8000] * 8
t0 = time.perf_counter()
out = solution.count_primes_batch(bench_in, 4)
ms = (time.perf_counter() - t0) * 1000.0
assert out == [1007] * 8, f"got {out}"
print(f"RUNTIME_MS={ms:.3f}")

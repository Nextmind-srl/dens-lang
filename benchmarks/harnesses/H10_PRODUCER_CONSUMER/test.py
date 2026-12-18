import time
import solution

def expected_checksum(n: int) -> int:
    return sum(((i * 31 + 17) % 100003) for i in range(n))

assert solution.run_producer_consumer(0, 10, 2, 4) == (0, 0)
assert solution.run_producer_consumer(3, 0, 2, 4) == (0, 0)
assert solution.run_producer_consumer(4, 50, 3, 2) == (200, expected_checksum(200))
assert solution.run_producer_consumer(8, 100, 2, 4) == (800, expected_checksum(800))
assert solution.run_producer_consumer(2, 200, 8, 1) == (400, expected_checksum(400))

want_bench = expected_checksum(40000)
t0 = time.perf_counter()
cb, sb = solution.run_producer_consumer(8, 5000, 8, 32)
ms = (time.perf_counter() - t0) * 1000.0
assert (cb, sb) == (40000, want_bench), f"got {(cb, sb)} want {(40000, want_bench)}"
print(f"RUNTIME_MS={ms:.3f}")
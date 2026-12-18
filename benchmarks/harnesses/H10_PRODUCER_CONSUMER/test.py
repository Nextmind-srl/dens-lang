import threading
import time
import solution

def expected_checksum(n: int) -> int:
    return sum(((i * 31 + 17) % 100003) for i in range(n))

# 1. FIFO, backpressure & close/drain test
solution.init_queue(2)
assert solution.enqueue(10) is True
assert solution.enqueue(20) is True

push_res = []
t_push = threading.Thread(target=lambda: push_res.append(solution.enqueue(30)))
t_push.start()

assert solution.dequeue() == (10, True)
assert solution.dequeue() == (20, True)
assert solution.dequeue() == (30, True)
t_push.join()
assert push_res == [True]

solution.close_queue()
solution.close_queue()
assert solution.enqueue(40) is False
assert solution.dequeue() == (0, False)

# 2. High-contention 8P / 8C deterministic checksum stress (40,000 items)
solution.init_queue(32)
want_bench = expected_checksum(40000)
lock = threading.Lock()
totals = [0, 0]
errs = []

def producer(pid: int):
    base = pid * 5000
    for k in range(5000):
        if not solution.enqueue(base + k):
            errs.append(f"producer {pid} enqueue returned False")
            return

def consumer():
    lc, ls = 0, 0
    while True:
        val, ok = solution.dequeue()
        if not ok:
            break
        lc += 1
        ls += (val * 31 + 17) % 100003
    with lock:
        totals[0] += lc
        totals[1] += ls

p_threads = [threading.Thread(target=producer, args=(p,)) for p in range(8)]
c_threads = [threading.Thread(target=consumer) for _ in range(8)]
t0 = time.perf_counter()
for th in c_threads:
    th.start()
for th in p_threads:
    th.start()
for th in p_threads:
    th.join()
solution.close_queue()
for th in c_threads:
    th.join()
ms = (time.perf_counter() - t0) * 1000.0

assert not errs, f"errors: {errs}"
assert (totals[0], totals[1]) == (40000, want_bench), f"got {totals} want {[40000, want_bench]}"
print(f"RUNTIME_MS={ms:.3f}")
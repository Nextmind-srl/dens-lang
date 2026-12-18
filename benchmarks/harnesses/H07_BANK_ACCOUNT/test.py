import time
import solution

def expect_err(fn, label):
    try:
        fn()
    except ValueError:
        return
    raise AssertionError(f"expected ValueError: {label}")

solution.reset_accounts()
expect_err(lambda: solution.open_account("", 100), "empty id")
expect_err(lambda: solution.open_account("bad", -1), "negative initial")
solution.open_account("acc1", 1000)
expect_err(lambda: solution.open_account("acc1", 0), "duplicate open")

assert solution.balance("acc1") == 1000
assert solution.deposit("acc1", 500) == 1500
expect_err(lambda: solution.deposit("acc1", 0), "zero deposit")
expect_err(lambda: solution.deposit("missing", 10), "missing deposit")

assert solution.withdraw("acc1", 400) == 1100
expect_err(lambda: solution.withdraw("acc1", 1200), "overdraft")
expect_err(lambda: solution.withdraw("acc1", -5), "negative withdraw")

assert solution.close_account("acc1") == 1100
expect_err(lambda: solution.close_account("acc1"), "double close")
expect_err(lambda: solution.balance("acc1"), "closed balance")
expect_err(lambda: solution.deposit("acc1", 10), "closed deposit")
expect_err(lambda: solution.withdraw("acc1", 10), "closed withdraw")
expect_err(lambda: solution.open_account("acc1", 0), "reopen closed")

solution.reset_accounts()
solution.open_account("bench", 100)
t0 = time.perf_counter()
acc = 0
for _ in range(20000):
    acc += solution.deposit("bench", 50)
    acc += solution.withdraw("bench", 50)
ms = (time.perf_counter() - t0) * 1000.0
assert acc > 0
print(f"RUNTIME_MS={ms:.3f}")
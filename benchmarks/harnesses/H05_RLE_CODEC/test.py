import time
import solution

assert solution.rle_encode("") == ""
assert solution.rle_decode("") == ""
assert solution.rle_encode("AAABBC") == "3A2B1C"
assert solution.rle_decode("3A2B1C") == "AAABBC"
long_a = "A" * 12 + "b"
assert solution.rle_encode(long_a) == "12A1b"
assert solution.rle_decode("12A1b") == long_a

ok = False
try:
    solution.rle_encode("AA3B")
except ValueError:
    ok = True
assert ok, "digit in encode"

for bad in ["A3B", "3A12", "0A"]:
    ok = False
    try:
        solution.rle_decode(bad)
    except ValueError:
        ok = True
    assert ok, f"bad decode {bad}"

payload = "AAAAABBBCCDDDDDDz" * 20
t0 = time.perf_counter()
acc = 0
for _ in range(5000):
    enc = solution.rle_encode(payload)
    dec = solution.rle_decode(enc)
    acc += len(dec)
ms = (time.perf_counter() - t0) * 1000.0
assert acc == 5000 * len(payload)
print(f"RUNTIME_MS={ms:.3f}")

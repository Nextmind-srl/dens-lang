import time
import solution

empty = solution.tally_tournament(["", "   ", "bad;line", ";B;win", "A;A;win", "A;B;tie"])
assert empty == [], f"expected empty, got {empty}"

matches = [
    "  Allegoric Alaskans;Blithering Badgers;win  ",
    "Devastating Donkeys;Courageous Californians;draw",
    "Devastating Donkeys;Allegoric Alaskans;win",
    "Courageous Californians;Blithering Badgers;loss",
    "invalid;row",
    "Blithering Badgers;Devastating Donkeys;loss",
    "Allegoric Alaskans;Courageous Californians;win",
]
got = solution.tally_tournament(matches)
want = [
    "Devastating Donkeys|3|2|1|0|7",
    "Allegoric Alaskans|3|2|0|1|6",
    "Blithering Badgers|3|1|0|2|3",
    "Courageous Californians|3|0|1|2|1",
]
assert got == want, f"got {got} want {want}"

ties = solution.tally_tournament(["Zebras;Bears;draw", "Alphas;Tigers;draw"])
assert ties == [
    "Alphas|1|0|1|0|1",
    "Bears|1|0|1|0|1",
    "Tigers|1|0|1|0|1",
    "Zebras|1|0|1|0|1",
], f"ties got {ties}"

t0 = time.perf_counter()
acc = 0
for _ in range(5000):
    acc += len(solution.tally_tournament(matches))
ms = (time.perf_counter() - t0) * 1000.0
assert acc == 20000
print(f"RUNTIME_MS={ms:.3f}")
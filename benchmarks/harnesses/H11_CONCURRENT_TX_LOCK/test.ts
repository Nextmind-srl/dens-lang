import { resetLedger, transferAtomic, getBalance, getStats } from "./solution.ts";
import assert from "node:assert/strict";

resetLedger({ A: 1000, B: 500, C: 200 });
transferAtomic([
  { from: "A", to: "B", amount: 300 },
  { from: "B", to: "C", amount: 400 },
]);
assert.deepEqual([getBalance("A"), getBalance("B"), getBalance("C")], [700, 400, 600]);

assert.throws(() =>
  transferAtomic([
    { from: "A", to: "B", amount: 500 },
    { from: "B", to: "C", amount: 2000 },
  ])
);
assert.deepEqual([getBalance("A"), getBalance("B"), getBalance("C")], [700, 400, 600]);

assert.throws(() =>
  transferAtomic([
    { from: "C", to: "A", amount: 100 },
    { from: "A", to: "GHOST", amount: 10 },
  ])
);
assert.deepEqual([getBalance("A"), getBalance("C")], [700, 600]);

assert.throws(() => transferAtomic([]));
assert.throws(() => getBalance("GHOST"));
assert.deepEqual(getStats(), [1700, 1, 3]);

resetLedger({ A: 10000, B: 10000, C: 10000, D: 10000 });
const t0 = performance.now();
await Promise.all(
  Array.from({ length: 8 }, async (_, wid) => {
    for (let it = 0; it < 125; it++) {
      if (wid % 2 === 0) {
        transferAtomic([
          { from: "A", to: "B", amount: 10 },
          { from: "B", to: "C", amount: 5 },
        ]);
      } else {
        transferAtomic([
          { from: "C", to: "B", amount: 5 },
          { from: "B", to: "A", amount: 10 },
        ]);
      }
      assert.throws(() =>
        transferAtomic([
          { from: "A", to: "D", amount: 50 },
          { from: "D", to: "A", amount: 999999 },
        ])
      );
      await Promise.resolve();
    }
  })
);
const ms = performance.now() - t0;

for (const k of ["A", "B", "C", "D"]) {
  assert.equal(getBalance(k), 10000);
}
assert.deepEqual(getStats(), [40000, 1000, 1000]);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
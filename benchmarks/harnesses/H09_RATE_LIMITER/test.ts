import { checkRateLimit } from "./solution.ts";
import assert from "node:assert/strict";

assert.equal(checkRateLimit([], 1000, 60, 3), 2);
assert.equal(checkRateLimit([999, 945, 1005, 940, 1000, 900], 1000, 60, 5), 1);
assert.equal(checkRateLimit([980, 990], 1000, 60, 3), 0);
assert.equal(checkRateLimit([980, 990, 995], 1000, 60, 3), -1);
assert.equal(checkRateLimit([980, 990, 995, 999], 1000, 60, 3), -1);

assert.throws(() => checkRateLimit([100], 1000, 0, 3));
assert.throws(() => checkRateLimit([100], 1000, -5, 3));
assert.throws(() => checkRateLimit([100], 1000, 60, 0));

const sample = [900, 940, 950, 960, 975, 990, 1000, 1010];
const t0 = performance.now();
let acc = 0;
for (let i = 0; i < 20000; i++) {
  acc += checkRateLimit(sample, 1000, 60, 10);
}
const ms = performance.now() - t0;
assert.ok(acc > 0);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
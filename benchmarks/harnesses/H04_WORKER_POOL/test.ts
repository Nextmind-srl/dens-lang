import { countPrimesBatch } from "./solution.ts";
import assert from "node:assert/strict";

const res = await countPrimesBatch([-5, 0, 1, 2, 10, 100, 1000], 4);
assert.deepEqual(res, [0, 0, 0, 1, 4, 25, 168]);
assert.deepEqual(await countPrimesBatch([], 2), []);
assert.deepEqual(await countPrimesBatch([10, 20], 0), [4, 8]);

const benchIn = [8000, 8000, 8000, 8000, 8000, 8000, 8000, 8000];
const t0 = performance.now();
const out = await countPrimesBatch(benchIn, 4);
const ms = performance.now() - t0;
assert.deepEqual(out, [1007, 1007, 1007, 1007, 1007, 1007, 1007, 1007]);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);

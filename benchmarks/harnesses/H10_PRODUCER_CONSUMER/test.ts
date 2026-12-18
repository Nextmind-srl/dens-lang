import { runProducerConsumer } from "./solution.ts";
import assert from "node:assert/strict";

function expectedChecksum(n: number): number {
  let sum = 0;
  for (let i = 0; i < n; i++) {
    sum += (i * 31 + 17) % 100003;
  }
  return sum;
}

assert.deepEqual(await runProducerConsumer(0, 10, 2, 4), [0, 0]);
assert.deepEqual(await runProducerConsumer(3, 0, 2, 4), [0, 0]);
assert.deepEqual(await runProducerConsumer(4, 50, 3, 2), [200, expectedChecksum(200)]);
assert.deepEqual(await runProducerConsumer(8, 100, 2, 4), [800, expectedChecksum(800)]);
assert.deepEqual(await runProducerConsumer(2, 200, 8, 1), [400, expectedChecksum(400)]);

const wantBench = expectedChecksum(40000);
const t0 = performance.now();
const res = await runProducerConsumer(8, 5000, 8, 32);
const ms = performance.now() - t0;
assert.deepEqual(res, [40000, wantBench]);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
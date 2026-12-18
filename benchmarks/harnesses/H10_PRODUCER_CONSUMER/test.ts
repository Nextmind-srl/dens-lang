import { initQueue, enqueue, dequeue, closeQueue } from "./solution.ts";
import assert from "node:assert/strict";

function expectedChecksum(n: number): number {
  let sum = 0;
  for (let i = 0; i < n; i++) {
    sum += (i * 31 + 17) % 100003;
  }
  return sum;
}

initQueue(2);
assert.equal(await enqueue(10), true);
assert.equal(await enqueue(20), true);

const blockedPush = enqueue(30);
assert.deepEqual(await dequeue(), [10, true]);
assert.deepEqual(await dequeue(), [20, true]);
assert.deepEqual(await dequeue(), [30, true]);
assert.equal(await blockedPush, true);

closeQueue();
closeQueue();
assert.equal(await enqueue(40), false);
assert.deepEqual(await dequeue(), [0, false]);

initQueue(32);
const wantBench = expectedChecksum(40000);
const t0 = performance.now();
let totalCnt = 0;
let totalSum = 0;

const producers = Promise.all(
  Array.from({ length: 8 }, async (_, pid) => {
    const base = pid * 5000;
    for (let k = 0; k < 5000; k++) {
      assert.equal(await enqueue(base + k), true);
    }
  })
).then(() => closeQueue());

const consumers = Promise.all(
  Array.from({ length: 8 }, async () => {
    while (true) {
      const [id, ok] = await dequeue();
      if (!ok) break;
      totalCnt++;
      totalSum += (id * 31 + 17) % 100003;
    }
  })
);

await Promise.all([producers, consumers]);
const ms = performance.now() - t0;
assert.equal(totalCnt, 40000);
assert.equal(totalSum, wantBench);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
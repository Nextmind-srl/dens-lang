import { summarizeLedger } from "./solution.ts";
import assert from "node:assert/strict";

const txs = [
  { id: "1", currency: "EUR", amount: 100.0, status: "SETTLED" },
  { id: "2", currency: "USD", amount: 200.0, status: "SETTLED" },
  { id: "3", currency: "EUR", amount: 500.0, status: "PENDING" },
  { id: "4", currency: "GBP", amount: 300.0, status: "SETTLED" },
  { id: "5", currency: "EUR", amount: -50.0, status: "SETTLED" },
  { id: "6", currency: "USD", amount: 0.0, status: "SETTLED" },
  { id: "7", currency: "EUR", amount: 33.33, status: "SETTLED" },
];
const res = summarizeLedger(txs);
assert.equal(res.count, 3);
assert.ok(Math.abs(res.total - 327.33) < 0.01, `got ${res.total}`);
const emp = summarizeLedger([]);
assert.equal(emp.count, 0);
assert.equal(emp.total, 0);

const big = [];
for (let i = 0; i < 5000; i++) {
  if (i % 3 === 0) big.push({ id: "e", currency: "EUR", amount: 100.0, status: "SETTLED" });
  else if (i % 3 === 1) big.push({ id: "u", currency: "USD", amount: 50.0, status: "SETTLED" });
  else big.push({ id: "x", currency: "EUR", amount: 999.0, status: "FAILED" });
}
const t0 = performance.now();
let acc = 0;
for (let r = 0; r < 200; r++) {
  const s = summarizeLedger(big);
  acc += s.total + s.count;
}
const ms = performance.now() - t0;
assert.ok(acc > 0);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);

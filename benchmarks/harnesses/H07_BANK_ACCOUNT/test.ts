import { resetAccounts, openAccount, deposit, withdraw, closeAccount, balance } from "./solution.ts";
import assert from "node:assert/strict";

resetAccounts();
assert.throws(() => openAccount("", 100));
assert.throws(() => openAccount("bad", -1));
openAccount("acc1", 1000);
assert.throws(() => openAccount("acc1", 0));

assert.equal(balance("acc1"), 1000);
assert.equal(deposit("acc1", 500), 1500);
assert.throws(() => deposit("acc1", 0));
assert.throws(() => deposit("missing", 10));

assert.equal(withdraw("acc1", 400), 1100);
assert.throws(() => withdraw("acc1", 1200));
assert.throws(() => withdraw("acc1", -5));

assert.equal(closeAccount("acc1"), 1100);
assert.throws(() => closeAccount("acc1"));
assert.throws(() => balance("acc1"));
assert.throws(() => deposit("acc1", 10));
assert.throws(() => withdraw("acc1", 10));
assert.throws(() => openAccount("acc1", 0));

resetAccounts();
openAccount("bench", 100);
const t0 = performance.now();
let acc = 0;
for (let i = 0; i < 20000; i++) {
  acc += deposit("bench", 50);
  acc += withdraw("bench", 50);
}
const ms = performance.now() - t0;
assert.ok(acc > 0);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
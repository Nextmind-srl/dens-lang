import { canTransition, applyTransitions } from "./solution.ts";
import assert from "node:assert/strict";

assert.equal(canTransition("DRAFT", "PAID"), true);
assert.equal(canTransition("DRAFT", "CANCELLED"), true);
assert.equal(canTransition("PAID", "SHIPPED"), true);
assert.equal(canTransition("PAID", "REFUNDED"), true);
assert.equal(canTransition("SHIPPED", "DELIVERED"), true);
assert.equal(canTransition("DELIVERED", "REFUNDED"), true);

assert.equal(canTransition("DRAFT", "SHIPPED"), false);
assert.equal(canTransition("CANCELLED", "PAID"), false);
assert.equal(canTransition("REFUNDED", "PAID"), false);
assert.equal(canTransition("PAID", "PAID"), false);
assert.equal(canTransition("UNKNOWN", "PAID"), false);

assert.equal(applyTransitions("DRAFT", ["PAID", "SHIPPED", "DELIVERED", "REFUNDED"]), "REFUNDED");
assert.equal(applyTransitions("DRAFT", []), "DRAFT");
assert.throws(() => applyTransitions("DRAFT", ["PAID", "CANCELLED"]));
assert.throws(() => applyTransitions("INVALID", ["PAID"]));

const t0 = performance.now();
const steps = ["PAID", "SHIPPED", "DELIVERED", "REFUNDED"];
let ok = 0;
for (let i = 0; i < 20000; i++) {
  if (applyTransitions("DRAFT", steps) === "REFUNDED") ok++;
}
const ms = performance.now() - t0;
assert.equal(ok, 20000);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);

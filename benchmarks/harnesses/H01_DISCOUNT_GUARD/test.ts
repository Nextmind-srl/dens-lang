import { calcDiscount } from "./solution.ts";
import assert from "node:assert/strict";

function approxEq(a: number, b: number, label: string) {
  assert.ok(Math.abs(a - b) < 0.001, `${label}: got ${a} want ${b}`);
}

approxEq(calcDiscount(0.0, "GOLD", false), 0.0, "zero");
approxEq(calcDiscount(100.0, "GOLD", false), 80.0, "gold 100");
approxEq(calcDiscount(100.0, "SILVER", true), 85.0, "silver vip");
approxEq(calcDiscount(600.0, "BRONZE", false), 558.0, "bronze 600");
approxEq(calcDiscount(1200.0, "GOLD", true), 840.0, "gold vip 1200");
approxEq(calcDiscount(1000.0, "NONE", false), 950.0, "none 1000");
approxEq(calcDiscount(123.45, "SILVER", false), 111.11, "rounding");

assert.throws(() => calcDiscount(-5.0, "GOLD", false));

const t0 = performance.now();
let acc = 0;
for (let i = 0; i < 50000; i++) {
  acc += calcDiscount(1200.0, "GOLD", true);
}
const ms = performance.now() - t0;
assert.ok(acc > 0);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);

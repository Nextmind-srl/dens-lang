import { rleEncode, rleDecode } from "./solution.ts";
import assert from "node:assert/strict";

assert.equal(rleEncode(""), "");
assert.equal(rleDecode(""), "");
assert.equal(rleEncode("AAABBC"), "3A2B1C");
assert.equal(rleDecode("3A2B1C"), "AAABBC");
const longA = "A".repeat(12) + "b";
assert.equal(rleEncode(longA), "12A1b");
assert.equal(rleDecode("12A1b"), longA);

assert.throws(() => rleEncode("AA3B"));
for (const bad of ["A3B", "3A12", "0A"]) {
  assert.throws(() => rleDecode(bad), `bad ${bad}`);
}

const payload = "AAAAABBBCCDDDDDDz".repeat(20);
const t0 = performance.now();
let acc = 0;
for (let i = 0; i < 5000; i++) {
  const enc = rleEncode(payload);
  const dec = rleDecode(enc);
  acc += dec.length;
}
const ms = performance.now() - t0;
assert.equal(acc, 5000 * payload.length);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);

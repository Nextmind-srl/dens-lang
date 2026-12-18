import { tallyTournament } from "./solution.ts";
import assert from "node:assert/strict";

assert.deepEqual(tallyTournament(["", "   ", "bad;line", ";B;win", "A;A;win", "A;B;tie"]), []);

const matches = [
  "  Allegoric Alaskans;Blithering Badgers;win  ",
  "Devastating Donkeys;Courageous Californians;draw",
  "Devastating Donkeys;Allegoric Alaskans;win",
  "Courageous Californians;Blithering Badgers;loss",
  "invalid;row",
  "Blithering Badgers;Devastating Donkeys;loss",
  "Allegoric Alaskans;Courageous Californians;win",
];
assert.deepEqual(tallyTournament(matches), [
  "Devastating Donkeys|3|2|1|0|7",
  "Allegoric Alaskans|3|2|0|1|6",
  "Blithering Badgers|3|1|0|2|3",
  "Courageous Californians|3|0|1|2|1",
]);

assert.deepEqual(tallyTournament(["Zebras;Bears;draw", "Alphas;Tigers;draw"]), [
  "Alphas|1|0|1|0|1",
  "Bears|1|0|1|0|1",
  "Tigers|1|0|1|0|1",
  "Zebras|1|0|1|0|1",
]);

const t0 = performance.now();
let acc = 0;
for (let i = 0; i < 5000; i++) {
  acc += tallyTournament(matches).length;
}
const ms = performance.now() - t0;
assert.equal(acc, 20000);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
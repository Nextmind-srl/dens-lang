import assert from "node:assert/strict";
import * as s from "./solution.ts";

function expect(code: string, fn: () => unknown, label: string) {
  let threw = false;
  try {
    fn();
  } catch (e: unknown) {
    threw = true;
    const msg = e instanceof Error ? e.message : String(e);
    assert.ok(msg.startsWith(code), `${label}: want ${code}, got '${msg}'`);
  }
  assert.ok(threw, `${label}: want ${code}, got no error`);
}

const L1: s.Line[] = [
  { sku: "A", qty: 2, unitCents: 1050 },
  { sku: "B", qty: 1, unitCents: 999 },
];

s.reset();
// --- create + money ---
assert.equal(s.createInvoice("ACCOUNTANT", "anna@acme.it", 22, L1), 1);
assert.equal(s.invoiceStatus(1), "DRAFT");
assert.equal(s.invoiceTotal(1), 3781); // 3099 + round(681.78) = 3099 + 682
assert.equal(s.invoiceBalance(1), 3781);

// --- authorization comes first ---
expect("FORBIDDEN", () => s.createInvoice("VIEWER", "x@y.com", 22, L1), "viewer create");
expect("FORBIDDEN", () => s.createInvoice("ROOT", "x@y.com", 22, L1), "unknown role create");
expect("FORBIDDEN", () => s.createInvoice("VIEWER", "bad", 99, []), "role before validation");

// --- validation ---
expect("VALIDATION", () => s.createInvoice("ADMIN", "bad-email", 22, L1), "email no @");
expect("VALIDATION", () => s.createInvoice("ADMIN", "a@b", 22, L1), "email no dot");
expect("VALIDATION", () => s.createInvoice("ADMIN", "a@.com", 22, L1), "email leading dot");
expect("VALIDATION", () => s.createInvoice("ADMIN", "a@b.", 22, L1), "email trailing dot");
expect("VALIDATION", () => s.createInvoice("ADMIN", "@b.com", 22, L1), "email empty local");
expect("VALIDATION", () => s.createInvoice("ADMIN", "a@@b.com", 22, L1), "email double @");
expect("VALIDATION", () => s.createInvoice("ADMIN", "a b@c.com", 22, L1), "email space");
expect("VALIDATION", () => s.createInvoice("ADMIN", "x@y.com", 31, L1), "vat > 30");
expect("VALIDATION", () => s.createInvoice("ADMIN", "x@y.com", -1, L1), "vat < 0");
expect("VALIDATION", () => s.createInvoice("ADMIN", "x@y.com", 22, []), "empty lines");
expect("VALIDATION", () => s.createInvoice("ADMIN", "x@y.com", 22, [{ sku: "A", qty: 0, unitCents: 100 }]), "qty 0");
expect("VALIDATION", () => s.createInvoice("ADMIN", "x@y.com", 22, [{ sku: "A", qty: 10001, unitCents: 100 }]), "qty > 10000");
expect("VALIDATION", () => s.createInvoice("ADMIN", "x@y.com", 22, [{ sku: "A", qty: 1, unitCents: 0 }]), "unit 0");
expect("VALIDATION", () => s.createInvoice("ADMIN", "x@y.com", 22, [{ sku: "A", qty: 1, unitCents: 10000001 }]), "unit > max");
expect("VALIDATION", () => s.createInvoice("ADMIN", "x@y.com", 22, [{ sku: "", qty: 1, unitCents: 100 }]), "empty sku");
const lines51: s.Line[] = Array.from({ length: 51 }, () => ({ sku: "A", qty: 1, unitCents: 1 }));
expect("VALIDATION", () => s.createInvoice("ADMIN", "x@y.com", 22, lines51), "51 lines");

// failed creations must not consume ids
assert.equal(s.createInvoice("ADMIN", "b@c.org", 0, [{ sku: "X", qty: 3, unitCents: 100 }]), 2);
assert.equal(s.invoiceTotal(2), 300);

// --- lifecycle ---
expect("CONFLICT", () => s.pay("ACCOUNTANT", 1, 100), "pay draft");
expect("FORBIDDEN", () => s.issue("VIEWER", 1), "viewer issue");
expect("NOT_FOUND", () => s.issue("ADMIN", 99), "issue missing");
expect("FORBIDDEN", () => s.issue("VIEWER", 99), "role before existence");
s.issue("ACCOUNTANT", 1);
assert.equal(s.invoiceStatus(1), "ISSUED");
expect("CONFLICT", () => s.issue("ADMIN", 1), "double issue");

expect("VALIDATION", () => s.pay("ACCOUNTANT", 1, 0), "pay 0");
expect("VALIDATION", () => s.pay("ACCOUNTANT", 1, -5), "pay negative");
expect("NOT_FOUND", () => s.pay("ACCOUNTANT", 99, -5), "existence before validation");
expect("CONFLICT", () => s.pay("ACCOUNTANT", 1, 5000), "overpayment");
assert.equal(s.invoiceBalance(1), 3781);
s.pay("ACCOUNTANT", 1, 1000);
assert.equal(s.invoiceStatus(1), "PARTIALLY_PAID");
assert.equal(s.invoiceBalance(1), 2781);
expect("CONFLICT", () => s.voidInvoice("ADMIN", 1), "void partially paid");
s.pay("ADMIN", 1, 2781);
assert.equal(s.invoiceStatus(1), "PAID");
assert.equal(s.invoiceBalance(1), 0);
expect("CONFLICT", () => s.pay("ADMIN", 1, 1), "pay paid");

expect("FORBIDDEN", () => s.voidInvoice("ACCOUNTANT", 2), "accountant void");
s.voidInvoice("ADMIN", 2);
assert.equal(s.invoiceStatus(2), "VOID");
expect("CONFLICT", () => s.issue("ADMIN", 2), "issue void");
expect("CONFLICT", () => s.voidInvoice("ADMIN", 2), "void void");

// --- rounding half up ---
assert.equal(s.createInvoice("ADMIN", "c@d.net", 10, [{ sku: "Y", qty: 1, unitCents: 1000 }]), 3);
assert.equal(s.invoiceTotal(3), 1100);
assert.equal(s.createInvoice("ADMIN", "d@e.io", 5, [{ sku: "Z", qty: 1, unitCents: 333 }]), 4);
assert.equal(s.invoiceTotal(4), 350); // 333 + round(16.65) = 333 + 17
assert.equal(s.createInvoice("ADMIN", "e@f.io", 10, [{ sku: "Q", qty: 1, unitCents: 5 }]), 5);
assert.equal(s.invoiceTotal(5), 6); // 5 + round(0.5) = 5 + 1
s.issue("ADMIN", 3);
s.issue("ADMIN", 4);

// --- atomic batch ---
const snapshot = s.auditLog();
expect("CONFLICT", () => s.payBatch("ACCOUNTANT", [
  { invoiceId: 3, amountCents: 500 },
  { invoiceId: 4, amountCents: 350 },
  { invoiceId: 3, amountCents: 700 },
]), "batch overpay rollback");
expect("NOT_FOUND", () => s.payBatch("ACCOUNTANT", [
  { invoiceId: 3, amountCents: 100 },
  { invoiceId: 99, amountCents: 1 },
]), "batch missing rollback");
expect("VALIDATION", () => s.payBatch("ACCOUNTANT", [
  { invoiceId: 3, amountCents: 100 },
  { invoiceId: 4, amountCents: 0 },
]), "batch zero rollback");
expect("CONFLICT", () => s.payBatch("ACCOUNTANT", [
  { invoiceId: 3, amountCents: 100 },
  { invoiceId: 5, amountCents: 1 },
]), "batch draft rollback");
expect("FORBIDDEN", () => s.payBatch("VIEWER", [{ invoiceId: 3, amountCents: 100 }]), "batch viewer");
expect("VALIDATION", () => s.payBatch("ADMIN", []), "batch empty");
assert.equal(s.invoiceBalance(3), 1100);
assert.equal(s.invoiceStatus(3), "ISSUED");
assert.equal(s.invoiceBalance(4), 350);
assert.equal(s.invoiceStatus(4), "ISSUED");
assert.deepEqual(s.auditLog(), snapshot, "failed batches must not write audit entries");

s.payBatch("ACCOUNTANT", [
  { invoiceId: 3, amountCents: 500 },
  { invoiceId: 4, amountCents: 350 },
  { invoiceId: 3, amountCents: 600 },
]);
assert.equal(s.invoiceStatus(3), "PAID");
assert.equal(s.invoiceBalance(3), 0);
assert.equal(s.invoiceStatus(4), "PAID");

// --- reads on unknown ids ---
expect("NOT_FOUND", () => s.invoiceStatus(42), "status 42");
expect("NOT_FOUND", () => s.invoiceTotal(42), "total 42");
expect("NOT_FOUND", () => s.invoiceBalance(42), "balance 42");

// --- audit ---
const want = [
  "CREATE:1", "CREATE:2", "ISSUE:1", "PAY:1", "PAY:1", "VOID:2",
  "CREATE:3", "CREATE:4", "CREATE:5", "ISSUE:3", "ISSUE:4",
  "PAY:3", "PAY:4", "PAY:3",
];
const got = s.auditLog();
assert.deepEqual(got, want);
got.push("TAMPER");
assert.deepEqual(s.auditLog(), want, "auditLog must return a copy");

// --- reset ---
s.reset();
assert.deepEqual(s.auditLog(), []);
expect("NOT_FOUND", () => s.invoiceStatus(1), "after reset");
assert.equal(s.createInvoice("ADMIN", "z@z.io", 0, [{ sku: "A", qty: 1, unitCents: 1 }]), 1);

// --- benchmark (identical workload in every language) ---
s.reset();
const lines: s.Line[] = [
  { sku: "A", qty: 3, unitCents: 1999 },
  { sku: "B", qty: 1, unitCents: 45000 },
  { sku: "C", qty: 12, unitCents: 250 },
];
const t0 = performance.now();
for (let k = 0; k < 2000; k++) {
  const id = s.createInvoice("ADMIN", "bench@acme.it", 22, lines);
  s.issue("ACCOUNTANT", id);
  const half = Math.floor(s.invoiceTotal(id) / 2);
  s.pay("ACCOUNTANT", id, half);
  s.payBatch("ACCOUNTANT", [{ invoiceId: id, amountCents: s.invoiceBalance(id) }]);
}
const ms = performance.now() - t0;
assert.equal(s.invoiceStatus(2000), "PAID");
assert.equal(s.auditLog().length, 8000);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);

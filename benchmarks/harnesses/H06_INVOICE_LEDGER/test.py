import time
import solution as s


def expect(code, fn, *args):
    try:
        fn(*args)
    except ValueError as e:
        assert str(e).startswith(code), f"{fn.__name__}{args}: want {code}, got '{e}'"
        return
    raise AssertionError(f"{fn.__name__}{args}: want {code}, got no error")


L1 = [("A", 2, 1050), ("B", 1, 999)]

s.reset()
# --- create + money ---
assert s.create_invoice("ACCOUNTANT", "anna@acme.it", 22, L1) == 1
assert s.invoice_status(1) == "DRAFT"
assert s.invoice_total(1) == 3781          # 3099 + round(681.78) = 3099 + 682
assert s.invoice_balance(1) == 3781

# --- authorization comes first ---
expect("FORBIDDEN", s.create_invoice, "VIEWER", "x@y.com", 22, L1)
expect("FORBIDDEN", s.create_invoice, "ROOT", "x@y.com", 22, L1)
expect("FORBIDDEN", s.create_invoice, "VIEWER", "bad", 99, [])

# --- validation ---
expect("VALIDATION", s.create_invoice, "ADMIN", "bad-email", 22, L1)
expect("VALIDATION", s.create_invoice, "ADMIN", "a@b", 22, L1)
expect("VALIDATION", s.create_invoice, "ADMIN", "a@.com", 22, L1)
expect("VALIDATION", s.create_invoice, "ADMIN", "a@b.", 22, L1)
expect("VALIDATION", s.create_invoice, "ADMIN", "@b.com", 22, L1)
expect("VALIDATION", s.create_invoice, "ADMIN", "a@@b.com", 22, L1)
expect("VALIDATION", s.create_invoice, "ADMIN", "a b@c.com", 22, L1)
expect("VALIDATION", s.create_invoice, "ADMIN", "x@y.com", 31, L1)
expect("VALIDATION", s.create_invoice, "ADMIN", "x@y.com", -1, L1)
expect("VALIDATION", s.create_invoice, "ADMIN", "x@y.com", 22, [])
expect("VALIDATION", s.create_invoice, "ADMIN", "x@y.com", 22, [("A", 0, 100)])
expect("VALIDATION", s.create_invoice, "ADMIN", "x@y.com", 22, [("A", 10001, 100)])
expect("VALIDATION", s.create_invoice, "ADMIN", "x@y.com", 22, [("A", 1, 0)])
expect("VALIDATION", s.create_invoice, "ADMIN", "x@y.com", 22, [("A", 1, 10000001)])
expect("VALIDATION", s.create_invoice, "ADMIN", "x@y.com", 22, [("", 1, 100)])
expect("VALIDATION", s.create_invoice, "ADMIN", "x@y.com", 22, [("A", 1, 1)] * 51)

# failed creations must not consume ids
assert s.create_invoice("ADMIN", "b@c.org", 0, [("X", 3, 100)]) == 2
assert s.invoice_total(2) == 300

# --- lifecycle ---
expect("CONFLICT", s.pay, "ACCOUNTANT", 1, 100)        # still DRAFT
expect("FORBIDDEN", s.issue, "VIEWER", 1)
expect("NOT_FOUND", s.issue, "ADMIN", 99)
expect("FORBIDDEN", s.issue, "VIEWER", 99)              # role before existence
s.issue("ACCOUNTANT", 1)
assert s.invoice_status(1) == "ISSUED"
expect("CONFLICT", s.issue, "ADMIN", 1)

expect("VALIDATION", s.pay, "ACCOUNTANT", 1, 0)
expect("VALIDATION", s.pay, "ACCOUNTANT", 1, -5)
expect("NOT_FOUND", s.pay, "ACCOUNTANT", 99, -5)        # existence before validation
expect("CONFLICT", s.pay, "ACCOUNTANT", 1, 5000)        # overpayment
assert s.invoice_balance(1) == 3781
s.pay("ACCOUNTANT", 1, 1000)
assert s.invoice_status(1) == "PARTIALLY_PAID"
assert s.invoice_balance(1) == 2781
expect("CONFLICT", s.void_invoice, "ADMIN", 1)
s.pay("ADMIN", 1, 2781)
assert s.invoice_status(1) == "PAID"
assert s.invoice_balance(1) == 0
expect("CONFLICT", s.pay, "ADMIN", 1, 1)

expect("FORBIDDEN", s.void_invoice, "ACCOUNTANT", 2)
s.void_invoice("ADMIN", 2)
assert s.invoice_status(2) == "VOID"
expect("CONFLICT", s.issue, "ADMIN", 2)
expect("CONFLICT", s.void_invoice, "ADMIN", 2)

# --- rounding half up ---
assert s.create_invoice("ADMIN", "c@d.net", 10, [("Y", 1, 1000)]) == 3
assert s.invoice_total(3) == 1100
assert s.create_invoice("ADMIN", "d@e.io", 5, [("Z", 1, 333)]) == 4
assert s.invoice_total(4) == 350           # 333 + round(16.65) = 333 + 17
assert s.create_invoice("ADMIN", "e@f.io", 10, [("Q", 1, 5)]) == 5
assert s.invoice_total(5) == 6             # 5 + round(0.5) = 5 + 1
s.issue("ADMIN", 3)
s.issue("ADMIN", 4)

# --- atomic batch ---
snapshot = s.audit_log()
expect("CONFLICT", s.pay_batch, "ACCOUNTANT", [(3, 500), (4, 350), (3, 700)])
expect("NOT_FOUND", s.pay_batch, "ACCOUNTANT", [(3, 100), (99, 1)])
expect("VALIDATION", s.pay_batch, "ACCOUNTANT", [(3, 100), (4, 0)])
expect("CONFLICT", s.pay_batch, "ACCOUNTANT", [(3, 100), (5, 1)])   # 5 is DRAFT
expect("FORBIDDEN", s.pay_batch, "VIEWER", [(3, 100)])
expect("VALIDATION", s.pay_batch, "ADMIN", [])
assert s.invoice_balance(3) == 1100 and s.invoice_status(3) == "ISSUED"
assert s.invoice_balance(4) == 350 and s.invoice_status(4) == "ISSUED"
assert s.audit_log() == snapshot, "failed batches must not write audit entries"

s.pay_batch("ACCOUNTANT", [(3, 500), (4, 350), (3, 600)])
assert s.invoice_status(3) == "PAID" and s.invoice_balance(3) == 0
assert s.invoice_status(4) == "PAID"

# --- reads on unknown ids ---
expect("NOT_FOUND", s.invoice_status, 42)
expect("NOT_FOUND", s.invoice_total, 42)
expect("NOT_FOUND", s.invoice_balance, 42)

# --- audit ---
want = ["CREATE:1", "CREATE:2", "ISSUE:1", "PAY:1", "PAY:1", "VOID:2",
        "CREATE:3", "CREATE:4", "CREATE:5", "ISSUE:3", "ISSUE:4",
        "PAY:3", "PAY:4", "PAY:3"]
got = s.audit_log()
assert got == want, f"audit: got {got}"
got.append("TAMPER")
assert s.audit_log() == want, "audit_log must return a copy"

# --- reset ---
s.reset()
assert s.audit_log() == []
expect("NOT_FOUND", s.invoice_status, 1)
assert s.create_invoice("ADMIN", "z@z.io", 0, [("A", 1, 1)]) == 1

# --- benchmark (identical workload in every language) ---
s.reset()
lines = [("A", 3, 1999), ("B", 1, 45000), ("C", 12, 250)]
t0 = time.perf_counter()
for _ in range(2000):
    i = s.create_invoice("ADMIN", "bench@acme.it", 22, lines)
    s.issue("ACCOUNTANT", i)
    half = s.invoice_total(i) // 2
    s.pay("ACCOUNTANT", i, half)
    s.pay_batch("ACCOUNTANT", [(i, s.invoice_balance(i))])
ms = (time.perf_counter() - t0) * 1000.0
assert s.invoice_status(2000) == "PAID" and len(s.audit_log()) == 8000
print(f"RUNTIME_MS={ms:.3f}")

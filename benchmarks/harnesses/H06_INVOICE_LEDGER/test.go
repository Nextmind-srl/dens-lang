package eval

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func expectCode(t *testing.T, code string, err error, what string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: want %s, got no error", what, code)
	}
	if !strings.HasPrefix(err.Error(), code) {
		t.Fatalf("%s: want %s, got %q", what, code, err.Error())
	}
}

func mustEq[T comparable](t *testing.T, got T, err error, want T, what string) {
	t.Helper()
	if err != nil || got != want {
		t.Fatalf("%s: got %v (err=%v), want %v", what, got, err, want)
	}
}

func mustOK(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: unexpected error %v", what, err)
	}
}

func TestHiddenInvoiceLedger(t *testing.T) {
	L1 := []Line{{Sku: "A", Qty: 2, UnitCents: 1050}, {Sku: "B", Qty: 1, UnitCents: 999}}
	create := func(role, email string, vat int, lines []Line) error {
		_, err := CreateInvoice(role, email, vat, lines)
		return err
	}

	Reset()
	id, err := CreateInvoice("ACCOUNTANT", "anna@acme.it", 22, L1)
	mustEq(t, id, err, 1, "create 1")
	st, err := InvoiceStatus(1)
	mustEq(t, st, err, "DRAFT", "status 1")
	tot, err := InvoiceTotal(1)
	mustEq(t, tot, err, int64(3781), "total 1")
	bal, err := InvoiceBalance(1)
	mustEq(t, bal, err, int64(3781), "balance 1")

	// authorization first
	expectCode(t, "FORBIDDEN", create("VIEWER", "x@y.com", 22, L1), "viewer create")
	expectCode(t, "FORBIDDEN", create("ROOT", "x@y.com", 22, L1), "unknown role")
	expectCode(t, "FORBIDDEN", create("VIEWER", "bad", 99, nil), "role before validation")

	// validation
	for _, e := range []string{"bad-email", "a@b", "a@.com", "a@b.", "@b.com", "a@@b.com", "a b@c.com"} {
		expectCode(t, "VALIDATION", create("ADMIN", e, 22, L1), "email "+e)
	}
	expectCode(t, "VALIDATION", create("ADMIN", "x@y.com", 31, L1), "vat 31")
	expectCode(t, "VALIDATION", create("ADMIN", "x@y.com", -1, L1), "vat -1")
	expectCode(t, "VALIDATION", create("ADMIN", "x@y.com", 22, []Line{}), "no lines")
	expectCode(t, "VALIDATION", create("ADMIN", "x@y.com", 22, []Line{{"A", 0, 100}}), "qty 0")
	expectCode(t, "VALIDATION", create("ADMIN", "x@y.com", 22, []Line{{"A", 10001, 100}}), "qty 10001")
	expectCode(t, "VALIDATION", create("ADMIN", "x@y.com", 22, []Line{{"A", 1, 0}}), "unit 0")
	expectCode(t, "VALIDATION", create("ADMIN", "x@y.com", 22, []Line{{"A", 1, 10000001}}), "unit too big")
	expectCode(t, "VALIDATION", create("ADMIN", "x@y.com", 22, []Line{{"", 1, 100}}), "empty sku")
	many := make([]Line, 51)
	for i := range many {
		many[i] = Line{"A", 1, 1}
	}
	expectCode(t, "VALIDATION", create("ADMIN", "x@y.com", 22, many), "51 lines")

	id, err = CreateInvoice("ADMIN", "b@c.org", 0, []Line{{"X", 3, 100}})
	mustEq(t, id, err, 2, "failed creates must not consume ids")
	tot, err = InvoiceTotal(2)
	mustEq(t, tot, err, int64(300), "total 2")

	// lifecycle
	expectCode(t, "CONFLICT", Pay("ACCOUNTANT", 1, 100), "pay draft")
	expectCode(t, "FORBIDDEN", Issue("VIEWER", 1), "viewer issue")
	expectCode(t, "NOT_FOUND", Issue("ADMIN", 99), "issue unknown")
	expectCode(t, "FORBIDDEN", Issue("VIEWER", 99), "role before existence")
	mustOK(t, Issue("ACCOUNTANT", 1), "issue 1")
	st, err = InvoiceStatus(1)
	mustEq(t, st, err, "ISSUED", "status issued")
	expectCode(t, "CONFLICT", Issue("ADMIN", 1), "double issue")

	expectCode(t, "VALIDATION", Pay("ACCOUNTANT", 1, 0), "pay 0")
	expectCode(t, "VALIDATION", Pay("ACCOUNTANT", 1, -5), "pay negative")
	expectCode(t, "NOT_FOUND", Pay("ACCOUNTANT", 99, -5), "existence before validation")
	expectCode(t, "CONFLICT", Pay("ACCOUNTANT", 1, 5000), "overpay")
	bal, err = InvoiceBalance(1)
	mustEq(t, bal, err, int64(3781), "balance unchanged after overpay")
	mustOK(t, Pay("ACCOUNTANT", 1, 1000), "partial pay")
	st, err = InvoiceStatus(1)
	mustEq(t, st, err, "PARTIALLY_PAID", "partially paid")
	bal, err = InvoiceBalance(1)
	mustEq(t, bal, err, int64(2781), "balance after partial")
	expectCode(t, "CONFLICT", VoidInvoice("ADMIN", 1), "void partially paid")
	mustOK(t, Pay("ADMIN", 1, 2781), "final pay")
	st, err = InvoiceStatus(1)
	mustEq(t, st, err, "PAID", "paid")
	bal, err = InvoiceBalance(1)
	mustEq(t, bal, err, int64(0), "balance 0")
	expectCode(t, "CONFLICT", Pay("ADMIN", 1, 1), "pay paid")

	expectCode(t, "FORBIDDEN", VoidInvoice("ACCOUNTANT", 2), "accountant void")
	mustOK(t, VoidInvoice("ADMIN", 2), "void 2")
	st, err = InvoiceStatus(2)
	mustEq(t, st, err, "VOID", "void status")
	expectCode(t, "CONFLICT", Issue("ADMIN", 2), "issue void")
	expectCode(t, "CONFLICT", VoidInvoice("ADMIN", 2), "double void")

	// rounding half up
	id, err = CreateInvoice("ADMIN", "c@d.net", 10, []Line{{"Y", 1, 1000}})
	mustEq(t, id, err, 3, "create 3")
	tot, err = InvoiceTotal(3)
	mustEq(t, tot, err, int64(1100), "total 3")
	id, err = CreateInvoice("ADMIN", "d@e.io", 5, []Line{{"Z", 1, 333}})
	mustEq(t, id, err, 4, "create 4")
	tot, err = InvoiceTotal(4)
	mustEq(t, tot, err, int64(350), "total 4 (16.65 -> 17)")
	id, err = CreateInvoice("ADMIN", "e@f.io", 10, []Line{{"Q", 1, 5}})
	mustEq(t, id, err, 5, "create 5")
	tot, err = InvoiceTotal(5)
	mustEq(t, tot, err, int64(6), "total 5 (0.5 -> 1)")
	mustOK(t, Issue("ADMIN", 3), "issue 3")
	mustOK(t, Issue("ADMIN", 4), "issue 4")

	// atomic batch
	snapshot := AuditLog()
	expectCode(t, "CONFLICT", PayBatch("ACCOUNTANT", []PayItem{{3, 500}, {4, 350}, {3, 700}}), "batch overpay")
	expectCode(t, "NOT_FOUND", PayBatch("ACCOUNTANT", []PayItem{{3, 100}, {99, 1}}), "batch unknown")
	expectCode(t, "VALIDATION", PayBatch("ACCOUNTANT", []PayItem{{3, 100}, {4, 0}}), "batch zero")
	expectCode(t, "CONFLICT", PayBatch("ACCOUNTANT", []PayItem{{3, 100}, {5, 1}}), "batch draft")
	expectCode(t, "FORBIDDEN", PayBatch("VIEWER", []PayItem{{3, 100}}), "batch viewer")
	expectCode(t, "VALIDATION", PayBatch("ADMIN", []PayItem{}), "batch empty")
	bal, err = InvoiceBalance(3)
	mustEq(t, bal, err, int64(1100), "batch rollback 3")
	bal, err = InvoiceBalance(4)
	mustEq(t, bal, err, int64(350), "batch rollback 4")
	st, err = InvoiceStatus(3)
	mustEq(t, st, err, "ISSUED", "batch rollback status 3")
	if !reflect.DeepEqual(AuditLog(), snapshot) {
		t.Fatalf("failed batches must not write audit entries: %v", AuditLog())
	}
	mustOK(t, PayBatch("ACCOUNTANT", []PayItem{{3, 500}, {4, 350}, {3, 600}}), "batch ok")
	st, err = InvoiceStatus(3)
	mustEq(t, st, err, "PAID", "batch paid 3")
	st, err = InvoiceStatus(4)
	mustEq(t, st, err, "PAID", "batch paid 4")

	// unknown reads
	_, err = InvoiceStatus(42)
	expectCode(t, "NOT_FOUND", err, "status 42")
	_, err = InvoiceTotal(42)
	expectCode(t, "NOT_FOUND", err, "total 42")
	_, err = InvoiceBalance(42)
	expectCode(t, "NOT_FOUND", err, "balance 42")

	// audit
	want := []string{"CREATE:1", "CREATE:2", "ISSUE:1", "PAY:1", "PAY:1", "VOID:2",
		"CREATE:3", "CREATE:4", "CREATE:5", "ISSUE:3", "ISSUE:4",
		"PAY:3", "PAY:4", "PAY:3"}
	got := AuditLog()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("audit: got %v", got)
	}
	got[0] = "TAMPER"
	if !reflect.DeepEqual(AuditLog(), want) {
		t.Fatalf("AuditLog must return a copy")
	}

	// reset
	Reset()
	if len(AuditLog()) != 0 {
		t.Fatalf("reset must clear audit")
	}
	_, err = InvoiceStatus(1)
	expectCode(t, "NOT_FOUND", err, "reset clears invoices")
	id, err = CreateInvoice("ADMIN", "z@z.io", 0, []Line{{"A", 1, 1}})
	mustEq(t, id, err, 1, "reset restarts ids")

	// benchmark (identical workload in every language)
	Reset()
	lines := []Line{{"A", 3, 1999}, {"B", 1, 45000}, {"C", 12, 250}}
	t0 := time.Now()
	for k := 0; k < 2000; k++ {
		i, err := CreateInvoice("ADMIN", "bench@acme.it", 22, lines)
		mustOK(t, err, "bench create")
		mustOK(t, Issue("ACCOUNTANT", i), "bench issue")
		tot, _ := InvoiceTotal(i)
		mustOK(t, Pay("ACCOUNTANT", i, tot/2), "bench pay")
		b, _ := InvoiceBalance(i)
		mustOK(t, PayBatch("ACCOUNTANT", []PayItem{{i, b}}), "bench batch")
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	st, err = InvoiceStatus(2000)
	if err != nil || st != "PAID" || len(AuditLog()) != 8000 {
		t.Fatalf("bench sanity")
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}

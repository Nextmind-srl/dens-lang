import java.util.ArrayList;
import java.util.List;

public class HarnessTest {
    static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }

    interface Op { void run(); }

    static void expect(String code, Op op, String what) {
        try {
            op.run();
        } catch (IllegalArgumentException e) {
            String m = e.getMessage() == null ? "" : e.getMessage();
            check(m.startsWith(code), what + ": want " + code + ", got '" + m + "'");
            return;
        }
        throw new AssertionError(what + ": want " + code + ", got no exception");
    }

    static Solution.Line ln(String sku, int qty, long unit) { return new Solution.Line(sku, qty, unit); }
    static Solution.PayItem pi(int id, long amt) { return new Solution.PayItem(id, amt); }

    public static void main(String[] args) {
        List<Solution.Line> L1 = List.of(ln("A", 2, 1050), ln("B", 1, 999));

        Solution.reset();
        check(Solution.createInvoice("ACCOUNTANT", "anna@acme.it", 22, L1) == 1, "create 1");
        check("DRAFT".equals(Solution.invoiceStatus(1)), "status 1");
        check(Solution.invoiceTotal(1) == 3781L, "total 1");
        check(Solution.invoiceBalance(1) == 3781L, "balance 1");

        expect("FORBIDDEN", () -> Solution.createInvoice("VIEWER", "x@y.com", 22, L1), "viewer create");
        expect("FORBIDDEN", () -> Solution.createInvoice("ROOT", "x@y.com", 22, L1), "unknown role");
        expect("FORBIDDEN", () -> Solution.createInvoice("VIEWER", "bad", 99, List.of()), "role before validation");

        for (String em : new String[]{"bad-email", "a@b", "a@.com", "a@b.", "@b.com", "a@@b.com", "a b@c.com"}) {
            expect("VALIDATION", () -> Solution.createInvoice("ADMIN", em, 22, L1), "email " + em);
        }
        expect("VALIDATION", () -> Solution.createInvoice("ADMIN", "x@y.com", 31, L1), "vat 31");
        expect("VALIDATION", () -> Solution.createInvoice("ADMIN", "x@y.com", -1, L1), "vat -1");
        expect("VALIDATION", () -> Solution.createInvoice("ADMIN", "x@y.com", 22, List.of()), "no lines");
        expect("VALIDATION", () -> Solution.createInvoice("ADMIN", "x@y.com", 22, List.of(ln("A", 0, 100))), "qty 0");
        expect("VALIDATION", () -> Solution.createInvoice("ADMIN", "x@y.com", 22, List.of(ln("A", 10001, 100))), "qty 10001");
        expect("VALIDATION", () -> Solution.createInvoice("ADMIN", "x@y.com", 22, List.of(ln("A", 1, 0))), "unit 0");
        expect("VALIDATION", () -> Solution.createInvoice("ADMIN", "x@y.com", 22, List.of(ln("A", 1, 10000001))), "unit too big");
        expect("VALIDATION", () -> Solution.createInvoice("ADMIN", "x@y.com", 22, List.of(ln("", 1, 100))), "empty sku");
        List<Solution.Line> many = new ArrayList<>();
        for (int k = 0; k < 51; k++) many.add(ln("A", 1, 1));
        expect("VALIDATION", () -> Solution.createInvoice("ADMIN", "x@y.com", 22, many), "51 lines");

        check(Solution.createInvoice("ADMIN", "b@c.org", 0, List.of(ln("X", 3, 100))) == 2, "failed creates must not consume ids");
        check(Solution.invoiceTotal(2) == 300L, "total 2");

        expect("CONFLICT", () -> Solution.pay("ACCOUNTANT", 1, 100), "pay draft");
        expect("FORBIDDEN", () -> Solution.issue("VIEWER", 1), "viewer issue");
        expect("NOT_FOUND", () -> Solution.issue("ADMIN", 99), "issue unknown");
        expect("FORBIDDEN", () -> Solution.issue("VIEWER", 99), "role before existence");
        Solution.issue("ACCOUNTANT", 1);
        check("ISSUED".equals(Solution.invoiceStatus(1)), "status issued");
        expect("CONFLICT", () -> Solution.issue("ADMIN", 1), "double issue");

        expect("VALIDATION", () -> Solution.pay("ACCOUNTANT", 1, 0), "pay 0");
        expect("VALIDATION", () -> Solution.pay("ACCOUNTANT", 1, -5), "pay negative");
        expect("NOT_FOUND", () -> Solution.pay("ACCOUNTANT", 99, -5), "existence before validation");
        expect("CONFLICT", () -> Solution.pay("ACCOUNTANT", 1, 5000), "overpay");
        check(Solution.invoiceBalance(1) == 3781L, "balance unchanged after overpay");
        Solution.pay("ACCOUNTANT", 1, 1000);
        check("PARTIALLY_PAID".equals(Solution.invoiceStatus(1)), "partially paid");
        check(Solution.invoiceBalance(1) == 2781L, "balance after partial");
        expect("CONFLICT", () -> Solution.voidInvoice("ADMIN", 1), "void partially paid");
        Solution.pay("ADMIN", 1, 2781);
        check("PAID".equals(Solution.invoiceStatus(1)), "paid");
        check(Solution.invoiceBalance(1) == 0L, "balance 0");
        expect("CONFLICT", () -> Solution.pay("ADMIN", 1, 1), "pay paid");

        expect("FORBIDDEN", () -> Solution.voidInvoice("ACCOUNTANT", 2), "accountant void");
        Solution.voidInvoice("ADMIN", 2);
        check("VOID".equals(Solution.invoiceStatus(2)), "void status");
        expect("CONFLICT", () -> Solution.issue("ADMIN", 2), "issue void");
        expect("CONFLICT", () -> Solution.voidInvoice("ADMIN", 2), "double void");

        check(Solution.createInvoice("ADMIN", "c@d.net", 10, List.of(ln("Y", 1, 1000))) == 3, "create 3");
        check(Solution.invoiceTotal(3) == 1100L, "total 3");
        check(Solution.createInvoice("ADMIN", "d@e.io", 5, List.of(ln("Z", 1, 333))) == 4, "create 4");
        check(Solution.invoiceTotal(4) == 350L, "total 4 (16.65 -> 17)");
        check(Solution.createInvoice("ADMIN", "e@f.io", 10, List.of(ln("Q", 1, 5))) == 5, "create 5");
        check(Solution.invoiceTotal(5) == 6L, "total 5 (0.5 -> 1)");
        Solution.issue("ADMIN", 3);
        Solution.issue("ADMIN", 4);

        List<String> snapshot = new ArrayList<>(Solution.auditLog());
        expect("CONFLICT", () -> Solution.payBatch("ACCOUNTANT", List.of(pi(3, 500), pi(4, 350), pi(3, 700))), "batch overpay");
        expect("NOT_FOUND", () -> Solution.payBatch("ACCOUNTANT", List.of(pi(3, 100), pi(99, 1))), "batch unknown");
        expect("VALIDATION", () -> Solution.payBatch("ACCOUNTANT", List.of(pi(3, 100), pi(4, 0))), "batch zero");
        expect("CONFLICT", () -> Solution.payBatch("ACCOUNTANT", List.of(pi(3, 100), pi(5, 1))), "batch draft");
        expect("FORBIDDEN", () -> Solution.payBatch("VIEWER", List.of(pi(3, 100))), "batch viewer");
        expect("VALIDATION", () -> Solution.payBatch("ADMIN", List.of()), "batch empty");
        check(Solution.invoiceBalance(3) == 1100L, "batch rollback 3");
        check(Solution.invoiceBalance(4) == 350L, "batch rollback 4");
        check("ISSUED".equals(Solution.invoiceStatus(3)), "batch rollback status 3");
        check(Solution.auditLog().equals(snapshot), "failed batches must not write audit entries");
        Solution.payBatch("ACCOUNTANT", List.of(pi(3, 500), pi(4, 350), pi(3, 600)));
        check("PAID".equals(Solution.invoiceStatus(3)), "batch paid 3");
        check("PAID".equals(Solution.invoiceStatus(4)), "batch paid 4");

        expect("NOT_FOUND", () -> Solution.invoiceStatus(42), "status 42");
        expect("NOT_FOUND", () -> Solution.invoiceTotal(42), "total 42");
        expect("NOT_FOUND", () -> Solution.invoiceBalance(42), "balance 42");

        List<String> want = List.of("CREATE:1", "CREATE:2", "ISSUE:1", "PAY:1", "PAY:1", "VOID:2",
                "CREATE:3", "CREATE:4", "CREATE:5", "ISSUE:3", "ISSUE:4", "PAY:3", "PAY:4", "PAY:3");
        List<String> got = Solution.auditLog();
        check(want.equals(got), "audit: got " + got);
        try { got.add("TAMPER"); } catch (UnsupportedOperationException ignored) { }
        check(want.equals(Solution.auditLog()), "auditLog must return a copy");

        Solution.reset();
        check(Solution.auditLog().isEmpty(), "reset must clear audit");
        expect("NOT_FOUND", () -> Solution.invoiceStatus(1), "reset clears invoices");
        check(Solution.createInvoice("ADMIN", "z@z.io", 0, List.of(ln("A", 1, 1))) == 1, "reset restarts ids");

        Solution.reset();
        List<Solution.Line> bl = List.of(ln("A", 3, 1999), ln("B", 1, 45000), ln("C", 12, 250));
        long t0 = System.nanoTime();
        for (int k = 0; k < 2000; k++) {
            int i = Solution.createInvoice("ADMIN", "bench@acme.it", 22, bl);
            Solution.issue("ACCOUNTANT", i);
            Solution.pay("ACCOUNTANT", i, Solution.invoiceTotal(i) / 2);
            Solution.payBatch("ACCOUNTANT", List.of(pi(i, Solution.invoiceBalance(i))));
        }
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        check("PAID".equals(Solution.invoiceStatus(2000)) && Solution.auditLog().size() == 8000, "bench sanity");
        System.out.printf("RUNTIME_MS=%.3f%n", ms);
    }
}

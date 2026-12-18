public class HarnessTest {
    static void check(long got, long want, String label) {
        if (got != want) {
            throw new AssertionError(label + ": got " + got + " want " + want);
        }
    }
    static void expectErr(Runnable r, String label) {
        try {
            r.run();
        } catch (RuntimeException e) {
            return;
        }
        throw new AssertionError("expected error: " + label);
    }
    public static void main(String[] args) {
        Solution.resetAccounts();
        expectErr(() -> Solution.openAccount("", 100), "empty id");
        expectErr(() -> Solution.openAccount("bad", -1), "negative initial");
        Solution.openAccount("acc1", 1000);
        expectErr(() -> Solution.openAccount("acc1", 0), "duplicate open");

        check(Solution.balance("acc1"), 1000, "balance");
        check(Solution.deposit("acc1", 500), 1500, "deposit");
        expectErr(() -> Solution.deposit("acc1", 0), "zero deposit");
        expectErr(() -> Solution.deposit("missing", 10), "missing deposit");

        check(Solution.withdraw("acc1", 400), 1100, "withdraw");
        expectErr(() -> Solution.withdraw("acc1", 1200), "overdraft");
        expectErr(() -> Solution.withdraw("acc1", -5), "negative withdraw");

        check(Solution.closeAccount("acc1"), 1100, "close");
        expectErr(() -> Solution.closeAccount("acc1"), "double close");
        expectErr(() -> Solution.balance("acc1"), "closed balance");
        expectErr(() -> Solution.deposit("acc1", 10), "closed deposit");
        expectErr(() -> Solution.withdraw("acc1", 10), "closed withdraw");
        expectErr(() -> Solution.openAccount("acc1", 0), "reopen closed");

        Solution.resetAccounts();
        Solution.openAccount("bench", 100);
        long t0 = System.nanoTime();
        long acc = 0;
        for (int i = 0; i < 20000; i++) {
            acc += Solution.deposit("bench", 50);
            acc += Solution.withdraw("bench", 50);
        }
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        if (acc <= 0) throw new AssertionError("bench sanity");
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}
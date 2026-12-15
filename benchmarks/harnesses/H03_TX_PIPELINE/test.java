public class HarnessTest {
    public static void main(String[] args) {
        Solution.Tx[] txs = new Solution.Tx[] {
            new Solution.Tx("1", "EUR", 100.0, "SETTLED"),
            new Solution.Tx("2", "USD", 200.0, "SETTLED"),
            new Solution.Tx("3", "EUR", 500.0, "PENDING"),
            new Solution.Tx("4", "GBP", 300.0, "SETTLED"),
            new Solution.Tx("5", "EUR", -50.0, "SETTLED"),
            new Solution.Tx("6", "USD", 0.0, "SETTLED"),
            new Solution.Tx("7", "EUR", 33.33, "SETTLED"),
        };
        Solution.Summary res = Solution.summarizeLedger(txs);
        if (res.count != 3 || Math.abs(res.total - 327.33) >= 0.01) {
            throw new AssertionError("got " + res.total + " / " + res.count);
        }
        Solution.Summary empty = Solution.summarizeLedger(new Solution.Tx[0]);
        if (empty.count != 0 || empty.total != 0.0) throw new AssertionError("empty");

        Solution.Tx[] big = new Solution.Tx[5000];
        for (int i = 0; i < 5000; i++) {
            if (i % 3 == 0) big[i] = new Solution.Tx("e", "EUR", 100.0, "SETTLED");
            else if (i % 3 == 1) big[i] = new Solution.Tx("u", "USD", 50.0, "SETTLED");
            else big[i] = new Solution.Tx("x", "EUR", 999.0, "FAILED");
        }
        long t0 = System.nanoTime();
        double acc = 0.0;
        for (int r = 0; r < 200; r++) {
            Solution.Summary s = Solution.summarizeLedger(big);
            acc += s.total + s.count;
        }
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        if (acc <= 0) throw new AssertionError("bench");
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}

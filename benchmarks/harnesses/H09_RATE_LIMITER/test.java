public class HarnessTest {
    static void check(int got, int want, String label) {
        if (got != want) {
            throw new AssertionError(label + ": got " + got + " want " + want);
        }
    }
    static void expectErr(Runnable r, String label) {
        try {
            r.run();
        } catch (IllegalArgumentException e) {
            return;
        }
        throw new AssertionError("expected IllegalArgumentException: " + label);
    }
    public static void main(String[] args) {
        check(Solution.checkRateLimit(new long[]{}, 1000, 60, 3), 2, "empty");
        check(Solution.checkRateLimit(new long[]{999, 945, 1005, 940, 1000, 900}, 1000, 60, 5), 1, "boundary");
        check(Solution.checkRateLimit(new long[]{980, 990}, 1000, 60, 3), 0, "last slot");
        check(Solution.checkRateLimit(new long[]{980, 990, 995}, 1000, 60, 3), -1, "full");
        check(Solution.checkRateLimit(new long[]{980, 990, 995, 999}, 1000, 60, 3), -1, "over");

        expectErr(() -> Solution.checkRateLimit(new long[]{100}, 1000, 0, 3), "window=0");
        expectErr(() -> Solution.checkRateLimit(new long[]{100}, 1000, -5, 3), "window<0");
        expectErr(() -> Solution.checkRateLimit(new long[]{100}, 1000, 60, 0), "maxReq=0");

        long[] sample = new long[]{900, 940, 950, 960, 975, 990, 1000, 1010};
        long t0 = System.nanoTime();
        long acc = 0;
        for (int i = 0; i < 20000; i++) {
            acc += Solution.checkRateLimit(sample, 1000, 60, 10);
        }
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        if (acc <= 0) throw new AssertionError("bench sanity");
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}
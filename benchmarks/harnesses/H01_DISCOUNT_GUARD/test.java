public class HarnessTest {
    static void check(double got, double want, String label) {
        if (Math.abs(got - want) >= 0.001) {
            throw new AssertionError(label + ": got " + got + " want " + want);
        }
    }
    public static void main(String[] args) {
        check(Solution.calcDiscount(0.0, "GOLD", false), 0.0, "zero");
        check(Solution.calcDiscount(100.0, "GOLD", false), 80.0, "gold 100");
        check(Solution.calcDiscount(100.0, "SILVER", true), 85.0, "silver vip");
        check(Solution.calcDiscount(600.0, "BRONZE", false), 558.0, "bronze 600");
        check(Solution.calcDiscount(1200.0, "GOLD", true), 840.0, "gold vip 1200");
        check(Solution.calcDiscount(1000.0, "NONE", false), 950.0, "none 1000");
        check(Solution.calcDiscount(123.45, "SILVER", false), 111.11, "rounding");

        boolean negOk = false;
        try {
            Solution.calcDiscount(-5.0, "GOLD", false);
        } catch (IllegalArgumentException e) {
            negOk = true;
        }
        if (!negOk) throw new AssertionError("expected IllegalArgumentException");

        long t0 = System.nanoTime();
        double acc = 0.0;
        for (int i = 0; i < 50000; i++) {
            acc += Solution.calcDiscount(1200.0, "GOLD", true);
        }
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        if (acc <= 0) throw new AssertionError("bench sanity");
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}

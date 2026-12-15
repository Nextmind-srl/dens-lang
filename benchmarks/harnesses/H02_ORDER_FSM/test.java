public class HarnessTest {
    static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
    public static void main(String[] args) {
        check(Solution.canTransition("DRAFT", "PAID"), "draft->paid");
        check(Solution.canTransition("DRAFT", "CANCELLED"), "draft->cancelled");
        check(Solution.canTransition("PAID", "SHIPPED"), "paid->shipped");
        check(Solution.canTransition("PAID", "REFUNDED"), "paid->refunded");
        check(Solution.canTransition("SHIPPED", "DELIVERED"), "shipped->delivered");
        check(Solution.canTransition("DELIVERED", "REFUNDED"), "delivered->refunded");

        check(!Solution.canTransition("DRAFT", "SHIPPED"), "skip paid");
        check(!Solution.canTransition("CANCELLED", "PAID"), "term cancelled");
        check(!Solution.canTransition("REFUNDED", "PAID"), "term refunded");
        check(!Solution.canTransition("PAID", "PAID"), "self loop");
        check(!Solution.canTransition("UNKNOWN", "PAID"), "unknown");

        check("REFUNDED".equals(Solution.applyTransitions("DRAFT", new String[]{"PAID", "SHIPPED", "DELIVERED", "REFUNDED"})), "happy");
        check("DRAFT".equals(Solution.applyTransitions("DRAFT", new String[]{})), "empty");

        boolean f1 = false;
        try { Solution.applyTransitions("DRAFT", new String[]{"PAID", "CANCELLED"}); } catch (IllegalArgumentException e) { f1 = true; }
        check(f1, "paid->cancelled");
        boolean f2 = false;
        try { Solution.applyTransitions("INVALID", new String[]{"PAID"}); } catch (IllegalArgumentException e) { f2 = true; }
        check(f2, "invalid initial");

        long t0 = System.nanoTime();
        String[] steps = new String[]{"PAID", "SHIPPED", "DELIVERED", "REFUNDED"};
        int ok = 0;
        for (int i = 0; i < 20000; i++) {
            if ("REFUNDED".equals(Solution.applyTransitions("DRAFT", steps))) ok++;
        }
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        check(ok == 20000, "bench sanity");
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}

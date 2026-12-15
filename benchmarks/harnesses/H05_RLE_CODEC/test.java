public class HarnessTest {
    static void check(boolean cond, String msg) {
        if (!cond) throw new AssertionError(msg);
    }
    public static void main(String[] args) {
        check("".equals(Solution.rleEncode("")), "empty enc");
        check("".equals(Solution.rleDecode("")), "empty dec");
        check("3A2B1C".equals(Solution.rleEncode("AAABBC")), "basic enc");
        check("AAABBC".equals(Solution.rleDecode("3A2B1C")), "basic dec");
        String longA = "AAAAAAAAAAAAb";
        check("12A1b".equals(Solution.rleEncode(longA)), "multi enc");
        check(longA.equals(Solution.rleDecode("12A1b")), "multi dec");

        boolean f = false;
        try { Solution.rleEncode("AA3B"); } catch (IllegalArgumentException e) { f = true; }
        check(f, "digit enc");

        for (String bad : new String[]{"A3B", "3A12", "0A"}) {
            boolean fb = false;
            try { Solution.rleDecode(bad); } catch (IllegalArgumentException e) { fb = true; }
            check(fb, "bad dec " + bad);
        }

        String payload = "AAAAABBBCCDDDDDDz".repeat(20);
        long t0 = System.nanoTime();
        int acc = 0;
        for (int i = 0; i < 5000; i++) {
            String enc = Solution.rleEncode(payload);
            String dec = Solution.rleDecode(enc);
            acc += dec.length();
        }
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        check(acc == 5000 * payload.length(), "bench");
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}

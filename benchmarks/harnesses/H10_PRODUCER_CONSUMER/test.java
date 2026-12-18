public class HarnessTest {
    static long expectedChecksum(int n) {
        long sum = 0;
        for (int i = 0; i < n; i++) {
            sum += ((long) i * 31L + 17L) % 100003L;
        }
        return sum;
    }
    static void check(int p, int k, int c, int b, long wantCnt) {
        long[] got = Solution.runProducerConsumer(p, k, c, b);
        long wantSum = expectedChecksum((int) wantCnt);
        if (got == null || got.length != 2 || got[0] != wantCnt || got[1] != wantSum) {
            throw new AssertionError("case ("+p+","+k+","+c+","+b+"): got [" +
                (got == null ? "null" : got[0]+","+got[1]) + "] want ["+wantCnt+","+wantSum+"]");
        }
    }
    public static void main(String[] args) {
        check(0, 10, 2, 4, 0);
        check(3, 0, 2, 4, 0);
        check(4, 50, 3, 2, 200);
        check(8, 100, 2, 4, 800);
        check(2, 200, 8, 1, 400);

        long wantBench = expectedChecksum(40000);
        long t0 = System.nanoTime();
        long[] got = Solution.runProducerConsumer(8, 5000, 8, 32);
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        if (got == null || got.length != 2 || got[0] != 40000 || got[1] != wantBench) {
            throw new AssertionError("bench mismatch");
        }
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}
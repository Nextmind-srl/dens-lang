import java.util.Arrays;

public class HarnessTest {
    public static void main(String[] args) {
        int[] res = Solution.countPrimesBatch(new int[]{-5, 0, 1, 2, 10, 100, 1000}, 4);
        int[] want = new int[]{0, 0, 0, 1, 4, 25, 168};
        if (!Arrays.equals(res, want)) throw new AssertionError("got " + Arrays.toString(res));
        if (Solution.countPrimesBatch(new int[0], 2).length != 0) throw new AssertionError("empty");
        int[] w0 = Solution.countPrimesBatch(new int[]{10, 20}, 0);
        if (!Arrays.equals(w0, new int[]{4, 8})) throw new AssertionError("w0");

        int[] benchIn = new int[]{8000, 8000, 8000, 8000, 8000, 8000, 8000, 8000};
        long t0 = System.nanoTime();
        int[] out = Solution.countPrimesBatch(benchIn, 4);
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        if (out.length != 8 || out[0] != 1007 || out[7] != 1007) throw new AssertionError("bench");
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}

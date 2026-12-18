import java.util.*;
import java.util.concurrent.CopyOnWriteArrayList;

public class HarnessTest {
    static void expectErr(Runnable r, String label) {
        try {
            r.run();
        } catch (RuntimeException e) {
            return;
        }
        throw new AssertionError("expected error: " + label);
    }
    public static void main(String[] args) throws Exception {
        Solution.resetLedger(Map.of("A", 1000L, "B", 500L, "C", 200L));
        Solution.transferAtomic(List.of(
            new Solution.TxStep("A", "B", 300),
            new Solution.TxStep("B", "C", 400)
        ));
        if (Solution.getBalance("A") != 700 || Solution.getBalance("B") != 400 || Solution.getBalance("C") != 600) {
            throw new AssertionError("after commit mismatch");
        }

        expectErr(() -> Solution.transferAtomic(List.of(
            new Solution.TxStep("A", "B", 500),
            new Solution.TxStep("B", "C", 2000)
        )), "step 2 overdraft");
        if (Solution.getBalance("A") != 700 || Solution.getBalance("B") != 400 || Solution.getBalance("C") != 600) {
            throw new AssertionError("rollback 1 leaked state");
        }

        expectErr(() -> Solution.transferAtomic(List.of(
            new Solution.TxStep("C", "A", 100),
            new Solution.TxStep("A", "GHOST", 10)
        )), "step 2 missing");
        if (Solution.getBalance("A") != 700 || Solution.getBalance("C") != 600) {
            throw new AssertionError("rollback 2 leaked state");
        }

        expectErr(() -> Solution.transferAtomic(List.of()), "empty steps");
        expectErr(() -> Solution.getBalance("GHOST"), "missing balance");

        long[] st = Solution.getStats();
        if (st[0] != 1700 || st[1] != 1 || st[2] != 3) {
            throw new AssertionError("stats mismatch: " + Arrays.toString(st));
        }

        Solution.resetLedger(Map.of("A", 10000L, "B", 10000L, "C", 10000L, "D", 10000L));
        List<String> errs = new CopyOnWriteArrayList<>();
        List<Thread> threads = new ArrayList<>();
        for (int w = 0; w < 8; w++) {
            final int wid = w;
            threads.add(new Thread(() -> {
                for (int it = 0; it < 125; it++) {
                    try {
                        if (wid % 2 == 0) {
                            Solution.transferAtomic(List.of(
                                new Solution.TxStep("A", "B", 10),
                                new Solution.TxStep("B", "C", 5)
                            ));
                        } else {
                            Solution.transferAtomic(List.of(
                                new Solution.TxStep("C", "B", 5),
                                new Solution.TxStep("B", "A", 10)
                            ));
                        }
                    } catch (Throwable t) {
                        errs.add("worker " + wid + ": " + t);
                    }
                    try {
                        Solution.transferAtomic(List.of(
                            new Solution.TxStep("A", "D", 50),
                            new Solution.TxStep("D", "A", 999999)
                        ));
                        errs.add("worker " + wid + ": expected rollback");
                    } catch (RuntimeException expected) {
                    }
                }
            }));
        }
        long t0 = System.nanoTime();
        for (Thread th : threads) th.start();
        for (Thread th : threads) th.join();
        double ms = (System.nanoTime() - t0) / 1_000_000.0;

        if (!errs.isEmpty()) throw new AssertionError("worker errs: " + errs);
        for (String k : List.of("A", "B", "C", "D")) {
            if (Solution.getBalance(k) != 10000) {
                throw new AssertionError("final " + k + " = " + Solution.getBalance(k));
            }
        }
        long[] fin = Solution.getStats();
        if (fin[0] != 40000 || fin[1] != 1000 || fin[2] != 1000) {
            throw new AssertionError("final stats: " + Arrays.toString(fin));
        }
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}
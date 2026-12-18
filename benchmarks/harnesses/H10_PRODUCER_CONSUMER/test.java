import java.util.*;
import java.util.concurrent.*;
import java.util.concurrent.atomic.AtomicLong;

public class HarnessTest {
    static long expectedChecksum(int n) {
        long sum = 0;
        for (int i = 0; i < n; i++) {
            sum += ((long) i * 31L + 17L) % 100003L;
        }
        return sum;
    }
    public static void main(String[] args) throws Exception {
        Solution.initQueue(2);
        if (!Solution.enqueue(10) || !Solution.enqueue(20)) {
            throw new AssertionError("initial enqueue failed");
        }
        CompletableFuture<Boolean> pushFut = CompletableFuture.supplyAsync(() -> Solution.enqueue(30));
        long[] d1 = Solution.dequeue(), d2 = Solution.dequeue(), d3 = Solution.dequeue();
        if (d1[1] != 1 || d1[0] != 10 || d2[1] != 1 || d2[0] != 20 || d3[1] != 1 || d3[0] != 30) {
            throw new AssertionError("FIFO mismatch");
        }
        if (!pushFut.get()) throw new AssertionError("blocked producer failed");

        Solution.closeQueue();
        Solution.closeQueue();
        if (Solution.enqueue(40)) throw new AssertionError("enqueue after close must fail");
        long[] d4 = Solution.dequeue();
        if (d4[1] != 0 || d4[0] != 0) throw new AssertionError("dequeue after close mismatch");

        Solution.initQueue(32);
        long wantBench = expectedChecksum(40000);
        AtomicLong totalCnt = new AtomicLong(), totalSum = new AtomicLong();
        List<String> errs = new CopyOnWriteArrayList<>();
        List<Thread> pThreads = new ArrayList<>(), cThreads = new ArrayList<>();
        for (int p = 0; p < 8; p++) {
            final int pid = p;
            pThreads.add(new Thread(() -> {
                long base = (long) pid * 5000L;
                for (int k = 0; k < 5000; k++) {
                    if (!Solution.enqueue(base + k)) {
                        errs.add("producer failed");
                        return;
                    }
                }
            }));
        }
        for (int c = 0; c < 8; c++) {
            cThreads.add(new Thread(() -> {
                long lc = 0, ls = 0;
                while (true) {
                    long[] item = Solution.dequeue();
                    if (item[1] == 0) break;
                    lc++;
                    ls += (item[0] * 31L + 17L) % 100003L;
                }
                totalCnt.addAndGet(lc);
                totalSum.addAndGet(ls);
            }));
        }
        long t0 = System.nanoTime();
        for (Thread th : cThreads) th.start();
        for (Thread th : pThreads) th.start();
        for (Thread th : pThreads) th.join();
        Solution.closeQueue();
        for (Thread th : cThreads) th.join();
        double ms = (System.nanoTime() - t0) / 1_000_000.0;

        if (!errs.isEmpty()) throw new AssertionError("errors: " + errs);
        if (totalCnt.get() != 40000 || totalSum.get() != wantBench) {
            throw new AssertionError("stress mismatch: " + totalCnt.get() + "," + totalSum.get());
        }
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}
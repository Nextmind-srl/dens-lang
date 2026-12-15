import java.util.*;

public class BenchRunner {
    public static void main(String[] args) throws Exception {
        long t0 = System.nanoTime();
        ClearingEngine.runAllTests();
        double testMs = (System.nanoTime() - t0) / 1_000_000.0;

        // Stress 1: 50,000 fraud evaluations
        ClearingEngine.PaymentTx sampleTx = new ClearingEngine.PaymentTx(
            "TX-STRESS", "MRC-01", "USD", 18500.0, "DE", 2, 15, ClearingEngine.PaymentState.PendingKYC
        );
        long t1 = System.nanoTime();
        double acc = 0.0;
        for (int i = 0; i < 50000; i++) {
            acc += ClearingEngine.evaluatePayment(sampleTx).feeEur();
        }
        double evalMs = (System.nanoTime() - t1) / 1_000_000.0;

        // Stress 2: Reconciliation over 50,000 txs + 20,000 invoices
        List<ClearingEngine.PaymentTx> bigTxs = new ArrayList<>(50000);
        for (int i = 0; i < 50000; i++) {
            bigTxs.add(new ClearingEngine.PaymentTx(
                String.format("TX-%06d", i), "MRC-01", (i % 2 == 0 ? "EUR" : "USD"),
                1000.0 + (i % 40000), "IT", 3, 12,
                (i % 3 != 0 ? ClearingEngine.PaymentState.Settled : ClearingEngine.PaymentState.Cancelled)
            ));
        }
        List<ClearingEngine.Invoice> bigInvs = new ArrayList<>(20000);
        for (int i = 0; i < 20000; i++) {
            bigInvs.add(new ClearingEngine.Invoice(
                String.format("INV-%06d", i), "MRC-01", 5000.0, 1000.0, 20,
                (i % 2 == 0 ? ClearingEngine.InvoiceState.Overdue : ClearingEngine.InvoiceState.Disputed)
            ));
        }
        long t2 = System.nanoTime();
        ClearingEngine.ReconcileReport rep = ClearingEngine.buildReconciliation(new ClearingEngine.ReconcileReq("MRC-01", bigTxs, bigInvs));
        double recMs = (System.nanoTime() - t2) / 1_000_000.0;

        // Stress 3: 4,000 parallel clearing tasks across 8 workers
        List<ClearingEngine.PaymentTx> parTxs = bigTxs.subList(0, 4000);
        long t3 = System.nanoTime();
        List<String> pres = ClearingEngine.clearPaymentsParallel(parTxs);
        double parMs = (System.nanoTime() - t3) / 1_000_000.0;

        System.out.printf(Locale.ROOT,
            "{\"lang\":\"Java 25 LTS\",\"test_ms\":%.2f,\"eval50k_ms\":%.2f,\"reconcile70k_ms\":%.2f,\"parallel4k_ms\":%.2f,\"total_stress_ms\":%.2f,\"check\":%d}%n",
            testMs, evalMs, recMs, parMs, (evalMs + recMs + parMs), pres.size() + rep.settledCount() + (acc > 0 ? 1 : 0));
    }
}

import java.util.*;
import java.util.concurrent.*;

/**
 * Enterprise FinTech Clearing, Anti-Fraud, Multi-Currency FX & Reconciliation Engine
 * Idiomatic Java 25 equivalent of 04_enterprise_fintech_clearing.dens
 */
public class ClearingEngine {

    public enum PaymentState {
        Draft, PendingKYC, Cancelled, Approved, Rejected, Escalated, Settled, PayFailed, Reversed, Refunded;

        private static final Map<PaymentState, Set<PaymentState>> TRANSITIONS = Map.of(
            Draft, Set.of(PendingKYC, Cancelled),
            PendingKYC, Set.of(Approved, Rejected, Escalated),
            Escalated, Set.of(Approved, Rejected),
            Approved, Set.of(Settled, PayFailed),
            PayFailed, Set.of(PendingKYC, Reversed),
            Settled, Set.of(Refunded)
        );

        public void canTransition(PaymentState to) {
            if (!TRANSITIONS.getOrDefault(this, Set.of()).contains(to)) {
                throw new IllegalArgumentException("invalid PaymentState transition: " + this + " -> " + to);
            }
        }
    }

    public enum InvoiceState {
        Issued, PartPaid, InvPaid, Overdue, Disputed, WrittenOff;

        private static final Map<InvoiceState, Set<InvoiceState>> TRANSITIONS = Map.of(
            Issued, Set.of(PartPaid, InvPaid, Overdue, Disputed),
            PartPaid, Set.of(InvPaid, Overdue),
            Overdue, Set.of(InvPaid, WrittenOff),
            Disputed, Set.of(Issued, WrittenOff)
        );

        public void canTransition(InvoiceState to) {
            if (!TRANSITIONS.getOrDefault(this, Set.of()).contains(to)) {
                throw new IllegalArgumentException("invalid InvoiceState transition: " + this + " -> " + to);
            }
        }
    }

    public enum RiskTier {
        RiskLow, RiskMed, RiskHigh, RiskBlocked;

        private static final Map<RiskTier, Set<RiskTier>> TRANSITIONS = Map.of(
            RiskLow, Set.of(RiskMed, RiskHigh),
            RiskMed, Set.of(RiskLow, RiskHigh, RiskBlocked),
            RiskHigh, Set.of(RiskMed, RiskBlocked)
        );

        public void canTransition(RiskTier to) {
            if (!TRANSITIONS.getOrDefault(this, Set.of()).contains(to)) {
                throw new IllegalArgumentException("invalid RiskTier transition: " + this + " -> " + to);
            }
        }
    }

    public record Merchant(String id, String name, String email, String country, double dailyLimitEur, int kycLevel, boolean active) {
        public void validate() {
            if (id == null || id.length() <= 2) throw new IllegalArgumentException("id length must be > 2");
            if (name == null || name.length() <= 2) throw new IllegalArgumentException("name length must be > 2");
            if (email == null || !email.contains("@") || !email.contains(".")) throw new IllegalArgumentException("invalid email");
            if (country == null || country.length() < 2) throw new IllegalArgumentException("country length must be >= 2");
            if (dailyLimitEur <= 0) throw new IllegalArgumentException("dailyLimitEur must be > 0");
            if (kycLevel < 1 || kycLevel > 3) throw new IllegalArgumentException("kycLevel out of range [1..3]");
        }
    }

    public record Counterparty(String iban, String bic, String country, boolean sanctioned) {
        public void validate() {
            if (iban == null || iban.length() <= 10) throw new IllegalArgumentException("iban length must be > 10");
            if (bic == null || bic.length() < 8) throw new IllegalArgumentException("bic length must be >= 8");
            if (country == null || country.length() < 2) throw new IllegalArgumentException("country length must be >= 2");
        }
    }

    public record PaymentTx(String txId, String merchantId, String currency, double amount, String country, int kycLevel, int hourUtc, PaymentState status) {
        public void validate() {
            if (txId == null || txId.length() <= 3) throw new IllegalArgumentException("txId length must be > 3");
            if (merchantId == null || merchantId.length() <= 2) throw new IllegalArgumentException("merchantId length must be > 2");
            if (currency == null || currency.length() < 3) throw new IllegalArgumentException("currency length must be >= 3");
            if (amount <= 0) throw new IllegalArgumentException("amount must be > 0");
            if (country == null || country.length() < 2) throw new IllegalArgumentException("country length must be >= 2");
            if (kycLevel < 1 || kycLevel > 3) throw new IllegalArgumentException("kycLevel out of range [1..3]");
            if (hourUtc < 0 || hourUtc > 23) throw new IllegalArgumentException("hourUtc out of range [0..23]");
            if (status == null) throw new IllegalArgumentException("invalid status");
        }
    }

    public record Invoice(String invId, String merchantId, double amountEur, double paidEur, int daysLate, InvoiceState status) {
        public void validate() {
            if (invId == null || invId.length() <= 3) throw new IllegalArgumentException("invId length must be > 3");
            if (merchantId == null || merchantId.length() <= 2) throw new IllegalArgumentException("merchantId length must be > 2");
            if (amountEur <= 0) throw new IllegalArgumentException("amountEur must be > 0");
            if (paidEur < 0) throw new IllegalArgumentException("paidEur must be >= 0");
            if (daysLate < 0 || daysLate > 3650) throw new IllegalArgumentException("daysLate out of range");
            if (status == null) throw new IllegalArgumentException("invalid status");
        }
    }

    public record FXQuote(String pair, double rate, double spreadBps) {}
    public record FraudResult(String txId, int score, RiskTier tier, double feeEur, double eurAmount, boolean approved) {}
    public record TransitionReq(String txId, PaymentState from, PaymentState to) {
        public void validate() {
            if (txId == null || txId.length() <= 3) throw new IllegalArgumentException("txId length must be > 3");
            if (from == null || to == null) throw new IllegalArgumentException("missing state");
        }
    }
    public record TransitionRes(String txId, PaymentState from, PaymentState to, boolean ok) {}
    public record ReconcileReq(String merchantId, List<PaymentTx> txs, List<Invoice> invoices) {
        public void validate() {
            if (merchantId == null || merchantId.length() <= 2) throw new IllegalArgumentException("merchantId length must be > 2");
        }
    }
    public record ReconcileReport(String merchantId, double settledEur, int settledCount, int highRiskCount, double overdueEur, double disputedEur, double netCoveragePct) {}

    private record CacheEntry(FXQuote val, long expNanos) {}
    private static final ConcurrentHashMap<String, CacheEntry> FX_CACHE = new ConcurrentHashMap<>();
    private static final long FX_TTL_NANOS = TimeUnit.MINUTES.toNanos(5);

    public static FXQuote getFXQuote(String pair) {
        long now = System.nanoTime();
        CacheEntry hit = FX_CACHE.get(pair);
        if (hit != null && now < hit.expNanos()) {
            return hit.val();
        }
        String p = pair.trim().toUpperCase(Locale.ROOT);
        FXQuote q = switch (p) {
            case "EUR/EUR" -> new FXQuote("EUR/EUR", 1.0, 0.0);
            case "USD/EUR" -> new FXQuote("USD/EUR", 0.92, 15.0);
            case "GBP/EUR" -> new FXQuote("GBP/EUR", 1.17, 20.0);
            case "CHF/EUR" -> new FXQuote("CHF/EUR", 1.06, 12.0);
            case "JPY/EUR" -> new FXQuote("JPY/EUR", 0.0061, 25.0);
            default -> throw new IllegalArgumentException("unsupported fx pair: " + p);
        };
        FX_CACHE.put(pair, new CacheEntry(q, now + FX_TTL_NANOS));
        return q;
    }

    public static double convertToEUR(double amount, String currency) {
        FXQuote q = getFXQuote(currency.toUpperCase(Locale.ROOT) + "/EUR");
        double gross = amount * q.rate();
        double spread = gross * (q.spreadBps() / 10000.0);
        return Math.round((gross - spread) * 100.0) / 100.0;
    }

    public static int countryRiskPoints(String country) {
        String c = country.toUpperCase(Locale.ROOT);
        if (c.equals("KP") || c.equals("IR") || c.equals("SY")) return 85;
        if (c.equals("KY") || c.equals("PA") || c.equals("VG")) return 40;
        if (c.equals("IT") || c.equals("DE") || c.equals("FR") || c.equals("CH")) return 5;
        return 20;
    }

    public static int amountRiskPoints(double eur) {
        if (eur >= 100000) return 45;
        if (eur >= 25000) return 25;
        if (eur >= 5000) return 10;
        return 0;
    }

    public static RiskTier classifyRisk(int score) {
        if (score >= 80) return RiskTier.RiskBlocked;
        if (score >= 55) return RiskTier.RiskHigh;
        if (score >= 30) return RiskTier.RiskMed;
        return RiskTier.RiskLow;
    }

    public static double calcFeeBps(RiskTier tier, int kycLevel) {
        if (tier == RiskTier.RiskBlocked) return 0.0;
        if (tier == RiskTier.RiskHigh) return 145.0;
        if (tier == RiskTier.RiskMed && kycLevel < 2) return 95.0;
        if (tier == RiskTier.RiskMed) return 65.0;
        return 35.0;
    }

    public static FraudResult evaluatePayment(PaymentTx tx) {
        tx.validate();
        double eur = convertToEUR(tx.amount(), tx.currency());
        int score = countryRiskPoints(tx.country()) + amountRiskPoints(eur);
        if (tx.kycLevel() == 1) score += 15;
        if (tx.hourUtc() < 5 || tx.hourUtc() > 22) score += 10;
        if (score > 100) score = 100;
        RiskTier tier = classifyRisk(score);
        double bps = calcFeeBps(tier, tx.kycLevel());
        double fee = Math.round(eur * (bps / 10000.0) * 100.0) / 100.0;
        return new FraudResult(tx.txId(), score, tier, fee, eur, tier != RiskTier.RiskBlocked);
    }

    public static TransitionRes applyTransition(TransitionReq req) {
        req.validate();
        req.from().canTransition(req.to());
        return new TransitionRes(req.txId(), req.from(), req.to(), true);
    }

    public static double txEurSafe(PaymentTx tx) {
        try {
            return convertToEUR(tx.amount(), tx.currency());
        } catch (Exception e) {
            return 0.0;
        }
    }

    public static ReconcileReport buildReconciliation(ReconcileReq req) {
        req.validate();
        double setVol = 0.0;
        int setCnt = 0;
        int hiCnt = 0;
        for (PaymentTx tx : req.txs()) {
            if (tx.status() == PaymentState.Settled) {
                setVol += txEurSafe(tx);
                setCnt++;
            }
            if (tx.amount() >= 25000) hiCnt++;
        }
        double ovBal = 0.0;
        double dispBal = 0.0;
        for (Invoice inv : req.invoices()) {
            if (inv.status() == InvoiceState.Overdue) ovBal += (inv.amountEur() - inv.paidEur());
            if (inv.status() == InvoiceState.Disputed) dispBal += (inv.amountEur() - inv.paidEur());
        }
        double denom = ovBal + dispBal + setVol;
        double cov = denom > 0 ? Math.round((setVol / denom) * 10000.0) / 100.0 : 100.0;
        return new ReconcileReport(req.merchantId(), setVol, setCnt, hiCnt, ovBal, dispBal, cov);
    }

    public static String settleSingleTx(PaymentTx tx) {
        tx.validate();
        if (tx.txId().contains("TIMEOUT")) throw new RuntimeException("clearing house unavailable");
        FraudResult res = evaluatePayment(tx);
        if (!res.approved()) throw new RuntimeException("tx " + tx.txId() + " blocked by fraud engine");
        return String.format(Locale.ROOT, "SETTLED:%s:%.2fEUR:fee=%.2f", tx.txId(), res.eurAmount(), res.feeEur());
    }

    public static List<String> clearPaymentsParallel(List<PaymentTx> txs) throws Exception {
        ExecutorService pool = Executors.newFixedThreadPool(8);
        try {
            List<Future<String>> futures = new ArrayList<>(txs.size());
            for (PaymentTx tx : txs) {
                futures.add(pool.submit(() -> {
                    RuntimeException lastErr = null;
                    for (int att = 0; att < 3; att++) {
                        try {
                            return settleSingleTx(tx);
                        } catch (RuntimeException e) {
                            lastErr = e;
                            if (att + 1 < 3) Thread.sleep(10);
                        }
                    }
                    throw lastErr;
                }));
            }
            List<String> out = new ArrayList<>(txs.size());
            for (Future<String> f : futures) {
                out.add(f.get(2, TimeUnit.SECONDS));
            }
            return out;
        } finally {
            pool.shutdown();
        }
    }

    public static void verifyAuditChunk(List<String> ids) {
        if (ids.isEmpty()) throw new IllegalArgumentException("empty chunk");
        for (String id : ids) {
            if (id.startsWith("BAD")) throw new IllegalArgumentException("corrupt audit id");
        }
    }

    public static int dispatchAuditBatches(List<String> ids) {
        for (int i = 0; i < ids.size(); i += 4) {
            verifyAuditChunk(ids.subList(i, Math.min(i + 4, ids.size())));
        }
        int total = 0;
        for (int k = 0; k < ids.size(); k++) total++;
        return total;
    }

    public static int dispatchHttp(String method, String path, Map<String, String> params) {
        try {
            if (method.equals("GET") && path.equals("/api/fx/rate")) {
                getFXQuote(params.getOrDefault("pair", ""));
                return 200;
            }
            if (method.equals("POST") && path.equals("/api/payments/transition")) {
                applyTransition(new TransitionReq(params.get("txId"), PaymentState.valueOf(params.get("from")), PaymentState.valueOf(params.get("to"))));
                return 200;
            }
            return 404;
        } catch (Exception e) {
            return 400;
        }
    }

    public static void runAllTests() throws Exception {
        // 1. Validation & FSM
        new Merchant("MRC-01", "Nextmind Treasury", "ops@nextmind.it", "IT", 500000, 3, true).validate();
        boolean threw = false;
        try { new Merchant("M", "A", "invalid", "I", -10, 9, true).validate(); } catch (IllegalArgumentException e) { threw = true; }
        if (!threw) throw new AssertionError("expected validation error");
        new Counterparty("IT60X0542811101000000123456", "BCITITMM", "IT", false).validate();
        PaymentState.Draft.canTransition(PaymentState.PendingKYC);
        PaymentState.PendingKYC.canTransition(PaymentState.Approved);
        PaymentState.Approved.canTransition(PaymentState.Settled);
        threw = false;
        try { PaymentState.Draft.canTransition(PaymentState.Settled); } catch (IllegalArgumentException e) { threw = true; }
        if (!threw) throw new AssertionError("expected FSM error");
        InvoiceState.Issued.canTransition(InvoiceState.Overdue);

        // 2. Fraud & FX
        if (getFXQuote("USD/EUR").rate() != 0.92) throw new AssertionError("fx mismatch");
        if (getFXQuote("USD/EUR").rate() != 0.92) throw new AssertionError("memo fx mismatch");
        FraudResult rOk = evaluatePayment(new PaymentTx("TX-1001", "MRC-01", "EUR", 1200, "IT", 3, 14, PaymentState.PendingKYC));
        if (!rOk.approved() || rOk.tier() != RiskTier.RiskLow) throw new AssertionError("low risk expected");
        FraudResult rBad = evaluatePayment(new PaymentTx("TX-9999", "MRC-01", "USD", 150000, "KP", 1, 2, PaymentState.PendingKYC));
        if (rBad.approved() || rBad.tier() != RiskTier.RiskBlocked) throw new AssertionError("blocked expected");

        // 3. Reconciliation
        List<PaymentTx> txs = List.of(
            new PaymentTx("TX-01", "MRC-01", "EUR", 10000, "IT", 3, 10, PaymentState.Settled),
            new PaymentTx("TX-02", "MRC-01", "EUR", 30000, "DE", 3, 11, PaymentState.Settled),
            new PaymentTx("TX-03", "MRC-01", "EUR", 5000, "FR", 2, 12, PaymentState.Cancelled)
        );
        List<Invoice> invs = List.of(
            new Invoice("INV-01", "MRC-01", 8000, 2000, 30, InvoiceState.Overdue),
            new Invoice("INV-02", "MRC-01", 4000, 0, 10, InvoiceState.Disputed)
        );
        ReconcileReport rep = buildReconciliation(new ReconcileReq("MRC-01", txs, invs));
        if (rep.settledEur() != 40000 || rep.settledCount() != 2 || rep.highRiskCount() != 1 || rep.netCoveragePct() != 80.0) {
            throw new AssertionError("reconcile mismatch: " + rep);
        }

        // 4. Parallel clearing & batch
        List<PaymentTx> ptxs = List.of(
            new PaymentTx("TX-A1", "MRC-01", "EUR", 500, "IT", 3, 10, PaymentState.Approved),
            new PaymentTx("TX-A2", "MRC-01", "USD", 1000, "DE", 3, 11, PaymentState.Approved),
            new PaymentTx("TX-A3", "MRC-01", "GBP", 800, "FR", 2, 14, PaymentState.Approved),
            new PaymentTx("TX-A4", "MRC-01", "CHF", 400, "CH", 3, 15, PaymentState.Approved)
        );
        List<String> pres = clearPaymentsParallel(ptxs);
        if (pres.size() != 4 || !pres.get(0).startsWith("SETTLED:TX-A1")) throw new AssertionError("parallel clearing failed");
        if (dispatchAuditBatches(List.of("A1","A2","A3","A4","A5","A6","A7","A8","A9")) != 9) throw new AssertionError("batch failed");

        // 5. HTTP
        if (dispatchHttp("GET", "/api/fx/rate", Map.of("pair", "GBP/EUR")) != 200) throw new AssertionError("http fx failed");
        if (dispatchHttp("POST", "/api/payments/transition", Map.of("txId", "TX-2001", "from", "Draft", "to", "Settled")) != 400) throw new AssertionError("http 400 expected");
        if (dispatchHttp("POST", "/api/payments/transition", Map.of("txId", "TX-2001", "from", "PendingKYC", "to", "Approved")) != 200) throw new AssertionError("http 200 expected");
    }

    public static void main(String[] args) throws Exception {
        runAllTests();
        System.out.println("JAVA TESTS PASS");
    }
}

"""
Enterprise FinTech Clearing, Anti-Fraud, Multi-Currency FX & Reconciliation Engine
Idiomatic Python 3.13 equivalent of 04_enterprise_fintech_clearing.dens
"""
from __future__ import annotations
from concurrent.futures import ThreadPoolExecutor, TimeoutError as FuturesTimeout
from dataclasses import dataclass, asdict
from enum import Enum
from http.server import BaseHTTPRequestHandler
import io
import json
import threading
import time
from typing import Dict, List, Tuple
from urllib.parse import parse_qs, urlparse


class PaymentState(str, Enum):
    DRAFT = "Draft"
    PENDING_KYC = "PendingKYC"
    CANCELLED = "Cancelled"
    APPROVED = "Approved"
    REJECTED = "Rejected"
    ESCALATED = "Escalated"
    SETTLED = "Settled"
    PAY_FAILED = "PayFailed"
    REVERSED = "Reversed"
    REFUNDED = "Refunded"


PAYMENT_TRANSITIONS: Dict[PaymentState, Tuple[PaymentState, ...]] = {
    PaymentState.DRAFT: (PaymentState.PENDING_KYC, PaymentState.CANCELLED),
    PaymentState.PENDING_KYC: (PaymentState.APPROVED, PaymentState.REJECTED, PaymentState.ESCALATED),
    PaymentState.ESCALATED: (PaymentState.APPROVED, PaymentState.REJECTED),
    PaymentState.APPROVED: (PaymentState.SETTLED, PaymentState.PAY_FAILED),
    PaymentState.PAY_FAILED: (PaymentState.PENDING_KYC, PaymentState.REVERSED),
    PaymentState.SETTLED: (PaymentState.REFUNDED,),
}


def can_transition_payment(src: PaymentState, dst: PaymentState) -> None:
    if dst not in PAYMENT_TRANSITIONS.get(src, ()):
        raise ValueError(f"invalid PaymentState transition: {src.value} -> {dst.value}")


class InvoiceState(str, Enum):
    ISSUED = "Issued"
    PART_PAID = "PartPaid"
    INV_PAID = "InvPaid"
    OVERDUE = "Overdue"
    DISPUTED = "Disputed"
    WRITTEN_OFF = "WrittenOff"


INVOICE_TRANSITIONS: Dict[InvoiceState, Tuple[InvoiceState, ...]] = {
    InvoiceState.ISSUED: (InvoiceState.PART_PAID, InvoiceState.INV_PAID, InvoiceState.OVERDUE, InvoiceState.DISPUTED),
    InvoiceState.PART_PAID: (InvoiceState.INV_PAID, InvoiceState.OVERDUE),
    InvoiceState.OVERDUE: (InvoiceState.INV_PAID, InvoiceState.WRITTEN_OFF),
    InvoiceState.DISPUTED: (InvoiceState.ISSUED, InvoiceState.WRITTEN_OFF),
}


def can_transition_invoice(src: InvoiceState, dst: InvoiceState) -> None:
    if dst not in INVOICE_TRANSITIONS.get(src, ()):
        raise ValueError(f"invalid InvoiceState transition: {src.value} -> {dst.value}")


class RiskTier(str, Enum):
    RISK_LOW = "RiskLow"
    RISK_MED = "RiskMed"
    RISK_HIGH = "RiskHigh"
    RISK_BLOCKED = "RiskBlocked"


RISK_TRANSITIONS: Dict[RiskTier, Tuple[RiskTier, ...]] = {
    RiskTier.RISK_LOW: (RiskTier.RISK_MED, RiskTier.RISK_HIGH),
    RiskTier.RISK_MED: (RiskTier.RISK_LOW, RiskTier.RISK_HIGH, RiskTier.RISK_BLOCKED),
    RiskTier.RISK_HIGH: (RiskTier.RISK_MED, RiskTier.RISK_BLOCKED),
}


@dataclass
class Merchant:
    id: str
    name: str
    email: str
    country: str
    dailyLimitEur: float
    kycLevel: int
    active: bool

    def validate(self) -> None:
        if len(self.id) <= 2:
            raise ValueError("id length must be > 2")
        if len(self.name) <= 2:
            raise ValueError("name length must be > 2")
        if "@" not in self.email or "." not in self.email:
            raise ValueError(f"invalid email: {self.email}")
        if len(self.country) < 2:
            raise ValueError("country length must be >= 2")
        if self.dailyLimitEur <= 0:
            raise ValueError("dailyLimitEur must be > 0")
        if not (1 <= self.kycLevel <= 3):
            raise ValueError("kycLevel out of range [1..3]")


@dataclass
class Counterparty:
    iban: str
    bic: str
    country: str
    sanctioned: bool

    def validate(self) -> None:
        if len(self.iban) <= 10:
            raise ValueError("iban length must be > 10")
        if len(self.bic) < 8:
            raise ValueError("bic length must be >= 8")
        if len(self.country) < 2:
            raise ValueError("country length must be >= 2")


@dataclass
class PaymentTx:
    txId: str
    merchantId: str
    currency: str
    amount: float
    country: str
    kycLevel: int
    hourUtc: int
    status: PaymentState

    def validate(self) -> None:
        if len(self.txId) <= 3:
            raise ValueError("txId length must be > 3")
        if len(self.merchantId) <= 2:
            raise ValueError("merchantId length must be > 2")
        if len(self.currency) < 3:
            raise ValueError("currency length must be >= 3")
        if self.amount <= 0:
            raise ValueError("amount must be > 0")
        if len(self.country) < 2:
            raise ValueError("country length must be >= 2")
        if not (1 <= self.kycLevel <= 3):
            raise ValueError("kycLevel out of range [1..3]")
        if not (0 <= self.hourUtc <= 23):
            raise ValueError("hourUtc out of range [0..23]")
        if not isinstance(self.status, PaymentState):
            raise ValueError("invalid PaymentState")


@dataclass
class Invoice:
    invId: str
    merchantId: str
    amountEur: float
    paidEur: float
    daysLate: int
    status: InvoiceState

    def validate(self) -> None:
        if len(self.invId) <= 3:
            raise ValueError("invId length must be > 3")
        if len(self.merchantId) <= 2:
            raise ValueError("merchantId length must be > 2")
        if self.amountEur <= 0:
            raise ValueError("amountEur must be > 0")
        if self.paidEur < 0:
            raise ValueError("paidEur must be >= 0")
        if not (0 <= self.daysLate <= 3650):
            raise ValueError("daysLate out of range")
        if not isinstance(self.status, InvoiceState):
            raise ValueError("invalid InvoiceState")


@dataclass
class FXQuote:
    pair: str
    rate: float
    spreadBps: float


@dataclass
class FraudResult:
    txId: str
    score: int
    tier: RiskTier
    feeEur: float
    eurAmount: float
    approved: bool


@dataclass
class TransitionReq:
    txId: str
    src: PaymentState
    dst: PaymentState

    def validate(self) -> None:
        if len(self.txId) <= 3:
            raise ValueError("txId length must be > 3")


@dataclass
class TransitionRes:
    txId: str
    src: PaymentState
    dst: PaymentState
    ok: bool


@dataclass
class ReconcileReq:
    merchantId: str
    txs: List[PaymentTx]
    invoices: List[Invoice]

    def validate(self) -> None:
        if len(self.merchantId) <= 2:
            raise ValueError("merchantId length must be > 2")


@dataclass
class ReconcileReport:
    merchantId: str
    settledEur: float
    settledCount: int
    highRiskCount: int
    overdueEur: float
    disputedEur: float
    netCoveragePct: float


# Thread-safe 5-minute TTL cache for FX rates
_fx_lock = threading.RLock()
_fx_cache: Dict[str, Tuple[FXQuote, float]] = {}
_FX_TTL_SEC = 300.0


def get_fx_quote(pair: str) -> FXQuote:
    now = time.monotonic()
    with _fx_lock:
        hit = _fx_cache.get(pair)
        if hit is not None and now < hit[1]:
            return hit[0]
    p = pair.strip().upper()
    rates = {
        "EUR/EUR": FXQuote("EUR/EUR", 1.0, 0.0),
        "USD/EUR": FXQuote("USD/EUR", 0.92, 15.0),
        "GBP/EUR": FXQuote("GBP/EUR", 1.17, 20.0),
        "CHF/EUR": FXQuote("CHF/EUR", 1.06, 12.0),
        "JPY/EUR": FXQuote("JPY/EUR", 0.0061, 25.0),
    }
    if p not in rates:
        raise ValueError(f"unsupported fx pair: {p}")
    q = rates[p]
    with _fx_lock:
        _fx_cache[pair] = (q, now + _FX_TTL_SEC)
    return q


def convert_to_eur(amount: float, currency: str) -> float:
    q = get_fx_quote(currency.upper() + "/EUR")
    gross = amount * q.rate
    spread = gross * (q.spreadBps / 10000.0)
    return round(gross - spread, 2)


def country_risk_points(country: str) -> int:
    c = country.upper()
    if c in ("KP", "IR", "SY"):
        return 85
    if c in ("KY", "PA", "VG"):
        return 40
    if c in ("IT", "DE", "FR", "CH"):
        return 5
    return 20


def amount_risk_points(eur: float) -> int:
    if eur >= 100000:
        return 45
    if eur >= 25000:
        return 25
    if eur >= 5000:
        return 10
    return 0


def classify_risk(score: int) -> RiskTier:
    if score >= 80:
        return RiskTier.RISK_BLOCKED
    if score >= 55:
        return RiskTier.RISK_HIGH
    if score >= 30:
        return RiskTier.RISK_MED
    return RiskTier.RISK_LOW


def calc_fee_bps(tier: RiskTier, kyc_level: int) -> float:
    if tier == RiskTier.RISK_BLOCKED:
        return 0.0
    if tier == RiskTier.RISK_HIGH:
        return 145.0
    if tier == RiskTier.RISK_MED and kyc_level < 2:
        return 95.0
    if tier == RiskTier.RISK_MED:
        return 65.0
    return 35.0


def evaluate_payment(tx: PaymentTx) -> FraudResult:
    tx.validate()
    eur = convert_to_eur(tx.amount, tx.currency)
    score = country_risk_points(tx.country) + amount_risk_points(eur)
    if tx.kycLevel == 1:
        score += 15
    if tx.hourUtc < 5 or tx.hourUtc > 22:
        score += 10
    if score > 100:
        score = 100
    tier = classify_risk(score)
    bps = calc_fee_bps(tier, tx.kycLevel)
    fee = round(eur * (bps / 10000.0), 2)
    return FraudResult(tx.txId, score, tier, fee, eur, tier != RiskTier.RISK_BLOCKED)


def apply_transition(req: TransitionReq) -> TransitionRes:
    req.validate()
    can_transition_payment(req.src, req.dst)
    return TransitionRes(req.txId, req.src, req.dst, True)


def tx_eur_safe(tx: PaymentTx) -> float:
    try:
        return convert_to_eur(tx.amount, tx.currency)
    except Exception:
        return 0.0


def build_reconciliation(req: ReconcileReq) -> ReconcileReport:
    req.validate()
    set_vol = sum(tx_eur_safe(t) for t in req.txs if t.status == PaymentState.SETTLED)
    set_cnt = sum(1 for t in req.txs if t.status == PaymentState.SETTLED)
    hi_cnt = sum(1 for t in req.txs if t.amount >= 25000)
    ov_bal = sum(i.amountEur - i.paidEur for i in req.invoices if i.status == InvoiceState.OVERDUE)
    disp_bal = sum(i.amountEur - i.paidEur for i in req.invoices if i.status == InvoiceState.DISPUTED)
    denom = ov_bal + disp_bal + set_vol
    cov = round((set_vol / denom) * 100.0, 2) if denom > 0 else 100.0
    return ReconcileReport(req.merchantId, set_vol, set_cnt, hi_cnt, ov_bal, disp_bal, cov)


def settle_single_tx(tx: PaymentTx) -> str:
    tx.validate()
    if "TIMEOUT" in tx.txId:
        raise RuntimeError("clearing house unavailable")
    res = evaluate_payment(tx)
    if not res.approved:
        raise RuntimeError(f"tx {tx.txId} blocked by fraud engine (score={res.score})")
    return f"SETTLED:{tx.txId}:{res.eurAmount:.2f}EUR:fee={res.feeEur:.2f}"


def clear_payments_parallel(txs: List[PaymentTx]) -> List[str]:
    def worker(tx: PaymentTx) -> str:
        last_err = None
        for att in range(3):
            try:
                return settle_single_tx(tx)
            except Exception as e:
                last_err = e
                if att + 1 < 3:
                    time.sleep(0.01)
        raise last_err  # type: ignore

    with ThreadPoolExecutor(max_workers=8) as pool:
        futs = [pool.submit(worker, tx) for tx in txs]
        return [f.result(timeout=2.0) for f in futs]


def verify_audit_chunk(ids: List[str]) -> None:
    if not ids:
        raise ValueError("empty chunk")
    for aid in ids:
        if aid.startswith("BAD"):
            raise ValueError("corrupt audit id")


def dispatch_audit_batches(ids: List[str]) -> int:
    for i in range(0, len(ids), 4):
        verify_audit_chunk(ids[i:i + 4])
    total = 0
    for _ in range(len(ids)):
        total += 1
    return total


def dispatch_http(method: str, raw_url: str, body: str = "") -> Tuple[int, dict]:
    parsed = urlparse(raw_url)
    path = parsed.path
    try:
        if method == "GET" and path == "/api/fx/rate":
            pair = parse_qs(parsed.query).get("pair", [""])[0]
            return 200, asdict(get_fx_quote(pair))
        if method == "POST" and path == "/api/payments/score":
            d = json.loads(body)
            d["status"] = PaymentState(d["status"])
            res = evaluate_payment(PaymentTx(**d))
            out = asdict(res)
            out["tier"] = res.tier.value
            return 200, out
        if method == "POST" and path == "/api/payments/transition":
            d = json.loads(body)
            res = apply_transition(TransitionReq(d["txId"], PaymentState(d["from"]), PaymentState(d["to"])))
            return 200, {"txId": res.txId, "from": res.src.value, "to": res.dst.value, "ok": res.ok}
        if method == "POST" and path == "/api/invoices/reconcile":
            d = json.loads(body)
            txs = [PaymentTx(**{**x, "status": PaymentState(x["status"])}) for x in d["txs"]]
            invs = [Invoice(**{**x, "status": InvoiceState(x["status"])}) for x in d["invoices"]]
            return 200, asdict(build_reconciliation(ReconcileReq(d["merchantId"], txs, invs)))
        return 404, {"error": "not found"}
    except Exception as e:
        return 400, {"error": str(e)}


def run_all_tests() -> None:
    # 1. Validation & FSM
    Merchant("MRC-01", "Nextmind Treasury", "ops@nextmind.it", "IT", 500000, 3, True).validate()
    try:
        Merchant("M", "A", "invalid", "I", -10, 9, True).validate()
        raise AssertionError("expected error")
    except ValueError:
        pass
    Counterparty("IT60X0542811101000000123456", "BCITITMM", "IT", False).validate()
    can_transition_payment(PaymentState.DRAFT, PaymentState.PENDING_KYC)
    can_transition_payment(PaymentState.PENDING_KYC, PaymentState.APPROVED)
    can_transition_payment(PaymentState.APPROVED, PaymentState.SETTLED)
    try:
        can_transition_payment(PaymentState.DRAFT, PaymentState.SETTLED)
        raise AssertionError("expected FSM error")
    except ValueError:
        pass
    can_transition_invoice(InvoiceState.ISSUED, InvoiceState.OVERDUE)
    try:
        can_transition_invoice(InvoiceState.WRITTEN_OFF, InvoiceState.INV_PAID)
        raise AssertionError("expected Invoice FSM error")
    except ValueError:
        pass

    # 2. Fraud & FX
    assert get_fx_quote("USD/EUR").rate == 0.92
    assert get_fx_quote("USD/EUR").rate == 0.92
    r_ok = evaluate_payment(PaymentTx("TX-1001", "MRC-01", "EUR", 1200, "IT", 3, 14, PaymentState.PENDING_KYC))
    assert r_ok.approved and r_ok.tier == RiskTier.RISK_LOW
    r_bad = evaluate_payment(PaymentTx("TX-9999", "MRC-01", "USD", 150000, "KP", 1, 2, PaymentState.PENDING_KYC))
    assert (not r_bad.approved) and r_bad.tier == RiskTier.RISK_BLOCKED

    # 3. Reconciliation pipelines
    txs = [
        PaymentTx("TX-01", "MRC-01", "EUR", 10000, "IT", 3, 10, PaymentState.SETTLED),
        PaymentTx("TX-02", "MRC-01", "EUR", 30000, "DE", 3, 11, PaymentState.SETTLED),
        PaymentTx("TX-03", "MRC-01", "EUR", 5000, "FR", 2, 12, PaymentState.CANCELLED),
    ]
    invs = [
        Invoice("INV-01", "MRC-01", 8000, 2000, 30, InvoiceState.OVERDUE),
        Invoice("INV-02", "MRC-01", 4000, 0, 10, InvoiceState.DISPUTED),
    ]
    rep = build_reconciliation(ReconcileReq("MRC-01", txs, invs))
    assert rep.settledEur == 40000 and rep.settledCount == 2 and rep.highRiskCount == 1
    assert rep.overdueEur == 6000 and rep.disputedEur == 4000 and rep.netCoveragePct == 80.0

    # 4. Parallel clearing & batch
    ptxs = [
        PaymentTx("TX-A1", "MRC-01", "EUR", 500, "IT", 3, 10, PaymentState.APPROVED),
        PaymentTx("TX-A2", "MRC-01", "USD", 1000, "DE", 3, 11, PaymentState.APPROVED),
        PaymentTx("TX-A3", "MRC-01", "GBP", 800, "FR", 2, 14, PaymentState.APPROVED),
        PaymentTx("TX-A4", "MRC-01", "CHF", 400, "CH", 3, 15, PaymentState.APPROVED),
    ]
    res = clear_payments_parallel(ptxs)
    assert len(res) == 4 and res[0].startswith("SETTLED:TX-A1")
    assert dispatch_audit_batches(["A1", "A2", "A3", "A4", "A5", "A6", "A7", "A8", "A9"]) == 9

    # 5. HTTP E2E
    c1, b1 = dispatch_http("GET", "/api/fx/rate?pair=GBP/EUR")
    assert c1 == 200 and b1["rate"] == 1.17
    c2, b2 = dispatch_http("POST", "/api/payments/score", json.dumps({"txId": "TX-2001", "merchantId": "MRC-01", "currency": "EUR", "amount": 2500, "country": "IT", "kycLevel": 3, "hourUtc": 11, "status": "PendingKYC"}))
    assert c2 == 200 and b2["approved"] is True
    c3, _ = dispatch_http("POST", "/api/payments/transition", json.dumps({"txId": "TX-2001", "from": "Draft", "to": "Settled"}))
    assert c3 == 400
    c4, b4 = dispatch_http("POST", "/api/payments/transition", json.dumps({"txId": "TX-2001", "from": "PendingKYC", "to": "Approved"}))
    assert c4 == 200 and b4["ok"] is True


if __name__ == "__main__":
    run_all_tests()
    print("PYTHON TESTS PASS")

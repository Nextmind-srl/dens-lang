import json
import os

ROOT = os.path.dirname(os.path.abspath(__file__))

TASKS = {
    "H01_DISCOUNT_GUARD": {
        "spec": {
            "code": "H01_DISCOUNT_GUARD",
            "title": "Tiered E-Commerce Discount Guard",
            "category": "Business Logic / Guards",
            "description": "Implement a tiered discount calculator with VIP multiplier and strict input validation.",
            "common_rules": (
                "Compute final discounted price given amount (float64/double/float/number), "
                "tier (string: 'GOLD', 'SILVER', 'BRONZE', or anything else), and isVip (bool).\n"
                "Rules (applied in exact order):\n"
                "1. If amount < 0: return error (Dens: return 0, errors.New(\"negative amount\"); Go: return 0, errors.New(...); "
                "Python: raise ValueError(...); Java: throw new IllegalArgumentException(...); TS: throw new Error(...)).\n"
                "2. Base discount rate by tier: GOLD=0.20, SILVER=0.10, BRONZE=0.05, any other tier=0.0.\n"
                "3. Volume bonus: if amount >= 1000.0 add +0.05 to rate; else if amount >= 500.0 add +0.02 to rate.\n"
                "4. VIP bonus: if isVip is true, add +0.05 to rate.\n"
                "5. Cap total discount rate at 0.35 (max 35% off).\n"
                "6. Final price = amount * (1.0 - rate), rounded to 2 decimal places (math.Round(x*100)/100).\n"
                "Return ONLY production code. Do NOT write main() or any tests — an external hidden test suite will verify your code."
            ),
            "contracts": {
                "dens": (
                    "Module MUST be `M eval`.\n"
                    "Define function: `F calcDiscount(amount:f,tier:s,isVip:b)->?f`\n"
                    "Return error on negative amount via `return 0, errors.New(\"negative amount\")`."
                ),
                "go": (
                    "Package MUST be `package eval`.\n"
                    "Export function: `func CalcDiscount(amount float64, tier string, isVip bool) (float64, error)`"
                ),
                "python": (
                    "Define top-level function: `def calc_discount(amount: float, tier: str, is_vip: bool) -> float:`\n"
                    "Raise `ValueError` on negative amount."
                ),
                "java": (
                    "Define public class `Solution` (no package declaration) with static method:\n"
                    "`public static double calcDiscount(double amount, String tier, boolean isVip)`\n"
                    "Throw `IllegalArgumentException` on negative amount."
                ),
                "typescript": (
                    "Export function: `export function calcDiscount(amount: number, tier: string, isVip: boolean): number`\n"
                    "Throw `Error` on negative amount."
                ),
            },
        },
        "test.dens": r'''M eval
I fmt,math,time

F approxEq(a:f,b:f)->b{
  R math.Abs(a - b) < 0.001
}

TEST hiddenDiscountGuard{
  v0, e0 := calcDiscount(0.0, "GOLD", false)
  if e0 != nil || !approxEq(v0, 0.0) { t.Fatalf("zero amount: got %v err=%v", v0, e0) }

  v1, e1 := calcDiscount(100.0, "GOLD", false)
  if e1 != nil || !approxEq(v1, 80.0) { t.Fatalf("gold 100: got %v err=%v", v1, e1) }

  v2, e2 := calcDiscount(100.0, "SILVER", true)
  if e2 != nil || !approxEq(v2, 85.0) { t.Fatalf("silver vip 100: got %v err=%v", v2, e2) }

  v3, e3 := calcDiscount(600.0, "BRONZE", false)
  if e3 != nil || !approxEq(v3, 558.0) { t.Fatalf("bronze 600: got %v err=%v", v3, e3) }

  v4, e4 := calcDiscount(1200.0, "GOLD", true)
  if e4 != nil || !approxEq(v4, 840.0) { t.Fatalf("gold vip 1200: got %v err=%v", v4, e4) }

  v5, e5 := calcDiscount(1000.0, "NONE", false)
  if e5 != nil || !approxEq(v5, 950.0) { t.Fatalf("none 1000: got %v err=%v", v5, e5) }

  v6, e6 := calcDiscount(123.45, "SILVER", false)
  if e6 != nil || !approxEq(v6, 111.11) { t.Fatalf("rounding: got %v err=%v", v6, e6) }

  if _, en := calcDiscount(-5.0, "GOLD", false); en == nil { t.Fatalf("negative amount must error") }

  t0 := time.Now()
  acc := 0.0
  for i := 0; i < 50000; i++ {
    x, _ := calcDiscount(1200.0, "GOLD", true)
    acc += x
  }
  ms := float64(time.Since(t0).Microseconds()) / 1000.0
  if acc <= 0.0 { t.Fatalf("bench sanity") }
  fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.go": r'''package eval

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func approxEq(a, b float64) bool {
	return math.Abs(a-b) < 0.001
}

func TestHiddenDiscountGuard(t *testing.T) {
	cases := []struct {
		amt  float64
		tier string
		vip  bool
		want float64
	}{
		{0.0, "GOLD", false, 0.0},
		{100.0, "GOLD", false, 80.0},
		{100.0, "SILVER", true, 85.0},
		{600.0, "BRONZE", false, 558.0},
		{1200.0, "GOLD", true, 840.0},
		{1000.0, "NONE", false, 950.0},
		{123.45, "SILVER", false, 111.11},
	}
	for _, c := range cases {
		got, err := CalcDiscount(c.amt, c.tier, c.vip)
		if err != nil {
			t.Fatalf("unexpected err for %+v: %v", c, err)
		}
		if !approxEq(got, c.want) {
			t.Fatalf("case %+v: got %.4f want %.4f", c, got, c.want)
		}
	}
	if _, err := CalcDiscount(-5.0, "GOLD", false); err == nil {
		t.Fatalf("expected error on negative amount")
	}

	t0 := time.Now()
	acc := 0.0
	for i := 0; i < 50000; i++ {
		x, _ := CalcDiscount(1200.0, "GOLD", true)
		acc += x
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if acc <= 0 {
		t.Fatalf("bench sanity")
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.py": r'''import time
import solution

def approx_eq(a, b):
    return abs(a - b) < 0.001

cases = [
    (0.0, "GOLD", False, 0.0),
    (100.0, "GOLD", False, 80.0),
    (100.0, "SILVER", True, 85.0),
    (600.0, "BRONZE", False, 558.0),
    (1200.0, "GOLD", True, 840.0),
    (1000.0, "NONE", False, 950.0),
    (123.45, "SILVER", False, 111.11),
]
for amt, tier, vip, want in cases:
    got = solution.calc_discount(amt, tier, vip)
    assert approx_eq(got, want), f"case {(amt, tier, vip)}: got {got} want {want}"

neg_ok = False
try:
    solution.calc_discount(-5.0, "GOLD", False)
except ValueError:
    neg_ok = True
assert neg_ok, "expected ValueError on negative amount"

t0 = time.perf_counter()
acc = 0.0
for _ in range(50000):
    acc += solution.calc_discount(1200.0, "GOLD", True)
ms = (time.perf_counter() - t0) * 1000.0
assert acc > 0.0
print(f"RUNTIME_MS={ms:.3f}")
''',
        "test.java": r'''public class HarnessTest {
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
''',
        "test.ts": r'''import { calcDiscount } from "./solution.ts";
import assert from "node:assert/strict";

function approxEq(a: number, b: number, label: string) {
  assert.ok(Math.abs(a - b) < 0.001, `${label}: got ${a} want ${b}`);
}

approxEq(calcDiscount(0.0, "GOLD", false), 0.0, "zero");
approxEq(calcDiscount(100.0, "GOLD", false), 80.0, "gold 100");
approxEq(calcDiscount(100.0, "SILVER", true), 85.0, "silver vip");
approxEq(calcDiscount(600.0, "BRONZE", false), 558.0, "bronze 600");
approxEq(calcDiscount(1200.0, "GOLD", true), 840.0, "gold vip 1200");
approxEq(calcDiscount(1000.0, "NONE", false), 950.0, "none 1000");
approxEq(calcDiscount(123.45, "SILVER", false), 111.11, "rounding");

assert.throws(() => calcDiscount(-5.0, "GOLD", false));

const t0 = performance.now();
let acc = 0;
for (let i = 0; i < 50000; i++) {
  acc += calcDiscount(1200.0, "GOLD", true);
}
const ms = performance.now() - t0;
assert.ok(acc > 0);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
''',
    },

    "H02_ORDER_FSM": {
        "spec": {
            "code": "H02_ORDER_FSM",
            "title": "Strict Order Lifecycle FSM",
            "category": "State Machine / Domain Integrity",
            "description": "Implement a strict finite-state machine validator and sequence runner for e-commerce orders.",
            "common_rules": (
                "Valid states (uppercase strings): 'DRAFT', 'PAID', 'SHIPPED', 'DELIVERED', 'CANCELLED', 'REFUNDED'.\n"
                "Allowed transitions ONLY:\n"
                "- DRAFT -> PAID, CANCELLED\n"
                "- PAID -> SHIPPED, REFUNDED\n"
                "- SHIPPED -> DELIVERED\n"
                "- DELIVERED -> REFUNDED\n"
                "- CANCELLED -> (terminal, no transitions)\n"
                "- REFUNDED -> (terminal, no transitions)\n"
                "Implement:\n"
                "1. canTransition(from, to) -> bool (returns true ONLY if exact transition is allowed; false for self-transitions or unknown states).\n"
                "2. applyTransitions(initialState, steps) -> (finalState, error/exception): starts at initialState (must be a valid state, else error) "
                "and applies each next state in steps sequentially. If any step is invalid, return error immediately.\n"
                "Return ONLY production code. Do NOT write main() or any tests."
            ),
            "contracts": {
                "dens": (
                    "Module MUST be `M eval`.\n"
                    "Define functions:\n"
                    "- `F canTransition(from:s,to:s)->b`\n"
                    "- `F applyTransitions(initial:s,steps:[]s)->?s`"
                ),
                "go": (
                    "Package MUST be `package eval`.\n"
                    "Export functions:\n"
                    "- `func CanTransition(from, to string) bool`\n"
                    "- `func ApplyTransitions(initial string, steps []string) (string, error)`"
                ),
                "python": (
                    "Define top-level functions:\n"
                    "- `def can_transition(from_state: str, to_state: str) -> bool:`\n"
                    "- `def apply_transitions(initial: str, steps: list[str]) -> str:` (raise `ValueError` on invalid state/transition)"
                ),
                "java": (
                    "Define public class `Solution` (no package declaration) with static methods:\n"
                    "- `public static boolean canTransition(String from, String to)`\n"
                    "- `public static String applyTransitions(String initial, String[] steps)` (throw `IllegalArgumentException` on invalid)"
                ),
                "typescript": (
                    "Export functions:\n"
                    "- `export function canTransition(from: string, to: string): boolean`\n"
                    "- `export function applyTransitions(initial: string, steps: string[]): string` (throw `Error` on invalid)"
                ),
            },
        },
        "test.dens": r'''M eval
I fmt,time

TEST hiddenOrderFsm{
  if !canTransition("DRAFT", "PAID") || !canTransition("DRAFT", "CANCELLED") || !canTransition("PAID", "SHIPPED") || !canTransition("PAID", "REFUNDED") || !canTransition("SHIPPED", "DELIVERED") || !canTransition("DELIVERED", "REFUNDED") {
    t.Fatalf("valid transitions failed")
  }
  if canTransition("DRAFT", "SHIPPED") || canTransition("CANCELLED", "PAID") || canTransition("REFUNDED", "PAID") || canTransition("PAID", "PAID") || canTransition("UNKNOWN", "PAID") {
    t.Fatalf("invalid transitions allowed")
  }

  end1, err1 := applyTransitions("DRAFT", []string{"PAID", "SHIPPED", "DELIVERED", "REFUNDED"})
  if err1 != nil || end1 != "REFUNDED" { t.Fatalf("happy path failed: %s %v", end1, err1) }

  end2, err2 := applyTransitions("DRAFT", []string{})
  if err2 != nil || end2 != "DRAFT" { t.Fatalf("empty steps failed: %s %v", end2, err2) }

  if _, err := applyTransitions("DRAFT", []string{"PAID", "CANCELLED"}); err == nil { t.Fatalf("paid->cancelled must fail") }
  if _, err := applyTransitions("INVALID", []string{"PAID"}); err == nil { t.Fatalf("invalid initial must fail") }

  t0 := time.Now()
  steps := []string{"PAID", "SHIPPED", "DELIVERED", "REFUNDED"}
  ok := 0
  for i := 0; i < 20000; i++ {
    st, err := applyTransitions("DRAFT", steps)
    if err == nil && st == "REFUNDED" { ok++ }
  }
  ms := float64(time.Since(t0).Microseconds()) / 1000.0
  if ok != 20000 { t.Fatalf("bench sanity") }
  fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.go": r'''package eval

import (
	"fmt"
	"testing"
	"time"
)

func TestHiddenOrderFSM(t *testing.T) {
	if !CanTransition("DRAFT", "PAID") || !CanTransition("DRAFT", "CANCELLED") ||
		!CanTransition("PAID", "SHIPPED") || !CanTransition("PAID", "REFUNDED") ||
		!CanTransition("SHIPPED", "DELIVERED") || !CanTransition("DELIVERED", "REFUNDED") {
		t.Fatalf("valid transitions failed")
	}
	if CanTransition("DRAFT", "SHIPPED") || CanTransition("CANCELLED", "PAID") ||
		CanTransition("REFUNDED", "PAID") || CanTransition("PAID", "PAID") || CanTransition("UNKNOWN", "PAID") {
		t.Fatalf("invalid transitions allowed")
	}
	end1, err := ApplyTransitions("DRAFT", []string{"PAID", "SHIPPED", "DELIVERED", "REFUNDED"})
	if err != nil || end1 != "REFUNDED" {
		t.Fatalf("happy path failed: %s %v", end1, err)
	}
	end2, err := ApplyTransitions("DRAFT", []string{})
	if err != nil || end2 != "DRAFT" {
		t.Fatalf("empty steps failed: %s %v", end2, err)
	}
	if _, err := ApplyTransitions("DRAFT", []string{"PAID", "CANCELLED"}); err == nil {
		t.Fatalf("expected error on PAID->CANCELLED")
	}
	if _, err := ApplyTransitions("INVALID", []string{"PAID"}); err == nil {
		t.Fatalf("expected error on invalid initial")
	}

	t0 := time.Now()
	steps := []string{"PAID", "SHIPPED", "DELIVERED", "REFUNDED"}
	ok := 0
	for i := 0; i < 20000; i++ {
		st, err := ApplyTransitions("DRAFT", steps)
		if err == nil && st == "REFUNDED" {
			ok++
		}
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if ok != 20000 {
		t.Fatalf("bench sanity")
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.py": r'''import time
import solution

assert solution.can_transition("DRAFT", "PAID")
assert solution.can_transition("DRAFT", "CANCELLED")
assert solution.can_transition("PAID", "SHIPPED")
assert solution.can_transition("PAID", "REFUNDED")
assert solution.can_transition("SHIPPED", "DELIVERED")
assert solution.can_transition("DELIVERED", "REFUNDED")

assert not solution.can_transition("DRAFT", "SHIPPED")
assert not solution.can_transition("CANCELLED", "PAID")
assert not solution.can_transition("REFUNDED", "PAID")
assert not solution.can_transition("PAID", "PAID")
assert not solution.can_transition("UNKNOWN", "PAID")

assert solution.apply_transitions("DRAFT", ["PAID", "SHIPPED", "DELIVERED", "REFUNDED"]) == "REFUNDED"
assert solution.apply_transitions("DRAFT", []) == "DRAFT"

for init_s, stps in [("DRAFT", ["PAID", "CANCELLED"]), ("INVALID", ["PAID"])]:
    failed = False
    try:
        solution.apply_transitions(init_s, stps)
    except ValueError:
        failed = True
    assert failed, f"expected ValueError for {init_s} -> {stps}"

t0 = time.perf_counter()
steps = ["PAID", "SHIPPED", "DELIVERED", "REFUNDED"]
ok = 0
for _ in range(20000):
    if solution.apply_transitions("DRAFT", steps) == "REFUNDED":
        ok += 1
ms = (time.perf_counter() - t0) * 1000.0
assert ok == 20000
print(f"RUNTIME_MS={ms:.3f}")
''',
        "test.java": r'''public class HarnessTest {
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
''',
        "test.ts": r'''import { canTransition, applyTransitions } from "./solution.ts";
import assert from "node:assert/strict";

assert.equal(canTransition("DRAFT", "PAID"), true);
assert.equal(canTransition("DRAFT", "CANCELLED"), true);
assert.equal(canTransition("PAID", "SHIPPED"), true);
assert.equal(canTransition("PAID", "REFUNDED"), true);
assert.equal(canTransition("SHIPPED", "DELIVERED"), true);
assert.equal(canTransition("DELIVERED", "REFUNDED"), true);

assert.equal(canTransition("DRAFT", "SHIPPED"), false);
assert.equal(canTransition("CANCELLED", "PAID"), false);
assert.equal(canTransition("REFUNDED", "PAID"), false);
assert.equal(canTransition("PAID", "PAID"), false);
assert.equal(canTransition("UNKNOWN", "PAID"), false);

assert.equal(applyTransitions("DRAFT", ["PAID", "SHIPPED", "DELIVERED", "REFUNDED"]), "REFUNDED");
assert.equal(applyTransitions("DRAFT", []), "DRAFT");
assert.throws(() => applyTransitions("DRAFT", ["PAID", "CANCELLED"]));
assert.throws(() => applyTransitions("INVALID", ["PAID"]));

const t0 = performance.now();
const steps = ["PAID", "SHIPPED", "DELIVERED", "REFUNDED"];
let ok = 0;
for (let i = 0; i < 20000; i++) {
  if (applyTransitions("DRAFT", steps) === "REFUNDED") ok++;
}
const ms = performance.now() - t0;
assert.equal(ok, 20000);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
''',
    },

    "H03_TX_PIPELINE": {
        "spec": {
            "code": "H03_TX_PIPELINE",
            "title": "Financial Ledger Aggregation Pipeline",
            "category": "Data Pipeline / Filtering & Aggregation",
            "description": "Filter valid ledger transactions, deduct 1.5% fee on EUR or 2.0% fee on USD, and return net total and count.",
            "common_rules": (
                "Given a list of ledger transactions where each transaction has: id (string), currency (string), amount (float64/double/number), status (string).\n"
                "Rules:\n"
                "1. Keep ONLY transactions where status == 'SETTLED' AND amount > 0.0 AND (currency == 'EUR' OR currency == 'USD').\n"
                "2. For each kept transaction, compute net amount:\n"
                "   - If currency == 'EUR': net = amount * 0.985 (1.5% fee)\n"
                "   - If currency == 'USD': net = amount * 0.980 (2.0% fee)\n"
                "3. Sum all net amounts and round the final sum to 2 decimal places. Also return the count of kept transactions.\n"
                "Return ONLY production code. Do NOT write main() or any tests."
            ),
            "contracts": {
                "dens": (
                    "Module MUST be `M eval`.\n"
                    "Define struct: `T Tx(id:s,currency:s,amount:f,status:s)`\n"
                    "Define function: `F summarizeLedger(txs:[]Tx)->(f,i)` returning (netTotalRounded2, validCount)."
                ),
                "go": (
                    "Package MUST be `package eval`.\n"
                    "Define struct `type Tx struct { ID string; Currency string; Amount float64; Status string }`\n"
                    "Export function: `func SummarizeLedger(txs []Tx) (float64, int)`"
                ),
                "python": (
                    "Define top-level function: `def summarize_ledger(txs: list[dict]) -> tuple[float, int]:`\n"
                    "Each dict has keys `'id'`, `'currency'`, `'amount'`, `'status'`."
                ),
                "java": (
                    "Define public class `Solution` (no package) with:\n"
                    "- `public static class Tx { public String id; public String currency; public double amount; public String status; public Tx(String id, String currency, double amount, String status) { this.id=id; this.currency=currency; this.amount=amount; this.status=status; } }`\n"
                    "- `public static class Summary { public double total; public int count; public Summary(double total, int count) { this.total=total; this.count=count; } }`\n"
                    "- `public static Summary summarizeLedger(Tx[] txs)`"
                ),
                "typescript": (
                    "Export interface `export interface Tx { id: string; currency: string; amount: number; status: string; }`\n"
                    "Export function: `export function summarizeLedger(txs: Tx[]): { total: number; count: number }`"
                ),
            },
        },
        "test.dens": r'''M eval
I fmt,math,time

TEST hiddenTxPipeline{
  txs := []Tx{
    Tx{Id: "1", Currency: "EUR", Amount: 100.0, Status: "SETTLED"},
    Tx{Id: "2", Currency: "USD", Amount: 200.0, Status: "SETTLED"},
    Tx{Id: "3", Currency: "EUR", Amount: 500.0, Status: "PENDING"},
    Tx{Id: "4", Currency: "GBP", Amount: 300.0, Status: "SETTLED"},
    Tx{Id: "5", Currency: "EUR", Amount: -50.0, Status: "SETTLED"},
    Tx{Id: "6", Currency: "USD", Amount: 0.0, Status: "SETTLED"},
    Tx{Id: "7", Currency: "EUR", Amount: 33.33, Status: "SETTLED"},
  }
  tot, cnt := summarizeLedger(txs)
  if cnt != 3 || math.Abs(tot - 327.33) >= 0.01 { t.Fatalf("got (%.4f, %d) want (327.33, 3)", tot, cnt) }

  tot0, cnt0 := summarizeLedger([]Tx{})
  if cnt0 != 0 || tot0 != 0.0 { t.Fatalf("empty failed") }

  big := make([]Tx, 0, 5000)
  for i := 0; i < 5000; i++ {
    if i%3 == 0 {
      big = append(big, Tx{Id: "e", Currency: "EUR", Amount: 100.0, Status: "SETTLED"})
    } else if i%3 == 1 {
      big = append(big, Tx{Id: "u", Currency: "USD", Amount: 50.0, Status: "SETTLED"})
    } else {
      big = append(big, Tx{Id: "x", Currency: "EUR", Amount: 999.0, Status: "FAILED"})
    }
  }
  t0 := time.Now()
  acc := 0.0
  for r := 0; r < 200; r++ {
    s, c := summarizeLedger(big)
    acc += s + float64(c)
  }
  ms := float64(time.Since(t0).Microseconds()) / 1000.0
  if acc <= 0.0 { t.Fatalf("bench sanity") }
  fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.go": r'''package eval

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func TestHiddenTxPipeline(t *testing.T) {
	txs := []Tx{
		{ID: "1", Currency: "EUR", Amount: 100.0, Status: "SETTLED"},
		{ID: "2", Currency: "USD", Amount: 200.0, Status: "SETTLED"},
		{ID: "3", Currency: "EUR", Amount: 500.0, Status: "PENDING"},
		{ID: "4", Currency: "GBP", Amount: 300.0, Status: "SETTLED"},
		{ID: "5", Currency: "EUR", Amount: -50.0, Status: "SETTLED"},
		{ID: "6", Currency: "USD", Amount: 0.0, Status: "SETTLED"},
		{ID: "7", Currency: "EUR", Amount: 33.33, Status: "SETTLED"},
	}
	tot, cnt := SummarizeLedger(txs)
	if cnt != 3 || math.Abs(tot-327.33) >= 0.01 {
		t.Fatalf("got (%.4f, %d) want (327.33, 3)", tot, cnt)
	}
	tot0, cnt0 := SummarizeLedger([]Tx{})
	if cnt0 != 0 || tot0 != 0.0 {
		t.Fatalf("empty failed")
	}

	big := make([]Tx, 0, 5000)
	for i := 0; i < 5000; i++ {
		if i%3 == 0 {
			big = append(big, Tx{ID: "e", Currency: "EUR", Amount: 100.0, Status: "SETTLED"})
		} else if i%3 == 1 {
			big = append(big, Tx{ID: "u", Currency: "USD", Amount: 50.0, Status: "SETTLED"})
		} else {
			big = append(big, Tx{ID: "x", Currency: "EUR", Amount: 999.0, Status: "FAILED"})
		}
	}
	t0 := time.Now()
	acc := 0.0
	for r := 0; r < 200; r++ {
		s, c := SummarizeLedger(big)
		acc += s + float64(c)
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if acc <= 0 {
		t.Fatalf("bench sanity")
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.py": r'''import time
import solution

txs = [
    {"id": "1", "currency": "EUR", "amount": 100.0, "status": "SETTLED"},
    {"id": "2", "currency": "USD", "amount": 200.0, "status": "SETTLED"},
    {"id": "3", "currency": "EUR", "amount": 500.0, "status": "PENDING"},
    {"id": "4", "currency": "GBP", "amount": 300.0, "status": "SETTLED"},
    {"id": "5", "currency": "EUR", "amount": -50.0, "status": "SETTLED"},
    {"id": "6", "currency": "USD", "amount": 0.0, "status": "SETTLED"},
    {"id": "7", "currency": "EUR", "amount": 33.33, "status": "SETTLED"},
]
tot, cnt = solution.summarize_ledger(txs)
assert cnt == 3 and abs(tot - 327.33) < 0.01, f"got {(tot, cnt)}"
assert solution.summarize_ledger([]) == (0.0, 0)

big = []
for i in range(5000):
    if i % 3 == 0:
        big.append({"id": "e", "currency": "EUR", "amount": 100.0, "status": "SETTLED"})
    elif i % 3 == 1:
        big.append({"id": "u", "currency": "USD", "amount": 50.0, "status": "SETTLED"})
    else:
        big.append({"id": "x", "currency": "EUR", "amount": 999.0, "status": "FAILED"})

t0 = time.perf_counter()
acc = 0.0
for _ in range(200):
    s, c = solution.summarize_ledger(big)
    acc += s + c
ms = (time.perf_counter() - t0) * 1000.0
assert acc > 0
print(f"RUNTIME_MS={ms:.3f}")
''',
        "test.java": r'''public class HarnessTest {
    public static void main(String[] args) {
        Solution.Tx[] txs = new Solution.Tx[] {
            new Solution.Tx("1", "EUR", 100.0, "SETTLED"),
            new Solution.Tx("2", "USD", 200.0, "SETTLED"),
            new Solution.Tx("3", "EUR", 500.0, "PENDING"),
            new Solution.Tx("4", "GBP", 300.0, "SETTLED"),
            new Solution.Tx("5", "EUR", -50.0, "SETTLED"),
            new Solution.Tx("6", "USD", 0.0, "SETTLED"),
            new Solution.Tx("7", "EUR", 33.33, "SETTLED"),
        };
        Solution.Summary res = Solution.summarizeLedger(txs);
        if (res.count != 3 || Math.abs(res.total - 327.33) >= 0.01) {
            throw new AssertionError("got " + res.total + " / " + res.count);
        }
        Solution.Summary empty = Solution.summarizeLedger(new Solution.Tx[0]);
        if (empty.count != 0 || empty.total != 0.0) throw new AssertionError("empty");

        Solution.Tx[] big = new Solution.Tx[5000];
        for (int i = 0; i < 5000; i++) {
            if (i % 3 == 0) big[i] = new Solution.Tx("e", "EUR", 100.0, "SETTLED");
            else if (i % 3 == 1) big[i] = new Solution.Tx("u", "USD", 50.0, "SETTLED");
            else big[i] = new Solution.Tx("x", "EUR", 999.0, "FAILED");
        }
        long t0 = System.nanoTime();
        double acc = 0.0;
        for (int r = 0; r < 200; r++) {
            Solution.Summary s = Solution.summarizeLedger(big);
            acc += s.total + s.count;
        }
        double ms = (System.nanoTime() - t0) / 1_000_000.0;
        if (acc <= 0) throw new AssertionError("bench");
        System.out.printf(java.util.Locale.US, "RUNTIME_MS=%.3f%n", ms);
    }
}
''',
        "test.ts": r'''import { summarizeLedger } from "./solution.ts";
import assert from "node:assert/strict";

const txs = [
  { id: "1", currency: "EUR", amount: 100.0, status: "SETTLED" },
  { id: "2", currency: "USD", amount: 200.0, status: "SETTLED" },
  { id: "3", currency: "EUR", amount: 500.0, status: "PENDING" },
  { id: "4", currency: "GBP", amount: 300.0, status: "SETTLED" },
  { id: "5", currency: "EUR", amount: -50.0, status: "SETTLED" },
  { id: "6", currency: "USD", amount: 0.0, status: "SETTLED" },
  { id: "7", currency: "EUR", amount: 33.33, status: "SETTLED" },
];
const res = summarizeLedger(txs);
assert.equal(res.count, 3);
assert.ok(Math.abs(res.total - 327.33) < 0.01, `got ${res.total}`);
const emp = summarizeLedger([]);
assert.equal(emp.count, 0);
assert.equal(emp.total, 0);

const big = [];
for (let i = 0; i < 5000; i++) {
  if (i % 3 === 0) big.push({ id: "e", currency: "EUR", amount: 100.0, status: "SETTLED" });
  else if (i % 3 === 1) big.push({ id: "u", currency: "USD", amount: 50.0, status: "SETTLED" });
  else big.push({ id: "x", currency: "EUR", amount: 999.0, status: "FAILED" });
}
const t0 = performance.now();
let acc = 0;
for (let r = 0; r < 200; r++) {
  const s = summarizeLedger(big);
  acc += s.total + s.count;
}
const ms = performance.now() - t0;
assert.ok(acc > 0);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
''',
    },

    "H04_WORKER_POOL": {
        "spec": {
            "code": "H04_WORKER_POOL",
            "title": "Concurrent Prime Counter (Bounded Workers)",
            "category": "Concurrency / CPU-Bound Parallelism",
            "description": "Count prime numbers across a slice of integer upper bounds using bounded concurrency, preserving exact output order.",
            "common_rules": (
                "Implement `countPrimesBatch(limits, workers)`:\n"
                "- Input: a list of integers `limits` (e.g. [10, 100, 1000]) and `workers` (int >= 1; if <= 0 treat as 1).\n"
                "- For each `n` in `limits`, compute how many prime numbers `p` satisfy `2 <= p <= n` (if n < 2, count is 0).\n"
                "- Execute the work across up to `workers` concurrent workers (goroutines/channels in Dens/Go, ThreadPoolExecutor in Python, ExecutorService in Java, Promise/async in TS) and return results in the EXACT same index order as `limits`.\n"
                "- IMPORTANT for Java: always shut down your ExecutorService before returning so the JVM exits cleanly!\n"
                "Return ONLY production code. Do NOT write main() or any tests."
            ),
            "contracts": {
                "dens": (
                    "Module MUST be `M eval`.\n"
                    "Define function: `F countPrimesBatch(limits:[]i,workers:i)->[]i`"
                ),
                "go": (
                    "Package MUST be `package eval`.\n"
                    "Export function: `func CountPrimesBatch(limits []int, workers int) []int`"
                ),
                "python": (
                    "Define top-level function: `def count_primes_batch(limits: list[int], workers: int) -> list[int]:`"
                ),
                "java": (
                    "Define public class `Solution` (no package) with static method:\n"
                    "`public static int[] countPrimesBatch(int[] limits, int workers)`"
                ),
                "typescript": (
                    "Export async OR sync function: `export async function countPrimesBatch(limits: number[], workers: number): Promise<number[]>` (returning `number[]` or `Promise<number[]>` is both accepted)."
                ),
            },
        },
        "test.dens": r'''M eval
I fmt,time

TEST hiddenWorkerPool{
  res := countPrimesBatch([]int{-5, 0, 1, 2, 10, 100, 1000}, 4)
  want := []int{0, 0, 0, 1, 4, 25, 168}
  if len(res) != len(want) { t.Fatalf("len got %d want %d", len(res), len(want)) }
  for i := range want {
    if res[i] != want[i] { t.Fatalf("idx %d: got %d want %d", i, res[i], want[i]) }
  }
  if len(countPrimesBatch([]int{}, 2)) != 0 { t.Fatalf("empty failed") }
  w0 := countPrimesBatch([]int{10, 20}, 0)
  if len(w0) != 2 || w0[0] != 4 || w0[1] != 8 { t.Fatalf("workers<=0 failed: %v", w0) }

  benchIn := []int{8000, 8000, 8000, 8000, 8000, 8000, 8000, 8000}
  t0 := time.Now()
  out := countPrimesBatch(benchIn, 4)
  ms := float64(time.Since(t0).Microseconds()) / 1000.0
  if len(out) != 8 || out[0] != 1007 || out[7] != 1007 { t.Fatalf("bench wrong: %v", out) }
  fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.go": r'''package eval

import (
	"fmt"
	"testing"
	"time"
)

func TestHiddenWorkerPool(t *testing.T) {
	res := CountPrimesBatch([]int{-5, 0, 1, 2, 10, 100, 1000}, 4)
	want := []int{0, 0, 0, 1, 4, 25, 168}
	if len(res) != len(want) {
		t.Fatalf("len got %d want %d", len(res), len(want))
	}
	for i := range want {
		if res[i] != want[i] {
			t.Fatalf("idx %d: got %d want %d", i, res[i], want[i])
		}
	}
	if len(CountPrimesBatch([]int{}, 2)) != 0 {
		t.Fatalf("empty failed")
	}
	w0 := CountPrimesBatch([]int{10, 20}, 0)
	if len(w0) != 2 || w0[0] != 4 || w0[1] != 8 {
		t.Fatalf("workers<=0 failed: %v", w0)
	}

	benchIn := []int{8000, 8000, 8000, 8000, 8000, 8000, 8000, 8000}
	t0 := time.Now()
	out := CountPrimesBatch(benchIn, 4)
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if len(out) != 8 || out[0] != 1007 || out[7] != 1007 {
		t.Fatalf("bench wrong: %v", out)
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.py": r'''import time
import solution

res = solution.count_primes_batch([-5, 0, 1, 2, 10, 100, 1000], 4)
assert res == [0, 0, 0, 1, 4, 25, 168], f"got {res}"
assert solution.count_primes_batch([], 2) == []
assert solution.count_primes_batch([10, 20], 0) == [4, 8]

bench_in = [8000] * 8
t0 = time.perf_counter()
out = solution.count_primes_batch(bench_in, 4)
ms = (time.perf_counter() - t0) * 1000.0
assert out == [1007] * 8, f"got {out}"
print(f"RUNTIME_MS={ms:.3f}")
''',
        "test.java": r'''import java.util.Arrays;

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
''',
        "test.ts": r'''import { countPrimesBatch } from "./solution.ts";
import assert from "node:assert/strict";

const res = await countPrimesBatch([-5, 0, 1, 2, 10, 100, 1000], 4);
assert.deepEqual(res, [0, 0, 0, 1, 4, 25, 168]);
assert.deepEqual(await countPrimesBatch([], 2), []);
assert.deepEqual(await countPrimesBatch([10, 20], 0), [4, 8]);

const benchIn = [8000, 8000, 8000, 8000, 8000, 8000, 8000, 8000];
const t0 = performance.now();
const out = await countPrimesBatch(benchIn, 4);
const ms = performance.now() - t0;
assert.deepEqual(out, [1007, 1007, 1007, 1007, 1007, 1007, 1007, 1007]);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
''',
    },

    "H05_RLE_CODEC": {
        "spec": {
            "code": "H05_RLE_CODEC",
            "title": "Strict Run-Length Codec (Encode & Decode)",
            "category": "String Algorithms / Error Handling",
            "description": "Implement reversible Run-Length Encoding and Decoding for ASCII letter strings with strict validation.",
            "common_rules": (
                "Implement two functions: `rleEncode(input)` and `rleDecode(input)`.\n"
                "Rules for `rleEncode(input)`:\n"
                "- Empty string returns empty string \"\".\n"
                "- Input must contain ONLY ASCII letters (A-Z, a-z). If any digit or non-letter character is present, return error/throw.\n"
                "- Encode each consecutive run of the same character as `<count><char>`, e.g. 'AAABBC' -> '3A2B1C', 'x' -> '1x'.\n"
                "Rules for `rleDecode(input)`:\n"
                "- Empty string returns empty string \"\".\n"
                "- Input must be a valid sequence of `<positive_integer><single_ascii_letter>` pairs (e.g. '12A1B').\n"
                "- Reject malformed strings (leading letter without count, trailing digits without letter, count == 0, non-letter symbol) with error/throw.\n"
                "Return ONLY production code. Do NOT write main() or any tests."
            ),
            "contracts": {
                "dens": (
                    "Module MUST be `M eval`.\n"
                    "Define functions:\n"
                    "- `F rleEncode(input:s)->?s`\n"
                    "- `F rleDecode(input:s)->?s`"
                ),
                "go": (
                    "Package MUST be `package eval`.\n"
                    "Export functions:\n"
                    "- `func RleEncode(input string) (string, error)`\n"
                    "- `func RleDecode(input string) (string, error)`"
                ),
                "python": (
                    "Define top-level functions:\n"
                    "- `def rle_encode(text: str) -> str:` (raise `ValueError` on invalid)\n"
                    "- `def rle_decode(text: str) -> str:` (raise `ValueError` on invalid)"
                ),
                "java": (
                    "Define public class `Solution` (no package) with static methods:\n"
                    "- `public static String rleEncode(String input)` (throw `IllegalArgumentException`)\n"
                    "- `public static String rleDecode(String input)` (throw `IllegalArgumentException`)"
                ),
                "typescript": (
                    "Export functions:\n"
                    "- `export function rleEncode(input: string): string` (throw `Error`)\n"
                    "- `export function rleDecode(input: string): string` (throw `Error`)"
                ),
            },
        },
        "test.dens": r'''M eval
I fmt,strings,time

TEST hiddenRleCodec{
  if s, err := rleEncode(""); err != nil || s != "" { t.Fatalf("empty enc") }
  if s, err := rleDecode(""); err != nil || s != "" { t.Fatalf("empty dec") }
  if s, err := rleEncode("AAABBC"); err != nil || s != "3A2B1C" { t.Fatalf("basic enc: %s %v", s, err) }
  if s, err := rleDecode("3A2B1C"); err != nil || s != "AAABBC" { t.Fatalf("basic dec: %s %v", s, err) }
  longA := strings.Repeat("A", 12) + "b"
  if s, err := rleEncode(longA); err != nil || s != "12A1b" { t.Fatalf("multi enc: %s %v", s, err) }
  if s, err := rleDecode("12A1b"); err != nil || s != longA { t.Fatalf("multi dec: %s %v", s, err) }
  if _, err := rleEncode("AA3B"); err == nil { t.Fatalf("digit in encode must fail") }
  for _, bad := range []string{"A3B", "3A12", "0A"} {
    if _, err := rleDecode(bad); err == nil { t.Fatalf("bad decode %q must fail", bad) }
  }

  payload := strings.Repeat("AAAAABBBCCDDDDDDz", 20)
  t0 := time.Now()
  acc := 0
  for i := 0; i < 5000; i++ {
    enc, _ := rleEncode(payload)
    dec, _ := rleDecode(enc)
    acc += len(dec)
  }
  ms := float64(time.Since(t0).Microseconds()) / 1000.0
  if acc != 5000*len(payload) { t.Fatalf("bench sanity") }
  fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.go": r'''package eval

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestHiddenRleCodec(t *testing.T) {
	if s, err := RleEncode(""); err != nil || s != "" {
		t.Fatalf("empty enc")
	}
	if s, err := RleDecode(""); err != nil || s != "" {
		t.Fatalf("empty dec")
	}
	if s, err := RleEncode("AAABBC"); err != nil || s != "3A2B1C" {
		t.Fatalf("basic enc: %s %v", s, err)
	}
	if s, err := RleDecode("3A2B1C"); err != nil || s != "AAABBC" {
		t.Fatalf("basic dec: %s %v", s, err)
	}
	longA := strings.Repeat("A", 12) + "b"
	if s, err := RleEncode(longA); err != nil || s != "12A1b" {
		t.Fatalf("multi-digit enc: %s %v", s, err)
	}
	if s, err := RleDecode("12A1b"); err != nil || s != longA {
		t.Fatalf("multi-digit dec: %s %v", s, err)
	}
	if _, err := RleEncode("AA3B"); err == nil {
		t.Fatalf("expected error on digit in encode")
	}
	for _, bad := range []string{"A3B", "3A12", "0A"} {
		if _, err := RleDecode(bad); err == nil {
			t.Fatalf("expected error on bad decode %q", bad)
		}
	}

	payload := strings.Repeat("AAAAABBBCCDDDDDDz", 20)
	t0 := time.Now()
	acc := 0
	for i := 0; i < 5000; i++ {
		enc, _ := RleEncode(payload)
		dec, _ := RleDecode(enc)
		acc += len(dec)
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if acc != 5000*len(payload) {
		t.Fatalf("bench sanity")
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
''',
        "test.py": r'''import time
import solution

assert solution.rle_encode("") == ""
assert solution.rle_decode("") == ""
assert solution.rle_encode("AAABBC") == "3A2B1C"
assert solution.rle_decode("3A2B1C") == "AAABBC"
long_a = "A" * 12 + "b"
assert solution.rle_encode(long_a) == "12A1b"
assert solution.rle_decode("12A1b") == long_a

ok = False
try:
    solution.rle_encode("AA3B")
except ValueError:
    ok = True
assert ok, "digit in encode"

for bad in ["A3B", "3A12", "0A"]:
    ok = False
    try:
        solution.rle_decode(bad)
    except ValueError:
        ok = True
    assert ok, f"bad decode {bad}"

payload = "AAAAABBBCCDDDDDDz" * 20
t0 = time.perf_counter()
acc = 0
for _ in range(5000):
    enc = solution.rle_encode(payload)
    dec = solution.rle_decode(enc)
    acc += len(dec)
ms = (time.perf_counter() - t0) * 1000.0
assert acc == 5000 * len(payload)
print(f"RUNTIME_MS={ms:.3f}")
''',
        "test.java": r'''public class HarnessTest {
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
''',
        "test.ts": r'''import { rleEncode, rleDecode } from "./solution.ts";
import assert from "node:assert/strict";

assert.equal(rleEncode(""), "");
assert.equal(rleDecode(""), "");
assert.equal(rleEncode("AAABBC"), "3A2B1C");
assert.equal(rleDecode("3A2B1C"), "AAABBC");
const longA = "A".repeat(12) + "b";
assert.equal(rleEncode(longA), "12A1b");
assert.equal(rleDecode("12A1b"), longA);

assert.throws(() => rleEncode("AA3B"));
for (const bad of ["A3B", "3A12", "0A"]) {
  assert.throws(() => rleDecode(bad), `bad ${bad}`);
}

const payload = "AAAAABBBCCDDDDDDz".repeat(20);
const t0 = performance.now();
let acc = 0;
for (let i = 0; i < 5000; i++) {
  const enc = rleEncode(payload);
  const dec = rleDecode(enc);
  acc += dec.length;
}
const ms = performance.now() - t0;
assert.equal(acc, 5000 * payload.length);
console.log(`RUNTIME_MS=${ms.toFixed(3)}`);
''',
    },
}

os.makedirs(ROOT, exist_ok=True)
for code, data in TASKS.items():
    tdir = os.path.join(ROOT, code)
    os.makedirs(tdir, exist_ok=True)
    with open(os.path.join(tdir, "spec.json"), "w", encoding="utf-8") as f:
        json.dump(data["spec"], f, indent=2, ensure_ascii=False)
    for fname in ["test.dens", "test.go", "test.py", "test.java", "test.ts"]:
        with open(os.path.join(tdir, fname), "w", encoding="utf-8", newline="\n") as f:
            f.write(data[fname])
print(f"Regenerated {len(TASKS)} hidden harnesses with exact Dens v0.3 syntax in {ROOT}")

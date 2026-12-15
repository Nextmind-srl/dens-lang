package eval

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

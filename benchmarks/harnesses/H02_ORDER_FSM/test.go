package eval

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

package eval

import (
	"fmt"
	"testing"
	"time"
)

func TestHiddenRateLimiter(t *testing.T) {
	v, err := CheckRateLimit([]int64{}, 1000, 60, 3)
	if err != nil || v != 2 {
		t.Fatalf("empty got %d err=%v want 2", v, err)
	}
	v, err = CheckRateLimit([]int64{999, 945, 1005, 940, 1000, 900}, 1000, 60, 5)
	if err != nil || v != 1 {
		t.Fatalf("boundary/unsorted got %d err=%v want 1", v, err)
	}
	v, err = CheckRateLimit([]int64{980, 990}, 1000, 60, 3)
	if err != nil || v != 0 {
		t.Fatalf("last slot got %d err=%v want 0", v, err)
	}
	v, err = CheckRateLimit([]int64{980, 990, 995}, 1000, 60, 3)
	if err != nil || v != -1 {
		t.Fatalf("full got %d err=%v want -1", v, err)
	}
	v, err = CheckRateLimit([]int64{980, 990, 995, 999}, 1000, 60, 3)
	if err != nil || v != -1 {
		t.Fatalf("over got %d err=%v want -1", v, err)
	}

	if _, err := CheckRateLimit([]int64{100}, 1000, 0, 3); err == nil {
		t.Fatalf("expected err on windowSec=0")
	}
	if _, err := CheckRateLimit([]int64{100}, 1000, -5, 3); err == nil {
		t.Fatalf("expected err on windowSec<0")
	}
	if _, err := CheckRateLimit([]int64{100}, 1000, 60, 0); err == nil {
		t.Fatalf("expected err on maxReq=0")
	}

	sample := []int64{900, 940, 950, 960, 975, 990, 1000, 1010}
	t0 := time.Now()
	acc := 0
	for i := 0; i < 20000; i++ {
		rem, _ := CheckRateLimit(sample, 1000, 60, 10)
		acc += rem
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if acc <= 0 {
		t.Fatalf("bench sanity: %d", acc)
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
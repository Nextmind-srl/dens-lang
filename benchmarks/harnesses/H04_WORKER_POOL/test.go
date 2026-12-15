package eval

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

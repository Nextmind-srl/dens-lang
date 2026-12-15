package eval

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

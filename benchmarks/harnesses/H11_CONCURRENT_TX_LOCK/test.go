package eval

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestHiddenConcurrentTxLock(t *testing.T) {
	ResetLedger(map[string]int64{"A": 1000, "B": 500, "C": 200})

	if err := TransferAtomic([]TxStep{{From: "A", To: "B", Amount: 300}, {From: "B", To: "C", Amount: 400}}); err != nil {
		t.Fatalf("valid 2-step tx err: %v", err)
	}
	a, _ := GetBalance("A")
	b, _ := GetBalance("B")
	c, _ := GetBalance("C")
	if a != 700 || b != 400 || c != 600 {
		t.Fatalf("after commit got (%d,%d,%d)", a, b, c)
	}

	if err := TransferAtomic([]TxStep{{From: "A", To: "B", Amount: 500}, {From: "B", To: "C", Amount: 2000}}); err == nil {
		t.Fatalf("expected rollback on step 2 overdraft")
	}
	a, _ = GetBalance("A")
	b, _ = GetBalance("B")
	c, _ = GetBalance("C")
	if a != 700 || b != 400 || c != 600 {
		t.Fatalf("rollback leaked state: (%d,%d,%d)", a, b, c)
	}

	if err := TransferAtomic([]TxStep{{From: "C", To: "A", Amount: 100}, {From: "A", To: "GHOST", Amount: 10}}); err == nil {
		t.Fatalf("expected rollback on missing account")
	}
	a, _ = GetBalance("A")
	c, _ = GetBalance("C")
	if a != 700 || c != 600 {
		t.Fatalf("rollback 2 leaked state: A=%d C=%d", a, c)
	}

	if err := TransferAtomic([]TxStep{}); err == nil {
		t.Fatalf("expected error on empty steps")
	}
	if _, err := GetBalance("GHOST"); err == nil {
		t.Fatalf("expected error getting missing balance")
	}
	tot, com, rb := GetStats()
	if tot != 1700 || com != 1 || rb != 3 {
		t.Fatalf("stats got (%d,%d,%d) want (1700,1,3)", tot, com, rb)
	}

	ResetLedger(map[string]int64{"A": 10000, "B": 10000, "C": 10000, "D": 10000})
	t0 := time.Now()
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(wid int) {
			defer wg.Done()
			for it := 0; it < 125; it++ {
				if wid%2 == 0 {
					if e := TransferAtomic([]TxStep{{From: "A", To: "B", Amount: 10}, {From: "B", To: "C", Amount: 5}}); e != nil {
						t.Errorf("worker %d even err: %v", wid, e)
					}
				} else {
					if e := TransferAtomic([]TxStep{{From: "C", To: "B", Amount: 5}, {From: "B", To: "A", Amount: 10}}); e != nil {
						t.Errorf("worker %d odd err: %v", wid, e)
					}
				}
				if e := TransferAtomic([]TxStep{{From: "A", To: "D", Amount: 50}, {From: "D", To: "A", Amount: 999999}}); e == nil {
					t.Errorf("worker %d expected rollback error", wid)
				}
			}
		}(w)
	}
	wg.Wait()
	ms := float64(time.Since(t0).Microseconds()) / 1000.0

	for _, k := range []string{"A", "B", "C", "D"} {
		bal, err := GetBalance(k)
		if err != nil || bal != 10000 {
			t.Fatalf("final %s got %d err=%v want 10000", k, bal, err)
		}
	}
	tot, com, rb = GetStats()
	if tot != 40000 || com != 1000 || rb != 1000 {
		t.Fatalf("final stats got (%d,%d,%d) want (40000,1000,1000)", tot, com, rb)
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
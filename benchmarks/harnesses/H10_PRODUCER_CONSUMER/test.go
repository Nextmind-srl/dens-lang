package eval

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func expectedChecksum(n int) int64 {
	var sum int64
	for i := 0; i < n; i++ {
		id := int64(i)
		sum += (id*31 + 17) % 100003
	}
	return sum
}

func TestHiddenProducerConsumer(t *testing.T) {
	InitQueue(2)
	if !Enqueue(10) || !Enqueue(20) {
		t.Fatalf("initial enqueue failed")
	}
	pushDone := make(chan bool, 1)
	go func() {
		pushDone <- Enqueue(30)
	}()

	v1, ok1 := Dequeue()
	v2, ok2 := Dequeue()
	v3, ok3 := Dequeue()
	if !ok1 || v1 != 10 || !ok2 || v2 != 20 || !ok3 || v3 != 30 {
		t.Fatalf("FIFO got (%d,%v) (%d,%v) (%d,%v)", v1, ok1, v2, ok2, v3, ok3)
	}
	if !<-pushDone {
		t.Fatalf("blocked producer should return true")
	}

	CloseQueue()
	CloseQueue()
	if Enqueue(40) {
		t.Fatalf("enqueue after close must return false")
	}
	if v4, ok4 := Dequeue(); ok4 || v4 != 0 {
		t.Fatalf("dequeue after close/drain got (%d,%v) want (0,false)", v4, ok4)
	}

	InitQueue(32)
	wantBench := expectedChecksum(40000)
	t0 := time.Now()
	var pWg sync.WaitGroup
	for p := 0; p < 8; p++ {
		pWg.Add(1)
		go func(pid int) {
			defer pWg.Done()
			base := int64(pid) * 5000
			for k := 0; k < 5000; k++ {
				if !Enqueue(base + int64(k)) {
					t.Errorf("enqueue failed while open")
					return
				}
			}
		}(p)
	}
	var cWg sync.WaitGroup
	var totalCnt, totalSum int64
	for c := 0; c < 8; c++ {
		cWg.Add(1)
		go func() {
			defer cWg.Done()
			var lc, ls int64
			for {
				id, ok := Dequeue()
				if !ok {
					break
				}
				lc++
				ls += (id*31 + 17) % 100003
			}
			atomic.AddInt64(&totalCnt, lc)
			atomic.AddInt64(&totalSum, ls)
		}()
	}
	pWg.Wait()
	CloseQueue()
	cWg.Wait()
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if totalCnt != 40000 || totalSum != wantBench {
		t.Fatalf("stress got (%d,%d) want (40000,%d)", totalCnt, totalSum, wantBench)
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
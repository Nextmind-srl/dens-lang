package eval

import (
	"fmt"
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
	if c, s := RunProducerConsumer(0, 10, 2, 4); c != 0 || s != 0 {
		t.Fatalf("zero producers got (%d,%d)", c, s)
	}
	if c, s := RunProducerConsumer(3, 0, 2, 4); c != 0 || s != 0 {
		t.Fatalf("zero items got (%d,%d)", c, s)
	}
	if c, s := RunProducerConsumer(4, 50, 3, 2); c != 200 || s != expectedChecksum(200) {
		t.Fatalf("small buf got (%d,%d)", c, s)
	}
	if c, s := RunProducerConsumer(8, 100, 2, 4); c != 800 || s != expectedChecksum(800) {
		t.Fatalf("many prod got (%d,%d)", c, s)
	}
	if c, s := RunProducerConsumer(2, 200, 8, 1); c != 400 || s != expectedChecksum(400) {
		t.Fatalf("buf=1 got (%d,%d)", c, s)
	}

	wantBench := expectedChecksum(40000)
	t0 := time.Now()
	cb, sb := RunProducerConsumer(8, 5000, 8, 32)
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if cb != 40000 || sb != wantBench {
		t.Fatalf("bench got (%d,%d) want (40000,%d)", cb, sb, wantBench)
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
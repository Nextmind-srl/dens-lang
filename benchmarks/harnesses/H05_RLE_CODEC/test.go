package eval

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

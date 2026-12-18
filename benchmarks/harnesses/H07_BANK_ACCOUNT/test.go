package eval

import (
	"fmt"
	"testing"
	"time"
)

func TestHiddenBankAccount(t *testing.T) {
	ResetAccounts()
	if err := OpenAccount("", 100); err == nil {
		t.Fatalf("expected error on empty id")
	}
	if err := OpenAccount("bad", -1); err == nil {
		t.Fatalf("expected error on negative initial balance")
	}
	if err := OpenAccount("acc1", 1000); err != nil {
		t.Fatalf("open acc1 err: %v", err)
	}
	if err := OpenAccount("acc1", 0); err == nil {
		t.Fatalf("expected error on duplicate open")
	}

	b, err := Balance("acc1")
	if err != nil || b != 1000 {
		t.Fatalf("balance got %d err=%v want 1000", b, err)
	}
	b, err = Deposit("acc1", 500)
	if err != nil || b != 1500 {
		t.Fatalf("deposit got %d err=%v want 1500", b, err)
	}
	if _, err := Deposit("acc1", 0); err == nil {
		t.Fatalf("expected error on zero deposit")
	}
	if _, err := Deposit("missing", 10); err == nil {
		t.Fatalf("expected error on missing deposit")
	}
	b, err = Withdraw("acc1", 400)
	if err != nil || b != 1100 {
		t.Fatalf("withdraw got %d err=%v want 1100", b, err)
	}
	if _, err := Withdraw("acc1", 1200); err == nil {
		t.Fatalf("expected error on overdraft")
	}
	if _, err := Withdraw("acc1", -5); err == nil {
		t.Fatalf("expected error on negative withdraw")
	}

	fin, err := CloseAccount("acc1")
	if err != nil || fin != 1100 {
		t.Fatalf("close got %d err=%v want 1100", fin, err)
	}
	if _, err := CloseAccount("acc1"); err == nil {
		t.Fatalf("expected error on double close")
	}
	if _, err := Balance("acc1"); err == nil {
		t.Fatalf("expected error on closed balance")
	}
	if _, err := Deposit("acc1", 10); err == nil {
		t.Fatalf("expected error on closed deposit")
	}
	if _, err := Withdraw("acc1", 10); err == nil {
		t.Fatalf("expected error on closed withdraw")
	}
	if err := OpenAccount("acc1", 0); err == nil {
		t.Fatalf("expected error reopening closed id")
	}

	ResetAccounts()
	if err := OpenAccount("bench", 100); err != nil {
		t.Fatalf("open bench err: %v", err)
	}
	t0 := time.Now()
	var acc int64
	for i := 0; i < 20000; i++ {
		d, _ := Deposit("bench", 50)
		w, _ := Withdraw("bench", 50)
		acc += d + w
	}
	ms := float64(time.Since(t0).Microseconds()) / 1000.0
	if acc <= 0 {
		t.Fatalf("bench sanity")
	}
	fmt.Printf("RUNTIME_MS=%.3f\n", ms)
}
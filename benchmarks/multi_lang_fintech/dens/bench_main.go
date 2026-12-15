package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	clearing "dens_bench_clearing/pkg"
)

func main() {
	// Stress 1: 50,000 fraud evaluations
	sampleTx := clearing.PaymentTx{
		TxId: "TX-STRESS", MerchantId: "MRC-01", Currency: "USD",
		Amount: 18500.0, Country: "DE", KycLevel: 2, HourUtc: 15, Status: clearing.PendingKYC,
	}
	t1 := time.Now()
	acc := 0.0
	for i := 0; i < 50000; i++ {
		r, err := clearing.EvaluatePayment(sampleTx)
		if err != nil {
			panic(err)
		}
		acc += r.FeeEur
	}
	evalMs := float64(time.Since(t1).Microseconds()) / 1000.0

	// Stress 2: Reconciliation over 50,000 txs + 20,000 invoices
	bigTxs := make([]clearing.PaymentTx, 50000)
	for i := 0; i < 50000; i++ {
		cur := "EUR"
		if i%2 == 1 {
			cur = "USD"
		}
		st := clearing.Settled
		if i%3 == 0 {
			st = clearing.Cancelled
		}
		bigTxs[i] = clearing.PaymentTx{
			TxId: fmt.Sprintf("TX-%06d", i), MerchantId: "MRC-01", Currency: cur,
			Amount: 1000.0 + float64(i%40000), Country: "IT", KycLevel: 3, HourUtc: 12, Status: st,
		}
	}
	bigInvs := make([]clearing.Invoice, 20000)
	for i := 0; i < 20000; i++ {
		st := clearing.Overdue
		if i%2 == 1 {
			st = clearing.Disputed
		}
		bigInvs[i] = clearing.Invoice{
			InvId: fmt.Sprintf("INV-%06d", i), MerchantId: "MRC-01",
			AmountEur: 5000.0, PaidEur: 1000.0, DaysLate: 20, Status: st,
		}
	}
	t2 := time.Now()
	rep, err := clearing.BuildReconciliation(clearing.ReconcileReq{MerchantId: "MRC-01", Txs: bigTxs, Invoices: bigInvs})
	if err != nil {
		panic(err)
	}
	recMs := float64(time.Since(t2).Microseconds()) / 1000.0

	// Stress 3: 4,000 parallel clearing tasks across 8 workers
	t3 := time.Now()
	pres, err := clearing.ClearPaymentsParallel(bigTxs[:4000])
	if err != nil {
		panic(err)
	}
	parMs := float64(time.Since(t3).Microseconds()) / 1000.0

	chk := len(pres) + rep.SettledCount
	if acc > 0 {
		chk++
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"lang":            "Dens -> Go 1.27 Native",
		"eval50k_ms":      float64(int(evalMs*100)) / 100,
		"reconcile70k_ms": float64(int(recMs*100)) / 100,
		"parallel4k_ms":   float64(int(parMs*100)) / 100,
		"total_stress_ms": float64(int((evalMs+recMs+parMs)*100)) / 100,
		"check":           chk,
	})
}

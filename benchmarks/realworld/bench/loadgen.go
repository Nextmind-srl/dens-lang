//go:build ignore

// loadgen: minimal keep-alive HTTP load generator (stdlib only) used by run_benchmark.py.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func main() {
	url := flag.String("url", "", "target URL")
	method := flag.String("method", "GET", "HTTP method")
	body := flag.String("body", "", "request body (%d is replaced by a unique counter)")
	auth := flag.String("auth", "", "Authorization header value")
	n := flag.Int("n", 10000, "total requests")
	c := flag.Int("c", 50, "concurrent workers")
	flag.Parse()

	tr := &http.Transport{MaxIdleConns: *c * 2, MaxIdleConnsPerHost: *c * 2}
	client := &http.Client{Transport: tr, Timeout: 30 * time.Second}
	var next, errs atomic.Int64
	lat := make([][]time.Duration, *c)
	var wg sync.WaitGroup
	start := time.Now()
	for w := 0; w < *c; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for {
				i := next.Add(1)
				if i > int64(*n) {
					return
				}
				var rd io.Reader
				if *body != "" {
					rd = strings.NewReader(strings.ReplaceAll(*body, "%d", fmt.Sprint(i)))
				}
				req, _ := http.NewRequest(*method, *url, rd)
				req.Header.Set("Content-Type", "application/json")
				if *auth != "" {
					req.Header.Set("Authorization", *auth)
				}
				t0 := time.Now()
				resp, err := client.Do(req)
				if err != nil {
					errs.Add(1)
					continue
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode >= 300 {
					errs.Add(1)
				}
				lat[w] = append(lat[w], time.Since(t0))
			}
		}(w)
	}
	wg.Wait()
	elapsed := time.Since(start)
	var all []time.Duration
	for _, l := range lat {
		all = append(all, l...)
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	pct := func(p float64) float64 {
		if len(all) == 0 {
			return 0
		}
		return float64(all[int(p*float64(len(all)-1))].Microseconds()) / 1000
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"requests": len(all), "errors": errs.Load(), "seconds": elapsed.Seconds(),
		"rps": float64(len(all)) / elapsed.Seconds(), "p50_ms": pct(0.50), "p95_ms": pct(0.95), "p99_ms": pct(0.99),
	})
}

#!/usr/bin/env bash
# Dens 30-second Terminal Demo (ready for asciinema / VHS)
set -e
cd "$(dirname "$0")/.."
DENS="./bin/dens"
[ -f "./bin/dens.exe" ] && DENS="./bin/dens.exe"

clear
echo "=== 1/4: 19 lines of Dens (benchmarks/01_worker_pool.dens) ==="
cat benchmarks/01_worker_pool.dens
sleep 3

echo ""
echo "=== 2/4: Transpile to idiomatic Go (dens emit) ==="
GO_LINES=$($DENS emit benchmarks/01_worker_pool.dens | wc -l)
echo "Generated Go production lines: $GO_LINES (sync.WaitGroup, channels, context.WithTimeout, retry backoff)"
sleep 2

echo ""
echo "=== 3/4: Build + Verify Native Binary (dens build) ==="
$DENS build benchmarks/01_worker_pool.dens
sleep 2

echo ""
echo "=== 4/4: Full Automated Benchmark Suite (dens bench) ==="
$DENS bench benchmarks

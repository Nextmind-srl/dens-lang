#!/usr/bin/env bash
# Runs Schemathesis against a running Order Fulfillment server (default http://127.0.0.1:8085).
#   dens build .
#   JWT_SECRET=bench-secret PORT=8085 .dens_build/order_fulfillment/order_fulfillment &
#   pip install schemathesis && bench/run_schemathesis.sh
set -euo pipefail
HOST="${HOST:-http://127.0.0.1:8085}"
SPEC="${SPEC:-$(dirname "$0")/../openapi.yaml}"
SEED="${SEED:-1}"
TOK="$(curl -s -X POST "$HOST/api/auth/token" -H 'Content-Type: application/json' -d '{"username":"fuzzer"}' | python3 -c 'import sys,json; print(json.load(sys.stdin)["token"])')"
exec st run "$SPEC" --url "$HOST" \
  -H "Authorization: Bearer $TOK" --checks all --max-examples "${N:-300}" --workers 1 --seed "$SEED"

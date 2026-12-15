#!/usr/bin/env bash
# Runs Schemathesis against a running Petstore server (default http://localhost:8080).
#   dens build .
#   JWT_SECRET=test PORT=8080 .dens_build/petstore/petstore &      # (binary name = folder name)
#   pip install schemathesis && bench/run_schemathesis.sh
set -euo pipefail
HOST="${HOST:-http://localhost:8080}"
SPEC="${SPEC:-$(dirname "$0")/../petstore_json.yaml}"
TOK="$(curl -s "$HOST/user/login?username=ann&password=x" | tr -d '"')"
exec st run "$SPEC" --url "$HOST" \
  -H "Authorization: Bearer $TOK" --checks all --max-examples "${N:-300}" --workers 1

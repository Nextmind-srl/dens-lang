#!/usr/bin/env bash
# Runs the official RealWorld API suite (Bruno collection, generated from the Hurl source of truth)
# against a running server. Usage: HOST=http://localhost:8000 ./run_api_suite.sh
# Needs: git, node/npx. The suite is fetched from github.com/gothinkster/realworld (specs/api/bruno).
set -euo pipefail
HOST="${HOST:-http://localhost:8000}"
DIR="${REALWORLD_SPECS:-/tmp/realworld-specs}"
[ -d "$DIR" ] || git clone -q --depth 1 https://github.com/gothinkster/realworld.git "$DIR"
cd "$DIR/specs/api/bruno"
for f in auth profiles articles favorites comments tags feed pagination errors-auth errors-articles errors-authorization errors-comments errors-profiles; do
  printf '%-22s ' "$f"
  npx -y @usebruno/cli run "$f" --env local --env-var "host=$HOST" --sandbox safe 2>&1 | grep -E "│ (Requests|Assertions)" | sed 's/│//g' | xargs
done

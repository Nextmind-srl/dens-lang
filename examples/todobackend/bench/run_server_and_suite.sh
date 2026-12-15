#!/usr/bin/env bash
# usage: bench/run_server_and_suite.sh <path to todo-backend-js-spec clone>
# Starts the built server on :8080 with a fresh database, runs the official spec headless, stops the server.
set -euo pipefail
cd "$(dirname "$0")/.."
SPEC="${1:?path to a clone of TodoBackend/todo-backend-js-spec}"
DB="$(mktemp -u).db"
PORT=8080 DB_PATH="$DB" .dens_build/todobackend/todobackend & PID=$!
trap 'kill $PID 2>/dev/null; rm -f "$DB"*' EXIT
sleep 1
python3 bench/run_suite.py "$SPEC" http://localhost:8080/todos

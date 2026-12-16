#!/usr/bin/env bash
# Runs Todo-Backend on a REAL Postgres: builds a temporary variant of the example (dialect=postgres, lib/pq),
# runs the inline tests and a small HTTP smoke test (persistence across restart, 40 concurrent POSTs, quoting).
# usage: bench/run_postgres.sh "host=localhost port=5432 user=postgres password=postgres dbname=dens_test sslmode=disable"
# The database must exist and be empty: every run drops and recreates schema "public" of that database.
set -euo pipefail
DSN="${1:?connection string, e.g. host=localhost user=postgres password=postgres dbname=dens_test sslmode=disable}"
HERE="$(cd "$(dirname "$0")/.." && pwd)"
DENS="${DENS:-dens}"
W="$(mktemp -d)"; trap 'rm -rf "$W"' EXIT
cp "$HERE"/0*.dens "$W"/
sed -i 's|USE _ "modernc.org/sqlite"|USE _ "github.com/lib/pq"|; s|STORE Todo in db as "todos"|STORE Todo in db as "todos" dialect=postgres|; s|sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)\&_pragma=busy_timeout(5000)")!|sql.Open("postgres", path)!|; s|d.SetMaxOpenConns(1)|d.SetMaxOpenConns(8)|' "$W/01_todos.dens"
sed -i "s|^dbFile := .*|dbFile := \"$DSN\"|" "$W/03_test.dens"
psql -q -c 'DROP SCHEMA public CASCADE; CREATE SCHEMA public;' "$DSN" 2>&1 | grep -v NOTICE || true
"$DENS" build "$W" -o "$W/todo_pg"
psql -q -c 'DROP SCHEMA public CASCADE; CREATE SCHEMA public;' "$DSN" 2>&1 | grep -v NOTICE || true
DB_PATH="$DSN" PORT=18080 "$W/todo_pg" & PID=$!; sleep 1
for i in 1 2 3; do curl -s -X POST localhost:18080/todos -d "{\"title\":\"t$i\"}" -o /dev/null -w "%{http_code} "; done; echo
seq 40 | xargs -P 20 -I{} curl -s -X POST localhost:18080/todos -d '{"title":"c{}"}' -o /dev/null -w "%{http_code}\n" | sort | uniq -c
curl -s -X PATCH localhost:18080/todos/2 -d "{\"title\":\"it's ok; DROP TABLE todos\"}"; echo
kill $PID; wait $PID 2>/dev/null || true
DB_PATH="$DSN" PORT=18080 "$W/todo_pg" & PID=$!; sleep 1
PY="$(command -v python3 || command -v python)"
echo -n "after restart, todos: "; curl -s localhost:18080/todos | "$PY" -c "import sys,json;print(len(json.load(sys.stdin)))"
kill $PID; wait $PID 2>/dev/null || true
echo "OK (expected 43)"

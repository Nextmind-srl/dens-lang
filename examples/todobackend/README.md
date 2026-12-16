# Todo-Backend in Dens

The [Todo-Backend](https://todobackend.com) API (a todo list over HTTP) written in **Dens**, a macro language that
transpiles to Go: 2 files / 91 non-blank lines (792 `cl100k` tokens), with SQLite persistence and the CORS headers a
browser needs. A third file has inline tests.

It is checked with the **official Todo-Backend spec**: a mocha suite written by the Todo-Backend project, not by us, that
runs in a real browser against the server (so CORS is really enforced).

**Result: 16 of 16 specs pass, in 3 runs out of 3, in headless Chromium.** See [RESULTS.md](RESULTS.md) for what it took
and what it changed in Dens.

## Run it

You need Go and the `dens` CLI (`go install github.com/Nextmind-srl/dens-lang/cmd/dens@latest`, see the
[main README](../../README.md)). From this folder:

```bash
dens build .                                  # transpile, run the inline tests, build the binary
PORT=8080 .dens_build/todobackend/todobackend &
```

The official spec is a static page (`index.html`) of [this repository](https://github.com/TodoBackend/todo-backend-js-spec): serve it locally and open `index.html?http://localhost:8080/todos`. To run it headless, as we did:

```bash
git clone https://github.com/TodoBackend/todo-backend-js-spec
pip install playwright && playwright install chromium
python3 bench/run_suite.py ./todo-backend-js-spec http://localhost:8080/todos
```

`dens emit .` prints the generated Go (about 740 lines of standard `gofmt` Go, plus 64 `//line` source-map comments).

## What is in it

| File | Content |
|---|---|
| `01_todos.dens` | the `Todo` type, `STORE` (SQLite), 8 routes, CORS through `ctx.Out`, `OPTIONS` preflight |
| `02_server.dens` | `main` |
| `03_test.dens` | inline `TEST` of the whole API (CORS, 201/422/404/204, `url`, `PATCH`, order) |
| `bench/run_suite.py` | runs the official spec in headless Chromium and prints each result |
| `bench/results/` | raw output of two runs |

Written by an AI (Claude) in one session. No Go or Python version was written, so no size comparison is claimed.

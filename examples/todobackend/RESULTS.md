# Todo-Backend: results

Date: 2026-12-15. Official spec: `TodoBackend/todo-backend-js-spec` (16 specs, run in headless Chromium through
Playwright). Server: the Dens build, SQLite file, one connection.

## Result

| Run | Passes | Failures |
|---|---:|---:|
| 1 | 16 | 0 |
| 2 | 16 | 0 |
| 3 | 16 | 0 |

The data also persists across a restart of the server (checked by hand). Raw output: `bench/results/`.

## What it took

Written once; the first run of the spec (16/16) came after fixing three gaps in Dens that the example exposed.
They were found in this order, each at build or first run:

| # | Where | Problem | Fix in Dens |
|---|---|---|---|
| 1 | build | handlers could not read the request `Host`, needed to build the absolute `url` of each todo | `ctx.Headers["Host"]` |
| 2 | build | `J.int` and `J.bool` had no default for a missing key (only `J.str` had), so a `PATCH` could not keep the old value | optional default for `J.int`, `J.float`, `J.bool` (same rule as `J.str`: used only when the key is absent) |
| 3 | first run | `SQL logic error: near "order"`: `STORE` did not quote column names and `order` is an SQL reserved word | `STORE` quotes a column only when its name is a reserved word (other names are untouched, so hand-written `WHERE` clauses keep working, also on Postgres) |

Each one has a regression test (`TestV095HostJDefaultsReservedColumn`). Codegen tests are now 30. The CORS side needed
nothing new: it is the `ctx.Out` and `HTTP OPTIONS` added for the Petstore example.

## Size

Code only, tests excluded: 91 non-blank lines, 792 tokens (`cl100k_base`); the generated Go is about 740 non-blank lines of code (plus 64 `//line` source-map comments).
There is no Go or Python version of this example, so there is **no size comparison** here.

## Limits

- One author (an AI), one session, one machine. Spec run in Chromium only.
- The spec has 16 checks and no negative cases (validation, errors): the inline tests cover `422` and `404`, the official
  suite does not.
- `url` assumes `http`; behind a TLS proxy it would need the forwarded scheme.

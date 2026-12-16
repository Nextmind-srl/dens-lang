# Petstore + Schemathesis: results and analysis

Date: 2026-12-15. Schemathesis 4.36.1, all checks enabled (`--checks all`), 300 examples per operation, one worker.
Raw output of each stage: `bench/results/`.

## 1. Headline

| Spec | Runs | Test cases | Failures | Server errors |
|---|---|---:|---:|---:|
| Corrected spec (`petstore_json.yaml`) | 3 seeds | 10,367 (2,977 + 4,185 + 3,205) | **0** | 0 |
| Uncorrected subset (`bench/petstore_json_unfixed.yaml`) | seed 1 | 2,859 | 3 | 0 |

Written once and corrected over six Schemathesis runs, in under two hours of wall-clock in total. The path from the first run (16 findings) to the final one
produced four additions to Dens, one fix in the CLI, and a list of mistakes in the code; they are in sections 3 and 5.

## 2. Progress of the runs

| Run | Cases | Failures | What was found | What changed afterwards |
|---|---:|---:|---|---|
| 1 | 1,565 | 16 | 11 valid requests rejected, 4 responses violating the schema, 1 wrong status for an undeclared method | code made less strict; `status: null` bug fixed; 405 handlers |
| 4 | 2,804 | 3 | `405` without `Allow` (x2, Dens could not set headers); a user with an empty name that cannot be read back | Dens: response headers (`ctx.Out`) |
| 5 | 2,903 | 3 | `Allow` lists on `OPTIONS` too wide (x2), `PUT /user` redirected by the router | Dens: `HTTP OPTIONS`; empty-username special routes removed |
| 6 | 3,617 | 2 | the response of an absent body did not satisfy the (now stricter) `User` schema | four spec corrections |
| final | 2,977 / 4,185 / 3,205 | 0 | | |

(Runs 2 and 3 were intermediate and are not listed. The number of cases differs between runs because Schemathesis
stops exploring an operation after it finds a failure.)

## 3. The first run: 16 findings, by cause

| Check | Count | Cause | Whose fault |
|---|---:|---|---|
| ST202 valid request rejected | 11 | the code was **stricter than the spec**: empty `tags`, empty `username` on login, free-text `status` on `POST /pet/{id}`, absent bodies where the spec does not mark the body required, `{}` as a user, `PUT /pet` without `id`, empty upload | the author of the code (business rules the spec never declared) |
| ST108 response violates schema | 4 | `POST /pet/{id}` without `status` wrote `"status": null` into the stored pet (the schema has no nullable) | the author of the code: a real bug |
| ST204 undeclared method | 1 | `POST /pet/findByStatus` matched the `POST /pet/{petId}` route and answered `400` instead of `405` | route design |

When an AI writes an API from a spec it tends to add sensible-looking validation that the spec does not ask for,
and a spec-driven tester punishes exactly that. The generated Go did what the Dens source said.

## 4. Why the spec needed four corrections

The Petstore spec is not self-consistent around users. `username` is optional, and may be empty, but it is the key
in `/user/{username}`: a server that accepts the empty value cannot serve the user back (Schemathesis check ST302),
one that rejects it fails ST202. Bodies that are the whole point of an operation are not marked required, and
`createWithList` returns a single `User` even for an empty list. With the spec as published the server has 3
findings, all of this kind; after the corrections, none. They are listed in the README so that anyone can run the
uncorrected version (`SPEC=bench/petstore_json_unfixed.yaml`).

## 5. What this changed in Dens

Dens changes made because of this example (all in `dens-lang`, with a test):

- **`ctx.Out`: response headers from handlers**, sent with the success and the error response
  (`ctx.Out["Allow"] = "GET, HEAD"` then `FAIL ... 405 "..."`). Before, a `405` without `Allow` was the only
  thing Dens could produce.
- **`ctx.QueryAll`**: every value of a repeated query parameter (`?tags=a&tags=b`); `ctx.Query` keeps the first one.
- **`HTTP OPTIONS`** is now accepted as a route method.
- **`dens build .`** (the current folder) named the build after `.` and produced no package: fixed, and it was also the
  command printed in the RealWorld README.
- The codegen tests are now 30; the official RealWorld suite is still **157/157** with the new transpiler.

Still open (found while writing, not changed):

- **The `J.*` helpers read numbers through `float64`** (by reading the builtin source), so int64 values above 2^53
  lose precision. The code uses `json.Decoder.UseNumber()` in plain Go instead; the inline test keeps
  `9007199254740993` exact.
- **Transpiler limits met while writing, 3 failing builds out of 9** (log below): a type assertion on `.` inside a
  pipeline stage, and short type names (`i64`, `b`) not translated inside a function type.
- **Go's router adds the methods of a wildcard route** to the `Allow` header it generates for a literal sibling path
  (`/pet/findByStatus` also matches `/pet/{petId}`), which is why `OPTIONS` handlers are declared for those two paths.

## 6. Size

Code only, tests excluded: 365 non-blank lines, 3,236 tokens (`cl100k_base`); the generated Go is about 1,130 non-blank lines of code (plus 273 `//line` source-map comments).
No Go or Python version was written, so this repository makes **no size comparison** for this example.

## 7. Limits of this experiment

- One author (an AI), one session; the seeds of the runs are in the raw files.
- The spec was changed in two ways (scope, and four corrections), both documented. A run on the unmodified official
  spec was not possible: its XML, form and OAuth2 parts are outside what this example implements.
- State is in memory; the behaviour of the real Petstore server was not used as a reference, only its spec.
- Schemathesis finding nothing does not prove the absence of bugs.

## 8. Errors made while writing (log)

| # | Phase | Error | Cause | Fix | Type |
|---|---|---|---|---|---|
| 1 | Build 1 | gofmt error `expected operand, found '.'` | type assertion on `.` inside a `?( )` pipeline stage | a `for` loop with `out = ? cond => append(...)` | Dens limit |
| 2 | Build 2 | `undefined: i64`, `undefined: b` | short types not translated inside `func(i64)b` | wrote `func(int64)bool` | Dens limit |
| 3 | Build 4 | syntax error | `? c => v \| _ => d` used as a function argument | assignment before the call | author |
| 4 | Build 8 | `HTTP O ...` not recognized | only `HTTP OPTIONS` (long form) is parsed | the long form (and `OPTIONS` added to the parser) | author / Dens |
| 5 | Build 9 | syntax error | `R x => cond` instead of `R cond => x` | reordered | author |
| 6 | Tests | 2 inline-test assertions out of date after a design change | | updated | author |

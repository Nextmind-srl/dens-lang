# Swagger Petstore in Dens, checked with Schemathesis

The [Swagger Petstore](https://github.com/swagger-api/swagger-petstore) API (OpenAPI 3.0: pets, store orders, users;
19 operations) written in **Dens**, a macro language that transpiles to Go, in 4 files / 365 non-blank lines
(plus a 5th file with inline tests).

It is checked with [Schemathesis](https://schemathesis.readthedocs.io), a property-based API tester that generates
thousands of valid and invalid requests from the OpenAPI spec and checks every response (status codes, content
types, response schemas, rejection of invalid input, acceptance of valid input, auth, unsupported methods,
`Allow` headers...).

**Result: three runs with different seeds, 10,367 generated test cases, 0 failures, no server error.** This is on the
Petstore spec with four small corrections (all listed below); on the unmodified spec the same server has 3 findings,
all caused by the spec's own flaws. The path to that result also improved Dens itself. Read [RESULTS.md](RESULTS.md)
before quoting any number from here.

## Run it

Dens emits Go, so you need a Go toolchain and the `dens` CLI
(`go install github.com/Nextmind-srl/dens-lang/cmd/dens@latest`, see the [main README](../../README.md)).
Run the commands from this folder.

```bash
dens build .                                  # transpile, run the inline tests, build the binary
JWT_SECRET=test PORT=8080 .dens_build/petstore/petstore &
pip install schemathesis
bench/run_schemathesis.sh                     # N=100 for a faster run
SPEC=bench/petstore_json_unfixed.yaml bench/run_schemathesis.sh   # the spec without the four corrections
```

`dens emit .` prints the generated Go (about 1,130 lines of standard `gofmt` Go, plus 273 `//line` source-map comments), so you can read exactly what the
Dens constructs turn into. State is in memory; every route is serialized by one lock (`HTTP * [lock]`).

## Layout

| File | Content |
|---|---|
| `01_model.dens` | state, strict JSON parsing (exact int64 numbers), validation helpers |
| `02_pets.dens` | pet routes, `findByStatus`, `findByTags`, upload, inventory, `Allow` headers |
| `03_store_users.dens` | orders and users, login (returns a signed token) |
| `04_server.dens` | `main`: routes + `net/http` server |
| `05_test.dens` | inline `TEST` blocks (helpers + an in-process API walk-through) |
| `petstore_json.yaml` | the spec Schemathesis runs against (see below) |
| `bench/` | the runner, the original spec, the uncorrected subset, raw Schemathesis output of each stage |

## The spec that was tested

The official Petstore OpenAPI 3.0.4 (`bench/petstore_original_openapi.yaml`) with these changes, all in
`petstore_json.yaml`:

1. *Scope:* JSON only (the XML and form-encoded variants are removed), `servers` pointing at localhost, and the
   OAuth2/api-key schemes replaced by a bearer token (Dens `[auth=*]`; `GET /user/login` returns one).
2. *Four corrections of spec flaws:* `User.username` is required and not empty (it is the key of `/user/{username}`);
   the request body is required on `POST /user`, `POST /user/createWithList` and `PUT /user/{username}` (the body is the
   point of those operations); `createWithList` needs at least one user (it returns a `User`).

`bench/petstore_json_unfixed.yaml` has only change 1. Run against it, the server has 3 findings, all of the kind
"schema-valid request rejected" about missing or empty usernames: the corrections above are exactly what turns them
into rejections the spec asks for.

## About the code

Written by an AI (Claude) in one session, following the Dens manual. No Go or Python version was written, so no size
comparison is claimed. Dens is a v0.9 release candidate; the project, its spec and the other benchmarks are in the
[main README](../../README.md).

# S3-Compatible Object Storage Server in Dens, checked with `ceph/s3-tests`

An **S3-compatible object storage server** written in **Dens** (5 files, 1,110 non-blank lines, plus a 6th file with inline tests), streaming object payloads directly to/from disk (`[stream]` + `ctx.BodyReader` + `*os.File` streaming download) and metadata in SQLite via `STORE`, with **AWS Signature V4** authentication, XML responses (`[as application/xml]`), `ListObjects` v1 & v2 pagination, `Range` / `ETag` / date conditionals, batch `DeleteObjects`, and **`FSM` + `TX`-driven Multipart Uploads**.

It is tested against the official **[`ceph/s3-tests`](https://github.com/ceph/s3-tests)** suite (the same `boto3` conformance suite used by Ceph RGW and MinIO).

**Result (fixed core scope):** **157 of 157 executed tests pass (100%)**, reproducible across **2 consecutive runs**, with **0 server panics**; **681 tests** in `test_s3.py` are explicitly excluded as out-of-scope enterprise S3 features (ACL, Versioning, Lifecycle, SSE/KMS, Object Lock, Bucket Policy, Logging, CORS, Website, Tagging, etc.). Read [RESULTS.md](RESULTS.md) before quoting any number — it lists the exact excluded categories, the mutation tests, and the Dens language refinements added.

## Run it

From this folder:

```bash
dens build .                                           # transpile, run inline TESTs, build binary
PORT=8090 S3_DB=/tmp/s3.db S3_DATA=/tmp/s3_blobs .dens_build/s3_server/s3_server &
```

You can talk to it directly with `aws --endpoint-url http://127.0.0.1:8090 s3 ...` or `boto3`, or run the `ceph/s3-tests` subset:

```bash
git clone --depth 1 https://github.com/ceph/s3-tests bench/s3-tests
pip install boto3 munch isodate requests pytz httplib2 lxml pytest
bench/run_s3tests.sh
```

`dens emit .` prints the generated Go (~4,735 lines of standard `gofmt` Go).

## Layout

| File | Content |
|---|---|
| `01_model.dens` | `FSM UploadState`, `T[...]` models (`Bucket`, `ObjMeta` with reserved SQL column `"key"`, `Multipart`, `Part`, `Cred`), `STORE`, `QUERY`, disk blob helpers, S3 XML error formatter |
| `02_sigv4.dens` | AWS Signature Version 4 verification (`Authorization` header + presigned URLs) and `aws-chunked` payload unwrapping |
| `03_buckets.dens` | Bucket CRUD, `ListObjects` v1 & v2 (`prefix`, `delimiter`, `CommonPrefixes`, `max-keys`, `marker`/`continuation-token`, `encoding-type=url`), `ListObjectVersions` (for suite teardown), `ListMultipartUploads`, batch `DeleteObjects` (`TX in db`) |
| `04_objects.dens` | Object `PUT`/`GET`/`HEAD`/`DELETE`/`COPY`, `Range` (206/416), `ETag` (MD5 + multipart `-N`), `If-Match`/`If-None-Match` (304/412), `Content-MD5`, `Cache-Control`/`Expires`, `x-amz-meta-*`, and `FSM`+`TX` Multipart Uploads |
| `05_server.dens` | `main`: SQLite + disk init, default `s3-tests` credentials, `net/http` server |
| `06_test.dens` | Inline `TEST` covering SigV4 (valid + tampered 403), buckets, objects, Range 206, 304, Copy, ListV2, and 5 MiB Multipart Upload |
| `bench/` | `s3tests.conf`, `run_s3tests.sh`, and raw `pytest` outputs from Runs 1 & 2 |

## About the code

Written by an AI (Gemini) in one session. No Go or Python version was written, so **no size comparison is claimed**.

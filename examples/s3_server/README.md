# S3-Compatible Object Storage Server in Dens, checked with `ceph/s3-tests`

An **S3-compatible object storage server** written in **Dens** (6 files, 1,639 non-blank lines, plus a 7th file with inline tests), streaming object payloads directly to/from disk (`[stream]` + `ctx.BodyReader` + `*os.File` streaming download) and metadata in SQLite via `STORE`, with **AWS Signature V4** authentication, browser **POST Object** uploads with Policy/HMAC-SHA1, XML responses (`[as application/xml]`, `X.*`), `ListObjects` v1 & v2 pagination, `Range` / `ETag` / date conditionals, batch `DeleteObjects`, and **`FSM` + `TX`-driven Multipart Uploads**.

It is tested against the official **[`ceph/s3-tests`](https://github.com/ceph/s3-tests)** suite (the same `boto3` conformance suite used by Ceph RGW and MinIO).

**Result (fixed core scope):** **272 of 272 executed tests pass (100%)**, with **0 server panics**. The scope is 157 tests picked by name prefix, 82 further core tests listed one by one in `bench/core_extra.txt`, and 33 browser `POST` object form/policy tests (`test_post_object*`, excluding 3 that require object tagging or checksums). The other **566** tests of `test_s3.py` are not run: they need features this server does not have (real versioning with stored versions, ACL grant XML, SSE/KMS, Object Lock, bucket policy/IAM, lifecycle, logging, CORS, website, tagging, checksums, ...). Two of the 272 (`test_atomic_dual_conditional_write_1mb`, `test_atomic_write_bucket_gone`) are run with botocore's `AWS_REQUEST_CHECKSUM_CALCULATION=when_required`, because their own "interrupt" hook fires once per read of the request body and botocore >= 1.36 reads it twice by default. Read [RESULTS.md](RESULTS.md) before quoting any number.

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

`dens emit .` prints the generated Go (~3,550 lines of standard `gofmt` Go, plus 1,472 `//line` source-map comments).

## Layout

| File | Content |
|---|---|
| `01_model.dens` | `FSM UploadState`, `T[...]` models (`Bucket`, `ObjMeta` with reserved SQL column `"key"`, `Multipart`, `Part`, `Cred`), `STORE`, `QUERY`, disk blob helpers, S3 XML error formatter |
| `02_sigv4.dens` | AWS Signature Version 4 verification (`Authorization` header + presigned URLs) and `aws-chunked` payload unwrapping |
| `03_buckets.dens` | Bucket CRUD, `ListObjects` v1 & v2 (`prefix`, `delimiter`, `CommonPrefixes`, `max-keys`, `marker`/`continuation-token`, `encoding-type=url`), `ListObjectVersions` (for suite teardown), `ListMultipartUploads`, batch `DeleteObjects` (`TX in db`) |
| `04_objects.dens` | Object `PUT`/`GET`/`HEAD`/`DELETE`/`COPY`, `Range` (206/416), `ETag` (MD5 + multipart `-N`), `If-Match`/`If-None-Match` (304/412), `Content-MD5`, `UploadPartCopy`, `GetObject?partNumber`, canned ACLs (`x-amz-acl`, anonymous access to public objects), versioning flag + delete markers, presigned-URL expiry, `x-amz-meta-*` and response headers, and `FSM`+`TX` Multipart Uploads |
| `05_server.dens` | `main`: SQLite + disk init, default `s3-tests` credentials, `net/http` server |
| `06_test.dens` | Inline `TEST` covering SigV4 (valid + tampered 403), buckets, objects, Range 206, 304, Copy, ListV2, and 5 MiB Multipart Upload |
| `07_post_object.dens` | Browser `POST` Object (`multipart/form-data`), Policy JSON validation (`expiration`, `eq`, `starts-with`, `content-length-range`), HMAC-SHA1 signature, `200`/`201`/`204`/`303` responses |
| `bench/` | `s3tests.conf`, `run_s3tests.sh`, and `core_extra.txt` (the 82 extra tests), and raw `pytest` outputs |

## About the code

Written by an AI (Gemini) in one session. No Go or Python version was written, so **no size comparison is claimed**.

## Known simplifications

- Versioning is a flag plus delete markers: no older versions are stored (`?versions` lists current objects and markers only).
- ACLs are canned ACLs only (`x-amz-acl`); grant XML bodies answer `501 NotImplemented`.
- The `x-rgw-*` HEAD-bucket headers and the `?usage` summary exist only because two Ceph-specific tests ask for them.
- `x-amz-request-id` is sent on error responses only.
- SigV4 trusts the `x-amz-content-sha256` header; the body hash is not re-checked.

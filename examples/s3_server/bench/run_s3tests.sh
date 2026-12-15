#!/usr/bin/env bash
# Runs the scoped core subset of ceph/s3-tests against a running Dens S3 server (default 127.0.0.1:8090).
#   dens build .
#   PORT=8090 .dens_build/s3_server/s3_server &
#   git clone --depth 1 https://github.com/ceph/s3-tests bench/s3-tests
#   pip install -r bench/s3-tests/requirements.txt
#   bench/run_s3tests.sh
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export S3TEST_CONF="${S3TEST_CONF:-$ROOT/bench/s3tests.conf}"
EXPR="(test_bucket_list or test_bucket_listv2 or test_bucket_create or test_bucket_delete or test_list_buckets or test_object_write or test_get_object or test_put_object or test_delete_object or test_delete_objects or test_ranged_request or test_object_copy or test_multipart_upload or test_abort_multipart) and not (acl or versioning or versioned or version_if_match or current_if_match or encryption or sse or kms or policy or lifecycle or cors or lock or website or tag or logging or tenant or checksum or glacier or restore or cloud or retention or legal or post_object or anonymous or public or owner or grant or redirect or storage_class or compress or torrent or attributes or return_data or not_owned_object_bucket)"
cd "$ROOT/bench/s3-tests"
exec python3 -m pytest s3tests/functional/test_s3.py -k "$EXPR" --tb=short -q

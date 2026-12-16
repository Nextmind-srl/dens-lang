#!/usr/bin/env bash
# Runs the scoped core subset of ceph/s3-tests (239 tests) against a running Dens S3 server (default 127.0.0.1:8090).
#   dens build .
#   PORT=8090 .dens_build/s3_server/s3_server &
#   git clone --depth 1 https://github.com/ceph/s3-tests bench/s3-tests
#   pip install -r bench/s3-tests/requirements.txt
#   bench/run_s3tests.sh
#
# Part A  157 tests picked by name prefix (buckets, object write/read, copy, delete, ranges, multipart).
# Part B   80 more core tests listed one by one in bench/core_extra.txt (see RESULTS.md for what they cover).
# Part C    2 tests (test_atomic_dual_conditional_write_1mb, test_atomic_write_bucket_gone) whose own
#           "interrupt" hook fires once per read of the request body. botocore >= 1.36 reads the body twice by
#           default (CRC32 checksum), so the hook fires twice; they are run with the documented botocore setting
#           AWS_REQUEST_CHECKSUM_CALCULATION=when_required (one read).
set -uo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
export S3TEST_CONF="${S3TEST_CONF:-$ROOT/bench/s3tests.conf}"
TESTS="${S3TESTS_DIR:-$ROOT/bench/s3-tests}"
EXPR="(test_bucket_list or test_bucket_listv2 or test_bucket_create or test_bucket_delete or test_list_buckets or test_object_write or test_get_object or test_put_object or test_delete_object or test_delete_objects or test_ranged_request or test_object_copy or test_multipart_upload or test_abort_multipart) and not (acl or versioning or versioned or version_if_match or current_if_match or encryption or sse or kms or policy or lifecycle or cors or lock or website or tag or logging or tenant or checksum or glacier or restore or cloud or retention or legal or post_object or anonymous or public or owner or grant or redirect or storage_class or compress or torrent or attributes or return_data or not_owned_object_bucket)"
SPECIAL="test_atomic_dual_conditional_write_1mb test_atomic_write_bucket_gone"
cd "$TESTS"
rc=0
echo "== A: 157 tests selected by prefix"
python3 -m pytest s3tests/functional/test_s3.py -k "$EXPR" --tb=short -q || rc=1
ids=()
while read -r t; do
  [ -z "$t" ] && continue
  case " $SPECIAL " in *" $t "*) continue ;; esac
  ids+=("s3tests/functional/test_s3.py::$t")
done < "$ROOT/bench/core_extra.txt"
echo "== B: ${#ids[@]} tests from bench/core_extra.txt"
python3 -m pytest "${ids[@]}" --tb=short -q || rc=1
sp=()
for t in $SPECIAL; do sp+=("s3tests/functional/test_s3.py::$t"); done
echo "== C: 2 tests with AWS_REQUEST_CHECKSUM_CALCULATION=when_required"
AWS_REQUEST_CHECKSUM_CALCULATION=when_required python3 -m pytest "${sp[@]}" --tb=short -q || rc=1
echo "== D: 33 browser POST object tests (policy + HMAC-SHA1)"
python3 -m pytest s3tests/functional/test_s3.py -k "test_post_object and not (tags or checksum)" --tb=short -q || rc=1
exit $rc

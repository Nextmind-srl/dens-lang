#!/usr/bin/env python3
"""Real A/B maintenance benchmark across MULTIPLE existing Dens example apps
(not just examples/s3_server): generalizes benchmarks/quantized_s3_ab/run_ab.py
to one task set spanning several real applications already in the repo
(s3_server, todobackend, petstore), to check whether the quantized-context
accuracy drop seen on small local models (qwen2.5-coder:7b) on s3_server is
specific to that app or systemic across different domains/styles.

Arm A (full_repo): all .dens files of the task's OWN app supplied verbatim.
Arm B (quantized): output of `dens context <app_dir> <symbol> --budget 1200 [flags]`.

Methodology mirrors benchmarks/quantized_s3_ab/run_ab.py exactly (same
verification approach: brace-balanced function splice + hidden regression
assertions appended to the app's own test file + the app's FULL existing
test suite re-run via `dens test .`). Reuses that script's parsing/splicing
code verbatim; only the "one fixed app dir" assumption is generalized to a
per-task `app_dir`.
"""

from __future__ import annotations

import argparse
import json
import re
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[2]
DENS_EXE = REPO_ROOT / "bin" / "dens.exe"
OUT_DIR = Path(__file__).resolve().parent
RAW_RESULTS_PATH = OUT_DIR / "raw_results.json"

OLLAMA_URL = "http://127.0.0.1:11434/api/chat"
MODELS = ["qwen2.5-coder:14b", "qwen2.5-coder:7b"]
BUDGET_TOKENS = 1200
MAX_ATTEMPTS = 2
TEST_TIMEOUT_SEC = 45
OLLAMA_TIMEOUT_SEC = 600

SYSTEM_PROMPT = (
    "You are maintaining an existing Dens codebase. "
    "Dens is a compact language that transpiles to Go:\n"
    "- Function syntax: `F name(arg:type, ...)->?RetType{ ... }` (or `->RetType` / no return)\n"
    "- Error assertion macro: `FAIL <cond> <http_code> \"<ErrorCode>|<Message>\"` (auto-returns error)\n"
    "- Return statement: `R <expr>` (or `return ...`)\n"
    "- Ternary-like assignment: `x = ? cond => val`\n"
    "- Standard Go packages (`strings`, `strconv`, etc.) are already imported in `main`.\n\n"
    "Output ONLY the complete updated function `F <target_symbol>(...){...}` inside a single "
    "```dens code block. Do not rename the function or output any other functions."
)

TASKS: list[dict[str, Any]] = [
    {
        "id": "M1_CANNED_ACL",
        "app_dir": "examples/s3_server",
        "test_file": "06_test.dens",
        "file": "01_model.dens",
        "symbol": "cannedAcl",
        "context_flags": [],
        "spec": (
            "Task M1_CANNED_ACL — Update `F cannedAcl(h:s)->?s` in `01_model.dens` (keep exact signature):\n"
            "1. Normalize `h` by trimming surrounding whitespace and converting to lowercase "
            "(`norm := strings.TrimSpace(strings.ToLower(h))`).\n"
            "2. If `norm == \"\"`, return `\"private\"`.\n"
            "3. Allow `\"log-delivery-write\"` in addition to the existing 7 canned ACLs "
            "(`\"private\"`, `\"public-read\"`, `\"public-read-write\"`, `\"authenticated-read\"`, "
            "`\"bucket-owner-read\"`, `\"bucket-owner-full-control\"`, `\"aws-exec-read\"`).\n"
            "4. Otherwise call `FAIL true 400 \"InvalidArgument|Invalid canned ACL\"` and `R \"\"`."
        ),
        "hidden_test": """
// === AB HIDDEN TEST: M1_CANNED_ACL ===
aclNorm, aclErr := cannedAcl("  Log-Delivery-Write ")
aclErr == nil
aclNorm == "log-delivery-write"
aclBlank, aclBlankErr := cannedAcl("   ")
aclBlankErr == nil
aclBlank == "private"
_, aclBadErr := cannedAcl("custom-unknown")
aclBadErr != nil
r = signAndCall("PUT", "/my-bucket/acl-log.txt", "log", "AKTEST", "SKTEST", map[string]string{"X-Amz-Acl": "  Log-Delivery-Write  "})
r.Code == 200
r = signAndCall("PUT", "/my-bucket/acl-priv-ws.txt", "p", "AKTEST", "SKTEST", map[string]string{"X-Amz-Acl": "   "})
r.Code == 200
r = signAndCall("PUT", "/my-bucket/acl-bad.txt", "b", "AKTEST", "SKTEST", map[string]string{"X-Amz-Acl": "not-valid-acl"})
r.Code == 400
strings.Contains(r.Body.String(), "<Code>InvalidArgument</Code>") == true
""",
        "reference_patch": """F cannedAcl(h:s)->?s{
norm := strings.TrimSpace(strings.ToLower(h))
if norm == "" { R "private" }
for _, a := range []string{"private", "public-read", "public-read-write", "authenticated-read", "bucket-owner-read", "bucket-owner-full-control", "aws-exec-read", "log-delivery-write"} {
if norm == a { R norm }
}
FAIL true 400 "InvalidArgument|Invalid canned ACL"
R ""
}""",
    },
    {
        "id": "M2_PRECOND_MAX_SIZE",
        "app_dir": "examples/s3_server",
        "test_file": "06_test.dens",
        "file": "04_objects.dens",
        "symbol": "putPrecondErr",
        "context_flags": ["--edit-sig"],
        "spec": (
            "Task M2_PRECOND_MAX_SIZE — Update `F putPrecondErr(hdrs:{s:s},live:ObjMeta,exists:b)->?` "
            "in `04_objects.dens` (keep exact signature unchanged so `commitObject` compiles cleanly):\n"
            "1. Keep existing `if-none-match` and `if-match` checks intact.\n"
            "2. Also inspect optional header `hdrs[\"x-amz-if-max-size\"]`:\n"
            "   - If non-empty, parse base-10 int64: `maxSz, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)`.\n"
            "   - If `err != nil || maxSz < 0`, call `FAIL true 400 \"InvalidArgument|Invalid x-amz-if-max-size\"`.\n"
            "   - If `exists && live.Size > maxSz`, call "
            "`FAIL true 412 \"PreconditionFailed|At least one of the pre-conditions you specified did not hold\"`.\n"
            "3. Return `R nil` when all preconditions pass."
        ),
        "hidden_test": """
// === AB HIDDEN TEST: M2_PRECOND_MAX_SIZE ===
r = signAndCall("PUT", "/my-bucket/maxsz.txt", "1234567890", "AKTEST", "SKTEST", nil)
r.Code == 200
r = signAndCall("PUT", "/my-bucket/maxsz.txt", "tiny", "AKTEST", "SKTEST", map[string]string{"X-Amz-If-Max-Size": "5"})
r.Code == 412
strings.Contains(r.Body.String(), "<Code>PreconditionFailed</Code>") == true
r = signAndCall("PUT", "/my-bucket/maxsz.txt", "ok", "AKTEST", "SKTEST", map[string]string{"X-Amz-If-Max-Size": "10"})
r.Code == 200
r = signAndCall("PUT", "/my-bucket/maxsz.txt", "bad", "AKTEST", "SKTEST", map[string]string{"X-Amz-If-Max-Size": "abc"})
r.Code == 400
strings.Contains(r.Body.String(), "<Code>InvalidArgument</Code>") == true
r = signAndCall("PUT", "/my-bucket/maxsz.txt", "neg", "AKTEST", "SKTEST", map[string]string{"X-Amz-If-Max-Size": "-1"})
r.Code == 400
r = signAndCall("PUT", "/my-bucket/maxsz-fresh.txt", "fresh", "AKTEST", "SKTEST", map[string]string{"X-Amz-If-Max-Size": "0"})
r.Code == 200
""",
        "reference_patch": """F putPrecondErr(hdrs:{s:s},live:ObjMeta,exists:b)->?{
if inm := hdrs["if-none-match"]; inm != "" {
FAIL exists && (inm == "*" || strings.Trim(inm, "\\"") == strings.Trim(live.Etag, "\\"")) 412 "PreconditionFailed|At least one of the pre-conditions you specified did not hold"
}
if im := hdrs["if-match"]; im != "" {
FAIL !exists 404 "NoSuchKey|The specified key does not exist."
FAIL im != "*" && strings.Trim(im, "\\"") != strings.Trim(live.Etag, "\\"") 412 "PreconditionFailed|At least one of the pre-conditions you specified did not hold"
}
if raw := hdrs["x-amz-if-max-size"]; raw != "" {
maxSz, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
FAIL err != nil || maxSz < 0 400 "InvalidArgument|Invalid x-amz-if-max-size"
FAIL exists && live.Size > maxSz 412 "PreconditionFailed|At least one of the pre-conditions you specified did not hold"
}
R nil
}""",
    },
    {
        "id": "M3_PUTKEY_STORAGE_CLASS",
        "app_dir": "examples/s3_server",
        "test_file": "06_test.dens",
        "file": "04_objects.dens",
        "symbol": "putKey",
        "context_flags": [],
        "spec": (
            "Task M3_PUTKEY_STORAGE_CLASS — Update `F putKey(ctx:ReqCtx)->?any` in `04_objects.dens` "
            "(keep exact signature unchanged):\n"
            "1. Keep `?acl`, `uploadId`/`partNumber`, `x-amz-copy-source`, `cannedAcl`, `uniqueBlob`, `streamToBlob`, "
            "`content-md5`, `ObjMeta`, `commitObject`, `ETag`, and `versionHeader` intact.\n"
            "2. For standard PutObject requests (after handling `?acl`, `uploadPart`, `copyObject`), check optional header "
            "`sc := hdrs[\"x-amz-storage-class\"]`:\n"
            "   - If `sc != \"\"`, require `sc` to be strictly one of `"
            "\"STANDARD\", \"STANDARD_IA\", \"ONEZONE_IA\", \"GLACIER\", \"DEEP_ARCHIVE\"`.\n"
            "   - If not one of those 5 values, fail immediately (before streaming blob) with "
            "`FAIL true 400 \"InvalidStorageClass|The storage class you specified is not valid\"`.\n"
            "3. After `commitObject(...)!`, if `sc != \"\" && sc != \"STANDARD\"`, set `ctx.Out[\"x-amz-storage-class\"] = sc`."
        ),
        "hidden_test": """
// === AB HIDDEN TEST: M3_PUTKEY_STORAGE_CLASS ===
r = signAndCall("PUT", "/my-bucket/sc-ia.txt", "cold-data", "AKTEST", "SKTEST", map[string]string{"X-Amz-Storage-Class": "STANDARD_IA"})
r.Code == 200
len(r.Header()["x-amz-storage-class"]) == 1
r.Header()["x-amz-storage-class"][0] == "STANDARD_IA"
r = signAndCall("PUT", "/my-bucket/sc-std.txt", "std-data", "AKTEST", "SKTEST", map[string]string{"X-Amz-Storage-Class": "STANDARD"})
r.Code == 200
len(r.Header()["x-amz-storage-class"]) == 0
r = signAndCall("PUT", "/my-bucket/sc-bad.txt", "bad-data", "AKTEST", "SKTEST", map[string]string{"X-Amz-Storage-Class": "TAPE_99"})
r.Code == 400
strings.Contains(r.Body.String(), "<Code>InvalidStorageClass</Code>") == true
""",
        "reference_patch": """F putKey(ctx:ReqCtx)->?any{
key := ctx.Params["key"]
if key == "" { return createBucket(ctx) }
cred := authOpt(ctx)!
bucket := ctx.Params["bucket"]
bk, err := findBucket(bucket)
FAIL err != nil 404 "NoSuchBucket|The specified bucket does not exist"
FAIL !canWrite(cred, bk.Owner, bk.Acl) 403 "AccessDenied|Access Denied"
hdrs := lowerHeaders(ctx)
if _, hasAcl := ctx.QueryAll["acl"]; hasAcl {
return putObjectAcl(hdrs, bucket, key)
}
if ctx.Query["uploadId"] != "" && ctx.Query["partNumber"] != "" {
if hdrs["x-amz-copy-source"] != "" {
return uploadPartCopy(ctx, cred, hdrs, bucket, key)
}
return uploadPart(ctx, bucket, key)
}
if hdrs["x-amz-copy-source"] != "" {
return copyObject(ctx, cred, hdrs, bk, key)
}
sc := hdrs["x-amz-storage-class"]
if sc != "" {
validSc := sc == "STANDARD" || sc == "STANDARD_IA" || sc == "ONEZONE_IA" || sc == "GLACIER" || sc == "DEEP_ARCHIVE"
FAIL !validSc 400 "InvalidStorageClass|The storage class you specified is not valid"
}
acl := cannedAcl(hdrs["x-amz-acl"])!
rel := uniqueBlob(bucket + "/" + key + "/" + cred.UserId)
st := streamToBlob(rel, payloadReader(ctx))!
if md5Hdr := hdrs["content-md5"]; md5Hdr != "" && st.Md5B64 != md5Hdr {
removeBlob(rel)
FAIL true 400 "BadDigest|The Content-MD5 you specified did not match what we received."
}
etag := "\\"" + st.Md5Hex + "\\""
ct := hdrs["content-type"]
ct = ? ct == "" => "application/octet-stream"
rec := ObjMeta{Bucket: bucket, Key: key, Size: st.Size, Etag: etag, ContentType: ct, MetaJson: extractUserMeta(ctx), DiskPath: rel, LastModified: nowISO(), Acl: acl}
done := commitObject(rec, hdrs, rel)!
ctx.Out["ETag"] = etag
if sc != "" && sc != "STANDARD" {
ctx.Out["x-amz-storage-class"] = sc
}
versionHeader(ctx, bk, done)
R ""
}""",
    },
    {
        "id": "T1_TODO_ORDER_VALIDATION",
        "app_dir": "examples/todobackend",
        "test_file": "03_test.dens",
        "file": "01_todos.dens",
        "symbol": "patchTodo",
        "context_flags": [],
        "spec": (
            "Task T1_TODO_ORDER_VALIDATION — Update `F patchTodo(ctx:ReqCtx)->?any` in `01_todos.dens` "
            "(keep exact signature unchanged):\n"
            "1. Keep the existing `cors(ctx)`, `findTodo(ctx)!`, and the three `J.*` field updates "
            "(`title`, `completed`, `order`) exactly as they are.\n"
            "2. Keep the existing `FAIL t.Title == \"\" 422 \"title: can't be blank\"` check.\n"
            "3. Add a new check right after it: if `t.Order < 0`, call "
            "`FAIL true 422 \"order: must be >= 0\"`.\n"
            "4. Keep `t = SaveTodo(t)!` and `R view(ctx, t)` as the final two lines."
        ),
        "hidden_test": """
// === AB HIDDEN TEST: T1_TODO_ORDER_VALIDATION ===
code, body, _ = call("POST", "/todos", "{\\"title\\":\\"order check\\",\\"order\\":1}")
code == 201
code, _, _ = call("PATCH", "/todos/2", "{\\"order\\":-1}")
code == 422
code, body, _ = call("PATCH", "/todos/2", "{\\"order\\":3}")
code == 200
J.int(body, "order") == 3
""",
        "reference_patch": """F patchTodo(ctx:ReqCtx)->?any{
cors(ctx)
t := findTodo(ctx)!
t.Title = J.str(ctx.Body, "title", t.Title)
t.Completed = J.bool(ctx.Body, "completed", t.Completed)
t.Order = J.int(ctx.Body, "order", t.Order)
FAIL t.Title == "" 422 "title: can't be blank"
FAIL t.Order < 0 422 "order: must be >= 0"
t = SaveTodo(t)!
R view(ctx, t)
}""",
    },
    {
        "id": "P1_FINDBYSTATUS_MULTI",
        "app_dir": "examples/petstore",
        "test_file": "05_test.dens",
        "file": "02_pets.dens",
        "symbol": "findByStatus",
        "context_flags": [],
        "spec": (
            "Task P1_FINDBYSTATUS_MULTI — Update `F findByStatus(ctx:ReqCtx)->?any` in `02_pets.dens` "
            "(keep exact signature unchanged):\n"
            "1. Read `raw := ctx.Query[\"status\"]` and split it on commas into a list of candidate statuses.\n"
            "2. For each candidate, trim whitespace and lowercase it (so `\"SOLD\"`, `\" sold \"` are accepted).\n"
            "3. If ANY candidate (after normalizing) is not in `petStatuses`, "
            "`FAIL true 400 \"status: must be available, pending or sold\"` (same message/code as before).\n"
            "4. Return every pet in `sortedPets()` whose `status` field matches ANY of the normalized "
            "candidate statuses (union), preserving the existing sorted order."
        ),
        "hidden_test": """
// === AB HIDDEN TEST: P1_FINDBYSTATUS_MULTI ===
code, body = call("POST", "/pet", "{\\"name\\":\\"fresh\\",\\"photoUrls\\":[\\"a\\"],\\"status\\":\\"available\\"}", tok)
code == 200
code, body = call("GET", "/pet/findByStatus?status=SOLD", "", tok)
code == 200
len(J.path(body, "").([]any)) == 1
code, body = call("GET", "/pet/findByStatus?status=sold,available", "", tok)
code == 200
len(J.path(body, "").([]any)) == 2
code, _ = call("GET", "/pet/findByStatus?status=sold,bogus", "", tok)
code == 400
""",
        "reference_patch": """F findByStatus(ctx:ReqCtx)->?any{
raw := ctx.Query["status"]
wanted := []string{}
for _, v := range strings.Split(raw, ",") {
norm := strings.ToLower(strings.TrimSpace(v))
FAIL !slices.Contains(petStatuses, norm) 400 "status: must be available, pending or sold"
wanted = append(wanted, norm)
}
out := []any{}
for _, p := range sortedPets() {
st, _ := p.(map[string]any)["status"].(string)
out = ? slices.Contains(wanted, st) => append(out, p)
}
R out
}""",
    },
]


def find_function_span(source: str, func_name: str) -> tuple[int, int] | None:
    pattern = re.compile(rf"(?m)^F\s+{re.escape(func_name)}\s*\(")
    m = pattern.search(source)
    if not m:
        return None
    start = m.start()
    i = m.end() - 1
    n = len(source)

    paren_depth = 0
    in_str = False
    in_raw = False
    escape = False
    body_open = -1
    while i < n:
        ch = source[i]
        if in_str:
            if escape:
                escape = False
            elif ch == "\\":
                escape = True
            elif ch == '"':
                in_str = False
        elif in_raw:
            if ch == "`":
                in_raw = False
        else:
            if ch == '"':
                in_str = True
            elif ch == "`":
                in_raw = True
            elif ch == "(":
                paren_depth += 1
            elif ch == ")":
                paren_depth = max(0, paren_depth - 1)
            elif ch == "/" and i + 1 < n and source[i + 1] == "/":
                nl = source.find("\n", i)
                i = n if nl == -1 else nl
            elif ch == "{" and paren_depth == 0:
                body_open = i
                break
        i += 1
    if body_open == -1:
        return None

    depth = 0
    in_str = False
    in_raw = False
    escape = False
    i = body_open
    while i < n:
        ch = source[i]
        if in_str:
            if escape:
                escape = False
            elif ch == "\\":
                escape = True
            elif ch == '"':
                in_str = False
        elif in_raw:
            if ch == "`":
                in_raw = False
        else:
            if ch == '"':
                in_str = True
            elif ch == "`":
                in_raw = True
            elif ch == "/" and i + 1 < n and source[i + 1] == "/":
                nl = source.find("\n", i)
                i = n if nl == -1 else nl
            elif ch == "{":
                depth += 1
            elif ch == "}":
                depth -= 1
                if depth == 0:
                    return (start, i + 1)
        i += 1
    return None


def extract_function(raw_output: str, func_name: str) -> str | None:
    fences = re.findall(r"```[a-zA-Z0-9_-]*\s*\n(.*?)```", raw_output, flags=re.S)
    candidates = [b for b in fences if re.search(rf"\bF\s+{re.escape(func_name)}\s*\(", b)]
    candidates.extend(fences)
    candidates.append(raw_output)
    for cand in candidates:
        cand_norm = cand.replace("\r\n", "\n")
        cand_norm = re.sub(rf"(?m)^[ \t]+(?=F\s+{re.escape(func_name)}\s*\()", "", cand_norm)
        span = find_function_span(cand_norm, func_name)
        if span:
            return cand_norm[span[0] : span[1]]
    return None


def replace_function(file_text: str, func_name: str, new_func: str) -> str:
    norm = file_text.replace("\r\n", "\n")
    span = find_function_span(norm, func_name)
    if not span:
        raise ValueError(f"Function {func_name} not found in target file")
    return norm[: span[0]] + new_func.strip() + norm[span[1] :]


def build_full_repo_context(app_dir: Path) -> str:
    parts: list[str] = []
    for p in sorted(app_dir.glob("[0-9][0-9]_*.dens")):
        txt = p.read_text(encoding="utf-8")
        parts.append(f"=== {p.name} ===\n{txt}")
    return "\n\n".join(parts)


def build_quantized_context(app_dir: Path, symbol: str, flags: list[str]) -> str:
    cmd = [str(DENS_EXE), "context", str(app_dir), symbol, "--budget", str(BUDGET_TOKENS), *flags]
    proc = subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8", check=True)
    return proc.stdout


def copy_clean_app(app_dir: Path, dst: Path) -> None:
    for p in sorted(app_dir.glob("[0-9][0-9]_*.dens")):
        txt = p.read_text(encoding="utf-8").replace("\r\n", "\n")
        (dst / p.name).write_text(txt, encoding="utf-8", newline="\n")


def inject_hidden_test(tmp_dir: Path, test_file_name: str, hidden_snippet: str) -> None:
    test_file = tmp_dir / test_file_name
    txt = test_file.read_text(encoding="utf-8").replace("\r\n", "\n").rstrip()
    if not txt.endswith("}"):
        raise ValueError(f"Expected {test_file_name} to end with closing '}}'")
    updated = txt[:-1].rstrip() + "\n" + hidden_snippet.strip() + "\n}\n"
    test_file.write_text(updated, encoding="utf-8", newline="\n")


def run_dens_test(tmp_dir: Path) -> tuple[bool, int, str]:
    t0 = time.perf_counter()
    try:
        proc = subprocess.run(
            [str(DENS_EXE), "test", "."],
            cwd=str(tmp_dir),
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=TEST_TIMEOUT_SEC,
        )
        elapsed_ms = int((time.perf_counter() - t0) * 1000)
        combined = (proc.stdout or "") + ("\n" + proc.stderr if proc.stderr else "")
        ok = proc.returncode == 0
        return ok, elapsed_ms, combined.strip()
    except subprocess.TimeoutExpired as exc:
        elapsed_ms = int((time.perf_counter() - t0) * 1000)
        return False, elapsed_ms, f"TIMEOUT after {TEST_TIMEOUT_SEC}s: {exc}"


def call_ollama(model: str, messages: list[dict[str, str]], num_ctx: int) -> dict[str, Any]:
    payload = {
        "model": model,
        "messages": messages,
        "stream": False,
        "think": False,
        "options": {"temperature": 0.0, "num_ctx": num_ctx, "num_predict": 2048},
    }
    data = json.dumps(payload).encode("utf-8")
    req = urllib.request.Request(
        OLLAMA_URL, data=data, headers={"Content-Type": "application/json"}, method="POST"
    )
    t0 = time.perf_counter()
    with urllib.request.urlopen(req, timeout=OLLAMA_TIMEOUT_SEC) as resp:
        raw = resp.read().decode("utf-8")
    wall_ms = int((time.perf_counter() - t0) * 1000)
    parsed = json.loads(raw)
    parsed["_wall_ms"] = wall_ms
    return parsed


def apps_in(tasks: list[dict[str, Any]]) -> set[str]:
    return {t["app_dir"] for t in tasks}


def verify_reference_patches() -> bool:
    print("=== Verifying baseline & reference patches across all apps ===")
    for app_dir_rel in sorted(apps_in(TASKS)):
        app_dir = REPO_ROOT / app_dir_rel
        with tempfile.TemporaryDirectory(prefix="dens_ab_base_", ignore_cleanup_errors=True) as td:
            tmp = Path(td)
            copy_clean_app(app_dir, tmp)
            ok, ms, out = run_dens_test(tmp)
            print(f"Baseline clean {app_dir_rel}: ok={ok} ({ms} ms)")
            if not ok:
                print(out)
                return False

    for task in TASKS:
        app_dir = REPO_ROOT / task["app_dir"]
        with tempfile.TemporaryDirectory(prefix=f"dens_ab_ref_{task['id']}_", ignore_cleanup_errors=True) as td:
            tmp = Path(td)
            copy_clean_app(app_dir, tmp)
            target = tmp / task["file"]
            patched = replace_function(target.read_text(encoding="utf-8"), task["symbol"], task["reference_patch"])
            target.write_text(patched, encoding="utf-8", newline="\n")
            inject_hidden_test(tmp, task["test_file"], task["hidden_test"])
            ok, ms, out = run_dens_test(tmp)
            print(f"Reference {task['id']} ({task['app_dir']}): ok={ok} ({ms} ms)")
            if not ok:
                print(out)
                return False
    return True


def unload_model(model: str) -> None:
    payload = {"model": model, "messages": [], "keep_alive": 0}
    req = urllib.request.Request(
        OLLAMA_URL, data=json.dumps(payload).encode("utf-8"), headers={"Content-Type": "application/json"}, method="POST"
    )
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            resp.read()
    except Exception:
        pass


def run_single(model: str, arm: str, task: dict[str, Any], full_ctx: str, quant_ctx: str) -> dict[str, Any]:
    context_text = full_ctx if arm == "full_repo" else quant_ctx
    num_ctx = 28672 if arm == "full_repo" else 4096

    user_prompt = (
        f"CONTEXT ({arm}):\n"
        f"{context_text}\n\n"
        f"TASK:\n{task['spec']}\n\n"
        f"Return ONLY the updated `F {task['symbol']}(...){{...}}` inside a single ```dens block."
    )
    messages: list[dict[str, str]] = [
        {"role": "system", "content": SYSTEM_PROMPT},
        {"role": "user", "content": user_prompt},
    ]

    attempts: list[dict[str, Any]] = []
    passed = False
    pass_attempt: int | None = None
    app_dir = REPO_ROOT / task["app_dir"]

    for attempt_idx in range(1, MAX_ATTEMPTS + 1):
        try:
            resp = call_ollama(model, messages, num_ctx=num_ctx)
        except (urllib.error.URLError, TimeoutError, OSError) as exc:
            attempts.append(
                {
                    "attempt": attempt_idx,
                    "prompt_tokens": 0,
                    "completion_tokens": 0,
                    "wall_ms": OLLAMA_TIMEOUT_SEC * 1000,
                    "passed": False,
                    "failure_stage": "ollama_error",
                    "error_summary": str(exc),
                }
            )
            break

        reply = resp.get("message", {}).get("content", "")
        prompt_tok = int(resp.get("prompt_eval_count") or 0)
        comp_tok = int(resp.get("eval_count") or 0)
        wall_ms = int(resp.get("_wall_ms") or 0)

        extracted = extract_function(reply, task["symbol"])
        if not extracted:
            err_msg = f"Could not extract `F {task['symbol']}(...) {{ ... }}` from your response."
            attempts.append(
                {
                    "attempt": attempt_idx,
                    "prompt_tokens": prompt_tok,
                    "completion_tokens": comp_tok,
                    "wall_ms": wall_ms,
                    "passed": False,
                    "failure_stage": "extract",
                    "error_summary": err_msg,
                }
            )
            messages.append({"role": "assistant", "content": reply})
            messages.append(
                {
                    "role": "user",
                    "content": err_msg + " Return ONLY the complete `F " + task["symbol"] + "(...){...}` in a ```dens block.",
                }
            )
            continue

        with tempfile.TemporaryDirectory(prefix=f"dens_ab_{task['id']}_", ignore_cleanup_errors=True) as td:
            tmp = Path(td)
            copy_clean_app(app_dir, tmp)
            target = tmp / task["file"]
            try:
                patched = replace_function(target.read_text(encoding="utf-8"), task["symbol"], extracted)
            except Exception as exc:
                err_msg = f"Patch error: {exc}"
                attempts.append(
                    {
                        "attempt": attempt_idx,
                        "prompt_tokens": prompt_tok,
                        "completion_tokens": comp_tok,
                        "wall_ms": wall_ms,
                        "passed": False,
                        "failure_stage": "patch",
                        "error_summary": err_msg,
                    }
                )
                break
            target.write_text(patched, encoding="utf-8", newline="\n")
            inject_hidden_test(tmp, task["test_file"], task["hidden_test"])
            ok, test_ms, test_out = run_dens_test(tmp)

        tail = "\n".join(test_out.splitlines()[-25:])
        attempts.append(
            {
                "attempt": attempt_idx,
                "prompt_tokens": prompt_tok,
                "completion_tokens": comp_tok,
                "wall_ms": wall_ms,
                "test_ms": test_ms,
                "passed": ok,
                "failure_stage": None if ok else "dens_test",
                "error_summary": None if ok else tail,
            }
        )
        if ok:
            passed = True
            pass_attempt = attempt_idx
            break

        messages.append({"role": "assistant", "content": reply})
        messages.append(
            {
                "role": "user",
                "content": (
                    f"`dens test .` failed with:\n```\n{tail}\n```\n"
                    f"Fix `F {task['symbol']}` and return ONLY the updated `F {task['symbol']}(...){{...}}` inside a ```dens block."
                ),
            }
        )

    tot_prompt = sum(a.get("prompt_tokens", 0) for a in attempts)
    tot_comp = sum(a.get("completion_tokens", 0) for a in attempts)
    tot_wall = sum(a.get("wall_ms", 0) for a in attempts)
    att1_prompt = attempts[0].get("prompt_tokens", 0) if attempts else 0
    return {
        "model": model,
        "arm": arm,
        "task_id": task["id"],
        "app_dir": task["app_dir"],
        "symbol": task["symbol"],
        "file": task["file"],
        "context_chars": len(context_text),
        "passed": passed,
        "pass_attempt": pass_attempt,
        "attempt1_prompt_tokens": att1_prompt,
        "total_prompt_tokens": tot_prompt,
        "total_completion_tokens": tot_comp,
        "total_tokens": tot_prompt + tot_comp,
        "total_wall_ms": tot_wall,
        "attempts": attempts,
    }


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--verify-ref", action="store_true", help="Only verify baseline and reference patches.")
    parser.add_argument("--resume", action="store_true", help="Skip baseline verify and resume missing runs from raw_results.json.")
    args = parser.parse_args()

    if not args.resume:
        if not verify_reference_patches():
            print("Reference verification failed!")
            return 1
        if args.verify_ref:
            print("All reference patches passed!")
            return 0

    full_ctxs = {t["id"]: build_full_repo_context(REPO_ROOT / t["app_dir"]) for t in TASKS}
    quant_contexts = {t["id"]: build_quantized_context(REPO_ROOT / t["app_dir"], t["symbol"], t["context_flags"]) for t in TASKS}

    for t in TASKS:
        print(f"[{t['id']}] app={t['app_dir']} full={len(full_ctxs[t['id']])} chars quantized={len(quant_contexts[t['id']])} chars")

    results: list[dict[str, Any]] = []
    done_keys: set[tuple[str, str, str]] = set()
    if args.resume and RAW_RESULTS_PATH.exists():
        prev = json.loads(RAW_RESULTS_PATH.read_text(encoding="utf-8"))
        results = list(prev.get("runs") or [])
        done_keys = {(r["model"], r["arm"], r["task_id"]) for r in results}
        print(f"Resuming with {len(results)} completed runs already in raw_results.json")

    repo_commit = subprocess.run(
        ["git", "rev-parse", "--short", "HEAD"], cwd=str(REPO_ROOT), capture_output=True, text=True
    ).stdout.strip()

    def write_results() -> None:
        payload = {
            "benchmark": "quantized_multiapp_ab",
            "repo_commit": repo_commit,
            "budget_tokens": BUDGET_TOKENS,
            "max_attempts": MAX_ATTEMPTS,
            "models": MODELS,
            "tasks": [{"id": t["id"], "app_dir": t["app_dir"]} for t in TASKS],
            "full_repo_chars": {k: len(v) for k, v in full_ctxs.items()},
            "quantized_chars": {k: len(v) for k, v in quant_contexts.items()},
            "runs": results,
        }
        RAW_RESULTS_PATH.write_text(json.dumps(payload, indent=2), encoding="utf-8", newline="\n")

    for model in MODELS:
        for arm in ("quantized", "full_repo"):
            pending_tasks = [t for t in TASKS if (model, arm, t["id"]) not in done_keys]
            if not pending_tasks:
                continue
            unload_model(model)
            for task in pending_tasks:
                print(f"Running model={model} arm={arm} task={task['id']} ({task['app_dir']}) ...", flush=True)
                res = run_single(model, arm, task, full_ctxs[task["id"]], quant_contexts[task["id"]])
                results.append(res)
                write_results()
                print(
                    f"  -> passed={res['passed']} (attempt={res['pass_attempt']}) "
                    f"att1_prompt={res['attempt1_prompt_tokens']} tot_tok={res['total_tokens']} wall={res['total_wall_ms']}ms",
                    flush=True,
                )
        unload_model(model)

    print(f"Wrote {RAW_RESULTS_PATH}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

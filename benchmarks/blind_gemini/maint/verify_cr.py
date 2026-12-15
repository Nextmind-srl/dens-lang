import sys, json, urllib.request, urllib.error, uuid

BASE = sys.argv[1].rstrip("/")
uid = uuid.uuid4().hex[:8]

def req(method, path, body=None, token=None):
    headers = {"Content-Type": "application/json"}
    if token:
        headers["Authorization"] = f"Token {token}"
    data = json.dumps(body).encode("utf-8") if body is not None else None
    r = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(r, timeout=10) as resp:
            raw = resp.read().decode("utf-8")
            return resp.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as e:
        raw = e.read().decode("utf-8")
        return e.code, (json.loads(raw) if raw else None)

passed = 0
total = 0
def check(name, cond, detail=""):
    global passed, total
    total += 1
    if cond:
        passed += 1
        print(f"PASS  {name}")
    else:
        print(f"FAIL  {name}: {detail}")

# 0. Register user
st, res = req("POST", "/api/users", {"user": {"username": f"cr_{uid}", "email": f"cr_{uid}@example.com", "password": "Password123!"}})
check("register", st in (200, 201) and res and "user" in res, f"st={st} res={res}")
tok = res["user"]["token"]

# 1. CR1: >5 tags rejected with 422 and exact error message
st, res = req("POST", "/api/articles", {"article": {"title": f"Too Many Tags {uid}", "description": "desc", "body": "hello world", "tagList": ["t1","t2","t3","t4","t5","t6"]}}, tok)
check("cr1_reject_6_tags_status", st == 422, f"got {st} {res}")
errs = (res or {}).get("errors", {}).get("tagList", [])
check("cr1_reject_6_tags_msg", errs == ["must have at most 5 tags"], f"got {res}")

# 2. CR1 boundary: 5 tags accepted + CR3 readingTimeMinutes=1 for short body
st, res = req("POST", "/api/articles", {"article": {"title": f"Five Tags Alpha {uid}", "description": "Quantum physics intro", "body": "one two three", "tagList": ["a","b","c","d","e"]}}, tok)
check("cr1_allow_5_tags", st in (200, 201), f"got {st} {res}")
art1 = (res or {}).get("article", {})
check("cr3_short_body_reading_time", art1.get("readingTimeMinutes") == 1, f"got {art1.get('readingTimeMinutes')}")

# 3. CR3: 401 words -> ceil(401/200) = 3 minutes
long_body = " ".join(["word"] * 401)
st, res = req("POST", "/api/articles", {"article": {"title": f"Long Read Beta {uid}", "description": "Deep dive into compilers", "body": long_body, "tagList": ["compilers"]}}, tok)
check("cr3_create_long", st in (200, 201), f"got {st} {res}")
art2 = (res or {}).get("article", {})
check("cr3_401_words_is_3_min", art2.get("readingTimeMinutes") == 3, f"got {art2.get('readingTimeMinutes')}")

# 4. CR3: GET single article includes readingTimeMinutes
st, res = req("GET", f"/api/articles/{art2.get('slug','')}")
check("cr3_get_single_reading_time", st == 200 and (res or {}).get("article", {}).get("readingTimeMinutes") == 3, f"got {st} {res}")

# 5. CR2: GET /api/articles?q=QUANTUM (case-insensitive match on description)
st, res = req("GET", f"/api/articles?q=QUANTUM&author=cr_{uid}")
arts = (res or {}).get("articles", [])
check("cr2_filter_q_description_ci", st == 200 and len(arts) == 1 and arts[0].get("slug") == art1.get("slug"), f"got {len(arts)} {arts}")
check("cr3_list_includes_reading_time", len(arts) == 1 and arts[0].get("readingTimeMinutes") == 1, f"got {arts}")

# 6. CR2: GET /api/articles?q=beta (case-insensitive match on title)
st, res = req("GET", f"/api/articles?q=beta&author=cr_{uid}")
arts = (res or {}).get("articles", [])
check("cr2_filter_q_title_ci", st == 200 and len(arts) == 1 and arts[0].get("slug") == art2.get("slug") and arts[0].get("readingTimeMinutes") == 3, f"got {len(arts)} {arts}")

print(f"CR_TOTAL {passed}/{total}")
sys.exit(0 if passed == total else 1)

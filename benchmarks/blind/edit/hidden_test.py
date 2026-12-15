#!/usr/bin/env python3
"""Hidden acceptance tests for EDIT_TASK.md (C1 pagination cap, C2 popular tags, C3 length limits).
Usage: hidden_test.py http://localhost:PORT  -> prints C1 a/b C2 a/b C3 a/b; needs a fresh server."""
import json, sys, urllib.request, urllib.error, random

BASE = sys.argv[1].rstrip("/") + "/api"
res = {"C1": [0, 0], "C2": [0, 0], "C3": [0, 0]}
fails = []


def call(method, path, body=None, token=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(BASE + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", "Token " + token)
    try:
        with urllib.request.urlopen(req, timeout=10) as r:
            raw = r.read()
            return r.status, (json.loads(raw) if raw else None)
    except urllib.error.HTTPError as e:
        raw = e.read()
        try:
            return e.code, json.loads(raw) if raw else None
        except Exception:
            return e.code, None
    except Exception as e:
        return 0, str(e)


def check(c, name, cond):
    res[c][1] += 1
    if cond:
        res[c][0] += 1
    else:
        fails.append(f"{c} {name}")


def user(name):
    s, b = call("POST", "/users", {"user": {"username": name, "email": name + "@x.io", "password": "password123"}})
    return b["user"]["token"]


sfx = str(random.randint(1000, 9999))
ta, tb = user("ua" + sfx), user("ub" + sfx)

# C2 popular tags
s, b = call("GET", "/tags/popular")
check("C2", "empty", s == 200 and b == {"tags": []})
for tags in (["zeta", "alpha"], ["zeta", "beta"], ["zeta", "alpha", "beta", "gamma"],
             ["t%02d" % i for i in range(1, 12)]):
    call("POST", "/articles", {"article": {"title": "T " + "-".join(tags), "description": "d", "body": "b", "tagList": tags}}, ta)
s, b = call("GET", "/tags/popular?n=4")
exp4 = [{"tag": "zeta", "count": 3}, {"tag": "alpha", "count": 2}, {"tag": "beta", "count": 2}, {"tag": "gamma", "count": 1}]
check("C2", "n=4 order+counts", s == 200 and isinstance(b, dict) and b.get("tags") == exp4)
s, b = call("GET", "/tags/popular")
tl = b.get("tags") if isinstance(b, dict) else None
check("C2", "default n=10", s == 200 and isinstance(tl, list) and len(tl) == 10 and tl[:4] == exp4
      and tl[4:] == [{"tag": "t%02d" % i, "count": 1} for i in range(1, 7)])
s, b = call("GET", "/tags/popular?n=1")
check("C2", "n=1", s == 200 and isinstance(b, dict) and b.get("tags") == exp4[:1])
s, b = call("GET", "/tags")
check("C2", "/tags unchanged", s == 200 and isinstance(b, dict) and sorted(b.get("tags", [])) ==
      sorted(["zeta", "alpha", "beta", "gamma"] + ["t%02d" % i for i in range(1, 12)]))

# C3 length limits
s, b = call("POST", "/articles", {"article": {"title": "x" * 121, "description": "d", "body": "b"}}, ta)
check("C3", "create title 121", s == 422 and b == {"errors": {"title": ["is too long"]}})
s, b = call("POST", "/articles", {"article": {"title": "L" * 120, "description": "d", "body": "b"}}, ta)
check("C3", "create title 120 ok", s in (200, 201))
s, b = call("POST", "/articles", {"article": {"title": "body long", "description": "d", "body": "y" * 10001}}, ta)
check("C3", "create body 10001", s == 422 and b == {"errors": {"body": ["is too long"]}})
s, b = call("POST", "/articles", {"article": {"title": "body ok", "description": "d", "body": "y" * 10000}}, ta)
check("C3", "create body 10000 ok", s in (200, 201))
slug = b["article"]["slug"] if isinstance(b, dict) and "article" in b else "missing"
s, b = call("PUT", "/articles/" + slug, {"article": {"title": "z" * 121}}, ta)
check("C3", "update title 121", s == 422 and b == {"errors": {"title": ["is too long"]}})
s, b = call("PUT", "/articles/" + slug, {"article": {"body": "w" * 10001}}, ta)
check("C3", "update body 10001", s == 422 and b == {"errors": {"body": ["is too long"]}})
s, b = call("GET", "/articles/" + slug)
check("C3", "unchanged after 422", s == 200 and b["article"]["title"] == "body ok" and len(b["article"]["body"]) == 10000)
s, b = call("PUT", "/articles/" + slug, {"article": {"title": "ok title"}}, ta)
check("C3", "normal update ok", s == 200 and b["article"]["title"] == "ok title")

# C1 pagination cap (A has 6 articles so far; add 54 -> 60)
for i in range(54):
    call("POST", "/articles", {"article": {"title": "bulk %d %s" % (i, sfx), "description": "d", "body": "b"}}, ta)
call("POST", "/profiles/ua" + sfx + "/follow", None, tb)


def n_articles(q, tok=None, path="/articles"):
    s, b = call("GET", path + q, None, tok)
    if s != 200 or not isinstance(b, dict):
        return (s, None, None)
    return (s, len(b.get("articles", [])), b.get("articlesCount"))


for q, exp in (("?limit=100", 50), ("?limit=51", 50), ("?limit=50", 50), ("?limit=30", 30), ("", 20),
               ("?limit=abc", 20), ("?limit=0", 20), ("?limit=-5", 20), ("?limit=100&offset=55", 5)):
    s, n, cnt = n_articles(q)
    check("C1", "articles" + q, s == 200 and n == exp and cnt == 60)
for q, exp in (("?limit=100", 50), ("?limit=0", 20), ("", 20)):
    s, n, cnt = n_articles(q, tb, "/articles/feed")
    check("C1", "feed" + q, s == 200 and n == exp and cnt == 60)

print(" ".join(f"{k} {v[0]}/{v[1]}" for k, v in res.items()))
for f in fails:
    print("FAIL", f)

import base64
import hashlib
import hmac
import itertools
import json
import os
import re
import secrets
import time
from datetime import datetime, timezone

from fastapi import FastAPI, Request
from fastapi.responses import JSONResponse, Response

JWT_SECRET = os.environ.get("JWT_SECRET", "dev-secret").encode()
EMAIL_RE = re.compile(r"^[^@\s]+@[^@\s]+\.[^@\s]+$")

app = FastAPI()

users = {}
articles = {}
comments = {}
follows = set()
favorites = set()
ids = itertools.count(1)


class ApiError(Exception):
    def __init__(self, status, field, message):
        self.status = status
        self.body = {"errors": {field: [message]}}


@app.exception_handler(ApiError)
async def api_error_handler(request, exc):
    return JSONResponse(exc.body, status_code=exc.status)


def now():
    return datetime.now(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def b64(data):
    return base64.urlsafe_b64encode(data).rstrip(b"=")


def sign(payload):
    head = b64(json.dumps({"alg": "HS256", "typ": "JWT"}).encode())
    body = b64(json.dumps(payload).encode())
    sig = b64(hmac.new(JWT_SECRET, head + b"." + body, hashlib.sha256).digest())
    return b".".join([head, body, sig]).decode()


def verify(token):
    try:
        head, body, sig = token.encode().split(b".")
        expected = b64(hmac.new(JWT_SECRET, head + b"." + body, hashlib.sha256).digest())
        if not hmac.compare_digest(sig, expected):
            return None
        payload = json.loads(base64.urlsafe_b64decode(body + b"=" * (-len(body) % 4)))
        return payload if payload.get("exp", 0) > time.time() else None
    except Exception:
        return None


def hash_password(password, salt):
    return hashlib.pbkdf2_hmac("sha256", password.encode(), salt, 10000)


def make_token(user):
    return sign({"sub": user["username"], "exp": int(time.time()) + 7 * 86400})


def current_user(request, required=True):
    header = request.headers.get("authorization", "")
    if header.startswith("Token "):
        payload = verify(header[6:].strip())
        user = users.get(payload["sub"]) if payload else None
        if user:
            return user
        raise ApiError(401, "token", "is invalid")
    if required:
        raise ApiError(401, "token", "is missing")
    return None


async def payload(request, key):
    try:
        data = await request.json()
    except Exception:
        raise ApiError(422, "body", "is invalid")
    inner = data.get(key) if isinstance(data, dict) else None
    if not isinstance(inner, dict):
        raise ApiError(422, key, "can't be blank")
    return inner


def blank(value):
    return not isinstance(value, str) or not value.strip()


def require(data, field):
    if blank(data.get(field)):
        raise ApiError(422, field, "can't be blank")
    return data[field]


def check_email(email):
    if not EMAIL_RE.match(email):
        raise ApiError(422, "email", "is invalid")


def check_password(password):
    if blank(password):
        raise ApiError(422, "password", "can't be blank")
    if len(password) < 8:
        raise ApiError(422, "password", "is too short (minimum is 8 characters)")


def check_length(data, field, maximum):
    value = data.get(field)
    if isinstance(value, str) and len(value) > maximum:
        raise ApiError(422, field, "is too long")


def user_json(user):
    return {"user": {
        "username": user["username"],
        "email": user["email"],
        "bio": user["bio"],
        "image": user["image"],
        "token": make_token(user),
    }}


def profile_json(user, viewer):
    return {
        "username": user["username"],
        "bio": user["bio"],
        "image": user["image"],
        "following": bool(viewer) and (viewer["username"], user["username"]) in follows,
    }


def article_json(article, viewer, with_body=True):
    result = {
        "slug": article["slug"],
        "title": article["title"],
        "description": article["description"],
        "tagList": article["tagList"],
        "createdAt": article["createdAt"],
        "updatedAt": article["updatedAt"],
        "favorited": bool(viewer) and (viewer["username"], article["slug"]) in favorites,
        "favoritesCount": sum(1 for _, slug in favorites if slug == article["slug"]),
        "author": profile_json(users[article["author"]], viewer),
    }
    if with_body:
        result["body"] = article["body"]
    return result


def comment_json(comment, viewer):
    return {
        "id": comment["id"],
        "body": comment["body"],
        "createdAt": comment["createdAt"],
        "updatedAt": comment["updatedAt"],
        "author": profile_json(users[comment["author"]], viewer),
    }


def find_article(slug):
    article = articles.get(slug)
    if not article:
        raise ApiError(404, "article", "not found")
    return article


def find_user(username):
    user = users.get(username)
    if not user:
        raise ApiError(404, "profile", "not found")
    return user


@app.post("/api/users", status_code=201)
async def register(request: Request):
    data = await payload(request, "user")
    username = require(data, "username")
    email = require(data, "email")
    password = require(data, "password")
    check_email(email)
    check_password(password)
    if username in users:
        raise ApiError(409, "username", "has already been taken")
    if any(u["email"] == email for u in users.values()):
        raise ApiError(409, "email", "has already been taken")
    salt = secrets.token_bytes(16)
    user = {"username": username, "email": email, "bio": None, "image": None,
            "salt": salt, "hash": hash_password(password, salt)}
    users[username] = user
    return user_json(user)


@app.post("/api/users/login")
async def login(request: Request):
    data = await payload(request, "user")
    email = require(data, "email")
    password = require(data, "password")
    check_email(email)
    user = next((u for u in users.values() if u["email"] == email), None)
    if not user or not hmac.compare_digest(user["hash"], hash_password(password, user["salt"])):
        raise ApiError(401, "credentials", "invalid")
    return user_json(user)


@app.get("/api/user")
async def get_user(request: Request):
    return user_json(current_user(request))


@app.put("/api/user")
async def update_user(request: Request):
    user = current_user(request)
    data = await payload(request, "user")
    if "username" in data:
        username = require(data, "username")
        if username != user["username"] and username in users:
            raise ApiError(409, "username", "has already been taken")
    if "email" in data:
        email = require(data, "email")
        check_email(email)
        if any(u["email"] == email and u is not user for u in users.values()):
            raise ApiError(409, "email", "has already been taken")
    if "password" in data:
        check_password(data["password"])
    if "username" in data and data["username"] != user["username"]:
        old = user["username"]
        new = data["username"]
        del users[old]
        user["username"] = new
        users[new] = user
        for article in articles.values():
            if article["author"] == old:
                article["author"] = new
        for comment in comments.values():
            if comment["author"] == old:
                comment["author"] = new
        for pair in list(follows):
            if old in pair:
                follows.discard(pair)
                follows.add(tuple(new if n == old else n for n in pair))
        for pair in list(favorites):
            if pair[0] == old:
                favorites.discard(pair)
                favorites.add((new, pair[1]))
    if "email" in data:
        user["email"] = data["email"]
    if "password" in data:
        user["salt"] = secrets.token_bytes(16)
        user["hash"] = hash_password(data["password"], user["salt"])
    for field in ("bio", "image"):
        if field in data:
            user[field] = data[field] or None
    return user_json(user)


@app.get("/api/profiles/{username}")
async def get_profile(username: str, request: Request):
    viewer = current_user(request, required=False)
    return {"profile": profile_json(find_user(username), viewer)}


@app.post("/api/profiles/{username}/follow")
async def follow(username: str, request: Request):
    viewer = current_user(request)
    target = find_user(username)
    follows.add((viewer["username"], username))
    return {"profile": profile_json(target, viewer)}


@app.delete("/api/profiles/{username}/follow")
async def unfollow(username: str, request: Request):
    viewer = current_user(request)
    target = find_user(username)
    follows.discard((viewer["username"], username))
    return {"profile": profile_json(target, viewer)}


def paginate(items, request, viewer):
    def to_int(name, default):
        try:
            return max(0, int(request.query_params.get(name, default)))
        except ValueError:
            return default
    limit, offset = to_int("limit", 20), to_int("offset", 0)
    limit = min(limit, 50) if limit >= 1 else 20
    items = sorted(items, key=lambda a: a["seq"], reverse=True)
    return {
        "articles": [article_json(a, viewer, with_body=False) for a in items[offset:offset + limit]],
        "articlesCount": len(items),
    }


@app.get("/api/articles/feed")
async def feed(request: Request):
    viewer = current_user(request)
    items = [a for a in articles.values() if (viewer["username"], a["author"]) in follows]
    return paginate(items, request, viewer)


@app.get("/api/articles")
async def list_articles(request: Request):
    viewer = current_user(request, required=False)
    params = request.query_params
    items = list(articles.values())
    if params.get("tag"):
        items = [a for a in items if params["tag"] in a["tagList"]]
    if params.get("author"):
        items = [a for a in items if a["author"] == params["author"]]
    if params.get("favorited"):
        items = [a for a in items if (params["favorited"], a["slug"]) in favorites]
    return paginate(items, request, viewer)


@app.post("/api/articles", status_code=201)
async def create_article(request: Request):
    user = current_user(request)
    data = await payload(request, "article")
    title = require(data, "title")
    description = require(data, "description")
    body = require(data, "body")
    check_length(data, "title", 120)
    check_length(data, "body", 10000)
    tags = data.get("tagList", [])
    if not isinstance(tags, list) or not all(isinstance(t, str) for t in tags):
        raise ApiError(422, "tagList", "is invalid")
    base = re.sub(r"[^a-z0-9]+", "-", title.lower()).strip("-") or "article"
    slug = f"{base}-{secrets.token_hex(4)}"
    stamp = now()
    article = {"seq": next(ids), "slug": slug, "title": title, "description": description,
               "body": body, "tagList": list(dict.fromkeys(tags)), "author": user["username"],
               "createdAt": stamp, "updatedAt": stamp}
    articles[slug] = article
    return {"article": article_json(article, user)}


@app.get("/api/articles/{slug}")
async def get_article(slug: str, request: Request):
    viewer = current_user(request, required=False)
    return {"article": article_json(find_article(slug), viewer)}


@app.put("/api/articles/{slug}")
async def update_article(slug: str, request: Request):
    user = current_user(request)
    article = find_article(slug)
    if article["author"] != user["username"]:
        raise ApiError(403, "article", "forbidden")
    data = await payload(request, "article")
    for field in ("title", "description", "body"):
        if field in data:
            require(data, field)
    check_length(data, "title", 120)
    check_length(data, "body", 10000)
    if "tagList" in data:
        tags = data["tagList"]
        if not isinstance(tags, list) or not all(isinstance(t, str) for t in tags):
            raise ApiError(422, "tagList", "is invalid")
        article["tagList"] = list(dict.fromkeys(tags))
    for field in ("title", "description", "body"):
        if field in data:
            article[field] = data[field]
    article["updatedAt"] = now()
    return {"article": article_json(article, user)}


@app.delete("/api/articles/{slug}")
async def delete_article(slug: str, request: Request):
    user = current_user(request)
    article = find_article(slug)
    if article["author"] != user["username"]:
        raise ApiError(403, "article", "forbidden")
    del articles[slug]
    for cid in [c for c, v in comments.items() if v["article"] == slug]:
        del comments[cid]
    for pair in [p for p in favorites if p[1] == slug]:
        favorites.discard(pair)
    return Response(status_code=204)


@app.post("/api/articles/{slug}/favorite")
async def favorite(slug: str, request: Request):
    user = current_user(request)
    article = find_article(slug)
    favorites.add((user["username"], slug))
    return {"article": article_json(article, user)}


@app.delete("/api/articles/{slug}/favorite")
async def unfavorite(slug: str, request: Request):
    user = current_user(request)
    article = find_article(slug)
    favorites.discard((user["username"], slug))
    return {"article": article_json(article, user)}


@app.post("/api/articles/{slug}/comments", status_code=201)
async def add_comment(slug: str, request: Request):
    user = current_user(request)
    find_article(slug)
    data = await payload(request, "comment")
    body = require(data, "body")
    stamp = now()
    comment = {"id": next(ids), "article": slug, "body": body, "author": user["username"],
               "createdAt": stamp, "updatedAt": stamp}
    comments[comment["id"]] = comment
    return {"comment": comment_json(comment, user)}


@app.get("/api/articles/{slug}/comments")
async def list_comments(slug: str, request: Request):
    viewer = current_user(request, required=False)
    find_article(slug)
    items = [c for c in comments.values() if c["article"] == slug]
    return {"comments": [comment_json(c, viewer) for c in items]}


@app.delete("/api/articles/{slug}/comments/{comment_id}")
async def delete_comment(slug: str, comment_id: int, request: Request):
    user = current_user(request)
    find_article(slug)
    comment = comments.get(comment_id)
    if not comment or comment["article"] != slug:
        raise ApiError(404, "comment", "not found")
    if comment["author"] != user["username"]:
        raise ApiError(403, "comment", "forbidden")
    del comments[comment_id]
    return Response(status_code=204)


@app.get("/api/tags")
async def tags():
    return {"tags": sorted({t for a in articles.values() for t in a["tagList"]})}


@app.get("/api/tags/popular")
async def popular_tags(request: Request):
    try:
        n = int(request.query_params.get("n", 10))
    except ValueError:
        n = 10
    counts = {}
    for a in articles.values():
        for t in a["tagList"]:
            counts[t] = counts.get(t, 0) + 1
    ranked = sorted(counts.items(), key=lambda kv: (-kv[1], kv[0]))
    return {"tags": [{"tag": t, "count": c} for t, c in ranked[:max(0, n)]]}

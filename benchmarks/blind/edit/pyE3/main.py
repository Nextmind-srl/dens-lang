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


def make_token(username):
    head = b64(json.dumps({"alg": "HS256", "typ": "JWT"}).encode())
    payload = b64(json.dumps({"username": username, "exp": int(time.time()) + 7 * 86400}).encode())
    sig = b64(hmac.new(JWT_SECRET, head + b"." + payload, hashlib.sha256).digest())
    return b".".join((head, payload, sig)).decode()


def read_token(token):
    try:
        head, payload, sig = token.encode().split(b".")
        expected = b64(hmac.new(JWT_SECRET, head + b"." + payload, hashlib.sha256).digest())
        if not hmac.compare_digest(sig, expected):
            return None
        data = json.loads(base64.urlsafe_b64decode(payload + b"=" * (-len(payload) % 4)))
        if data["exp"] < time.time():
            return None
        return users.get(data["username"])
    except Exception:
        return None


def optional_user(request):
    header = request.headers.get("authorization", "")
    scheme, _, token = header.partition(" ")
    if scheme not in ("Token", "Bearer") or not token:
        return None
    return read_token(token.strip())


def require_user(request):
    header = request.headers.get("authorization", "")
    if not header:
        raise ApiError(401, "token", "is missing")
    user = optional_user(request)
    if user is None:
        raise ApiError(401, "token", "is invalid")
    return user


async def body_section(request, key):
    try:
        data = await request.json()
    except Exception:
        raise ApiError(422, "body", "is invalid")
    section = data.get(key) if isinstance(data, dict) else None
    if not isinstance(section, dict):
        raise ApiError(422, key, "can't be blank")
    return section


def hash_password(password, salt=None):
    salt = salt or secrets.token_bytes(16)
    return salt, hashlib.pbkdf2_hmac("sha256", password.encode(), salt, 10_000)


def check_text(section, field, max_length=None):
    value = section.get(field)
    if not isinstance(value, str) or not value.strip():
        raise ApiError(422, field, "can't be blank")
    if max_length and len(value) > max_length:
        raise ApiError(422, field, "is too long")
    return value


def check_email(value):
    if not isinstance(value, str) or not value.strip():
        raise ApiError(422, "email", "can't be blank")
    if not EMAIL_RE.match(value):
        raise ApiError(422, "email", "is invalid")
    return value


def check_password(value):
    if not isinstance(value, str) or not value:
        raise ApiError(422, "password", "can't be blank")
    if len(value) < 8:
        raise ApiError(422, "password", "is too short (minimum is 8 characters)")
    return value


def user_json(user):
    return {"user": {
        "email": user["email"],
        "username": user["username"],
        "bio": user["bio"],
        "image": user["image"],
        "token": make_token(user["username"]),
    }}


def profile_data(user, viewer):
    return {
        "username": user["username"],
        "bio": user["bio"],
        "image": user["image"],
        "following": bool(viewer and user["username"] in viewer["following"]),
    }


def article_data(article, viewer, with_body=True):
    data = {
        "slug": article["slug"],
        "title": article["title"],
        "description": article["description"],
        "tagList": article["tagList"],
        "createdAt": article["createdAt"],
        "updatedAt": article["updatedAt"],
        "favorited": bool(viewer and viewer["username"] in article["favoritedBy"]),
        "favoritesCount": len(article["favoritedBy"]),
        "author": profile_data(users[article["author"]], viewer),
    }
    if with_body:
        data["body"] = article["body"]
    return data


def comment_data(comment, viewer):
    return {
        "id": comment["id"],
        "createdAt": comment["createdAt"],
        "updatedAt": comment["updatedAt"],
        "body": comment["body"],
        "author": profile_data(users[comment["author"]], viewer),
    }


def find_article(slug):
    article = articles.get(slug)
    if article is None:
        raise ApiError(404, "article", "not found")
    return article


def find_profile(username):
    user = users.get(username)
    if user is None:
        raise ApiError(404, "profile", "not found")
    return user


def slugify(title):
    base = re.sub(r"[^a-z0-9]+", "-", title.lower()).strip("-") or "article"
    return f"{base}-{secrets.token_hex(4)}"


def parse_int(value, default, minimum=0):
    try:
        return max(minimum, int(value))
    except (TypeError, ValueError):
        return default


def paginate(request, items, viewer):
    limit = parse_int(request.query_params.get("limit"), 20)
    limit = min(limit, 50) if limit >= 1 else 20
    offset = parse_int(request.query_params.get("offset"), 0)
    items = sorted(items, key=lambda a: a["order"], reverse=True)
    page = items[offset:offset + limit]
    return {
        "articles": [article_data(a, viewer, with_body=False) for a in page],
        "articlesCount": len(items),
    }


@app.post("/api/users", status_code=201)
async def register(request: Request):
    section = await body_section(request, "user")
    username = check_text(section, "username")
    email = check_email(section.get("email"))
    password = check_password(section.get("password"))
    if username in users:
        raise ApiError(409, "username", "has already been taken")
    if any(u["email"].lower() == email.lower() for u in users.values()):
        raise ApiError(409, "email", "has already been taken")
    salt, digest = hash_password(password)
    users[username] = {
        "username": username, "email": email, "bio": None, "image": None,
        "salt": salt, "hash": digest, "following": set(),
    }
    return user_json(users[username])


@app.post("/api/users/login")
async def login(request: Request):
    section = await body_section(request, "user")
    email = check_email(section.get("email"))
    password = section.get("password")
    if not isinstance(password, str) or not password:
        raise ApiError(422, "password", "can't be blank")
    user = next((u for u in users.values() if u["email"].lower() == email.lower()), None)
    if user is None or not hmac.compare_digest(hash_password(password, user["salt"])[1], user["hash"]):
        raise ApiError(401, "credentials", "invalid")
    return user_json(user)


@app.get("/api/user")
async def current_user(request: Request):
    return user_json(require_user(request))


@app.put("/api/user")
async def update_user(request: Request):
    user = require_user(request)
    section = await body_section(request, "user")
    changes = {}
    if "username" in section:
        username = check_text(section, "username")
        if username != user["username"] and username in users:
            raise ApiError(409, "username", "has already been taken")
        changes["username"] = username
    if "email" in section:
        email = check_email(section["email"])
        if any(u is not user and u["email"].lower() == email.lower() for u in users.values()):
            raise ApiError(409, "email", "has already been taken")
        changes["email"] = email
    if "password" in section:
        changes["salt"], changes["hash"] = hash_password(check_password(section["password"]))
    for field in ("bio", "image"):
        if field in section:
            value = section[field]
            if value is not None and not isinstance(value, str):
                raise ApiError(422, field, "is invalid")
            changes[field] = value or None
    old_name = user["username"]
    user.update(changes)
    new_name = user["username"]
    if new_name != old_name:
        del users[old_name]
        users[new_name] = user
        for other in users.values():
            if old_name in other["following"]:
                other["following"].discard(old_name)
                other["following"].add(new_name)
        for article in articles.values():
            if article["author"] == old_name:
                article["author"] = new_name
            if old_name in article["favoritedBy"]:
                article["favoritedBy"].discard(old_name)
                article["favoritedBy"].add(new_name)
        for comment in comments.values():
            if comment["author"] == old_name:
                comment["author"] = new_name
    return user_json(user)


@app.get("/api/profiles/{username}")
async def get_profile(username: str, request: Request):
    return {"profile": profile_data(find_profile(username), optional_user(request))}


@app.post("/api/profiles/{username}/follow")
async def follow(username: str, request: Request):
    viewer = require_user(request)
    target = find_profile(username)
    viewer["following"].add(username)
    return {"profile": profile_data(target, viewer)}


@app.delete("/api/profiles/{username}/follow")
async def unfollow(username: str, request: Request):
    viewer = require_user(request)
    target = find_profile(username)
    viewer["following"].discard(username)
    return {"profile": profile_data(target, viewer)}


@app.get("/api/tags")
async def tags():
    seen = {}
    for article in articles.values():
        for tag in article["tagList"]:
            seen[tag] = True
    return {"tags": list(seen)}


@app.get("/api/tags/popular")
async def popular_tags(request: Request):
    counts = {}
    for article in articles.values():
        for tag in article["tagList"]:
            counts[tag] = counts.get(tag, 0) + 1
    n = parse_int(request.query_params.get("n"), 10)
    ranked = sorted(counts.items(), key=lambda item: (-item[1], item[0]))
    return {"tags": [{"tag": tag, "count": count} for tag, count in ranked[:n]]}


@app.get("/api/articles/feed")
async def feed(request: Request):
    viewer = require_user(request)
    items = [a for a in articles.values() if a["author"] in viewer["following"]]
    return paginate(request, items, viewer)


@app.get("/api/articles")
async def list_articles(request: Request):
    viewer = optional_user(request)
    params = request.query_params
    items = list(articles.values())
    if params.get("tag"):
        items = [a for a in items if params["tag"] in a["tagList"]]
    if params.get("author"):
        items = [a for a in items if a["author"] == params["author"]]
    if params.get("favorited"):
        items = [a for a in items if params["favorited"] in a["favoritedBy"]]
    return paginate(request, items, viewer)


def check_tags(value):
    if not isinstance(value, list) or not all(isinstance(t, str) for t in value):
        raise ApiError(422, "tagList", "is invalid")
    return list(dict.fromkeys(value))


@app.post("/api/articles", status_code=201)
async def create_article(request: Request):
    user = require_user(request)
    section = await body_section(request, "article")
    title = check_text(section, "title", 120)
    description = check_text(section, "description")
    body = check_text(section, "body", 10000)
    tag_list = check_tags(section["tagList"]) if "tagList" in section else []
    stamp = now()
    article = {
        "slug": slugify(title), "title": title, "description": description, "body": body,
        "tagList": tag_list, "createdAt": stamp, "updatedAt": stamp,
        "author": user["username"], "favoritedBy": set(), "order": next(ids),
    }
    articles[article["slug"]] = article
    return {"article": article_data(article, user)}


@app.get("/api/articles/{slug}")
async def get_article(slug: str, request: Request):
    return {"article": article_data(find_article(slug), optional_user(request))}


@app.put("/api/articles/{slug}")
async def update_article(slug: str, request: Request):
    user = require_user(request)
    article = find_article(slug)
    if article["author"] != user["username"]:
        raise ApiError(403, "article", "forbidden")
    section = await body_section(request, "article")
    limits = {"title": 120, "body": 10000}
    changes = {field: check_text(section, field, limits.get(field)) for field in ("title", "description", "body") if field in section}
    if "tagList" in section:
        changes["tagList"] = check_tags(section["tagList"])
    article.update(changes)
    article["updatedAt"] = now()
    return {"article": article_data(article, user)}


@app.delete("/api/articles/{slug}")
async def delete_article(slug: str, request: Request):
    user = require_user(request)
    article = find_article(slug)
    if article["author"] != user["username"]:
        raise ApiError(403, "article", "forbidden")
    del articles[slug]
    for cid in [c["id"] for c in comments.values() if c["article"] == slug]:
        del comments[cid]
    return Response(status_code=204)


@app.post("/api/articles/{slug}/favorite")
async def favorite(slug: str, request: Request):
    user = require_user(request)
    article = find_article(slug)
    article["favoritedBy"].add(user["username"])
    return {"article": article_data(article, user)}


@app.delete("/api/articles/{slug}/favorite")
async def unfavorite(slug: str, request: Request):
    user = require_user(request)
    article = find_article(slug)
    article["favoritedBy"].discard(user["username"])
    return {"article": article_data(article, user)}


@app.post("/api/articles/{slug}/comments", status_code=201)
async def add_comment(slug: str, request: Request):
    user = require_user(request)
    find_article(slug)
    section = await body_section(request, "comment")
    stamp = now()
    comment = {
        "id": next(ids), "article": slug, "body": check_text(section, "body"),
        "author": user["username"], "createdAt": stamp, "updatedAt": stamp,
    }
    comments[comment["id"]] = comment
    return {"comment": comment_data(comment, user)}


@app.get("/api/articles/{slug}/comments")
async def list_comments(slug: str, request: Request):
    viewer = optional_user(request)
    find_article(slug)
    items = [c for c in comments.values() if c["article"] == slug]
    return {"comments": [comment_data(c, viewer) for c in sorted(items, key=lambda c: c["id"], reverse=True)]}


@app.delete("/api/articles/{slug}/comments/{comment_id}")
async def delete_comment(slug: str, comment_id: int, request: Request):
    user = require_user(request)
    find_article(slug)
    comment = comments.get(comment_id)
    if comment is None or comment["article"] != slug:
        raise ApiError(404, "comment", "not found")
    if comment["author"] != user["username"]:
        raise ApiError(403, "comment", "forbidden")
    del comments[comment_id]
    return Response(status_code=204)


if __name__ == "__main__":
    import uvicorn
    uvicorn.run(app, port=int(os.environ.get("PORT", "8300")))

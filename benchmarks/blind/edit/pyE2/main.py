import base64
import hashlib
import hmac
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
state = {"user_id": 0, "comment_id": 0}


class ApiError(Exception):
    def __init__(self, status, field, message):
        self.status = status
        self.errors = {field: [message]}


@app.exception_handler(ApiError)
async def api_error_handler(request, exc):
    return JSONResponse({"errors": exc.errors}, status_code=exc.status)


def now():
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%f")[:-3] + "Z"


def b64(data):
    return base64.urlsafe_b64encode(data).rstrip(b"=")


def make_token(user_id):
    header = b64(json.dumps({"alg": "HS256", "typ": "JWT"}).encode())
    payload = b64(json.dumps({"id": user_id, "iat": int(time.time())}).encode())
    sig = b64(hmac.new(JWT_SECRET, header + b"." + payload, hashlib.sha256).digest())
    return b".".join([header, payload, sig]).decode()


def decode_token(token):
    try:
        header, payload, sig = token.encode().split(b".")
        expected = b64(hmac.new(JWT_SECRET, header + b"." + payload, hashlib.sha256).digest())
        if not hmac.compare_digest(sig, expected):
            return None
        return json.loads(base64.urlsafe_b64decode(payload + b"=" * (-len(payload) % 4)))["id"]
    except Exception:
        return None


def hash_password(password, salt):
    return hashlib.pbkdf2_hmac("sha256", password.encode(), salt, 10000).hex()


def optional_user(request):
    header = request.headers.get("authorization", "")
    if not header:
        return None
    token = header.split(" ", 1)[-1]
    user_id = decode_token(token)
    user = users.get(user_id)
    if not user:
        raise ApiError(401, "token", "is invalid")
    return user


def require_user(request):
    if not request.headers.get("authorization"):
        raise ApiError(401, "token", "is missing")
    return optional_user(request)


async def body_section(request, key):
    try:
        data = await request.json()
    except Exception:
        raise ApiError(422, "body", "is invalid")
    section = data.get(key) if isinstance(data, dict) else None
    if not isinstance(section, dict):
        raise ApiError(422, key, "can't be blank")
    return section


def blank(value):
    return not isinstance(value, str) or not value.strip()


def require_filled(section, field):
    if blank(section.get(field)):
        raise ApiError(422, field, "can't be blank")
    return section[field]


def check_email(email):
    if not EMAIL_RE.match(email):
        raise ApiError(422, "email", "is invalid")


def check_password(password):
    if len(password) < 8:
        raise ApiError(422, "password", "is too short (minimum is 8 characters)")


def user_json(user):
    return {"user": {
        "email": user["email"],
        "username": user["username"],
        "bio": user["bio"],
        "image": user["image"],
        "token": make_token(user["id"]),
    }}


def profile_dict(user, viewer):
    return {
        "username": user["username"],
        "bio": user["bio"],
        "image": user["image"],
        "following": bool(viewer and user["id"] in viewer["following"]),
    }


def article_dict(article, viewer, with_body=True):
    data = {
        "slug": article["slug"],
        "title": article["title"],
        "description": article["description"],
        "tagList": article["tagList"],
        "createdAt": article["createdAt"],
        "updatedAt": article["updatedAt"],
        "favorited": bool(viewer and viewer["id"] in article["favorites"]),
        "favoritesCount": len(article["favorites"]),
        "author": profile_dict(article["author"], viewer),
    }
    if with_body:
        data["body"] = article["body"]
    return data


def comment_dict(comment, viewer):
    return {
        "id": comment["id"],
        "createdAt": comment["createdAt"],
        "updatedAt": comment["updatedAt"],
        "body": comment["body"],
        "author": profile_dict(comment["author"], viewer),
    }


def find_user_by(field, value):
    return next((u for u in users.values() if u[field] == value), None)


def find_article(slug):
    article = articles.get(slug)
    if not article:
        raise ApiError(404, "article", "not found")
    return article


def make_slug(title):
    base = re.sub(r"[^a-z0-9]+", "-", title.lower()).strip("-") or "article"
    while True:
        slug = f"{base}-{secrets.token_hex(3)}"
        if slug not in articles:
            return slug


def int_param(request, name, default):
    try:
        return max(0, int(request.query_params.get(name, default)))
    except ValueError:
        return default


def paginate(request, items, viewer):
    limit = int_param(request, "limit", 20)
    limit = 20 if limit < 1 else min(limit, 50)
    offset = int_param(request, "offset", 0)
    page = items[offset:offset + limit]
    return {
        "articles": [article_dict(a, viewer, with_body=False) for a in page],
        "articlesCount": len(items),
    }


def newest_first(items):
    return sorted(items, key=lambda a: a["seq"], reverse=True)


@app.post("/api/users", status_code=201)
async def register(request: Request):
    section = await body_section(request, "user")
    username = require_filled(section, "username")
    email = require_filled(section, "email")
    password = require_filled(section, "password")
    check_email(email)
    check_password(password)
    if find_user_by("username", username):
        raise ApiError(409, "username", "has already been taken")
    if find_user_by("email", email):
        raise ApiError(409, "email", "has already been taken")
    state["user_id"] += 1
    salt = secrets.token_bytes(16)
    user = {
        "id": state["user_id"], "username": username, "email": email,
        "bio": None, "image": None, "salt": salt,
        "password": hash_password(password, salt), "following": set(),
    }
    users[user["id"]] = user
    return user_json(user)


@app.post("/api/users/login")
async def login(request: Request):
    section = await body_section(request, "user")
    email = require_filled(section, "email")
    password = require_filled(section, "password")
    check_email(email)
    user = find_user_by("email", email)
    if not user or not hmac.compare_digest(user["password"], hash_password(password, user["salt"])):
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
        username = require_filled(section, "username")
        other = find_user_by("username", username)
        if other and other["id"] != user["id"]:
            raise ApiError(409, "username", "has already been taken")
        changes["username"] = username
    if "email" in section:
        email = require_filled(section, "email")
        check_email(email)
        other = find_user_by("email", email)
        if other and other["id"] != user["id"]:
            raise ApiError(409, "email", "has already been taken")
        changes["email"] = email
    if "password" in section:
        password = section["password"]
        if not isinstance(password, str) or not password:
            raise ApiError(422, "password", "can't be blank")
        check_password(password)
        changes["password"] = hash_password(password, user["salt"])
    for field in ("bio", "image"):
        if field in section:
            value = section[field]
            if value is not None and not isinstance(value, str):
                raise ApiError(422, field, "is invalid")
            changes[field] = value or None
    user.update(changes)
    return user_json(user)


@app.get("/api/profiles/{username}")
async def get_profile(username: str, request: Request):
    viewer = optional_user(request)
    user = find_user_by("username", username)
    if not user:
        raise ApiError(404, "profile", "not found")
    return {"profile": profile_dict(user, viewer)}


@app.post("/api/profiles/{username}/follow")
async def follow(username: str, request: Request):
    viewer = require_user(request)
    user = find_user_by("username", username)
    if not user:
        raise ApiError(404, "profile", "not found")
    viewer["following"].add(user["id"])
    return {"profile": profile_dict(user, viewer)}


@app.delete("/api/profiles/{username}/follow")
async def unfollow(username: str, request: Request):
    viewer = require_user(request)
    user = find_user_by("username", username)
    if not user:
        raise ApiError(404, "profile", "not found")
    viewer["following"].discard(user["id"])
    return {"profile": profile_dict(user, viewer)}


@app.get("/api/tags")
async def get_tags():
    tags = []
    for article in articles.values():
        for tag in article["tagList"]:
            if tag not in tags:
                tags.append(tag)
    return {"tags": tags}


@app.get("/api/tags/popular")
async def popular_tags(request: Request):
    counts = {}
    for article in articles.values():
        for tag in article["tagList"]:
            counts[tag] = counts.get(tag, 0) + 1
    ranked = sorted(counts.items(), key=lambda kv: (-kv[1], kv[0]))
    n = int_param(request, "n", 10)
    return {"tags": [{"tag": tag, "count": count} for tag, count in ranked[:n]]}


@app.get("/api/articles/feed")
async def feed(request: Request):
    viewer = require_user(request)
    items = [a for a in articles.values() if a["author"]["id"] in viewer["following"]]
    return paginate(request, newest_first(items), viewer)


@app.get("/api/articles")
async def list_articles(request: Request):
    viewer = optional_user(request)
    params = request.query_params
    items = list(articles.values())
    if params.get("tag"):
        items = [a for a in items if params["tag"] in a["tagList"]]
    if params.get("author"):
        items = [a for a in items if a["author"]["username"] == params["author"]]
    if params.get("favorited"):
        fan = find_user_by("username", params["favorited"])
        items = [a for a in items if fan and fan["id"] in a["favorites"]]
    return paginate(request, newest_first(items), viewer)


def check_lengths(values):
    for field, limit in (("title", 120), ("body", 10000)):
        if field in values and len(values[field]) > limit:
            raise ApiError(422, field, "is too long")


def tag_list(section):
    tags = section["tagList"]
    if not isinstance(tags, list) or not all(isinstance(t, str) for t in tags):
        raise ApiError(422, "tagList", "is invalid")
    return list(dict.fromkeys(tags))


@app.post("/api/articles", status_code=201)
async def create_article(request: Request):
    user = require_user(request)
    section = await body_section(request, "article")
    title = require_filled(section, "title")
    description = require_filled(section, "description")
    body = require_filled(section, "body")
    check_lengths({"title": title, "body": body})
    tags = tag_list(section) if "tagList" in section else []
    stamp = now()
    state["seq"] = state.get("seq", 0) + 1
    article = {
        "slug": make_slug(title), "title": title, "description": description,
        "body": body, "tagList": tags, "createdAt": stamp, "updatedAt": stamp,
        "author": user, "favorites": set(), "seq": state["seq"],
    }
    articles[article["slug"]] = article
    return {"article": article_dict(article, user)}


@app.get("/api/articles/{slug}")
async def get_article(slug: str, request: Request):
    viewer = optional_user(request)
    return {"article": article_dict(find_article(slug), viewer)}


@app.put("/api/articles/{slug}")
async def update_article(slug: str, request: Request):
    user = require_user(request)
    article = find_article(slug)
    if article["author"]["id"] != user["id"]:
        raise ApiError(403, "article", "forbidden")
    section = await body_section(request, "article")
    changes = {f: require_filled(section, f) for f in ("title", "description", "body") if f in section}
    check_lengths(changes)
    if "tagList" in section:
        changes["tagList"] = tag_list(section)
    article.update(changes)
    article["updatedAt"] = now()
    return {"article": article_dict(article, user)}


@app.delete("/api/articles/{slug}")
async def delete_article(slug: str, request: Request):
    user = require_user(request)
    article = find_article(slug)
    if article["author"]["id"] != user["id"]:
        raise ApiError(403, "article", "forbidden")
    del articles[slug]
    comments.pop(slug, None)
    return Response(status_code=204)


@app.post("/api/articles/{slug}/favorite")
async def favorite(slug: str, request: Request):
    user = require_user(request)
    article = find_article(slug)
    article["favorites"].add(user["id"])
    return {"article": article_dict(article, user)}


@app.delete("/api/articles/{slug}/favorite")
async def unfavorite(slug: str, request: Request):
    user = require_user(request)
    article = find_article(slug)
    article["favorites"].discard(user["id"])
    return {"article": article_dict(article, user)}


@app.post("/api/articles/{slug}/comments", status_code=201)
async def add_comment(slug: str, request: Request):
    user = require_user(request)
    find_article(slug)
    section = await body_section(request, "comment")
    body = require_filled(section, "body")
    state["comment_id"] += 1
    stamp = now()
    comment = {"id": state["comment_id"], "body": body, "createdAt": stamp,
               "updatedAt": stamp, "author": user}
    comments.setdefault(slug, []).append(comment)
    return {"comment": comment_dict(comment, user)}


@app.get("/api/articles/{slug}/comments")
async def list_comments(slug: str, request: Request):
    viewer = optional_user(request)
    find_article(slug)
    return {"comments": [comment_dict(c, viewer) for c in comments.get(slug, [])]}


@app.delete("/api/articles/{slug}/comments/{comment_id}")
async def delete_comment(slug: str, comment_id: int, request: Request):
    user = require_user(request)
    find_article(slug)
    items = comments.get(slug, [])
    comment = next((c for c in items if c["id"] == comment_id), None)
    if not comment:
        raise ApiError(404, "comment", "not found")
    if comment["author"]["id"] != user["id"]:
        raise ApiError(403, "comment", "forbidden")
    items.remove(comment)
    return Response(status_code=204)

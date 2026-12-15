"""RealWorld (Conduit) API in FastAPI, in-memory, same design as the Dens and Go versions."""
import base64
import hashlib
import hmac
import os
import re
import threading
from datetime import datetime, timedelta, timezone
from typing import Any, Optional

from fastapi import Depends, FastAPI, Header, Request
from fastapi.responses import JSONResponse, Response

app = FastAPI()
SECRET = os.environ.get("JWT_SECRET", "dev-secret").encode()
LOCK = threading.Lock()


class ApiError(Exception):
    def __init__(self, status: int, field: str, msg: str):
        self.status, self.field, self.msg = status, field, msg


@app.exception_handler(ApiError)
async def api_error(_: Request, e: ApiError):
    return JSONResponse({"errors": {e.field: [e.msg]}}, status_code=e.status)


class DB:
    users: dict[str, dict] = {}
    by_name: dict[str, str] = {}
    by_email: dict[str, str] = {}
    follows: set[str] = set()
    articles: list[dict] = []
    by_slug: dict[str, dict] = {}
    comments: list[dict] = []
    next_id = 0
    last_stamp = ""


def new_id() -> int:
    DB.next_id += 1
    return DB.next_id


def stamp() -> str:
    fmt = lambda t: t.strftime("%Y-%m-%dT%H:%M:%S.") + f"{t.microsecond // 1000:03d}Z"
    now = datetime.now(timezone.utc)
    s = fmt(now)
    if s <= DB.last_stamp:
        s = fmt(now + timedelta(milliseconds=1))
    DB.last_stamp = s
    return s


# ---------------------------------------------------------------- auth
def sign(uid: str) -> str:
    p = base64.urlsafe_b64encode(uid.encode()).decode().rstrip("=")
    s = base64.urlsafe_b64encode(hmac.new(SECRET, p.encode(), hashlib.sha256).digest()).decode().rstrip("=")
    return f"{p}.{s}"


def verify(tok: str) -> Optional[str]:
    p, _, s = tok.partition(".")
    good = base64.urlsafe_b64encode(hmac.new(SECRET, p.encode(), hashlib.sha256).digest()).decode().rstrip("=")
    if not s or not hmac.compare_digest(s, good):
        return None
    uid = base64.urlsafe_b64decode(p + "=" * (-len(p) % 4)).decode()
    return uid if uid in DB.users else None


def _token(authorization: Optional[str]) -> Optional[str]:
    for scheme in ("Token ", "Bearer "):
        if authorization and authorization.startswith(scheme):
            return authorization[len(scheme):]
    return None


def optional_user(authorization: Optional[str] = Header(None)) -> str:
    tok = _token(authorization)
    return (verify(tok) or "") if tok else ""


def required_user(authorization: Optional[str] = Header(None)) -> str:
    tok = _token(authorization)
    if not tok:
        raise ApiError(401, "token", "is missing")
    uid = verify(tok)
    if not uid:
        raise ApiError(401, "token", "is invalid")
    return uid


# ---------------------------------------------------------------- helpers
def nullable(s: str):
    return s or None


def valid_email(e: str) -> bool:
    return bool(re.fullmatch(r"[^@\s]+@[^@\s]+\.[^@\s]+", e))


def hash_pw(pw: str) -> str:
    return hashlib.sha256(("conduit:" + pw).encode()).hexdigest()


def slugify(title: str) -> str:
    return re.sub(r"[^\w]+", "-", title.lower()).strip("-_")


def uniq(xs) -> list[str]:
    return list(dict.fromkeys(x for x in (xs or []) if isinstance(x, str) and x))


def as_int(v: Optional[str], default: int) -> int:
    try:
        n = int(v)
        return n if n >= 0 else default
    except (TypeError, ValueError):
        return default


async def fields(request: Request, root: str) -> dict:
    try:
        data = await request.json()
    except Exception:
        raise ApiError(422, "body", "invalid JSON")
    return (data or {}).get(root) or {}


def text(f: dict, k: str) -> str:
    v = f.get(k)
    return v if isinstance(v, str) else ""


# ---------------------------------------------------------------- views
def profile_view(u: dict, viewer: str) -> dict:
    return {"username": u["username"], "bio": nullable(u["bio"]), "image": nullable(u["image"]),
            "following": bool(viewer) and f"{viewer}>{u['id']}" in DB.follows}


def article_view(a: dict, viewer: str, full: bool = True) -> dict:
    v = {"slug": a["slug"], "title": a["title"], "description": a["description"], "tagList": a["tags"],
         "createdAt": a["created"], "updatedAt": a["updated"], "favorited": viewer in a["fav_by"],
         "favoritesCount": len(a["fav_by"]), "author": profile_view(DB.users[a["author"]], viewer)}
    if full:
        v["body"] = a["body"]
    return v


def comment_view(c: dict, viewer: str) -> dict:
    return {"id": c["id"], "createdAt": c["created"], "updatedAt": c["updated"], "body": c["body"],
            "author": profile_view(DB.users[c["author"]], viewer)}


def user_view(u: dict) -> dict:
    return {"user": {"email": u["email"], "token": sign(u["id"]), "username": u["username"],
                     "bio": nullable(u["bio"]), "image": nullable(u["image"])}}


# ---------------------------------------------------------------- users & profiles
def check_user(f: dict, partial: bool):
    """Shared rules for register / update: every present field must be valid."""
    for k in ("username", "email", "password"):
        if (not partial or k in f) and not text(f, k):
            raise ApiError(422, k, "can't be blank")
    if (not partial or "email" in f) and not valid_email(text(f, "email")):
        raise ApiError(422, "email", "is invalid")
    if (not partial or "password" in f) and len(text(f, "password")) < 8:
        raise ApiError(422, "password", "is too short (minimum is 8 characters)")


@app.post("/api/users", status_code=201)
async def register(request: Request):
    f = await fields(request, "user")
    check_user(f, partial=False)
    name, email = f["username"], f["email"]
    with LOCK:
        if name in DB.by_name:
            raise ApiError(409, "username", "has already been taken")
        if email in DB.by_email:
            raise ApiError(409, "email", "has already been taken")
        u = {"id": str(new_id()), "username": name, "email": email, "hash": hash_pw(f["password"]), "bio": "", "image": ""}
        DB.users[u["id"]] = u
        DB.by_name[name] = DB.by_email[email] = u["id"]
    return user_view(u)


@app.post("/api/users/login")
async def login(request: Request):
    f = await fields(request, "user")
    email, pw = text(f, "email"), text(f, "password")
    if not email:
        raise ApiError(422, "email", "can't be blank")
    if not pw:
        raise ApiError(422, "password", "can't be blank")
    if not valid_email(email):
        raise ApiError(422, "email", "is invalid")
    u = DB.users.get(DB.by_email.get(email, ""))
    if not u or u["hash"] != hash_pw(pw):
        raise ApiError(401, "credentials", "invalid")
    return user_view(u)


@app.get("/api/user")
def current_user(uid: str = Depends(required_user)):
    return user_view(DB.users[uid])


@app.put("/api/user")
async def update_user(request: Request, uid: str = Depends(required_user)):
    f = await fields(request, "user")
    u = DB.users[uid]
    check_user(f, partial=True)
    with LOCK:
        if "username" in f and DB.by_name.get(f["username"], uid) != uid:
            raise ApiError(409, "username", "has already been taken")
        if "email" in f and DB.by_email.get(f["email"], uid) != uid:
            raise ApiError(409, "email", "has already been taken")
        DB.by_name.pop(u["username"], None)
        DB.by_email.pop(u["email"], None)
        for k in ("username", "email", "bio", "image"):
            if k in f:
                u[k] = text(f, k)
        if "password" in f:
            u["hash"] = hash_pw(f["password"])
        DB.by_name[u["username"]] = DB.by_email[u["email"]] = uid
    return user_view(u)


def profile_of(username: str) -> dict:
    u = DB.users.get(DB.by_name.get(username, ""))
    if not u:
        raise ApiError(404, "profile", "not found")
    return u


@app.get("/api/profiles/{username}")
def get_profile(username: str, uid: str = Depends(optional_user)):
    return {"profile": profile_view(profile_of(username), uid)}


@app.post("/api/profiles/{username}/follow")
def follow(username: str, uid: str = Depends(required_user)):
    u = profile_of(username)
    DB.follows.add(f"{uid}>{u['id']}")
    return {"profile": profile_view(u, uid)}


@app.delete("/api/profiles/{username}/follow")
def unfollow(username: str, uid: str = Depends(required_user)):
    u = profile_of(username)
    DB.follows.discard(f"{uid}>{u['id']}")
    return {"profile": profile_view(u, uid)}


# ---------------------------------------------------------------- articles
def by_slug(slug: str) -> dict:
    a = DB.by_slug.get(slug)
    if not a:
        raise ApiError(404, "article", "not found")
    return a


def own_article(slug: str, uid: str) -> dict:
    a = by_slug(slug)
    if a["author"] != uid:
        raise ApiError(403, "article", "forbidden")
    return a


def page(xs: list, uid: str, limit: Optional[str], offset: Optional[str]) -> dict:
    lo = min(as_int(offset, 0), len(xs))
    hi = min(lo + as_int(limit, 20), len(xs))
    return {"articles": [article_view(a, uid, full=False) for a in xs[lo:hi]], "articlesCount": len(xs)}


@app.get("/api/articles")
def list_articles(tag: Optional[str] = None, author: Optional[str] = None, favorited: Optional[str] = None,
                  limit: Optional[str] = None, offset: Optional[str] = None, uid: str = Depends(optional_user)):
    author_id, fav_id = DB.by_name.get(author or ""), DB.by_name.get(favorited or "")
    xs = [a for a in reversed(DB.articles)
          if (not tag or tag in a["tags"])
          and (not author or a["author"] == author_id)
          and (not favorited or fav_id in a["fav_by"])]
    return page(xs, uid, limit, offset)


@app.get("/api/articles/feed")
def feed(limit: Optional[str] = None, offset: Optional[str] = None, uid: str = Depends(required_user)):
    xs = [a for a in reversed(DB.articles) if f"{uid}>{a['author']}" in DB.follows]
    return page(xs, uid, limit, offset)


@app.get("/api/articles/{slug}")
def get_article(slug: str, uid: str = Depends(optional_user)):
    return {"article": article_view(by_slug(slug), uid)}


def unique_slug(title: str, aid: int) -> str:
    s = slugify(title)
    return s if s and s not in DB.by_slug else f"{s}-{aid}"


@app.post("/api/articles", status_code=201)
async def create_article(request: Request, uid: str = Depends(required_user)):
    f = await fields(request, "article")
    for k in ("title", "description", "body"):
        if not text(f, k):
            raise ApiError(422, k, "can't be blank")
    with LOCK:
        aid, now = new_id(), stamp()
        a = {"id": aid, "slug": unique_slug(f["title"], aid), "title": f["title"], "description": f["description"],
             "body": f["body"], "tags": uniq(f.get("tagList")), "author": uid, "created": now, "updated": now,
             "fav_by": set()}
        DB.articles.append(a)
        DB.by_slug[a["slug"]] = a
    return {"article": article_view(a, uid)}


@app.put("/api/articles/{slug}")
async def update_article(slug: str, request: Request, uid: str = Depends(required_user)):
    a = own_article(slug, uid)
    f = await fields(request, "article")
    if "tagList" in f and f["tagList"] is None:
        raise ApiError(422, "tagList", "must be an array")
    for k in ("title", "description", "body"):
        if k in f and not text(f, k):
            raise ApiError(422, k, "can't be blank")
    with LOCK:
        if text(f, "title") and f["title"] != a["title"]:
            del DB.by_slug[a["slug"]]
            a["slug"], a["title"] = unique_slug(f["title"], a["id"]), f["title"]
            DB.by_slug[a["slug"]] = a
        for k in ("description", "body"):
            if k in f:
                a[k] = f[k]
        if "tagList" in f:
            a["tags"] = uniq(f["tagList"])
        a["updated"] = stamp()
    return {"article": article_view(a, uid)}


@app.delete("/api/articles/{slug}", status_code=204)
def delete_article(slug: str, uid: str = Depends(required_user)):
    a = own_article(slug, uid)
    with LOCK:
        del DB.by_slug[a["slug"]]
        DB.articles = [x for x in DB.articles if x is not a]
        DB.comments = [c for c in DB.comments if c["article"] != a["id"]]
    return Response(status_code=204)


@app.post("/api/articles/{slug}/favorite")
def favorite(slug: str, uid: str = Depends(required_user)):
    a = by_slug(slug)
    a["fav_by"].add(uid)
    return {"article": article_view(a, uid)}


@app.delete("/api/articles/{slug}/favorite")
def unfavorite(slug: str, uid: str = Depends(required_user)):
    a = by_slug(slug)
    a["fav_by"].discard(uid)
    return {"article": article_view(a, uid)}


@app.get("/api/tags")
def list_tags():
    return {"tags": list(dict.fromkeys(t for a in DB.articles for t in a["tags"]))}


# ---------------------------------------------------------------- comments
@app.post("/api/articles/{slug}/comments", status_code=201)
async def add_comment(slug: str, request: Request, uid: str = Depends(required_user)):
    a = by_slug(slug)
    body = text(await fields(request, "comment"), "body")
    if not body:
        raise ApiError(422, "body", "can't be blank")
    with LOCK:
        now = stamp()
        c = {"id": new_id(), "article": a["id"], "author": uid, "body": body, "created": now, "updated": now}
        DB.comments.append(c)
    return {"comment": comment_view(c, uid)}


@app.get("/api/articles/{slug}/comments")
def list_comments(slug: str, uid: str = Depends(optional_user)):
    a = by_slug(slug)
    return {"comments": [comment_view(c, uid) for c in DB.comments if c["article"] == a["id"]]}


@app.delete("/api/articles/{slug}/comments/{cid}", status_code=204)
def delete_comment(slug: str, cid: str, uid: str = Depends(required_user)):
    a = by_slug(slug)
    c = next((c for c in DB.comments if str(c["id"]) == cid and c["article"] == a["id"]), None)
    if not c:
        raise ApiError(404, "comment", "not found")
    if c["author"] != uid:
        raise ApiError(403, "comment", "forbidden")
    with LOCK:
        DB.comments.remove(c)
    return Response(status_code=204)

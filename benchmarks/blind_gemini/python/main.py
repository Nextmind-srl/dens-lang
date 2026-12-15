import os
from typing import Any, Dict, List, Optional

from fastapi import Depends, FastAPI, Query, Request, Response
from fastapi.responses import JSONResponse
import uvicorn

from auth import create_token, decode_token, hash_password, is_valid_email, verify_password
from store import Article, Comment, Store, User, now_iso


class APIError(Exception):
    def __init__(self, status_code: int, errors: Dict[str, List[str]]) -> None:
        self.status_code = status_code
        self.errors = errors


app = FastAPI()
store = Store()


@app.exception_handler(APIError)
async def api_error_handler(_request: Request, exc: APIError) -> JSONResponse:
    return JSONResponse(status_code=exc.status_code, content={"errors": exc.errors})


async def parse_json_body(request: Request) -> Dict[str, Any]:
    try:
        data = await request.json()
    except Exception:
        raise APIError(422, {"body": ["is invalid"]})
    if not isinstance(data, dict):
        raise APIError(422, {"body": ["is invalid"]})
    return data


def _extract_token(request: Request) -> Optional[str]:
    auth = request.headers.get("authorization")
    if not auth:
        return None
    parts = auth.split(" ", 1)
    if len(parts) != 2 or parts[0].lower() != "token" or not parts[1].strip():
        return None
    return parts[1].strip()


def get_optional_user(request: Request) -> Optional[User]:
    token = _extract_token(request)
    if not token:
        return None
    user_id = decode_token(token)
    if user_id is None:
        return None
    return store.users.get(user_id)


def get_current_user(request: Request) -> User:
    token = _extract_token(request)
    if not token:
        raise APIError(401, {"token": ["is missing"]})
    user_id = decode_token(token)
    if user_id is None:
        raise APIError(401, {"token": ["is invalid"]})
    user = store.users.get(user_id)
    if user is None:
        raise APIError(401, {"token": ["is invalid"]})
    return user


# --- Users & Auth ---


@app.post("/api/users", status_code=201)
async def register(request: Request) -> dict:
    body = await parse_json_body(request)
    payload = body.get("user")
    if not isinstance(payload, dict):
        raise APIError(422, {"user": ["can't be blank"]})

    username = payload.get("username")
    email = payload.get("email")
    password = payload.get("password")

    if not isinstance(username, str) or not username.strip():
        raise APIError(422, {"username": ["can't be blank"]})
    if not isinstance(email, str) or not email.strip():
        raise APIError(422, {"email": ["can't be blank"]})
    if not is_valid_email(email):
        raise APIError(422, {"email": ["is invalid"]})
    if not isinstance(password, str) or not password:
        raise APIError(422, {"password": ["can't be blank"]})

    if store.find_user_by_username(username) is not None:
        raise APIError(409, {"username": ["has already been taken"]})
    if store.find_user_by_email(email) is not None:
        raise APIError(409, {"email": ["has already been taken"]})

    user = User(
        id=store.next_user_id(),
        username=username,
        email=email,
        password_hash=hash_password(password),
    )
    store.users[user.id] = user
    return store.serialize_user(user, create_token(user.id))


@app.post("/api/users/login")
async def login(request: Request) -> dict:
    body = await parse_json_body(request)
    payload = body.get("user")
    if not isinstance(payload, dict):
        raise APIError(422, {"user": ["can't be blank"]})

    email = payload.get("email")
    password = payload.get("password")

    if not isinstance(email, str) or not email.strip():
        raise APIError(422, {"email": ["can't be blank"]})
    if not is_valid_email(email):
        raise APIError(422, {"email": ["is invalid"]})
    if not isinstance(password, str) or not password:
        raise APIError(422, {"password": ["can't be blank"]})

    user = store.find_user_by_email(email)
    if user is None or not verify_password(password, user.password_hash):
        raise APIError(401, {"credentials": ["invalid"]})

    return store.serialize_user(user, create_token(user.id))


@app.get("/api/user")
async def get_user(request: Request, current_user: User = Depends(get_current_user)) -> dict:
    token = _extract_token(request) or create_token(current_user.id)
    return store.serialize_user(current_user, token)


@app.put("/api/user")
async def update_user(request: Request, current_user: User = Depends(get_current_user)) -> dict:
    body = await parse_json_body(request)
    payload = body.get("user")
    if not isinstance(payload, dict):
        raise APIError(422, {"user": ["can't be blank"]})

    new_email = current_user.email
    new_username = current_user.username
    new_password_hash = current_user.password_hash
    new_bio = current_user.bio
    new_image = current_user.image

    if "email" in payload:
        email = payload["email"]
        if not isinstance(email, str) or not email.strip():
            raise APIError(422, {"email": ["can't be blank"]})
        if not is_valid_email(email):
            raise APIError(422, {"email": ["is invalid"]})
        existing = store.find_user_by_email(email)
        if existing is not None and existing.id != current_user.id:
            raise APIError(409, {"email": ["has already been taken"]})
        new_email = email

    if "username" in payload:
        username = payload["username"]
        if not isinstance(username, str) or not username.strip():
            raise APIError(422, {"username": ["can't be blank"]})
        existing = store.find_user_by_username(username)
        if existing is not None and existing.id != current_user.id:
            raise APIError(409, {"username": ["has already been taken"]})
        new_username = username

    if "password" in payload:
        password = payload["password"]
        if not isinstance(password, str) or not password:
            raise APIError(422, {"password": ["can't be blank"]})
        if len(password) < 8:
            raise APIError(422, {"password": ["is too short (minimum is 8 characters)"]})
        new_password_hash = hash_password(password)

    if "bio" in payload:
        bio = payload["bio"]
        if bio is None or bio == "":
            new_bio = None
        elif isinstance(bio, str):
            new_bio = bio
        else:
            raise APIError(422, {"bio": ["is invalid"]})

    if "image" in payload:
        image = payload["image"]
        if image is None or image == "":
            new_image = None
        elif isinstance(image, str):
            new_image = image
        else:
            raise APIError(422, {"image": ["is invalid"]})

    current_user.email = new_email
    current_user.username = new_username
    current_user.password_hash = new_password_hash
    current_user.bio = new_bio
    current_user.image = new_image

    return store.serialize_user(current_user, create_token(current_user.id))


# --- Profiles ---


@app.get("/api/profiles/{username}")
async def get_profile(username: str, viewer: Optional[User] = Depends(get_optional_user)) -> dict:
    target = store.find_user_by_username(username)
    if target is None:
        raise APIError(404, {"profile": ["not found"]})
    return store.serialize_profile(target, viewer)


@app.post("/api/profiles/{username}/follow")
async def follow_profile(username: str, current_user: User = Depends(get_current_user)) -> dict:
    target = store.find_user_by_username(username)
    if target is None:
        raise APIError(404, {"profile": ["not found"]})
    current_user.following.add(target.id)
    return store.serialize_profile(target, current_user)


@app.delete("/api/profiles/{username}/follow")
async def unfollow_profile(username: str, current_user: User = Depends(get_current_user)) -> dict:
    target = store.find_user_by_username(username)
    if target is None:
        raise APIError(404, {"profile": ["not found"]})
    current_user.following.discard(target.id)
    return store.serialize_profile(target, current_user)


# --- Articles ---


@app.get("/api/articles/feed")
async def feed_articles(
    limit: int = Query(20, ge=0),
    offset: int = Query(0, ge=0),
    current_user: User = Depends(get_current_user),
) -> dict:
    matched = [a for a in store.articles.values() if a.author_id in current_user.following]
    matched.sort(key=lambda a: a.seq, reverse=True)
    total = len(matched)
    page = matched[offset : offset + limit]
    return {
        "articles": [store.serialize_article_obj(a, current_user, include_body=False) for a in page],
        "articlesCount": total,
    }


@app.get("/api/articles")
async def list_articles(
    tag: Optional[str] = None,
    author: Optional[str] = None,
    favorited: Optional[str] = None,
    limit: int = Query(20, ge=0),
    offset: int = Query(0, ge=0),
    viewer: Optional[User] = Depends(get_optional_user),
) -> dict:
    matched = list(store.articles.values())
    if tag is not None:
        matched = [a for a in matched if tag in a.tag_list]
    if author is not None:
        author_user = store.find_user_by_username(author)
        if author_user is None:
            matched = []
        else:
            matched = [a for a in matched if a.author_id == author_user.id]
    if favorited is not None:
        fav_user = store.find_user_by_username(favorited)
        if fav_user is None:
            matched = []
        else:
            matched = [a for a in matched if fav_user.id in a.favorited_by]

    matched.sort(key=lambda a: a.seq, reverse=True)
    total = len(matched)
    page = matched[offset : offset + limit]
    return {
        "articles": [store.serialize_article_obj(a, viewer, include_body=False) for a in page],
        "articlesCount": total,
    }


@app.post("/api/articles", status_code=201)
async def create_article(request: Request, current_user: User = Depends(get_current_user)) -> dict:
    body = await parse_json_body(request)
    payload = body.get("article")
    if not isinstance(payload, dict):
        raise APIError(422, {"article": ["can't be blank"]})

    title = payload.get("title")
    description = payload.get("description")
    article_body = payload.get("body")

    if not isinstance(title, str) or not title.strip():
        raise APIError(422, {"title": ["can't be blank"]})
    if not isinstance(description, str) or not description.strip():
        raise APIError(422, {"description": ["can't be blank"]})
    if not isinstance(article_body, str) or not article_body.strip():
        raise APIError(422, {"body": ["can't be blank"]})

    tag_list: List[str] = []
    if "tagList" in payload:
        raw_tags = payload["tagList"]
        if not isinstance(raw_tags, list) or not all(isinstance(t, str) for t in raw_tags):
            raise APIError(422, {"tagList": ["is invalid"]})
        tag_list = sorted(set(raw_tags))

    ts = now_iso()
    article = Article(
        slug=store.unique_slug(title),
        title=title,
        description=description,
        body=article_body,
        tag_list=tag_list,
        author_id=current_user.id,
        created_at=ts,
        updated_at=ts,
        seq=store.next_article_seq(),
    )
    store.articles[article.slug] = article
    return {"article": store.serialize_article_obj(article, current_user, include_body=True)}


@app.get("/api/articles/{slug}")
async def get_article(slug: str, viewer: Optional[User] = Depends(get_optional_user)) -> dict:
    article = store.articles.get(slug)
    if article is None:
        raise APIError(404, {"article": ["not found"]})
    return {"article": store.serialize_article_obj(article, viewer, include_body=True)}


@app.put("/api/articles/{slug}")
async def update_article(slug: str, request: Request, current_user: User = Depends(get_current_user)) -> dict:
    article = store.articles.get(slug)
    if article is None:
        raise APIError(404, {"article": ["not found"]})
    if article.author_id != current_user.id:
        raise APIError(403, {"article": ["forbidden"]})

    body = await parse_json_body(request)
    payload = body.get("article")
    if not isinstance(payload, dict):
        raise APIError(422, {"article": ["can't be blank"]})

    new_title = article.title
    new_description = article.description
    new_body = article.body
    new_tag_list = article.tag_list

    if "title" in payload:
        title = payload["title"]
        if not isinstance(title, str) or not title.strip():
            raise APIError(422, {"title": ["can't be blank"]})
        new_title = title

    if "description" in payload:
        description = payload["description"]
        if not isinstance(description, str) or not description.strip():
            raise APIError(422, {"description": ["can't be blank"]})
        new_description = description

    if "body" in payload:
        article_body = payload["body"]
        if not isinstance(article_body, str) or not article_body.strip():
            raise APIError(422, {"body": ["can't be blank"]})
        new_body = article_body

    if "tagList" in payload:
        raw_tags = payload["tagList"]
        if not isinstance(raw_tags, list) or not all(isinstance(t, str) for t in raw_tags):
            raise APIError(422, {"tagList": ["is invalid"]})
        new_tag_list = sorted(set(raw_tags))

    if new_title != article.title:
        del store.articles[article.slug]
        article.slug = store.unique_slug(new_title)
        article.title = new_title
        store.articles[article.slug] = article

    article.description = new_description
    article.body = new_body
    article.tag_list = new_tag_list
    article.updated_at = now_iso(after=article.updated_at)

    return {"article": store.serialize_article_obj(article, current_user, include_body=True)}


@app.delete("/api/articles/{slug}", status_code=204)
async def delete_article(slug: str, current_user: User = Depends(get_current_user)) -> Response:
    article = store.articles.get(slug)
    if article is None:
        raise APIError(404, {"article": ["not found"]})
    if article.author_id != current_user.id:
        raise APIError(403, {"article": ["forbidden"]})
    del store.articles[slug]
    return Response(status_code=204)


# --- Favorites ---


@app.post("/api/articles/{slug}/favorite")
async def favorite_article(slug: str, current_user: User = Depends(get_current_user)) -> dict:
    article = store.articles.get(slug)
    if article is None:
        raise APIError(404, {"article": ["not found"]})
    article.favorited_by.add(current_user.id)
    return {"article": store.serialize_article_obj(article, current_user, include_body=True)}


@app.delete("/api/articles/{slug}/favorite")
async def unfavorite_article(slug: str, current_user: User = Depends(get_current_user)) -> dict:
    article = store.articles.get(slug)
    if article is None:
        raise APIError(404, {"article": ["not found"]})
    article.favorited_by.discard(current_user.id)
    return {"article": store.serialize_article_obj(article, current_user, include_body=True)}


# --- Comments ---


@app.post("/api/articles/{slug}/comments", status_code=201)
async def create_comment(slug: str, request: Request, current_user: User = Depends(get_current_user)) -> dict:
    article = store.articles.get(slug)
    if article is None:
        raise APIError(404, {"article": ["not found"]})

    body = await parse_json_body(request)
    payload = body.get("comment")
    if not isinstance(payload, dict):
        raise APIError(422, {"comment": ["can't be blank"]})

    comment_body = payload.get("body")
    if not isinstance(comment_body, str) or not comment_body.strip():
        raise APIError(422, {"body": ["can't be blank"]})

    ts = now_iso()
    comment = Comment(
        id=store.next_comment_id(),
        body=comment_body,
        author_id=current_user.id,
        created_at=ts,
        updated_at=ts,
    )
    article.comments.append(comment)
    return {"comment": store.serialize_comment_obj(comment, current_user)}


@app.get("/api/articles/{slug}/comments")
async def list_comments(slug: str, viewer: Optional[User] = Depends(get_optional_user)) -> dict:
    article = store.articles.get(slug)
    if article is None:
        raise APIError(404, {"article": ["not found"]})
    return {"comments": [store.serialize_comment_obj(c, viewer) for c in article.comments]}


@app.delete("/api/articles/{slug}/comments/{comment_id}", status_code=204)
async def delete_comment(slug: str, comment_id: int, current_user: User = Depends(get_current_user)) -> Response:
    article = store.articles.get(slug)
    if article is None:
        raise APIError(404, {"article": ["not found"]})

    target_idx = None
    for idx, c in enumerate(article.comments):
        if c.id == comment_id:
            target_idx = idx
            break
    if target_idx is None:
        raise APIError(404, {"comment": ["not found"]})

    if article.comments[target_idx].author_id != current_user.id:
        raise APIError(403, {"comment": ["forbidden"]})

    article.comments.pop(target_idx)
    return Response(status_code=204)


# --- Tags ---


@app.get("/api/tags")
async def list_tags() -> dict:
    tags = sorted({tag for article in store.articles.values() for tag in article.tag_list})
    return {"tags": tags}


if __name__ == "__main__":
    port = int(os.environ.get("PORT", "8130"))
    uvicorn.run(app, host="127.0.0.1", port=port)

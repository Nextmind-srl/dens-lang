from dataclasses import dataclass, field
from datetime import datetime, timedelta, timezone
import re
from typing import Dict, List, Optional, Set


def now_iso(after: Optional[str] = None) -> str:
    dt = datetime.now(timezone.utc)
    iso = dt.strftime("%Y-%m-%dT%H:%M:%S.") + f"{dt.microsecond // 1000:03d}Z"
    if after is not None and iso <= after:
        prev = datetime.strptime(after, "%Y-%m-%dT%H:%M:%S.%fZ").replace(tzinfo=timezone.utc)
        dt = prev + timedelta(milliseconds=1)
        iso = dt.strftime("%Y-%m-%dT%H:%M:%S.") + f"{dt.microsecond // 1000:03d}Z"
    return iso


def slugify(title: str) -> str:
    base = re.sub(r"[^a-z0-9]+", "-", title.lower()).strip("-")
    return base or "article"


@dataclass
class User:
    id: int
    username: str
    email: str
    password_hash: str
    bio: Optional[str] = None
    image: Optional[str] = None
    following: Set[int] = field(default_factory=set)


@dataclass
class Comment:
    id: int
    body: str
    author_id: int
    created_at: str
    updated_at: str


@dataclass
class Article:
    slug: str
    title: str
    description: str
    body: str
    tag_list: List[str]
    author_id: int
    created_at: str
    updated_at: str
    seq: int
    favorited_by: Set[int] = field(default_factory=set)
    comments: List[Comment] = field(default_factory=list)


class Store:
    def __init__(self) -> None:
        self.users: Dict[int, User] = {}
        self.articles: Dict[str, Article] = {}
        self._next_user_id = 1
        self._next_comment_id = 1
        self._next_article_seq = 1

    def next_user_id(self) -> int:
        uid = self._next_user_id
        self._next_user_id += 1
        return uid

    def next_comment_id(self) -> int:
        cid = self._next_comment_id
        self._next_comment_id += 1
        return cid

    def next_article_seq(self) -> int:
        seq = self._next_article_seq
        self._next_article_seq += 1
        return seq

    def find_user_by_email(self, email: str) -> Optional[User]:
        for u in self.users.values():
            if u.email == email:
                return u
        return None

    def find_user_by_username(self, username: str) -> Optional[User]:
        for u in self.users.values():
            if u.username == username:
                return u
        return None

    def unique_slug(self, title: str) -> str:
        base = slugify(title)
        if base not in self.articles:
            return base
        counter = 1
        while f"{base}-{counter}" in self.articles:
            counter += 1
        return f"{base}-{counter}"

    def serialize_user(self, user: User, token: str) -> dict:
        return {
            "user": {
                "username": user.username,
                "email": user.email,
                "bio": user.bio,
                "image": user.image,
                "token": token,
            }
        }

    def serialize_profile_obj(self, target: User, viewer: Optional[User]) -> dict:
        return {
            "username": target.username,
            "bio": target.bio,
            "image": target.image,
            "following": bool(viewer and target.id in viewer.following),
        }

    def serialize_profile(self, target: User, viewer: Optional[User]) -> dict:
        return {"profile": self.serialize_profile_obj(target, viewer)}

    def serialize_article_obj(self, article: Article, viewer: Optional[User], include_body: bool) -> dict:
        author = self.users[article.author_id]
        data = {
            "slug": article.slug,
            "title": article.title,
            "description": article.description,
            "tagList": list(article.tag_list),
            "createdAt": article.created_at,
            "updatedAt": article.updated_at,
            "favorited": bool(viewer and viewer.id in article.favorited_by),
            "favoritesCount": len(article.favorited_by),
            "author": self.serialize_profile_obj(author, viewer),
        }
        if include_body:
            data["body"] = article.body
        return data

    def serialize_comment_obj(self, comment: Comment, viewer: Optional[User]) -> dict:
        author = self.users[comment.author_id]
        return {
            "id": comment.id,
            "createdAt": comment.created_at,
            "updatedAt": comment.updated_at,
            "body": comment.body,
            "author": self.serialize_profile_obj(author, viewer),
        }

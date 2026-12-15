// RealWorld (Conduit) API in idiomatic Go (stdlib only, in-memory), baseline for the Dens comparison.
package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type User struct {
	ID, Username, Email, Hash, Bio, Image string
}

type Article struct {
	ID                             int
	Slug, Title, Description, Body string
	Tags                           []string
	AuthorID, CreatedAt, UpdatedAt string
	FavBy                          map[string]bool
}

type Comment struct {
	ID, ArticleID        int
	AuthorID, Body       string
	CreatedAt, UpdatedAt string
}

type Store struct {
	mu          sync.RWMutex
	users       map[string]*User
	userByName  map[string]string
	userByEmail map[string]string
	follows     map[string]bool
	articles    []*Article
	bySlug      map[string]*Article
	comments    []*Comment
	nextID      int
	lastStamp   string
}

var db = &Store{users: map[string]*User{}, userByName: map[string]string{}, userByEmail: map[string]string{},
	follows: map[string]bool{}, bySlug: map[string]*Article{}}

var secret = []byte("dev-secret")

// ---------------------------------------------------------------- errors

type apiError struct {
	status     int
	field, msg string
}

func (e *apiError) Error() string { return e.field + ": " + e.msg }

func fail(status int, field, msg string) error { return &apiError{status, field, msg} }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func writeErr(w http.ResponseWriter, err error) {
	var ae *apiError
	if !errors.As(err, &ae) {
		ae = &apiError{http.StatusInternalServerError, "body", err.Error()}
	}
	writeJSON(w, ae.status, map[string]any{"errors": map[string][]string{ae.field: {ae.msg}}})
}

// ---------------------------------------------------------------- auth

func sign(uid string) string {
	p := base64.RawURLEncoding.EncodeToString([]byte(uid))
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(p))
	return p + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func verify(tok string) (string, bool) {
	p, s, ok := strings.Cut(tok, ".")
	if !ok {
		return "", false
	}
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(p))
	if !hmac.Equal([]byte(s), []byte(base64.RawURLEncoding.EncodeToString(m.Sum(nil)))) {
		return "", false
	}
	uid, err := base64.RawURLEncoding.DecodeString(p)
	return string(uid), err == nil
}

// currentUser returns the authenticated user id ("" if none); err is set only when required and missing/invalid.
func currentUser(r *http.Request, required bool) (string, error) {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Token ")
	if !ok {
		tok, ok = strings.CutPrefix(h, "Bearer ")
	}
	if !ok {
		if required {
			return "", fail(401, "token", "is missing")
		}
		return "", nil
	}
	uid, valid := verify(tok)
	if !valid || db.users[uid] == nil {
		if required {
			return "", fail(401, "token", "is invalid")
		}
		return "", nil
	}
	return uid, nil
}

type handler func(r *http.Request, uid string) (int, any, error)

func route(mux *http.ServeMux, pattern string, auth bool, h handler) {
	write := !strings.HasPrefix(pattern, "GET ")
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		if write {
			db.mu.Lock()
			defer db.mu.Unlock()
		} else {
			db.mu.RLock()
			defer db.mu.RUnlock()
		}
		uid, err := currentUser(r, auth)
		if err != nil {
			writeErr(w, err)
			return
		}
		status, body, err := h(r, uid)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, status, body)
	})
}

// ---------------------------------------------------------------- helpers

func (s *Store) newID() int { s.nextID++; return s.nextID }

func (s *Store) stamp() string {
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if now <= s.lastStamp {
		now = time.Now().UTC().Add(time.Millisecond).Format("2006-01-02T15:04:05.000Z")
	}
	s.lastStamp = now
	return now
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

var (
	reEmail   = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	reNonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

func hashPw(pw string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte("conduit:"+pw))) }

func atoiOr(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return def
	}
	return n
}

func slugify(title string) string {
	return strings.Trim(reNonWord.ReplaceAllString(strings.ToLower(title), "-"), "-")
}

func uniq(xs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		if x != "" && !seen[x] {
			out = append(out, x)
		}
		seen[x] = true
	}
	return out
}

// body decodes {"<root>": {...}} into a map of raw fields so that absent, null and "" can be told apart.
func body(r *http.Request, root string) (map[string]json.RawMessage, error) {
	var env map[string]map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
		return nil, fail(422, "body", "invalid JSON")
	}
	if env[root] == nil {
		return map[string]json.RawMessage{}, nil
	}
	return env[root], nil
}

func str(f map[string]json.RawMessage, k string) string {
	var s string
	_ = json.Unmarshal(f[k], &s)
	return s
}

func strs(f map[string]json.RawMessage, k string) []string {
	var xs []string
	_ = json.Unmarshal(f[k], &xs)
	return xs
}

func present(f map[string]json.RawMessage, k string) bool { _, ok := f[k]; return ok }

// ---------------------------------------------------------------- views

func profileView(u *User, viewer string) map[string]any {
	return map[string]any{"username": u.Username, "bio": nullable(u.Bio), "image": nullable(u.Image),
		"following": viewer != "" && db.follows[viewer+">"+u.ID]}
}

func articleView(a *Article, viewer string, full bool) map[string]any {
	m := map[string]any{"slug": a.Slug, "title": a.Title, "description": a.Description, "tagList": a.Tags,
		"createdAt": a.CreatedAt, "updatedAt": a.UpdatedAt, "favorited": a.FavBy[viewer],
		"favoritesCount": len(a.FavBy), "author": profileView(db.users[a.AuthorID], viewer)}
	if full {
		m["body"] = a.Body
	}
	return m
}

func commentView(c *Comment, viewer string) map[string]any {
	return map[string]any{"id": c.ID, "createdAt": c.CreatedAt, "updatedAt": c.UpdatedAt, "body": c.Body,
		"author": profileView(db.users[c.AuthorID], viewer)}
}

func userView(u *User) map[string]any {
	return map[string]any{"user": map[string]any{"email": u.Email, "token": sign(u.ID), "username": u.Username,
		"bio": nullable(u.Bio), "image": nullable(u.Image)}}
}

// ---------------------------------------------------------------- users & profiles

// checkUser applies the shared rules of register / update: every present field must be valid.
func checkUser(f map[string]json.RawMessage, partial bool) error {
	for _, k := range []string{"username", "email", "password"} {
		if (!partial || present(f, k)) && str(f, k) == "" {
			return fail(422, k, "can't be blank")
		}
	}
	if (!partial || present(f, "email")) && !reEmail.MatchString(str(f, "email")) {
		return fail(422, "email", "is invalid")
	}
	if (!partial || present(f, "password")) && len(str(f, "password")) < 8 {
		return fail(422, "password", "is too short (minimum is 8 characters)")
	}
	return nil
}

func register(r *http.Request, _ string) (int, any, error) {
	f, err := body(r, "user")
	if err != nil {
		return 0, nil, err
	}
	if err := checkUser(f, false); err != nil {
		return 0, nil, err
	}
	name, email := str(f, "username"), str(f, "email")
	if db.userByName[name] != "" {
		return 0, nil, fail(409, "username", "has already been taken")
	}
	if db.userByEmail[email] != "" {
		return 0, nil, fail(409, "email", "has already been taken")
	}
	u := &User{ID: strconv.Itoa(db.newID()), Username: name, Email: email, Hash: hashPw(str(f, "password"))}
	db.users[u.ID], db.userByName[name], db.userByEmail[email] = u, u.ID, u.ID
	return http.StatusCreated, userView(u), nil
}

func login(r *http.Request, _ string) (int, any, error) {
	f, err := body(r, "user")
	if err != nil {
		return 0, nil, err
	}
	email, pw := str(f, "email"), str(f, "password")
	switch {
	case email == "":
		return 0, nil, fail(422, "email", "can't be blank")
	case pw == "":
		return 0, nil, fail(422, "password", "can't be blank")
	case !reEmail.MatchString(email):
		return 0, nil, fail(422, "email", "is invalid")
	}
	u := db.users[db.userByEmail[email]]
	if u == nil || u.Hash != hashPw(pw) {
		return 0, nil, fail(401, "credentials", "invalid")
	}
	return http.StatusOK, userView(u), nil
}

func getUser(_ *http.Request, uid string) (int, any, error) {
	return http.StatusOK, userView(db.users[uid]), nil
}

func updateUser(r *http.Request, uid string) (int, any, error) {
	u := db.users[uid]
	f, err := body(r, "user")
	if err != nil {
		return 0, nil, err
	}
	if err := checkUser(f, true); err != nil {
		return 0, nil, err
	}
	name, email, pw := str(f, "username"), str(f, "email"), str(f, "password")
	if id := db.userByName[name]; present(f, "username") && id != "" && id != uid {
		return 0, nil, fail(409, "username", "has already been taken")
	}
	if id := db.userByEmail[email]; present(f, "email") && id != "" && id != uid {
		return 0, nil, fail(409, "email", "has already been taken")
	}
	delete(db.userByName, u.Username)
	delete(db.userByEmail, u.Email)
	if present(f, "username") {
		u.Username = name
	}
	if present(f, "email") {
		u.Email = email
	}
	if present(f, "password") {
		u.Hash = hashPw(pw)
	}
	if present(f, "bio") {
		u.Bio = str(f, "bio")
	}
	if present(f, "image") {
		u.Image = str(f, "image")
	}
	db.userByName[u.Username], db.userByEmail[u.Email] = u.ID, u.ID
	return http.StatusOK, userView(u), nil
}

func profileOf(r *http.Request) (*User, error) {
	u := db.users[db.userByName[r.PathValue("username")]]
	if u == nil {
		return nil, fail(404, "profile", "not found")
	}
	return u, nil
}

func getProfile(r *http.Request, uid string) (int, any, error) {
	u, err := profileOf(r)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, map[string]any{"profile": profileView(u, uid)}, nil
}

func setFollow(on bool) handler {
	return func(r *http.Request, uid string) (int, any, error) {
		u, err := profileOf(r)
		if err != nil {
			return 0, nil, err
		}
		if on {
			db.follows[uid+">"+u.ID] = true
		} else {
			delete(db.follows, uid+">"+u.ID)
		}
		return http.StatusOK, map[string]any{"profile": profileView(u, uid)}, nil
	}
}

// ---------------------------------------------------------------- articles

func articleBySlug(r *http.Request) (*Article, error) {
	a := db.bySlug[r.PathValue("slug")]
	if a == nil {
		return nil, fail(404, "article", "not found")
	}
	return a, nil
}

func ownArticle(r *http.Request, uid string) (*Article, error) {
	a, err := articleBySlug(r)
	if err != nil {
		return nil, err
	}
	if a.AuthorID != uid {
		return nil, fail(403, "article", "forbidden")
	}
	return a, nil
}

func page(xs []*Article, r *http.Request, uid string) map[string]any {
	q := r.URL.Query()
	limit := atoiOr(q.Get("limit"), 20)
	lo := min(atoiOr(q.Get("offset"), 0), len(xs))
	hi := min(lo+limit, len(xs))
	views := []map[string]any{}
	for _, a := range xs[lo:hi] {
		views = append(views, articleView(a, uid, false))
	}
	return map[string]any{"articles": views, "articlesCount": len(xs)}
}

func newestFirst(keep func(*Article) bool) []*Article {
	out := []*Article{}
	for i := len(db.articles) - 1; i >= 0; i-- {
		if keep(db.articles[i]) {
			out = append(out, db.articles[i])
		}
	}
	return out
}

func listArticles(r *http.Request, uid string) (int, any, error) {
	q := r.URL.Query()
	tag, author, fav := q.Get("tag"), q.Get("author"), q.Get("favorited")
	authorID, favID := db.userByName[author], db.userByName[fav]
	xs := newestFirst(func(a *Article) bool {
		if tag != "" && !slices.Contains(a.Tags, tag) {
			return false
		}
		if author != "" && (authorID == "" || a.AuthorID != authorID) {
			return false
		}
		if fav != "" && (favID == "" || !a.FavBy[favID]) {
			return false
		}
		return true
	})
	return http.StatusOK, page(xs, r, uid), nil
}

func feed(r *http.Request, uid string) (int, any, error) {
	xs := newestFirst(func(a *Article) bool { return db.follows[uid+">"+a.AuthorID] })
	return http.StatusOK, page(xs, r, uid), nil
}

func getArticle(r *http.Request, uid string) (int, any, error) {
	a, err := articleBySlug(r)
	if err != nil {
		return 0, nil, err
	}
	return http.StatusOK, map[string]any{"article": articleView(a, uid, true)}, nil
}

func uniqueSlug(title string, id int) string {
	s := slugify(title)
	if s != "" && db.bySlug[s] == nil {
		return s
	}
	return fmt.Sprintf("%s-%d", s, id)
}

func createArticle(r *http.Request, uid string) (int, any, error) {
	f, err := body(r, "article")
	if err != nil {
		return 0, nil, err
	}
	for _, k := range []string{"title", "description", "body"} {
		if str(f, k) == "" {
			return 0, nil, fail(422, k, "can't be blank")
		}
	}
	id, now := db.newID(), db.stamp()
	a := &Article{ID: id, Slug: uniqueSlug(str(f, "title"), id), Title: str(f, "title"), Description: str(f, "description"),
		Body: str(f, "body"), Tags: uniq(strs(f, "tagList")), AuthorID: uid, CreatedAt: now, UpdatedAt: now, FavBy: map[string]bool{}}
	db.articles = append(db.articles, a)
	db.bySlug[a.Slug] = a
	return http.StatusCreated, map[string]any{"article": articleView(a, uid, true)}, nil
}

func updateArticle(r *http.Request, uid string) (int, any, error) {
	a, err := ownArticle(r, uid)
	if err != nil {
		return 0, nil, err
	}
	f, err := body(r, "article")
	if err != nil {
		return 0, nil, err
	}
	if present(f, "tagList") && string(f["tagList"]) == "null" {
		return 0, nil, fail(422, "tagList", "must be an array")
	}
	for _, k := range []string{"title", "description", "body"} {
		if present(f, k) && str(f, k) == "" {
			return 0, nil, fail(422, k, "can't be blank")
		}
	}
	if t := str(f, "title"); t != "" && t != a.Title {
		delete(db.bySlug, a.Slug)
		a.Slug = uniqueSlug(t, a.ID)
		db.bySlug[a.Slug] = a
		a.Title = t
	}
	if present(f, "description") {
		a.Description = str(f, "description")
	}
	if present(f, "body") {
		a.Body = str(f, "body")
	}
	if present(f, "tagList") {
		a.Tags = uniq(strs(f, "tagList"))
	}
	a.UpdatedAt = db.stamp()
	return http.StatusOK, map[string]any{"article": articleView(a, uid, true)}, nil
}

func deleteArticle(r *http.Request, uid string) (int, any, error) {
	a, err := ownArticle(r, uid)
	if err != nil {
		return 0, nil, err
	}
	delete(db.bySlug, a.Slug)
	db.articles = slices.DeleteFunc(db.articles, func(x *Article) bool { return x == a })
	db.comments = slices.DeleteFunc(db.comments, func(c *Comment) bool { return c.ArticleID == a.ID })
	return http.StatusNoContent, nil, nil
}

func setFavorite(on bool) handler {
	return func(r *http.Request, uid string) (int, any, error) {
		a, err := articleBySlug(r)
		if err != nil {
			return 0, nil, err
		}
		if on {
			a.FavBy[uid] = true
		} else {
			delete(a.FavBy, uid)
		}
		return http.StatusOK, map[string]any{"article": articleView(a, uid, true)}, nil
	}
}

func listTags(_ *http.Request, _ string) (int, any, error) {
	seen := map[string]bool{}
	tags := []string{}
	for _, a := range db.articles {
		for _, t := range a.Tags {
			if !seen[t] {
				seen[t] = true
				tags = append(tags, t)
			}
		}
	}
	return http.StatusOK, map[string]any{"tags": tags}, nil
}

// ---------------------------------------------------------------- comments

func addComment(r *http.Request, uid string) (int, any, error) {
	a, err := articleBySlug(r)
	if err != nil {
		return 0, nil, err
	}
	f, err := body(r, "comment")
	if err != nil {
		return 0, nil, err
	}
	if str(f, "body") == "" {
		return 0, nil, fail(422, "body", "can't be blank")
	}
	now := db.stamp()
	c := &Comment{ID: db.newID(), ArticleID: a.ID, AuthorID: uid, Body: str(f, "body"), CreatedAt: now, UpdatedAt: now}
	db.comments = append(db.comments, c)
	return http.StatusCreated, map[string]any{"comment": commentView(c, uid)}, nil
}

func listComments(r *http.Request, uid string) (int, any, error) {
	a, err := articleBySlug(r)
	if err != nil {
		return 0, nil, err
	}
	views := []map[string]any{}
	for _, c := range db.comments {
		if c.ArticleID == a.ID {
			views = append(views, commentView(c, uid))
		}
	}
	return http.StatusOK, map[string]any{"comments": views}, nil
}

func deleteComment(r *http.Request, uid string) (int, any, error) {
	a, err := articleBySlug(r)
	if err != nil {
		return 0, nil, err
	}
	id := atoiOr(r.PathValue("id"), -1)
	i := slices.IndexFunc(db.comments, func(c *Comment) bool { return c.ID == id && c.ArticleID == a.ID })
	if i < 0 {
		return 0, nil, fail(404, "comment", "not found")
	}
	if db.comments[i].AuthorID != uid {
		return 0, nil, fail(403, "comment", "forbidden")
	}
	db.comments = slices.Delete(db.comments, i, i+1)
	return http.StatusNoContent, nil, nil
}

// ---------------------------------------------------------------- main

func main() {
	if s := os.Getenv("JWT_SECRET"); s != "" {
		secret = []byte(s)
	}
	mux := http.NewServeMux()
	route(mux, "POST /api/users", false, register)
	route(mux, "POST /api/users/login", false, login)
	route(mux, "GET /api/user", true, getUser)
	route(mux, "PUT /api/user", true, updateUser)
	route(mux, "GET /api/profiles/{username}", false, getProfile)
	route(mux, "POST /api/profiles/{username}/follow", true, setFollow(true))
	route(mux, "DELETE /api/profiles/{username}/follow", true, setFollow(false))
	route(mux, "GET /api/articles", false, listArticles)
	route(mux, "GET /api/articles/feed", true, feed)
	route(mux, "GET /api/articles/{slug}", false, getArticle)
	route(mux, "POST /api/articles", true, createArticle)
	route(mux, "PUT /api/articles/{slug}", true, updateArticle)
	route(mux, "DELETE /api/articles/{slug}", true, deleteArticle)
	route(mux, "POST /api/articles/{slug}/favorite", true, setFavorite(true))
	route(mux, "DELETE /api/articles/{slug}/favorite", true, setFavorite(false))
	route(mux, "POST /api/articles/{slug}/comments", true, addComment)
	route(mux, "GET /api/articles/{slug}/comments", false, listComments)
	route(mux, "DELETE /api/articles/{slug}/comments/{id}", true, deleteComment)
	route(mux, "GET /api/tags", false, listTags)
	port := os.Getenv("PORT")
	if port == "" {
		port = "8000"
	}
	log.Println("conduit (go) listening on :" + port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

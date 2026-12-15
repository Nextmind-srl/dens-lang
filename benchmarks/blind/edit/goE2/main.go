package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type errs map[string][]string

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

var store = NewStore()

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		json.NewEncoder(w).Encode(v)
	}
}

func fail(w http.ResponseWriter, status int, field, msg string) {
	writeJSON(w, status, map[string]errs{"errors": {field: {msg}}})
}

func failMany(w http.ResponseWriter, status int, e errs) {
	writeJSON(w, status, map[string]errs{"errors": e})
}

func ts(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func bearer(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	for _, p := range []string{"Token ", "Bearer "} {
		if strings.HasPrefix(h, p) {
			return strings.TrimSpace(h[len(p):]), true
		}
	}
	return "", false
}

// currentUser must be called with the store lock held.
func currentUser(r *http.Request) *User {
	tok, ok := bearer(r)
	if !ok {
		return nil
	}
	id, err := parseToken(tok)
	if err != nil {
		return nil
	}
	return store.users[id]
}

type handler func(w http.ResponseWriter, r *http.Request, me *User)

func public(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store.mu.Lock()
		defer store.mu.Unlock()
		h(w, r, currentUser(r))
	}
}

func private(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store.mu.Lock()
		defer store.mu.Unlock()
		if _, ok := bearer(r); !ok {
			fail(w, 401, "token", "is missing")
			return
		}
		me := currentUser(r)
		if me == nil {
			fail(w, 401, "token", "is invalid")
			return
		}
		h(w, r, me)
	}
}

func decodeBody(r *http.Request, key string) (map[string]json.RawMessage, bool) {
	var outer map[string]json.RawMessage
	if json.NewDecoder(r.Body).Decode(&outer) != nil {
		return nil, false
	}
	var inner map[string]json.RawMessage
	if json.Unmarshal(outer[key], &inner) != nil || inner == nil {
		return nil, false
	}
	return inner, true
}

func isNull(raw json.RawMessage) bool { return string(raw) == "null" }

func strField(m map[string]json.RawMessage, k string) (string, bool) {
	raw, ok := m[k]
	if !ok {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func userJSON(u *User) map[string]any {
	return map[string]any{
		"user": map[string]any{
			"username": u.Username, "email": u.Email, "bio": u.Bio, "image": u.Image,
			"token": makeToken(u.ID),
		},
	}
}

func profileMap(u *User, me *User) map[string]any {
	return map[string]any{
		"username": u.Username, "bio": u.Bio, "image": u.Image,
		"following": me != nil && me.Following[u.ID],
	}
}

func register(w http.ResponseWriter, r *http.Request, _ *User) {
	in, ok := decodeBody(r, "user")
	if !ok {
		fail(w, 422, "user", "can't be blank")
		return
	}
	username, _ := strField(in, "username")
	email, _ := strField(in, "email")
	password, _ := strField(in, "password")
	e := errs{}
	if username == "" {
		e["username"] = []string{"can't be blank"}
	}
	if email == "" {
		e["email"] = []string{"can't be blank"}
	} else if !emailRe.MatchString(email) {
		e["email"] = []string{"is invalid"}
	}
	if password == "" {
		e["password"] = []string{"can't be blank"}
	} else if len(password) < 8 {
		e["password"] = []string{"is too short (minimum is 8 characters)"}
	}
	if len(e) > 0 {
		failMany(w, 422, e)
		return
	}
	if store.userByUsername(username) != nil {
		e["username"] = []string{"has already been taken"}
	}
	if store.userByEmail(email) != nil {
		e["email"] = []string{"has already been taken"}
	}
	if len(e) > 0 {
		failMany(w, 409, e)
		return
	}
	store.nextUser++
	u := &User{ID: store.nextUser, Username: username, Email: email, Salt: newSalt(), Following: map[int]bool{}}
	u.Hash = hashPassword(u.Salt, password)
	store.users[u.ID] = u
	writeJSON(w, 201, userJSON(u))
}

func login(w http.ResponseWriter, r *http.Request, _ *User) {
	in, ok := decodeBody(r, "user")
	if !ok {
		fail(w, 422, "user", "can't be blank")
		return
	}
	email, _ := strField(in, "email")
	password, _ := strField(in, "password")
	e := errs{}
	if email == "" {
		e["email"] = []string{"can't be blank"}
	} else if !emailRe.MatchString(email) {
		e["email"] = []string{"is invalid"}
	}
	if password == "" {
		e["password"] = []string{"can't be blank"}
	}
	if len(e) > 0 {
		failMany(w, 422, e)
		return
	}
	u := store.userByEmail(email)
	if u == nil || hashPassword(u.Salt, password) != u.Hash {
		fail(w, 401, "credentials", "invalid")
		return
	}
	writeJSON(w, 200, userJSON(u))
}

func getUser(w http.ResponseWriter, _ *http.Request, me *User) { writeJSON(w, 200, userJSON(me)) }

func updateUser(w http.ResponseWriter, r *http.Request, me *User) {
	in, ok := decodeBody(r, "user")
	if !ok {
		fail(w, 422, "user", "can't be blank")
		return
	}
	e := errs{}
	var username, email, password string
	_, hasUsername := in["username"]
	_, hasEmail := in["email"]
	_, hasPassword := in["password"]
	if hasUsername {
		username, _ = strField(in, "username")
		if username == "" {
			e["username"] = []string{"can't be blank"}
		}
	}
	if hasEmail {
		email, _ = strField(in, "email")
		if email == "" {
			e["email"] = []string{"can't be blank"}
		} else if !emailRe.MatchString(email) {
			e["email"] = []string{"is invalid"}
		}
	}
	if hasPassword {
		password, _ = strField(in, "password")
		if password == "" {
			e["password"] = []string{"can't be blank"}
		} else if len(password) < 8 {
			e["password"] = []string{"is too short (minimum is 8 characters)"}
		}
	}
	if len(e) > 0 {
		failMany(w, 422, e)
		return
	}
	if hasUsername {
		if o := store.userByUsername(username); o != nil && o.ID != me.ID {
			e["username"] = []string{"has already been taken"}
		}
	}
	if hasEmail {
		if o := store.userByEmail(email); o != nil && o.ID != me.ID {
			e["email"] = []string{"has already been taken"}
		}
	}
	if len(e) > 0 {
		failMany(w, 409, e)
		return
	}
	if hasUsername {
		me.Username = username
	}
	if hasEmail {
		me.Email = email
	}
	if hasPassword {
		me.Hash = hashPassword(me.Salt, password)
	}
	if raw, ok := in["bio"]; ok {
		s, _ := strField(in, "bio")
		me.Bio = nullable(s)
		if isNull(raw) {
			me.Bio = nil
		}
	}
	if raw, ok := in["image"]; ok {
		s, _ := strField(in, "image")
		me.Image = nullable(s)
		if isNull(raw) {
			me.Image = nil
		}
	}
	writeJSON(w, 200, userJSON(me))
}

func profileTarget(w http.ResponseWriter, r *http.Request) *User {
	u := store.userByUsername(r.PathValue("username"))
	if u == nil {
		fail(w, 404, "profile", "not found")
	}
	return u
}

func getProfile(w http.ResponseWriter, r *http.Request, me *User) {
	if u := profileTarget(w, r); u != nil {
		writeJSON(w, 200, map[string]any{"profile": profileMap(u, me)})
	}
}

func setFollow(follow bool) handler {
	return func(w http.ResponseWriter, r *http.Request, me *User) {
		u := profileTarget(w, r)
		if u == nil {
			return
		}
		if follow {
			me.Following[u.ID] = true
		} else {
			delete(me.Following, u.ID)
		}
		writeJSON(w, 200, map[string]any{"profile": profileMap(u, me)})
	}
}

func articleMap(a *Article, me *User, full bool) map[string]any {
	tags := a.Tags
	if tags == nil {
		tags = []string{}
	}
	m := map[string]any{
		"slug": a.Slug, "title": a.Title, "description": a.Description, "tagList": tags,
		"createdAt": ts(a.CreatedAt), "updatedAt": ts(a.UpdatedAt),
		"favorited": me != nil && a.Favorites[me.ID], "favoritesCount": len(a.Favorites),
		"author": profileMap(store.users[a.AuthorID], me),
	}
	if full {
		m["body"] = a.Body
	}
	return m
}

func articleResponse(w http.ResponseWriter, status int, a *Article, me *User) {
	writeJSON(w, status, map[string]any{"article": articleMap(a, me, true)})
}

func findArticle(w http.ResponseWriter, r *http.Request) *Article {
	a := store.articles[r.PathValue("slug")]
	if a == nil {
		fail(w, 404, "article", "not found")
	}
	return a
}

func intParam(r *http.Request, name string, def int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil && n >= 0 {
		return n
	}
	return def
}

func writeArticles(w http.ResponseWriter, r *http.Request, me *User, list []*Article) {
	sort.Slice(list, func(i, j int) bool { return list[i].Seq > list[j].Seq })
	total := len(list)
	offset := min(intParam(r, "offset", 0), total)
	limit := intParam(r, "limit", 20)
	if limit < 1 {
		limit = 20
	}
	end := min(offset+min(limit, 50), total)
	out := make([]map[string]any, 0, end-offset)
	for _, a := range list[offset:end] {
		out = append(out, articleMap(a, me, false))
	}
	writeJSON(w, 200, map[string]any{"articles": out, "articlesCount": total})
}

func listArticles(w http.ResponseWriter, r *http.Request, me *User) {
	q := r.URL.Query()
	var fav *User
	if name := q.Get("favorited"); name != "" {
		fav = store.userByUsername(name)
	}
	var list []*Article
	for _, a := range store.articles {
		if tag := q.Get("tag"); tag != "" && !hasTag(a, tag) {
			continue
		}
		if name := q.Get("author"); name != "" && store.users[a.AuthorID].Username != name {
			continue
		}
		if q.Get("favorited") != "" && (fav == nil || !a.Favorites[fav.ID]) {
			continue
		}
		list = append(list, a)
	}
	writeArticles(w, r, me, list)
}

func hasTag(a *Article, tag string) bool {
	for _, t := range a.Tags {
		if t == tag {
			return true
		}
	}
	return false
}

func feed(w http.ResponseWriter, r *http.Request, me *User) {
	var list []*Article
	for _, a := range store.articles {
		if me.Following[a.AuthorID] {
			list = append(list, a)
		}
	}
	writeArticles(w, r, me, list)
}

func getArticle(w http.ResponseWriter, r *http.Request, me *User) {
	if a := findArticle(w, r); a != nil {
		articleResponse(w, 200, a, me)
	}
}

func parseTags(raw json.RawMessage) ([]string, bool) {
	var tags []string
	if isNull(raw) || json.Unmarshal(raw, &tags) != nil {
		return nil, false
	}
	seen := map[string]bool{}
	out := []string{}
	for _, t := range tags {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out, true
}

func createArticle(w http.ResponseWriter, r *http.Request, me *User) {
	in, ok := decodeBody(r, "article")
	if !ok {
		fail(w, 422, "article", "can't be blank")
		return
	}
	title, _ := strField(in, "title")
	desc, _ := strField(in, "description")
	body, _ := strField(in, "body")
	e := errs{}
	if title == "" {
		e["title"] = []string{"can't be blank"}
	} else if utf8.RuneCountInString(title) > 120 {
		e["title"] = []string{"is too long"}
	}
	if desc == "" {
		e["description"] = []string{"can't be blank"}
	}
	if body == "" {
		e["body"] = []string{"can't be blank"}
	} else if utf8.RuneCountInString(body) > 10000 {
		e["body"] = []string{"is too long"}
	}
	tags := []string{}
	if raw, ok := in["tagList"]; ok {
		if tags, ok = parseTags(raw); !ok {
			e["tagList"] = []string{"is invalid"}
		}
	}
	if len(e) > 0 {
		failMany(w, 422, e)
		return
	}
	now := time.Now()
	store.nextArticle++
	a := &Article{
		Seq: store.nextArticle, Slug: store.uniqueSlug(title), Title: title, Description: desc, Body: body,
		Tags: tags, AuthorID: me.ID, Favorites: map[int]bool{}, CreatedAt: now, UpdatedAt: now,
	}
	store.articles[a.Slug] = a
	articleResponse(w, 201, a, me)
}

func updateArticle(w http.ResponseWriter, r *http.Request, me *User) {
	a := findArticle(w, r)
	if a == nil {
		return
	}
	if a.AuthorID != me.ID {
		fail(w, 403, "article", "forbidden")
		return
	}
	in, ok := decodeBody(r, "article")
	if !ok {
		fail(w, 422, "article", "can't be blank")
		return
	}
	e := errs{}
	fields := map[string]*string{"title": &a.Title, "description": &a.Description, "body": &a.Body}
	updates := map[string]string{}
	for k := range fields {
		if _, present := in[k]; present {
			v, _ := strField(in, k)
			if v == "" {
				e[k] = []string{"can't be blank"}
			} else if k == "title" && utf8.RuneCountInString(v) > 120 || k == "body" && utf8.RuneCountInString(v) > 10000 {
				e[k] = []string{"is too long"}
			}
			updates[k] = v
		}
	}
	var tags []string
	_, hasTags := in["tagList"]
	if hasTags {
		if tags, ok = parseTags(in["tagList"]); !ok {
			e["tagList"] = []string{"is invalid"}
		}
	}
	if len(e) > 0 {
		failMany(w, 422, e)
		return
	}
	for k, v := range updates {
		*fields[k] = v
	}
	if hasTags {
		a.Tags = tags
	}
	now := time.Now()
	if !now.Truncate(time.Millisecond).After(a.UpdatedAt.Truncate(time.Millisecond)) {
		now = a.UpdatedAt.Add(time.Millisecond)
	}
	a.UpdatedAt = now
	articleResponse(w, 200, a, me)
}

func deleteArticle(w http.ResponseWriter, r *http.Request, me *User) {
	a := findArticle(w, r)
	if a == nil {
		return
	}
	if a.AuthorID != me.ID {
		fail(w, 403, "article", "forbidden")
		return
	}
	delete(store.articles, a.Slug)
	for id, c := range store.comments {
		if c.ArticleSlug == a.Slug {
			delete(store.comments, id)
		}
	}
	w.WriteHeader(204)
}

func setFavorite(fav bool) handler {
	return func(w http.ResponseWriter, r *http.Request, me *User) {
		a := findArticle(w, r)
		if a == nil {
			return
		}
		if fav {
			a.Favorites[me.ID] = true
		} else {
			delete(a.Favorites, me.ID)
		}
		articleResponse(w, 200, a, me)
	}
}

func commentMap(c *Comment, me *User) map[string]any {
	return map[string]any{
		"id": c.ID, "body": c.Body, "createdAt": ts(c.CreatedAt), "updatedAt": ts(c.UpdatedAt),
		"author": profileMap(store.users[c.AuthorID], me),
	}
}

func addComment(w http.ResponseWriter, r *http.Request, me *User) {
	a := findArticle(w, r)
	if a == nil {
		return
	}
	in, ok := decodeBody(r, "comment")
	body, _ := strField(in, "body")
	if !ok || body == "" {
		fail(w, 422, "body", "can't be blank")
		return
	}
	now := time.Now()
	store.nextComment++
	c := &Comment{ID: store.nextComment, ArticleSlug: a.Slug, Body: body, AuthorID: me.ID, CreatedAt: now, UpdatedAt: now}
	store.comments[c.ID] = c
	writeJSON(w, 201, map[string]any{"comment": commentMap(c, me)})
}

func listComments(w http.ResponseWriter, r *http.Request, me *User) {
	a := findArticle(w, r)
	if a == nil {
		return
	}
	var list []*Comment
	for _, c := range store.comments {
		if c.ArticleSlug == a.Slug {
			list = append(list, c)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		out = append(out, commentMap(c, me))
	}
	writeJSON(w, 200, map[string]any{"comments": out})
}

func deleteComment(w http.ResponseWriter, r *http.Request, me *User) {
	a := findArticle(w, r)
	if a == nil {
		return
	}
	id, _ := strconv.Atoi(r.PathValue("id"))
	c := store.comments[id]
	if c == nil || c.ArticleSlug != a.Slug {
		fail(w, 404, "comment", "not found")
		return
	}
	if c.AuthorID != me.ID {
		fail(w, 403, "comment", "forbidden")
		return
	}
	delete(store.comments, id)
	w.WriteHeader(204)
}

func tags(w http.ResponseWriter, _ *http.Request, _ *User) {
	seen := map[string]bool{}
	out := []string{}
	for _, a := range store.articles {
		for _, t := range a.Tags {
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	sort.Strings(out)
	writeJSON(w, 200, map[string]any{"tags": out})
}

func popularTags(w http.ResponseWriter, r *http.Request, _ *User) {
	counts := map[string]int{}
	for _, a := range store.articles {
		seen := map[string]bool{}
		for _, t := range a.Tags {
			if !seen[t] {
				seen[t] = true
				counts[t]++
			}
		}
	}
	out := []map[string]any{}
	for t, c := range counts {
		out = append(out, map[string]any{"tag": t, "count": c})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i]["count"] != out[j]["count"] {
			return out[i]["count"].(int) > out[j]["count"].(int)
		}
		return out[i]["tag"].(string) < out[j]["tag"].(string)
	})
	out = out[:min(intParam(r, "n", 10), len(out))]
	writeJSON(w, 200, map[string]any{"tags": out})
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	jwtSecret = []byte(env("JWT_SECRET", "dev-secret"))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/users", public(register))
	mux.HandleFunc("POST /api/users/login", public(login))
	mux.HandleFunc("GET /api/user", private(getUser))
	mux.HandleFunc("PUT /api/user", private(updateUser))
	mux.HandleFunc("GET /api/profiles/{username}", public(getProfile))
	mux.HandleFunc("POST /api/profiles/{username}/follow", private(setFollow(true)))
	mux.HandleFunc("DELETE /api/profiles/{username}/follow", private(setFollow(false)))
	mux.HandleFunc("GET /api/articles", public(listArticles))
	mux.HandleFunc("GET /api/articles/feed", private(feed))
	mux.HandleFunc("POST /api/articles", private(createArticle))
	mux.HandleFunc("GET /api/articles/{slug}", public(getArticle))
	mux.HandleFunc("PUT /api/articles/{slug}", private(updateArticle))
	mux.HandleFunc("DELETE /api/articles/{slug}", private(deleteArticle))
	mux.HandleFunc("POST /api/articles/{slug}/favorite", private(setFavorite(true)))
	mux.HandleFunc("DELETE /api/articles/{slug}/favorite", private(setFavorite(false)))
	mux.HandleFunc("POST /api/articles/{slug}/comments", private(addComment))
	mux.HandleFunc("GET /api/articles/{slug}/comments", public(listComments))
	mux.HandleFunc("DELETE /api/articles/{slug}/comments/{id}", private(deleteComment))
	mux.HandleFunc("GET /api/tags", public(tags))
	mux.HandleFunc("GET /api/tags/popular", public(popularTags))
	addr := ":" + env("PORT", "8213")
	log.Fatal(http.ListenAndServe(addr, mux))
}

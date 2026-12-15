package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/mail"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type User struct {
	ID        int
	Username  string
	Email     string
	Hash      string
	Salt      string
	Bio       *string
	Image     *string
	Following map[int]bool
}

type Article struct {
	Slug        string
	Title       string
	Description string
	Body        string
	Tags        []string
	AuthorID    int
	Favorites   map[int]bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Comment struct {
	ID        int
	ArticleSl string
	Body      string
	AuthorID  int
	CreatedAt time.Time
	UpdatedAt time.Time
}

type Store struct {
	mu       sync.Mutex
	users    map[int]*User
	nextUser int
	articles []*Article
	comments []*Comment
	nextCmt  int
	slugSeq  int
}

type apiError struct {
	status int
	errs   map[string][]string
}

func (e *apiError) Error() string { return fmt.Sprint(e.errs) }

func fail(status int, field, msg string) *apiError {
	return &apiError{status, map[string][]string{field: {msg}}}
}

var (
	store  = &Store{users: map[int]*User{}, nextUser: 1, nextCmt: 1}
	secret []byte
)

func main() {
	secret = []byte(env("JWT_SECRET", "dev-secret"))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/users/login", handle(login))
	mux.HandleFunc("POST /api/users", handle(register))
	mux.HandleFunc("GET /api/user", handle(currentUser))
	mux.HandleFunc("PUT /api/user", handle(updateUser))
	mux.HandleFunc("GET /api/profiles/{username}", handle(getProfile))
	mux.HandleFunc("POST /api/profiles/{username}/follow", handle(follow(true)))
	mux.HandleFunc("DELETE /api/profiles/{username}/follow", handle(follow(false)))
	mux.HandleFunc("GET /api/articles/feed", handle(feed))
	mux.HandleFunc("GET /api/articles", handle(listArticles))
	mux.HandleFunc("POST /api/articles", handle(createArticle))
	mux.HandleFunc("GET /api/articles/{slug}", handle(getArticle))
	mux.HandleFunc("PUT /api/articles/{slug}", handle(updateArticle))
	mux.HandleFunc("DELETE /api/articles/{slug}", handle(deleteArticle))
	mux.HandleFunc("POST /api/articles/{slug}/favorite", handle(favorite(true)))
	mux.HandleFunc("DELETE /api/articles/{slug}/favorite", handle(favorite(false)))
	mux.HandleFunc("GET /api/articles/{slug}/comments", handle(listComments))
	mux.HandleFunc("POST /api/articles/{slug}/comments", handle(addComment))
	mux.HandleFunc("DELETE /api/articles/{slug}/comments/{id}", handle(deleteComment))
	mux.HandleFunc("GET /api/tags", handle(tags))
	mux.HandleFunc("GET /api/tags/popular", handle(popularTags))
	addr := ":" + env("PORT", "8212")
	log.Println("listening on", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

type ctx struct {
	r    *http.Request
	user *User
}

type handler func(c *ctx) (int, any, *apiError)

func handle(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		store.mu.Lock()
		defer store.mu.Unlock()
		c := &ctx{r: r}
		c.user = authUser(r)
		status, body, err := h(c)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			status, body = err.status, map[string]any{"errors": err.errs}
		}
		w.WriteHeader(status)
		if body != nil {
			json.NewEncoder(w).Encode(body)
		}
	}
}

func (c *ctx) requireUser() *apiError {
	if c.user == nil {
		return fail(401, "token", "is missing")
	}
	return nil
}

func decode(r *http.Request, key string) (map[string]json.RawMessage, *apiError) {
	var outer map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&outer); err != nil {
		return nil, fail(422, "body", "is invalid")
	}
	var inner map[string]json.RawMessage
	if raw, ok := outer[key]; ok {
		json.Unmarshal(raw, &inner)
	}
	if inner == nil {
		return nil, fail(422, key, "can't be blank")
	}
	return inner, nil
}

// field returns (value, present, isString)
func field(m map[string]json.RawMessage, k string) (val string, present bool, isStr bool) {
	raw, ok := m[k]
	if !ok {
		return "", false, false
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, true, true
	}
	return "", true, false
}

// ---- auth ----

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func sign(userID int) string {
	h := b64([]byte(`{"alg":"HS256","typ":"JWT"}`))
	p, _ := json.Marshal(map[string]any{"id": userID, "exp": time.Now().Add(72 * time.Hour).Unix()})
	msg := h + "." + b64(p)
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(msg))
	return msg + "." + b64(m.Sum(nil))
}

func authUser(r *http.Request) *User {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Token ")
	if !ok {
		tok, ok = strings.CutPrefix(h, "Bearer ")
		if !ok {
			return nil
		}
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil
	}
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(parts[0] + "." + parts[1]))
	if subtle.ConstantTimeCompare([]byte(b64(m.Sum(nil))), []byte(parts[2])) != 1 {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil
	}
	var claims struct {
		ID  int   `json:"id"`
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(raw, &claims) != nil || claims.Exp < time.Now().Unix() {
		return nil
	}
	return store.users[claims.ID]
}

func hashPassword(pw, salt string) string {
	m := hmac.New(sha256.New, []byte(salt))
	m.Write([]byte(pw))
	return hex.EncodeToString(m.Sum(nil))
}

func newSalt() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func validEmail(e string) bool {
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e {
		return false
	}
	at := strings.LastIndex(e, "@")
	return strings.Contains(e[at+1:], ".") || false
}

func userJSON(u *User) map[string]any {
	return map[string]any{"user": map[string]any{
		"username": u.Username, "email": u.Email, "bio": u.Bio, "image": u.Image, "token": sign(u.ID),
	}}
}

func (s *Store) findUser(f func(*User) bool) *User {
	for _, u := range s.users {
		if f(u) {
			return u
		}
	}
	return nil
}

func nonEmpty(p *string) *string {
	if p == nil || *p == "" {
		return nil
	}
	return p
}

func register(c *ctx) (int, any, *apiError) {
	m, err := decode(c.r, "user")
	if err != nil {
		return 0, nil, err
	}
	username, _, _ := field(m, "username")
	email, _, _ := field(m, "email")
	password, _, _ := field(m, "password")
	errs := map[string][]string{}
	if username == "" {
		errs["username"] = []string{"can't be blank"}
	}
	if email == "" {
		errs["email"] = []string{"can't be blank"}
	} else if !validEmail(email) {
		errs["email"] = []string{"is invalid"}
	}
	if password == "" {
		errs["password"] = []string{"can't be blank"}
	} else if len(password) < 8 {
		errs["password"] = []string{"is too short (minimum is 8 characters)"}
	}
	if len(errs) > 0 {
		return 0, nil, &apiError{422, errs}
	}
	if store.findUser(func(u *User) bool { return u.Username == username }) != nil {
		return 0, nil, fail(409, "username", "has already been taken")
	}
	if store.findUser(func(u *User) bool { return strings.EqualFold(u.Email, email) }) != nil {
		return 0, nil, fail(409, "email", "has already been taken")
	}
	salt := newSalt()
	u := &User{ID: store.nextUser, Username: username, Email: email, Salt: salt,
		Hash: hashPassword(password, salt), Following: map[int]bool{}}
	store.nextUser++
	store.users[u.ID] = u
	return 201, userJSON(u), nil
}

func login(c *ctx) (int, any, *apiError) {
	m, err := decode(c.r, "user")
	if err != nil {
		return 0, nil, err
	}
	email, _, _ := field(m, "email")
	password, _, _ := field(m, "password")
	errs := map[string][]string{}
	if email == "" {
		errs["email"] = []string{"can't be blank"}
	} else if !validEmail(email) {
		errs["email"] = []string{"is invalid"}
	}
	if password == "" {
		errs["password"] = []string{"can't be blank"}
	}
	if len(errs) > 0 {
		return 0, nil, &apiError{422, errs}
	}
	u := store.findUser(func(u *User) bool { return strings.EqualFold(u.Email, email) })
	if u == nil || subtle.ConstantTimeCompare([]byte(u.Hash), []byte(hashPassword(password, u.Salt))) != 1 {
		return 0, nil, fail(401, "credentials", "invalid")
	}
	return 200, userJSON(u), nil
}

func currentUser(c *ctx) (int, any, *apiError) {
	if err := c.requireUser(); err != nil {
		return 0, nil, err
	}
	return 200, userJSON(c.user), nil
}

func updateUser(c *ctx) (int, any, *apiError) {
	if err := c.requireUser(); err != nil {
		return 0, nil, err
	}
	m, err := decode(c.r, "user")
	if err != nil {
		return 0, nil, err
	}
	u := c.user
	errs := map[string][]string{}
	var newName, newEmail, newPass *string
	if v, ok, isStr := field(m, "username"); ok {
		if !isStr || v == "" {
			errs["username"] = []string{"can't be blank"}
		} else {
			newName = &v
		}
	}
	if v, ok, isStr := field(m, "email"); ok {
		if !isStr || v == "" {
			errs["email"] = []string{"can't be blank"}
		} else if !validEmail(v) {
			errs["email"] = []string{"is invalid"}
		} else {
			newEmail = &v
		}
	}
	if v, ok, isStr := field(m, "password"); ok {
		if !isStr || v == "" {
			errs["password"] = []string{"can't be blank"}
		} else if len(v) < 8 {
			errs["password"] = []string{"is too short (minimum is 8 characters)"}
		} else {
			newPass = &v
		}
	}
	if len(errs) > 0 {
		return 0, nil, &apiError{422, errs}
	}
	if newName != nil && *newName != u.Username {
		if store.findUser(func(o *User) bool { return o.Username == *newName }) != nil {
			return 0, nil, fail(409, "username", "has already been taken")
		}
	}
	if newEmail != nil && !strings.EqualFold(*newEmail, u.Email) {
		if store.findUser(func(o *User) bool { return strings.EqualFold(o.Email, *newEmail) }) != nil {
			return 0, nil, fail(409, "email", "has already been taken")
		}
	}
	if newName != nil {
		u.Username = *newName
	}
	if newEmail != nil {
		u.Email = *newEmail
	}
	if newPass != nil {
		u.Hash = hashPassword(*newPass, u.Salt)
	}
	if v, ok, isStr := field(m, "bio"); ok {
		if isStr {
			u.Bio = nonEmpty(&v)
		} else {
			u.Bio = nil
		}
	}
	if v, ok, isStr := field(m, "image"); ok {
		if isStr {
			u.Image = nonEmpty(&v)
		} else {
			u.Image = nil
		}
	}
	return 200, userJSON(u), nil
}

// ---- profiles ----

func profileJSON(u *User, viewer *User) map[string]any {
	return map[string]any{"username": u.Username, "bio": u.Bio, "image": u.Image,
		"following": viewer != nil && viewer.Following[u.ID]}
}

func getProfile(c *ctx) (int, any, *apiError) {
	name := c.r.PathValue("username")
	u := store.findUser(func(u *User) bool { return u.Username == name })
	if u == nil {
		return 0, nil, fail(404, "profile", "not found")
	}
	return 200, map[string]any{"profile": profileJSON(u, c.user)}, nil
}

func follow(on bool) handler {
	return func(c *ctx) (int, any, *apiError) {
		if err := c.requireUser(); err != nil {
			return 0, nil, err
		}
		name := c.r.PathValue("username")
		u := store.findUser(func(u *User) bool { return u.Username == name })
		if u == nil {
			return 0, nil, fail(404, "profile", "not found")
		}
		if on {
			c.user.Following[u.ID] = true
		} else {
			delete(c.user.Following, u.ID)
		}
		return 200, map[string]any{"profile": profileJSON(u, c.user)}, nil
	}
}

// ---- articles ----

func articleJSON(a *Article, viewer *User, withBody bool) map[string]any {
	tags := a.Tags
	if tags == nil {
		tags = []string{}
	}
	m := map[string]any{
		"slug": a.Slug, "title": a.Title, "description": a.Description, "tagList": tags,
		"createdAt": a.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
		"updatedAt": a.UpdatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
		"favorited": viewer != nil && a.Favorites[viewer.ID], "favoritesCount": len(a.Favorites),
		"author": profileJSON(store.users[a.AuthorID], viewer),
	}
	if withBody {
		m["body"] = a.Body
	}
	return m
}

func (s *Store) findArticle(slug string) *Article {
	for _, a := range s.articles {
		if a.Slug == slug {
			return a
		}
	}
	return nil
}

func makeSlug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	base := strings.Trim(b.String(), "-")
	if base == "" {
		base = "article"
	}
	store.slugSeq++
	rnd := make([]byte, 3)
	rand.Read(rnd)
	return base + "-" + hex.EncodeToString(rnd) + strconv.Itoa(store.slugSeq)
}

func parseTags(raw json.RawMessage) ([]string, bool) {
	var tags []string
	if raw == nil || json.Unmarshal(raw, &tags) != nil || tags == nil {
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

func createArticle(c *ctx) (int, any, *apiError) {
	if err := c.requireUser(); err != nil {
		return 0, nil, err
	}
	m, err := decode(c.r, "article")
	if err != nil {
		return 0, nil, err
	}
	title, _, _ := field(m, "title")
	desc, _, _ := field(m, "description")
	body, _, _ := field(m, "body")
	errs := map[string][]string{}
	for k, v := range map[string]string{"title": title, "description": desc, "body": body} {
		if v == "" {
			errs[k] = []string{"can't be blank"}
		}
	}
	if utf8.RuneCountInString(title) > 120 {
		errs["title"] = []string{"is too long"}
	}
	if utf8.RuneCountInString(body) > 10000 {
		errs["body"] = []string{"is too long"}
	}
	if len(errs) > 0 {
		return 0, nil, &apiError{422, errs}
	}
	tags := []string{}
	if raw, ok := m["tagList"]; ok {
		t, valid := parseTags(raw)
		if !valid {
			return 0, nil, fail(422, "tagList", "is invalid")
		}
		tags = t
	}
	now := time.Now()
	a := &Article{Slug: makeSlug(title), Title: title, Description: desc, Body: body, Tags: tags,
		AuthorID: c.user.ID, Favorites: map[int]bool{}, CreatedAt: now, UpdatedAt: now}
	store.articles = append(store.articles, a)
	return 201, map[string]any{"article": articleJSON(a, c.user, true)}, nil
}

func getArticle(c *ctx) (int, any, *apiError) {
	a := store.findArticle(c.r.PathValue("slug"))
	if a == nil {
		return 0, nil, fail(404, "article", "not found")
	}
	return 200, map[string]any{"article": articleJSON(a, c.user, true)}, nil
}

func updateArticle(c *ctx) (int, any, *apiError) {
	if err := c.requireUser(); err != nil {
		return 0, nil, err
	}
	a := store.findArticle(c.r.PathValue("slug"))
	if a == nil {
		return 0, nil, fail(404, "article", "not found")
	}
	if a.AuthorID != c.user.ID {
		return 0, nil, fail(403, "article", "forbidden")
	}
	m, err := decode(c.r, "article")
	if err != nil {
		return 0, nil, err
	}
	errs := map[string][]string{}
	set := map[string]*string{"title": &a.Title, "description": &a.Description, "body": &a.Body}
	vals := map[string]string{}
	for k := range set {
		if v, ok, isStr := field(m, k); ok {
			if !isStr || v == "" {
				errs[k] = []string{"can't be blank"}
			} else if k == "title" && utf8.RuneCountInString(v) > 120 {
				errs[k] = []string{"is too long"}
			} else if k == "body" && utf8.RuneCountInString(v) > 10000 {
				errs[k] = []string{"is too long"}
			} else {
				vals[k] = v
			}
		}
	}
	var tags []string
	hasTags := false
	if raw, ok := m["tagList"]; ok {
		t, valid := parseTags(raw)
		if !valid {
			errs["tagList"] = []string{"is invalid"}
		}
		tags, hasTags = t, valid
	}
	if len(errs) > 0 {
		return 0, nil, &apiError{422, errs}
	}
	for k, v := range vals {
		*set[k] = v
	}
	if hasTags {
		a.Tags = tags
	}
	a.UpdatedAt = time.Now()
	if !a.UpdatedAt.After(a.CreatedAt.Add(time.Millisecond - 1)) {
		a.UpdatedAt = a.CreatedAt.Add(time.Millisecond)
	}
	return 200, map[string]any{"article": articleJSON(a, c.user, true)}, nil
}

func deleteArticle(c *ctx) (int, any, *apiError) {
	if err := c.requireUser(); err != nil {
		return 0, nil, err
	}
	a := store.findArticle(c.r.PathValue("slug"))
	if a == nil {
		return 0, nil, fail(404, "article", "not found")
	}
	if a.AuthorID != c.user.ID {
		return 0, nil, fail(403, "article", "forbidden")
	}
	for i, x := range store.articles {
		if x == a {
			store.articles = append(store.articles[:i], store.articles[i+1:]...)
			break
		}
	}
	kept := store.comments[:0]
	for _, cm := range store.comments {
		if cm.ArticleSl != a.Slug {
			kept = append(kept, cm)
		}
	}
	store.comments = kept
	return 204, nil, nil
}

func queryInt(r *http.Request, k string, def int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil && n >= 0 {
		return n
	}
	return def
}

func paginate(c *ctx, filter func(*Article) bool) (int, any, *apiError) {
	limit, offset := queryInt(c.r, "limit", 20), queryInt(c.r, "offset", 0)
	if limit < 1 {
		limit = 20
	} else if limit > 50 {
		limit = 50
	}
	var matched []*Article
	for i := len(store.articles) - 1; i >= 0; i-- {
		if a := store.articles[i]; filter(a) {
			matched = append(matched, a)
		}
	}
	sort.SliceStable(matched, func(i, j int) bool { return matched[i].CreatedAt.After(matched[j].CreatedAt) })
	out := []map[string]any{}
	for i := offset; i < len(matched) && i < offset+limit; i++ {
		out = append(out, articleJSON(matched[i], c.user, false))
	}
	return 200, map[string]any{"articles": out, "articlesCount": len(matched)}, nil
}

func listArticles(c *ctx) (int, any, *apiError) {
	q := c.r.URL.Query()
	tag, author, fav := q.Get("tag"), q.Get("author"), q.Get("favorited")
	var favUser *User
	if fav != "" {
		favUser = store.findUser(func(u *User) bool { return u.Username == fav })
	}
	return paginate(c, func(a *Article) bool {
		if tag != "" {
			found := false
			for _, t := range a.Tags {
				found = found || t == tag
			}
			if !found {
				return false
			}
		}
		if author != "" && store.users[a.AuthorID].Username != author {
			return false
		}
		if fav != "" && (favUser == nil || !a.Favorites[favUser.ID]) {
			return false
		}
		return true
	})
}

func feed(c *ctx) (int, any, *apiError) {
	if err := c.requireUser(); err != nil {
		return 0, nil, err
	}
	return paginate(c, func(a *Article) bool { return c.user.Following[a.AuthorID] })
}

func favorite(on bool) handler {
	return func(c *ctx) (int, any, *apiError) {
		if err := c.requireUser(); err != nil {
			return 0, nil, err
		}
		a := store.findArticle(c.r.PathValue("slug"))
		if a == nil {
			return 0, nil, fail(404, "article", "not found")
		}
		if on {
			a.Favorites[c.user.ID] = true
		} else {
			delete(a.Favorites, c.user.ID)
		}
		return 200, map[string]any{"article": articleJSON(a, c.user, true)}, nil
	}
}

func tags(c *ctx) (int, any, *apiError) {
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
	return 200, map[string]any{"tags": out}, nil
}

func popularTags(c *ctx) (int, any, *apiError) {
	counts := map[string]int{}
	for _, a := range store.articles {
		for _, t := range a.Tags {
			counts[t]++
		}
	}
	names := []string{}
	for t := range counts {
		names = append(names, t)
	}
	sort.Slice(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	if n := queryInt(c.r, "n", 10); n < len(names) {
		names = names[:n]
	}
	out := []map[string]any{}
	for _, t := range names {
		out = append(out, map[string]any{"tag": t, "count": counts[t]})
	}
	return 200, map[string]any{"tags": out}, nil
}

// ---- comments ----

func commentJSON(cm *Comment, viewer *User) map[string]any {
	return map[string]any{"id": cm.ID, "body": cm.Body,
		"createdAt": cm.CreatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
		"updatedAt": cm.UpdatedAt.UTC().Format("2006-01-02T15:04:05.000Z"),
		"author":    profileJSON(store.users[cm.AuthorID], viewer)}
}

func listComments(c *ctx) (int, any, *apiError) {
	a := store.findArticle(c.r.PathValue("slug"))
	if a == nil {
		return 0, nil, fail(404, "article", "not found")
	}
	out := []map[string]any{}
	for i := len(store.comments) - 1; i >= 0; i-- {
		if cm := store.comments[i]; cm.ArticleSl == a.Slug {
			out = append(out, commentJSON(cm, c.user))
		}
	}
	return 200, map[string]any{"comments": out}, nil
}

func addComment(c *ctx) (int, any, *apiError) {
	if err := c.requireUser(); err != nil {
		return 0, nil, err
	}
	a := store.findArticle(c.r.PathValue("slug"))
	if a == nil {
		return 0, nil, fail(404, "article", "not found")
	}
	m, err := decode(c.r, "comment")
	if err != nil {
		return 0, nil, err
	}
	body, _, _ := field(m, "body")
	if body == "" {
		return 0, nil, fail(422, "body", "can't be blank")
	}
	now := time.Now()
	cm := &Comment{ID: store.nextCmt, ArticleSl: a.Slug, Body: body, AuthorID: c.user.ID, CreatedAt: now, UpdatedAt: now}
	store.nextCmt++
	store.comments = append(store.comments, cm)
	return 201, map[string]any{"comment": commentJSON(cm, c.user)}, nil
}

func deleteComment(c *ctx) (int, any, *apiError) {
	if err := c.requireUser(); err != nil {
		return 0, nil, err
	}
	a := store.findArticle(c.r.PathValue("slug"))
	if a == nil {
		return 0, nil, fail(404, "article", "not found")
	}
	id, _ := strconv.Atoi(c.r.PathValue("id"))
	for i, cm := range store.comments {
		if cm.ID == id && cm.ArticleSl == a.Slug {
			if cm.AuthorID != c.user.ID {
				return 0, nil, fail(403, "comment", "forbidden")
			}
			store.comments = append(store.comments[:i], store.comments[i+1:]...)
			return 204, nil, nil
		}
	}
	return 0, nil, fail(404, "comment", "not found")
}

package main

import (
	"encoding/json"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type user struct {
	ID        int
	Username  string
	Email     string
	Hash      string
	Bio       *string
	Image     *string
	Following map[int]bool
}

type article struct {
	ID        int
	Slug      string
	Title     string
	Desc      string
	Body      string
	Tags      []string
	AuthorID  int
	Created   time.Time
	Updated   time.Time
	Favorites map[int]bool
}

type comment struct {
	ID        int
	ArticleID int
	AuthorID  int
	Body      string
	Created   time.Time
	Updated   time.Time
}

type server struct {
	mu                                 sync.RWMutex
	secret                             string
	users                              map[int]*user
	articles                           []*article
	comments                           []*comment
	nextUser, nextArticle, nextComment int
}

func newServer(secret string) *server {
	return &server{secret: secret, users: map[int]*user{}, nextUser: 1, nextArticle: 1, nextComment: 1}
}

type errs map[string][]string

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, field, msg string) {
	writeJSON(w, status, map[string]errs{"errors": {field: {msg}}})
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/users", s.register)
	mux.HandleFunc("POST /api/users/login", s.login)
	mux.HandleFunc("GET /api/user", s.auth(s.currentUser))
	mux.HandleFunc("PUT /api/user", s.auth(s.updateUser))
	mux.HandleFunc("GET /api/profiles/{username}", s.optAuth(s.getProfile))
	mux.HandleFunc("POST /api/profiles/{username}/follow", s.auth(s.follow(true)))
	mux.HandleFunc("DELETE /api/profiles/{username}/follow", s.auth(s.follow(false)))
	mux.HandleFunc("GET /api/articles", s.optAuth(s.listArticles))
	mux.HandleFunc("GET /api/articles/feed", s.auth(s.feed))
	mux.HandleFunc("POST /api/articles", s.auth(s.createArticle))
	mux.HandleFunc("GET /api/articles/{slug}", s.optAuth(s.getArticle))
	mux.HandleFunc("PUT /api/articles/{slug}", s.auth(s.updateArticle))
	mux.HandleFunc("DELETE /api/articles/{slug}", s.auth(s.deleteArticle))
	mux.HandleFunc("POST /api/articles/{slug}/favorite", s.auth(s.favorite(true)))
	mux.HandleFunc("DELETE /api/articles/{slug}/favorite", s.auth(s.favorite(false)))
	mux.HandleFunc("GET /api/articles/{slug}/comments", s.optAuth(s.listComments))
	mux.HandleFunc("POST /api/articles/{slug}/comments", s.auth(s.addComment))
	mux.HandleFunc("DELETE /api/articles/{slug}/comments/{id}", s.auth(s.deleteComment))
	mux.HandleFunc("GET /api/tags", s.tags)
	mux.HandleFunc("GET /api/tags/popular", s.popularTags)
	return mux
}

type handler func(w http.ResponseWriter, r *http.Request, me *user)

func (s *server) currentFrom(r *http.Request) (*user, string) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return nil, "is missing"
	}
	token, ok := strings.CutPrefix(h, "Token ")
	if !ok {
		token, ok = strings.CutPrefix(h, "Bearer ")
	}
	if !ok {
		return nil, "is invalid"
	}
	id, err := parseToken(s.secret, strings.TrimSpace(token))
	if err != nil {
		return nil, "is invalid"
	}
	s.mu.RLock()
	u := s.users[id]
	s.mu.RUnlock()
	if u == nil {
		return nil, "is invalid"
	}
	return u, ""
}

func (s *server) auth(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, msg := s.currentFrom(r)
		if u == nil {
			fail(w, http.StatusUnauthorized, "token", msg)
			return
		}
		h(w, r, u)
	}
}

func (s *server) optAuth(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, _ := s.currentFrom(r)
		h(w, r, u)
	}
}

func decode(r *http.Request, key string) (map[string]json.RawMessage, bool) {
	var outer map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&outer); err != nil {
		return nil, false
	}
	var inner map[string]json.RawMessage
	if err := json.Unmarshal(outer[key], &inner); err != nil || inner == nil {
		return nil, false
	}
	return inner, true
}

// field reads a string field: present reports key presence, null reports JSON null, ok reports a string type.
func field(m map[string]json.RawMessage, key string) (val string, present, null, ok bool) {
	raw, present := m[key]
	if !present {
		return "", false, false, true
	}
	if string(raw) == "null" {
		return "", true, true, true
	}
	if err := json.Unmarshal(raw, &val); err != nil {
		return "", true, false, false
	}
	return val, true, false, true
}

func validEmail(e string) bool {
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && strings.Contains(e[strings.LastIndex(e, "@"):], ".")
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s *server) userJSON(u *user) map[string]any {
	return map[string]any{"user": map[string]any{
		"email": u.Email, "username": u.Username, "bio": u.Bio, "image": u.Image,
		"token": signToken(s.secret, u.ID),
	}}
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	m, ok := decode(r, "user")
	if !ok {
		fail(w, 422, "body", "is invalid")
		return
	}
	username, _, _, _ := field(m, "username")
	email, _, _, _ := field(m, "email")
	password, _, _, _ := field(m, "password")
	for _, c := range []struct{ name, v string }{{"username", username}, {"email", email}, {"password", password}} {
		if strings.TrimSpace(c.v) == "" {
			fail(w, 422, c.name, "can't be blank")
			return
		}
	}
	if !validEmail(email) {
		fail(w, 422, "email", "is invalid")
		return
	}
	if len(password) < 8 {
		fail(w, 422, "password", "is too short (minimum is 8 characters)")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, msg := s.conflict(username, email, 0); f != "" {
		fail(w, 409, f, msg)
		return
	}
	u := &user{ID: s.nextUser, Username: username, Email: email, Hash: hashPassword(password), Following: map[int]bool{}}
	s.nextUser++
	s.users[u.ID] = u
	writeJSON(w, 201, s.userJSON(u))
}

func (s *server) conflict(username, email string, self int) (string, string) {
	for _, u := range s.users {
		if u.ID == self {
			continue
		}
		if u.Username == username {
			return "username", "has already been taken"
		}
		if strings.EqualFold(u.Email, email) {
			return "email", "has already been taken"
		}
	}
	return "", ""
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	m, ok := decode(r, "user")
	if !ok {
		fail(w, 422, "body", "is invalid")
		return
	}
	email, _, _, _ := field(m, "email")
	password, _, _, _ := field(m, "password")
	if email == "" {
		fail(w, 422, "email", "can't be blank")
		return
	}
	if password == "" {
		fail(w, 422, "password", "can't be blank")
		return
	}
	if !validEmail(email) {
		fail(w, 422, "email", "is invalid")
		return
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, u := range s.users {
		if strings.EqualFold(u.Email, email) && checkPassword(u.Hash, password) {
			writeJSON(w, 200, s.userJSON(u))
			return
		}
	}
	fail(w, 401, "credentials", "invalid")
}

func (s *server) currentUser(w http.ResponseWriter, r *http.Request, me *user) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	writeJSON(w, 200, s.userJSON(me))
}

func (s *server) updateUser(w http.ResponseWriter, r *http.Request, me *user) {
	m, ok := decode(r, "user")
	if !ok {
		fail(w, 422, "body", "is invalid")
		return
	}
	username, uPresent, uNull, uOK := field(m, "username")
	email, ePresent, eNull, eOK := field(m, "email")
	password, pPresent, pNull, pOK := field(m, "password")
	bio, bPresent, _, bOK := field(m, "bio")
	image, iPresent, _, iOK := field(m, "image")
	switch {
	case uPresent && (uNull || !uOK || strings.TrimSpace(username) == ""):
		fail(w, 422, "username", "can't be blank")
		return
	case ePresent && (eNull || !eOK || email == ""):
		fail(w, 422, "email", "can't be blank")
		return
	case ePresent && !validEmail(email):
		fail(w, 422, "email", "is invalid")
		return
	case pPresent && (pNull || !pOK || password == ""):
		fail(w, 422, "password", "can't be blank")
		return
	case pPresent && len(password) < 8:
		fail(w, 422, "password", "is too short (minimum is 8 characters)")
		return
	case !bOK:
		fail(w, 422, "bio", "is invalid")
		return
	case !iOK:
		fail(w, 422, "image", "is invalid")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	newName, newEmail := me.Username, me.Email
	if uPresent {
		newName = username
	}
	if ePresent {
		newEmail = email
	}
	if f, msg := s.conflict(newName, newEmail, me.ID); f != "" {
		fail(w, 409, f, msg)
		return
	}
	me.Username, me.Email = newName, newEmail
	if pPresent {
		me.Hash = hashPassword(password)
	}
	if bPresent {
		me.Bio = nilIfEmpty(bio)
	}
	if iPresent {
		me.Image = nilIfEmpty(image)
	}
	writeJSON(w, 200, s.userJSON(me))
}

func (s *server) profileJSON(u, viewer *user) map[string]any {
	following := viewer != nil && viewer.Following[u.ID]
	return map[string]any{"username": u.Username, "bio": u.Bio, "image": u.Image, "following": following}
}

func (s *server) userByName(name string) *user {
	for _, u := range s.users {
		if u.Username == name {
			return u
		}
	}
	return nil
}

func (s *server) getProfile(w http.ResponseWriter, r *http.Request, me *user) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	u := s.userByName(r.PathValue("username"))
	if u == nil {
		fail(w, 404, "profile", "not found")
		return
	}
	writeJSON(w, 200, map[string]any{"profile": s.profileJSON(u, me)})
}

func (s *server) follow(on bool) handler {
	return func(w http.ResponseWriter, r *http.Request, me *user) {
		s.mu.Lock()
		defer s.mu.Unlock()
		u := s.userByName(r.PathValue("username"))
		if u == nil {
			fail(w, 404, "profile", "not found")
			return
		}
		if on {
			me.Following[u.ID] = true
		} else {
			delete(me.Following, u.ID)
		}
		writeJSON(w, 200, map[string]any{"profile": s.profileJSON(u, me)})
	}
}

func (s *server) tags(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]bool{}
	tags := []string{}
	for _, a := range s.articles {
		for _, t := range a.Tags {
			if !seen[t] {
				seen[t] = true
				tags = append(tags, t)
			}
		}
	}
	writeJSON(w, 200, map[string]any{"tags": tags})
}

func (s *server) popularTags(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	counts := map[string]int{}
	for _, a := range s.articles {
		for _, t := range a.Tags {
			counts[t]++
		}
	}
	type tagCount struct {
		Tag   string `json:"tag"`
		Count int    `json:"count"`
	}
	list := []tagCount{}
	for t, c := range counts {
		list = append(list, tagCount{t, c})
	}
	slices.SortFunc(list, func(a, b tagCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Tag, b.Tag)
	})
	list = list[:min(queryInt(r, "n", 10), len(list))]
	writeJSON(w, 200, map[string]any{"tags": list})
}

func queryInt(r *http.Request, key string, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || n < 0 {
		return def
	}
	return n
}

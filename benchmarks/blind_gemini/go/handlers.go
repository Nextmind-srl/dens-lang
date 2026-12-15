package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Server struct {
	store     *Store
	jwtSecret []byte
}

// Response DTOs

type userDTO struct {
	Email    string  `json:"email"`
	Token    string  `json:"token"`
	Username string  `json:"username"`
	Bio      *string `json:"bio"`
	Image    *string `json:"image"`
}

type profileDTO struct {
	Username  string  `json:"username"`
	Bio       *string `json:"bio"`
	Image     *string `json:"image"`
	Following bool    `json:"following"`
}

type articleDTO struct {
	Slug           string     `json:"slug"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	Body           string     `json:"body"`
	TagList        []string   `json:"tagList"`
	CreatedAt      string     `json:"createdAt"`
	UpdatedAt      string     `json:"updatedAt"`
	Favorited      bool       `json:"favorited"`
	FavoritesCount int        `json:"favoritesCount"`
	Author         profileDTO `json:"author"`
}

type articleListItemDTO struct {
	Slug           string     `json:"slug"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	TagList        []string   `json:"tagList"`
	CreatedAt      string     `json:"createdAt"`
	UpdatedAt      string     `json:"updatedAt"`
	Favorited      bool       `json:"favorited"`
	FavoritesCount int        `json:"favoritesCount"`
	Author         profileDTO `json:"author"`
}

type commentDTO struct {
	ID        int64      `json:"id"`
	CreatedAt string     `json:"createdAt"`
	UpdatedAt string     `json:"updatedAt"`
	Body      string     `json:"body"`
	Author    profileDTO `json:"author"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, field, msg string) {
	writeJSON(w, status, map[string]any{
		"errors": map[string][]string{
			field: {msg},
		},
	})
}

func extractBearerToken(r *http.Request) (string, bool) {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if auth == "" {
		return "", false
	}
	parts := strings.SplitN(auth, " ", 2)
	if len(parts) != 2 {
		return "", false
	}
	scheme := strings.ToLower(parts[0])
	if scheme != "token" && scheme != "bearer" {
		return "", false
	}
	tok := strings.TrimSpace(parts[1])
	if tok == "" {
		return "", false
	}
	return tok, true
}

func (srv *Server) optionalUserID(r *http.Request) int64 {
	tok, ok := extractBearerToken(r)
	if !ok {
		return 0
	}
	uid, err := verifyToken(tok, srv.jwtSecret)
	if err != nil {
		return 0
	}
	srv.store.mu.RLock()
	_, exists := srv.store.users[uid]
	srv.store.mu.RUnlock()
	if !exists {
		return 0
	}
	return uid
}

func (srv *Server) requireUser(w http.ResponseWriter, r *http.Request) (int64, string, bool) {
	tok, ok := extractBearerToken(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "token", "is missing")
		return 0, "", false
	}
	uid, err := verifyToken(tok, srv.jwtSecret)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "token", "is invalid")
		return 0, "", false
	}
	srv.store.mu.RLock()
	_, exists := srv.store.users[uid]
	srv.store.mu.RUnlock()
	if !exists {
		writeError(w, http.StatusUnauthorized, "token", "is invalid")
		return 0, "", false
	}
	return uid, tok, true
}

func (srv *Server) makeProfileLocked(u *User, viewerID int64) profileDTO {
	return profileDTO{
		Username:  u.Username,
		Bio:       u.Bio,
		Image:     u.Image,
		Following: srv.store.isFollowingLocked(viewerID, u.ID),
	}
}

func (srv *Server) makeArticleLocked(a *Article, viewerID int64) articleDTO {
	author := srv.store.users[a.AuthorID]
	_, fav := a.Favorites[viewerID]
	tags := make([]string, len(a.TagList))
	copy(tags, a.TagList)
	return articleDTO{
		Slug:           a.Slug,
		Title:          a.Title,
		Description:    a.Description,
		Body:           a.Body,
		TagList:        tags,
		CreatedAt:      formatTime(a.CreatedAt),
		UpdatedAt:      formatTime(a.UpdatedAt),
		Favorited:      viewerID != 0 && fav,
		FavoritesCount: len(a.Favorites),
		Author:         srv.makeProfileLocked(author, viewerID),
	}
}

func (srv *Server) makeArticleListItemLocked(a *Article, viewerID int64) articleListItemDTO {
	author := srv.store.users[a.AuthorID]
	_, fav := a.Favorites[viewerID]
	tags := make([]string, len(a.TagList))
	copy(tags, a.TagList)
	return articleListItemDTO{
		Slug:           a.Slug,
		Title:          a.Title,
		Description:    a.Description,
		TagList:        tags,
		CreatedAt:      formatTime(a.CreatedAt),
		UpdatedAt:      formatTime(a.UpdatedAt),
		Favorited:      viewerID != 0 && fav,
		FavoritesCount: len(a.Favorites),
		Author:         srv.makeProfileLocked(author, viewerID),
	}
}

func (srv *Server) makeCommentLocked(c *Comment, viewerID int64) commentDTO {
	author := srv.store.users[c.AuthorID]
	return commentDTO{
		ID:        c.ID,
		CreatedAt: formatTime(c.CreatedAt),
		UpdatedAt: formatTime(c.UpdatedAt),
		Body:      c.Body,
		Author:    srv.makeProfileLocked(author, viewerID),
	}
}

// Users & Auth

func (srv *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		User struct {
			Username string `json:"username"`
			Email    string `json:"email"`
			Password string `json:"password"`
		} `json:"user"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "body", "is invalid")
		return
	}

	username := strings.TrimSpace(req.User.Username)
	email := strings.TrimSpace(req.User.Email)
	password := req.User.Password

	if username == "" {
		writeError(w, http.StatusUnprocessableEntity, "username", "can't be blank")
		return
	}
	if email == "" {
		writeError(w, http.StatusUnprocessableEntity, "email", "can't be blank")
		return
	}
	if password == "" {
		writeError(w, http.StatusUnprocessableEntity, "password", "can't be blank")
		return
	}
	if !isValidEmail(email) {
		writeError(w, http.StatusUnprocessableEntity, "email", "is invalid")
		return
	}

	hash, err := hashPassword(password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server", "internal error")
		return
	}

	srv.store.mu.Lock()
	if _, exists := srv.store.userByName[username]; exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusConflict, "username", "has already been taken")
		return
	}
	if _, exists := srv.store.userByEmail[email]; exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusConflict, "email", "has already been taken")
		return
	}

	id := srv.store.nextUserID
	srv.store.nextUserID++
	u := &User{
		ID:           id,
		Username:     username,
		Email:        email,
		PasswordHash: hash,
	}
	srv.store.users[id] = u
	srv.store.userByName[username] = id
	srv.store.userByEmail[email] = id
	srv.store.mu.Unlock()

	tok, err := signToken(id, srv.jwtSecret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server", "internal error")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"user": userDTO{
			Email:    u.Email,
			Token:    tok,
			Username: u.Username,
			Bio:      u.Bio,
			Image:    u.Image,
		},
	})
}

func (srv *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		User struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		} `json:"user"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "body", "is invalid")
		return
	}

	email := strings.TrimSpace(req.User.Email)
	password := req.User.Password

	if email == "" {
		writeError(w, http.StatusUnprocessableEntity, "email", "can't be blank")
		return
	}
	if password == "" {
		writeError(w, http.StatusUnprocessableEntity, "password", "can't be blank")
		return
	}
	if !isValidEmail(email) {
		writeError(w, http.StatusUnprocessableEntity, "email", "is invalid")
		return
	}

	srv.store.mu.RLock()
	uid, exists := srv.store.userByEmail[email]
	var u *User
	if exists {
		u = srv.store.users[uid]
	}
	srv.store.mu.RUnlock()

	if u == nil || !checkPassword(u.PasswordHash, password) {
		writeError(w, http.StatusUnauthorized, "credentials", "invalid")
		return
	}

	tok, err := signToken(u.ID, srv.jwtSecret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server", "internal error")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user": userDTO{
			Email:    u.Email,
			Token:    tok,
			Username: u.Username,
			Bio:      u.Bio,
			Image:    u.Image,
		},
	})
}

func (srv *Server) handleGetCurrentUser(w http.ResponseWriter, r *http.Request) {
	uid, tok, ok := srv.requireUser(w, r)
	if !ok {
		return
	}

	srv.store.mu.RLock()
	u := srv.store.users[uid]
	dto := userDTO{
		Email:    u.Email,
		Token:    tok,
		Username: u.Username,
		Bio:      u.Bio,
		Image:    u.Image,
	}
	srv.store.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{"user": dto})
}

func (srv *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}

	var req struct {
		User map[string]json.RawMessage `json:"user"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.User == nil {
		writeError(w, http.StatusUnprocessableEntity, "body", "is invalid")
		return
	}

	var (
		hasEmail    bool
		newEmail    string
		hasUsername bool
		newUsername string
		hasPassword bool
		newPassHash string
		hasBio      bool
		newBio      *string
		hasImage    bool
		newImage    *string
	)

	if raw, present := req.User["email"]; present {
		hasEmail = true
		if string(raw) == "null" {
			writeError(w, http.StatusUnprocessableEntity, "email", "can't be blank")
			return
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "email", "is invalid")
			return
		}
		s = strings.TrimSpace(s)
		if s == "" {
			writeError(w, http.StatusUnprocessableEntity, "email", "can't be blank")
			return
		}
		if !isValidEmail(s) {
			writeError(w, http.StatusUnprocessableEntity, "email", "is invalid")
			return
		}
		newEmail = s
	}

	if raw, present := req.User["username"]; present {
		hasUsername = true
		if string(raw) == "null" {
			writeError(w, http.StatusUnprocessableEntity, "username", "can't be blank")
			return
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "username", "is invalid")
			return
		}
		s = strings.TrimSpace(s)
		if s == "" {
			writeError(w, http.StatusUnprocessableEntity, "username", "can't be blank")
			return
		}
		newUsername = s
	}

	if raw, present := req.User["password"]; present {
		hasPassword = true
		if string(raw) == "null" {
			writeError(w, http.StatusUnprocessableEntity, "password", "can't be blank")
			return
		}
		var s string
		if err := json.Unmarshal(raw, &s); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "password", "is invalid")
			return
		}
		if s == "" {
			writeError(w, http.StatusUnprocessableEntity, "password", "can't be blank")
			return
		}
		if len(s) < 8 {
			writeError(w, http.StatusUnprocessableEntity, "password", "is too short (minimum is 8 characters)")
			return
		}
		h, err := hashPassword(s)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "server", "internal error")
			return
		}
		newPassHash = h
	}

	if raw, present := req.User["bio"]; present {
		hasBio = true
		if string(raw) != "null" {
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				writeError(w, http.StatusUnprocessableEntity, "bio", "is invalid")
				return
			}
			if s != "" {
				newBio = &s
			}
		}
	}

	if raw, present := req.User["image"]; present {
		hasImage = true
		if string(raw) != "null" {
			var s string
			if err := json.Unmarshal(raw, &s); err != nil {
				writeError(w, http.StatusUnprocessableEntity, "image", "is invalid")
				return
			}
			if s != "" {
				newImage = &s
			}
		}
	}

	srv.store.mu.Lock()
	u := srv.store.users[uid]
	if hasUsername && newUsername != u.Username {
		if otherID, exists := srv.store.userByName[newUsername]; exists && otherID != uid {
			srv.store.mu.Unlock()
			writeError(w, http.StatusConflict, "username", "has already been taken")
			return
		}
	}
	if hasEmail && newEmail != u.Email {
		if otherID, exists := srv.store.userByEmail[newEmail]; exists && otherID != uid {
			srv.store.mu.Unlock()
			writeError(w, http.StatusConflict, "email", "has already been taken")
			return
		}
	}

	if hasUsername && newUsername != u.Username {
		delete(srv.store.userByName, u.Username)
		u.Username = newUsername
		srv.store.userByName[newUsername] = uid
	}
	if hasEmail && newEmail != u.Email {
		delete(srv.store.userByEmail, u.Email)
		u.Email = newEmail
		srv.store.userByEmail[newEmail] = uid
	}
	if hasPassword {
		u.PasswordHash = newPassHash
	}
	if hasBio {
		u.Bio = newBio
	}
	if hasImage {
		u.Image = newImage
	}

	dto := userDTO{
		Email:    u.Email,
		Username: u.Username,
		Bio:      u.Bio,
		Image:    u.Image,
	}
	srv.store.mu.Unlock()

	tok, err := signToken(uid, srv.jwtSecret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server", "internal error")
		return
	}
	dto.Token = tok

	writeJSON(w, http.StatusOK, map[string]any{"user": dto})
}

// Profiles

func (srv *Server) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	viewerID := srv.optionalUserID(r)

	srv.store.mu.RLock()
	targetID, exists := srv.store.userByName[username]
	if !exists {
		srv.store.mu.RUnlock()
		writeError(w, http.StatusNotFound, "profile", "not found")
		return
	}
	dto := srv.makeProfileLocked(srv.store.users[targetID], viewerID)
	srv.store.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{"profile": dto})
}

func (srv *Server) handleFollowProfile(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}
	username := r.PathValue("username")

	srv.store.mu.Lock()
	targetID, exists := srv.store.userByName[username]
	if !exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusNotFound, "profile", "not found")
		return
	}
	if srv.store.follows[uid] == nil {
		srv.store.follows[uid] = make(map[int64]struct{})
	}
	srv.store.follows[uid][targetID] = struct{}{}
	dto := srv.makeProfileLocked(srv.store.users[targetID], uid)
	srv.store.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"profile": dto})
}

func (srv *Server) handleUnfollowProfile(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}
	username := r.PathValue("username")

	srv.store.mu.Lock()
	targetID, exists := srv.store.userByName[username]
	if !exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusNotFound, "profile", "not found")
		return
	}
	if set := srv.store.follows[uid]; set != nil {
		delete(set, targetID)
	}
	dto := srv.makeProfileLocked(srv.store.users[targetID], uid)
	srv.store.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"profile": dto})
}

// Articles

func parsePagination(r *http.Request) (limit, offset int) {
	limit = 20
	offset = 0
	q := r.URL.Query()
	if l := q.Get("limit"); l != "" {
		if v, err := strconv.Atoi(l); err == nil && v >= 0 {
			limit = v
		}
	}
	if o := q.Get("offset"); o != "" {
		if v, err := strconv.Atoi(o); err == nil && v >= 0 {
			offset = v
		}
	}
	return limit, offset
}

func (srv *Server) handleListArticles(w http.ResponseWriter, r *http.Request) {
	viewerID := srv.optionalUserID(r)
	q := r.URL.Query()
	tagFilter := q.Get("tag")
	authorFilter := q.Get("author")
	favFilter := q.Get("favorited")
	limit, offset := parsePagination(r)

	srv.store.mu.RLock()
	var favUserID int64
	if favFilter != "" {
		var ok bool
		favUserID, ok = srv.store.userByName[favFilter]
		if !ok {
			srv.store.mu.RUnlock()
			writeJSON(w, http.StatusOK, map[string]any{
				"articles":      []articleListItemDTO{},
				"articlesCount": 0,
			})
			return
		}
	}

	matched := make([]*Article, 0)
	// Iterate in reverse creation order (most recent first)
	for i := len(srv.store.articleOrder) - 1; i >= 0; i-- {
		a := srv.store.articleOrder[i]
		if _, exists := srv.store.articles[a.Slug]; !exists {
			continue
		}
		if authorFilter != "" {
			author := srv.store.users[a.AuthorID]
			if author == nil || author.Username != authorFilter {
				continue
			}
		}
		if tagFilter != "" {
			found := false
			for _, t := range a.TagList {
				if t == tagFilter {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if favFilter != "" {
			if _, ok := a.Favorites[favUserID]; !ok {
				continue
			}
		}
		matched = append(matched, a)
	}

	total := len(matched)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}

	items := make([]articleListItemDTO, 0, end-start)
	for _, a := range matched[start:end] {
		items = append(items, srv.makeArticleListItemLocked(a, viewerID))
	}
	srv.store.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"articles":      items,
		"articlesCount": total,
	})
}

func (srv *Server) handleFeedArticles(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}
	limit, offset := parsePagination(r)

	srv.store.mu.RLock()
	following := srv.store.follows[uid]
	matched := make([]*Article, 0)
	if len(following) > 0 {
		for i := len(srv.store.articleOrder) - 1; i >= 0; i-- {
			a := srv.store.articleOrder[i]
			if _, exists := srv.store.articles[a.Slug]; !exists {
				continue
			}
			if _, isFollowed := following[a.AuthorID]; isFollowed {
				matched = append(matched, a)
			}
		}
	}

	total := len(matched)
	start := offset
	if start > total {
		start = total
	}
	end := start + limit
	if end > total {
		end = total
	}

	items := make([]articleListItemDTO, 0, end-start)
	for _, a := range matched[start:end] {
		items = append(items, srv.makeArticleListItemLocked(a, uid))
	}
	srv.store.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"articles":      items,
		"articlesCount": total,
	})
}

func (srv *Server) handleGetArticle(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	viewerID := srv.optionalUserID(r)

	srv.store.mu.RLock()
	a, exists := srv.store.articles[slug]
	if !exists {
		srv.store.mu.RUnlock()
		writeError(w, http.StatusNotFound, "article", "not found")
		return
	}
	dto := srv.makeArticleLocked(a, viewerID)
	srv.store.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{"article": dto})
}

func (srv *Server) handleCreateArticle(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}

	var req struct {
		Article struct {
			Title       string   `json:"title"`
			Description string   `json:"description"`
			Body        string   `json:"body"`
			TagList     []string `json:"tagList"`
		} `json:"article"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "body", "is invalid")
		return
	}

	title := strings.TrimSpace(req.Article.Title)
	desc := strings.TrimSpace(req.Article.Description)
	body := strings.TrimSpace(req.Article.Body)

	if title == "" {
		writeError(w, http.StatusUnprocessableEntity, "title", "can't be blank")
		return
	}
	if desc == "" {
		writeError(w, http.StatusUnprocessableEntity, "description", "can't be blank")
		return
	}
	if body == "" {
		writeError(w, http.StatusUnprocessableEntity, "body", "can't be blank")
		return
	}

	now := time.Now().UTC()

	srv.store.mu.Lock()
	id := srv.store.nextArticleID
	srv.store.nextArticleID++
	slug := srv.store.uniqueSlugLocked(req.Article.Title)
	a := &Article{
		ID:          id,
		Slug:        slug,
		Title:       req.Article.Title,
		Description: req.Article.Description,
		Body:        req.Article.Body,
		TagList:     dedupeTags(req.Article.TagList),
		CreatedAt:   now,
		UpdatedAt:   now,
		AuthorID:    uid,
		Favorites:   make(map[int64]struct{}),
	}
	srv.store.articles[slug] = a
	srv.store.articleOrder = append(srv.store.articleOrder, a)
	dto := srv.makeArticleLocked(a, uid)
	srv.store.mu.Unlock()

	writeJSON(w, http.StatusCreated, map[string]any{"article": dto})
}

func (srv *Server) handleUpdateArticle(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")

	var req struct {
		Article map[string]json.RawMessage `json:"article"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Article == nil {
		writeError(w, http.StatusUnprocessableEntity, "body", "is invalid")
		return
	}

	srv.store.mu.Lock()
	a, exists := srv.store.articles[slug]
	if !exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusNotFound, "article", "not found")
		return
	}
	if a.AuthorID != uid {
		srv.store.mu.Unlock()
		writeError(w, http.StatusForbidden, "article", "forbidden")
		return
	}

	var (
		hasTitle bool
		newTitle string
		hasDesc  bool
		newDesc  string
		hasBody  bool
		newBody  string
		hasTags  bool
		newTags  []string
	)

	if raw, present := req.Article["title"]; present {
		hasTitle = true
		if string(raw) == "null" {
			srv.store.mu.Unlock()
			writeError(w, http.StatusUnprocessableEntity, "title", "can't be blank")
			return
		}
		if err := json.Unmarshal(raw, &newTitle); err != nil || strings.TrimSpace(newTitle) == "" {
			srv.store.mu.Unlock()
			writeError(w, http.StatusUnprocessableEntity, "title", "can't be blank")
			return
		}
	}

	if raw, present := req.Article["description"]; present {
		hasDesc = true
		if string(raw) == "null" {
			srv.store.mu.Unlock()
			writeError(w, http.StatusUnprocessableEntity, "description", "can't be blank")
			return
		}
		if err := json.Unmarshal(raw, &newDesc); err != nil || strings.TrimSpace(newDesc) == "" {
			srv.store.mu.Unlock()
			writeError(w, http.StatusUnprocessableEntity, "description", "can't be blank")
			return
		}
	}

	if raw, present := req.Article["body"]; present {
		hasBody = true
		if string(raw) == "null" {
			srv.store.mu.Unlock()
			writeError(w, http.StatusUnprocessableEntity, "body", "can't be blank")
			return
		}
		if err := json.Unmarshal(raw, &newBody); err != nil || strings.TrimSpace(newBody) == "" {
			srv.store.mu.Unlock()
			writeError(w, http.StatusUnprocessableEntity, "body", "can't be blank")
			return
		}
	}

	if raw, present := req.Article["tagList"]; present {
		hasTags = true
		if string(raw) == "null" {
			srv.store.mu.Unlock()
			writeError(w, http.StatusUnprocessableEntity, "tagList", "can't be null")
			return
		}
		if err := json.Unmarshal(raw, &newTags); err != nil {
			srv.store.mu.Unlock()
			writeError(w, http.StatusUnprocessableEntity, "tagList", "is invalid")
			return
		}
	}

	if hasTitle && newTitle != a.Title {
		delete(srv.store.articles, a.Slug)
		a.Title = newTitle
		a.Slug = srv.store.uniqueSlugLocked(newTitle)
		srv.store.articles[a.Slug] = a
	}
	if hasDesc {
		a.Description = newDesc
	}
	if hasBody {
		a.Body = newBody
	}
	if hasTags {
		a.TagList = dedupeTags(newTags)
	}

	now := time.Now().UTC()
	if !now.After(a.UpdatedAt) {
		now = a.UpdatedAt.Add(time.Millisecond)
	}
	a.UpdatedAt = now

	dto := srv.makeArticleLocked(a, uid)
	srv.store.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"article": dto})
}

func (srv *Server) handleDeleteArticle(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")

	srv.store.mu.Lock()
	a, exists := srv.store.articles[slug]
	if !exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusNotFound, "article", "not found")
		return
	}
	if a.AuthorID != uid {
		srv.store.mu.Unlock()
		writeError(w, http.StatusForbidden, "article", "forbidden")
		return
	}
	delete(srv.store.articles, slug)
	srv.store.mu.Unlock()

	w.WriteHeader(http.StatusNoContent)
}

// Favorites

func (srv *Server) handleFavoriteArticle(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")

	srv.store.mu.Lock()
	a, exists := srv.store.articles[slug]
	if !exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusNotFound, "article", "not found")
		return
	}
	a.Favorites[uid] = struct{}{}
	dto := srv.makeArticleLocked(a, uid)
	srv.store.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"article": dto})
}

func (srv *Server) handleUnfavoriteArticle(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")

	srv.store.mu.Lock()
	a, exists := srv.store.articles[slug]
	if !exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusNotFound, "article", "not found")
		return
	}
	delete(a.Favorites, uid)
	dto := srv.makeArticleLocked(a, uid)
	srv.store.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"article": dto})
}

// Comments

func (srv *Server) handleCreateComment(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")

	var req struct {
		Comment struct {
			Body string `json:"body"`
		} `json:"comment"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "body", "is invalid")
		return
	}

	srv.store.mu.Lock()
	a, exists := srv.store.articles[slug]
	if !exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusNotFound, "article", "not found")
		return
	}
	if strings.TrimSpace(req.Comment.Body) == "" {
		srv.store.mu.Unlock()
		writeError(w, http.StatusUnprocessableEntity, "body", "can't be blank")
		return
	}

	now := time.Now().UTC()
	cid := srv.store.nextCommentID
	srv.store.nextCommentID++
	c := &Comment{
		ID:        cid,
		Body:      req.Comment.Body,
		CreatedAt: now,
		UpdatedAt: now,
		AuthorID:  uid,
	}
	a.Comments = append(a.Comments, c)
	dto := srv.makeCommentLocked(c, uid)
	srv.store.mu.Unlock()

	writeJSON(w, http.StatusCreated, map[string]any{"comment": dto})
}

func (srv *Server) handleListComments(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	viewerID := srv.optionalUserID(r)

	srv.store.mu.RLock()
	a, exists := srv.store.articles[slug]
	if !exists {
		srv.store.mu.RUnlock()
		writeError(w, http.StatusNotFound, "article", "not found")
		return
	}
	list := make([]commentDTO, 0, len(a.Comments))
	for _, c := range a.Comments {
		list = append(list, srv.makeCommentLocked(c, viewerID))
	}
	srv.store.mu.RUnlock()

	writeJSON(w, http.StatusOK, map[string]any{"comments": list})
}

func (srv *Server) handleDeleteComment(w http.ResponseWriter, r *http.Request) {
	uid, _, ok := srv.requireUser(w, r)
	if !ok {
		return
	}
	slug := r.PathValue("slug")
	idStr := r.PathValue("id")
	cid, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "comment", "not found")
		return
	}

	srv.store.mu.Lock()
	a, exists := srv.store.articles[slug]
	if !exists {
		srv.store.mu.Unlock()
		writeError(w, http.StatusNotFound, "article", "not found")
		return
	}
	idx := -1
	for i, c := range a.Comments {
		if c.ID == cid {
			idx = i
			break
		}
	}
	if idx == -1 {
		srv.store.mu.Unlock()
		writeError(w, http.StatusNotFound, "comment", "not found")
		return
	}
	if a.Comments[idx].AuthorID != uid {
		srv.store.mu.Unlock()
		writeError(w, http.StatusForbidden, "comment", "forbidden")
		return
	}
	a.Comments = append(a.Comments[:idx], a.Comments[idx+1:]...)
	srv.store.mu.Unlock()

	w.WriteHeader(http.StatusNoContent)
}

// Tags

func (srv *Server) handleGetTags(w http.ResponseWriter, r *http.Request) {
	srv.store.mu.RLock()
	seen := make(map[string]struct{})
	for _, a := range srv.store.articles {
		for _, t := range a.TagList {
			seen[t] = struct{}{}
		}
	}
	srv.store.mu.RUnlock()

	tags := make([]string, 0, len(seen))
	for t := range seen {
		tags = append(tags, t)
	}
	sort.Strings(tags)

	writeJSON(w, http.StatusOK, map[string]any{"tags": tags})
}

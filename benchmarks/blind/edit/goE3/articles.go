package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

func (s *server) makeSlug(title string) string {
	base := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if base == "" {
		base = "article"
	}
	for {
		suffix := make([]byte, 3)
		rand.Read(suffix)
		slug := base + "-" + hex.EncodeToString(suffix)
		if s.articleBySlug(slug) == nil {
			return slug
		}
	}
}

func (s *server) articleBySlug(slug string) *article {
	for _, a := range s.articles {
		if a.Slug == slug {
			return a
		}
	}
	return nil
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func (s *server) articleJSON(a *article, viewer *user, withBody bool) map[string]any {
	out := map[string]any{
		"slug": a.Slug, "title": a.Title, "description": a.Desc, "tagList": a.Tags,
		"createdAt": stamp(a.Created), "updatedAt": stamp(a.Updated),
		"favorited": viewer != nil && a.Favorites[viewer.ID], "favoritesCount": len(a.Favorites),
		"author": s.profileJSON(s.users[a.AuthorID], viewer),
	}
	if withBody {
		out["body"] = a.Body
	}
	return out
}

func (s *server) page(w http.ResponseWriter, r *http.Request, me *user, match func(*article) bool) {
	limit, offset := queryInt(r, "limit", 20), queryInt(r, "offset", 0)
	if limit < 1 {
		limit = 20
	}
	limit = min(limit, 50)
	var matched []*article
	for i := len(s.articles) - 1; i >= 0; i-- {
		if match(s.articles[i]) {
			matched = append(matched, s.articles[i])
		}
	}
	end := min(offset+limit, len(matched))
	list := []map[string]any{}
	if offset < end {
		for _, a := range matched[offset:end] {
			list = append(list, s.articleJSON(a, me, false))
		}
	}
	writeJSON(w, 200, map[string]any{"articles": list, "articlesCount": len(matched)})
}

func (s *server) listArticles(w http.ResponseWriter, r *http.Request, me *user) {
	q := r.URL.Query()
	s.mu.RLock()
	defer s.mu.RUnlock()
	var favoriter *user
	if name := q.Get("favorited"); name != "" {
		favoriter = s.userByName(name)
	}
	s.page(w, r, me, func(a *article) bool {
		if tag := q.Get("tag"); tag != "" && !slices.Contains(a.Tags, tag) {
			return false
		}
		if name := q.Get("author"); name != "" && s.users[a.AuthorID].Username != name {
			return false
		}
		if q.Get("favorited") != "" && (favoriter == nil || !a.Favorites[favoriter.ID]) {
			return false
		}
		return true
	})
}

func (s *server) feed(w http.ResponseWriter, r *http.Request, me *user) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	s.page(w, r, me, func(a *article) bool { return me.Following[a.AuthorID] })
}

func (s *server) getArticle(w http.ResponseWriter, r *http.Request, me *user) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a := s.articleBySlug(r.PathValue("slug"))
	if a == nil {
		fail(w, 404, "article", "not found")
		return
	}
	writeJSON(w, 200, map[string]any{"article": s.articleJSON(a, me, true)})
}

func parseTags(raw json.RawMessage) ([]string, bool) {
	var tags []string
	if string(raw) == "null" || json.Unmarshal(raw, &tags) != nil || tags == nil {
		return nil, false
	}
	return tags, true
}

func (s *server) createArticle(w http.ResponseWriter, r *http.Request, me *user) {
	m, ok := decode(r, "article")
	if !ok {
		fail(w, 422, "body", "is invalid")
		return
	}
	title, _, _, _ := field(m, "title")
	desc, _, _, _ := field(m, "description")
	body, _, _, _ := field(m, "body")
	for _, c := range []struct{ name, v string }{{"title", title}, {"description", desc}, {"body", body}} {
		if strings.TrimSpace(c.v) == "" {
			fail(w, 422, c.name, "can't be blank")
			return
		}
	}
	if utf8.RuneCountInString(title) > 120 {
		fail(w, 422, "title", "is too long")
		return
	}
	if utf8.RuneCountInString(body) > 10000 {
		fail(w, 422, "body", "is too long")
		return
	}
	tags := []string{}
	if raw, present := m["tagList"]; present {
		if tags, ok = parseTags(raw); !ok {
			fail(w, 422, "tagList", "is invalid")
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	a := &article{ID: s.nextArticle, Slug: s.makeSlug(title), Title: title, Desc: desc, Body: body,
		Tags: dedupe(tags), AuthorID: me.ID, Created: now, Updated: now, Favorites: map[int]bool{}}
	s.nextArticle++
	s.articles = append(s.articles, a)
	writeJSON(w, 201, map[string]any{"article": s.articleJSON(a, me, true)})
}

func dedupe(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func (s *server) updateArticle(w http.ResponseWriter, r *http.Request, me *user) {
	m, ok := decode(r, "article")
	if !ok {
		fail(w, 422, "body", "is invalid")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.articleBySlug(r.PathValue("slug"))
	if a == nil {
		fail(w, 404, "article", "not found")
		return
	}
	if a.AuthorID != me.ID {
		fail(w, 403, "article", "forbidden")
		return
	}
	title, tp, _, _ := field(m, "title")
	desc, dp, _, _ := field(m, "description")
	body, bp, _, _ := field(m, "body")
	for _, c := range []struct {
		name    string
		v       string
		present bool
	}{{"title", title, tp}, {"description", desc, dp}, {"body", body, bp}} {
		if c.present && strings.TrimSpace(c.v) == "" {
			fail(w, 422, c.name, "can't be blank")
			return
		}
	}
	if utf8.RuneCountInString(title) > 120 {
		fail(w, 422, "title", "is too long")
		return
	}
	if utf8.RuneCountInString(body) > 10000 {
		fail(w, 422, "body", "is too long")
		return
	}
	var tags []string
	raw, tagsPresent := m["tagList"]
	if tagsPresent {
		if tags, ok = parseTags(raw); !ok {
			fail(w, 422, "tagList", "is invalid")
			return
		}
	}
	if tp {
		a.Title = title
	}
	if dp {
		a.Desc = desc
	}
	if bp {
		a.Body = body
	}
	if tagsPresent {
		a.Tags = dedupe(tags)
	}
	a.Updated = time.Now()
	writeJSON(w, 200, map[string]any{"article": s.articleJSON(a, me, true)})
}

func (s *server) deleteArticle(w http.ResponseWriter, r *http.Request, me *user) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.articleBySlug(r.PathValue("slug"))
	if a == nil {
		fail(w, 404, "article", "not found")
		return
	}
	if a.AuthorID != me.ID {
		fail(w, 403, "article", "forbidden")
		return
	}
	s.articles = slices.DeleteFunc(s.articles, func(x *article) bool { return x == a })
	s.comments = slices.DeleteFunc(s.comments, func(c *comment) bool { return c.ArticleID == a.ID })
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) favorite(on bool) handler {
	return func(w http.ResponseWriter, r *http.Request, me *user) {
		s.mu.Lock()
		defer s.mu.Unlock()
		a := s.articleBySlug(r.PathValue("slug"))
		if a == nil {
			fail(w, 404, "article", "not found")
			return
		}
		if on {
			a.Favorites[me.ID] = true
		} else {
			delete(a.Favorites, me.ID)
		}
		writeJSON(w, 200, map[string]any{"article": s.articleJSON(a, me, true)})
	}
}

func (s *server) commentJSON(c *comment, viewer *user) map[string]any {
	return map[string]any{"id": c.ID, "body": c.Body, "createdAt": stamp(c.Created), "updatedAt": stamp(c.Updated),
		"author": s.profileJSON(s.users[c.AuthorID], viewer)}
}

func (s *server) listComments(w http.ResponseWriter, r *http.Request, me *user) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	a := s.articleBySlug(r.PathValue("slug"))
	if a == nil {
		fail(w, 404, "article", "not found")
		return
	}
	list := []map[string]any{}
	for _, c := range s.comments {
		if c.ArticleID == a.ID {
			list = append(list, s.commentJSON(c, me))
		}
	}
	writeJSON(w, 200, map[string]any{"comments": list})
}

func (s *server) addComment(w http.ResponseWriter, r *http.Request, me *user) {
	m, ok := decode(r, "comment")
	body, _, _, _ := field(m, "body")
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.articleBySlug(r.PathValue("slug"))
	if a == nil {
		fail(w, 404, "article", "not found")
		return
	}
	if !ok || strings.TrimSpace(body) == "" {
		fail(w, 422, "body", "can't be blank")
		return
	}
	now := time.Now()
	c := &comment{ID: s.nextComment, ArticleID: a.ID, AuthorID: me.ID, Body: body, Created: now, Updated: now}
	s.nextComment++
	s.comments = append(s.comments, c)
	writeJSON(w, 201, map[string]any{"comment": s.commentJSON(c, me)})
}

func (s *server) deleteComment(w http.ResponseWriter, r *http.Request, me *user) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.articleBySlug(r.PathValue("slug"))
	if a == nil {
		fail(w, 404, "article", "not found")
		return
	}
	idx := slices.IndexFunc(s.comments, func(c *comment) bool { return c.ID == id && c.ArticleID == a.ID })
	if idx < 0 {
		fail(w, 404, "comment", "not found")
		return
	}
	if s.comments[idx].AuthorID != me.ID {
		fail(w, 403, "comment", "forbidden")
		return
	}
	s.comments = slices.Delete(s.comments, idx, idx+1)
	w.WriteHeader(http.StatusNoContent)
}

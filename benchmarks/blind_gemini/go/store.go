package main

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

type User struct {
	ID           int64
	Username     string
	Email        string
	PasswordHash string
	Bio          *string
	Image        *string
}

type Article struct {
	ID          int64
	Slug        string
	Title       string
	Description string
	Body        string
	TagList     []string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	AuthorID    int64
	Favorites   map[int64]struct{}
	Comments    []*Comment
}

type Comment struct {
	ID        int64
	Body      string
	CreatedAt time.Time
	UpdatedAt time.Time
	AuthorID  int64
}

type Store struct {
	mu            sync.RWMutex
	nextUserID    int64
	nextArticleID int64
	nextCommentID int64

	users        map[int64]*User
	userByName   map[string]int64
	userByEmail  map[string]int64
	follows      map[int64]map[int64]struct{} // followerID -> set of followeeID
	articles     map[string]*Article          // slug -> article
	articleOrder []*Article                   // creation order (append-only, filtered on delete)
}

func NewStore() *Store {
	return &Store{
		nextUserID:    1,
		nextArticleID: 1,
		nextCommentID: 1,
		users:         make(map[int64]*User),
		userByName:    make(map[string]int64),
		userByEmail:   make(map[string]int64),
		follows:       make(map[int64]map[int64]struct{}),
		articles:      make(map[string]*Article),
	}
}

func (s *Store) isFollowingLocked(followerID, targetID int64) bool {
	if followerID == 0 {
		return false
	}
	set, ok := s.follows[followerID]
	if !ok {
		return false
	}
	_, following := set[targetID]
	return following
}

func slugify(title string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	res := strings.TrimRight(b.String(), "-")
	if res == "" {
		return "article"
	}
	return res
}

func (s *Store) uniqueSlugLocked(title string) string {
	base := slugify(title)
	if _, exists := s.articles[base]; !exists {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		if _, exists := s.articles[candidate]; !exists {
			return candidate
		}
	}
}

func dedupeTags(tags []string) []string {
	if len(tags) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}

func formatTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

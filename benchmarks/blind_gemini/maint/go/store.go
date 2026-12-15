package main

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

type User struct {
	ID        int
	Username  string
	Email     string
	Salt      string
	Hash      string
	Bio       *string
	Image     *string
	Following map[int]bool
}

type Article struct {
	Seq         int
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
	ID          int
	ArticleSlug string
	Body        string
	AuthorID    int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type Store struct {
	mu                                 sync.Mutex
	users                              map[int]*User
	articles                           map[string]*Article
	comments                           map[int]*Comment
	nextUser, nextArticle, nextComment int
}

func NewStore() *Store {
	return &Store{
		users:    map[int]*User{},
		articles: map[string]*Article{},
		comments: map[int]*Comment{},
	}
}

func (s *Store) userByUsername(name string) *User {
	for _, u := range s.users {
		if u.Username == name {
			return u
		}
	}
	return nil
}

func (s *Store) userByEmail(email string) *User {
	for _, u := range s.users {
		if strings.EqualFold(u.Email, email) {
			return u
		}
	}
	return nil
}

var nonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(title string) string {
	s := strings.Trim(nonAlnum.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if s == "" {
		s = "article"
	}
	return s
}

func (s *Store) uniqueSlug(title string) string {
	base := slugify(title)
	slug := base
	for n := 2; s.articles[slug] != nil; n++ {
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	return slug
}

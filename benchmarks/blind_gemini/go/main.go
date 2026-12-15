package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8120"
	}
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		secret = "conduit-default-secret"
	}

	srv := &Server{
		store:     NewStore(),
		jwtSecret: []byte(secret),
	}

	mux := http.NewServeMux()

	// Users & Auth
	mux.HandleFunc("POST /api/users", srv.handleRegister)
	mux.HandleFunc("POST /api/users/login", srv.handleLogin)
	mux.HandleFunc("GET /api/user", srv.handleGetCurrentUser)
	mux.HandleFunc("PUT /api/user", srv.handleUpdateUser)

	// Profiles
	mux.HandleFunc("GET /api/profiles/{username}", srv.handleGetProfile)
	mux.HandleFunc("POST /api/profiles/{username}/follow", srv.handleFollowProfile)
	mux.HandleFunc("DELETE /api/profiles/{username}/follow", srv.handleUnfollowProfile)

	// Articles
	mux.HandleFunc("GET /api/articles", srv.handleListArticles)
	mux.HandleFunc("GET /api/articles/feed", srv.handleFeedArticles)
	mux.HandleFunc("GET /api/articles/{slug}", srv.handleGetArticle)
	mux.HandleFunc("POST /api/articles", srv.handleCreateArticle)
	mux.HandleFunc("PUT /api/articles/{slug}", srv.handleUpdateArticle)
	mux.HandleFunc("DELETE /api/articles/{slug}", srv.handleDeleteArticle)

	// Favorites
	mux.HandleFunc("POST /api/articles/{slug}/favorite", srv.handleFavoriteArticle)
	mux.HandleFunc("DELETE /api/articles/{slug}/favorite", srv.handleUnfavoriteArticle)

	// Comments
	mux.HandleFunc("POST /api/articles/{slug}/comments", srv.handleCreateComment)
	mux.HandleFunc("GET /api/articles/{slug}/comments", srv.handleListComments)
	mux.HandleFunc("DELETE /api/articles/{slug}/comments/{id}", srv.handleDeleteComment)

	// Tags
	mux.HandleFunc("GET /api/tags", srv.handleGetTags)

	log.Printf("Conduit server listening on :%s", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatal(err)
	}
}

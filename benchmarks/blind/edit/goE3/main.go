package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8200"
	}
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		secret = "dev-secret"
	}
	s := newServer(secret)
	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, s.routes()))
}

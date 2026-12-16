package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Server struct {
	db *sql.DB
}

var apiKeys = map[string]string{
	"admin-key-1":    "admin",
	"customer-key-1": "customer",
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "orders.db"
	}

	db, err := openDB(dbPath)
	if err != nil {
		log.Fatalf("database init error: %v", err)
	}
	defer db.Close()

	srv := &Server{db: db}
	addr := ":" + port
	log.Printf("orders server listening on %s (db=%s)", addr, dbPath)
	if err := http.ListenAndServe(addr, srv); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	if path == "/health" {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}

	if !strings.HasPrefix(path, "/api/") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}

	key := r.Header.Get("X-API-Key")
	role, ok := apiKeys[key]
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing or invalid API key")
		return
	}

	trimmed := strings.TrimPrefix(path, "/api/")
	parts := strings.Split(trimmed, "/")

	switch parts[0] {
	case "customers":
		s.routeCustomers(w, r, role, parts[1:])
	case "products":
		s.routeProducts(w, r, role, parts[1:])
	case "orders":
		s.routeOrders(w, r, role, parts[1:])
	case "payments":
		s.routePayments(w, r, role, parts[1:])
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) routeCustomers(w http.ResponseWriter, r *http.Request, role string, rest []string) {
	switch len(rest) {
	case 0:
		switch r.Method {
		case http.MethodPost:
			if role != "admin" {
				writeError(w, http.StatusForbidden, "admin role required")
				return
			}
			s.handleCreateCustomer(w, r)
		case http.MethodGet:
			s.handleListCustomers(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	case 1:
		switch r.Method {
		case http.MethodGet:
			id, ok := parseID(rest[0])
			if !ok {
				writeError(w, http.StatusBadRequest, "invalid customer id")
				return
			}
			s.handleGetCustomer(w, r, id)
		case http.MethodPut:
			if role != "admin" {
				writeError(w, http.StatusForbidden, "admin role required")
				return
			}
			id, ok := parseID(rest[0])
			if !ok {
				writeError(w, http.StatusBadRequest, "invalid customer id")
				return
			}
			s.handleUpdateCustomer(w, r, id)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) routeProducts(w http.ResponseWriter, r *http.Request, role string, rest []string) {
	switch len(rest) {
	case 0:
		switch r.Method {
		case http.MethodPost:
			if role != "admin" {
				writeError(w, http.StatusForbidden, "admin role required")
				return
			}
			s.handleCreateProduct(w, r)
		case http.MethodGet:
			s.handleListProducts(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	case 1:
		switch r.Method {
		case http.MethodGet:
			id, ok := parseID(rest[0])
			if !ok {
				writeError(w, http.StatusBadRequest, "invalid product id")
				return
			}
			s.handleGetProduct(w, r, id)
		case http.MethodPut:
			if role != "admin" {
				writeError(w, http.StatusForbidden, "admin role required")
				return
			}
			id, ok := parseID(rest[0])
			if !ok {
				writeError(w, http.StatusBadRequest, "invalid product id")
				return
			}
			s.handleUpdateProduct(w, r, id)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) routeOrders(w http.ResponseWriter, r *http.Request, role string, rest []string) {
	switch len(rest) {
	case 0:
		switch r.Method {
		case http.MethodPost:
			s.handleCreateOrder(w, r)
		case http.MethodGet:
			s.handleListOrders(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	case 1:
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		id, ok := parseID(rest[0])
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid order id")
			return
		}
		s.handleGetOrder(w, r, id)
	case 2:
		switch rest[1] {
		case "transition":
			if r.Method != http.MethodPost {
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			if role != "admin" {
				writeError(w, http.StatusForbidden, "admin role required")
				return
			}
			id, ok := parseID(rest[0])
			if !ok {
				writeError(w, http.StatusBadRequest, "invalid order id")
				return
			}
			s.handleTransitionOrder(w, r, id)
		case "payments":
			if r.Method != http.MethodPost {
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			id, ok := parseID(rest[0])
			if !ok {
				writeError(w, http.StatusBadRequest, "invalid order id")
				return
			}
			s.handleCreatePayment(w, r, id)
		default:
			writeError(w, http.StatusNotFound, "not found")
		}
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

func (s *Server) routePayments(w http.ResponseWriter, r *http.Request, role string, rest []string) {
	switch len(rest) {
	case 1:
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		id, ok := parseID(rest[0])
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid payment id")
			return
		}
		s.handleGetPayment(w, r, id)
	case 2:
		if rest[1] != "transition" {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if role != "admin" {
			writeError(w, http.StatusForbidden, "admin role required")
			return
		}
		id, ok := parseID(rest[0])
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid payment id")
			return
		}
		s.handleTransitionPayment(w, r, id)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// --- Helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return errors.New("failed to read request body")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return errors.New("request body must be a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(dst); err != nil {
		return errors.New("malformed JSON body")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("unexpected trailing data in JSON body")
	}
	return nil
}

func parseID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func parsePagination(r *http.Request) (int, int, error) {
	q := r.URL.Query()
	limit := 20
	offset := 0

	if q.Has("limit") {
		v, err := strconv.Atoi(q.Get("limit"))
		if err != nil || v < 1 || v > 100 {
			return 0, 0, errors.New("limit must be an integer between 1 and 100")
		}
		limit = v
	}
	if q.Has("offset") {
		v, err := strconv.Atoi(q.Get("offset"))
		if err != nil || v < 0 {
			return 0, 0, errors.New("offset must be an integer >= 0")
		}
		offset = v
	}
	return limit, offset, nil
}

func validateName(s string) (string, bool) {
	trimmed := strings.TrimSpace(s)
	n := utf8.RuneCountInString(trimmed)
	if n < 1 || n > 80 {
		return "", false
	}
	return trimmed, true
}

func isValidSKU(s string) bool {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 64 {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func isValidEmail(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) {
			return false
		}
	}
	if strings.Count(s, "@") != 1 {
		return false
	}
	parts := strings.SplitN(s, "@", 2)
	local, domain := parts[0], parts[1]
	if local == "" || domain == "" {
		return false
	}
	if !strings.Contains(domain, ".") {
		return false
	}
	if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return false
	}
	return true
}

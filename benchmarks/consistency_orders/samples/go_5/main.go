package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
)

var apiKeys = map[string]string{
	"admin-key-1":    "admin",
	"customer-key-1": "customer",
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	if msg == "" {
		msg = http.StatusText(status)
	}
	writeJSON(w, status, map[string]string{"error": msg})
}

func requireRoles(next http.HandlerFunc, roles ...string) http.HandlerFunc {
	allowed := make(map[string]bool, len(roles))
	for _, r := range roles {
		allowed[r] = true
	}
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-API-Key")
		role, ok := apiKeys[key]
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or invalid API key")
			return
		}
		if !allowed[role] {
			writeError(w, http.StatusForbidden, "forbidden for role")
			return
		}
		next(w, r)
	}
}

func decodeJSONObject(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return errors.New("failed to read request body")
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return errors.New("empty request body")
	}
	if trimmed[0] != '{' {
		return errors.New("request body must be a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if err := dec.Decode(dst); err != nil {
		return errors.New("malformed JSON body")
	}
	// Ensure no trailing tokens after the JSON object.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("malformed JSON body")
	}
	return nil
}

func parseIDParam(r *http.Request, name string) (int64, error) {
	raw := r.PathValue(name)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("invalid %s parameter", name)
	}
	return id, nil
}

func parsePagination(r *http.Request) (int64, int64, error) {
	q := r.URL.Query()
	var limit int64 = 20
	var offset int64 = 0

	if q.Has("limit") {
		v, err := strconv.ParseInt(q.Get("limit"), 10, 64)
		if err != nil || v < 1 || v > 100 {
			return 0, 0, errors.New("limit must be an integer between 1 and 100")
		}
		limit = v
	}
	if q.Has("offset") {
		v, err := strconv.ParseInt(q.Get("offset"), 10, 64)
		if err != nil || v < 0 {
			return 0, 0, errors.New("offset must be an integer >= 0")
		}
		offset = v
	}
	return limit, offset, nil
}

// jsonErrorHandler wraps the mux so unmatched routes / wrong methods return JSON errors.
type jsonStatusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *jsonStatusWriter) WriteHeader(code int) {
	w.status = code
	if strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		w.wrote = true
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *jsonStatusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		if w.status == 0 {
			w.status = http.StatusOK
		}
		if w.status >= 400 && !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			w.wrote = true
			w.Header().Del("Content-Length")
			w.Header().Del("X-Content-Type-Options")
			writeError(w.ResponseWriter, w.status, strings.TrimSpace(string(b)))
			return len(b), nil
		}
		w.wrote = true
		w.ResponseWriter.WriteHeader(w.status)
	}
	return w.ResponseWriter.Write(b)
}

func newRouter(s *Server) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", s.handleHealth)

	mux.HandleFunc("POST /api/customers", requireRoles(s.handleCreateCustomer, "admin"))
	mux.HandleFunc("GET /api/customers", requireRoles(s.handleListCustomers, "admin", "customer"))
	mux.HandleFunc("GET /api/customers/{id}", requireRoles(s.handleGetCustomer, "admin", "customer"))
	mux.HandleFunc("PUT /api/customers/{id}", requireRoles(s.handleUpdateCustomer, "admin"))

	mux.HandleFunc("POST /api/products", requireRoles(s.handleCreateProduct, "admin"))
	mux.HandleFunc("GET /api/products", requireRoles(s.handleListProducts, "admin", "customer"))
	mux.HandleFunc("GET /api/products/{id}", requireRoles(s.handleGetProduct, "admin", "customer"))
	mux.HandleFunc("PUT /api/products/{id}", requireRoles(s.handleUpdateProduct, "admin"))

	mux.HandleFunc("POST /api/orders", requireRoles(s.handleCreateOrder, "admin", "customer"))
	mux.HandleFunc("GET /api/orders", requireRoles(s.handleListOrders, "admin", "customer"))
	mux.HandleFunc("GET /api/orders/{id}", requireRoles(s.handleGetOrder, "admin", "customer"))
	mux.HandleFunc("POST /api/orders/{id}/transition", requireRoles(s.handleTransitionOrder, "admin"))

	mux.HandleFunc("POST /api/orders/{id}/payments", requireRoles(s.handleCreatePayment, "admin", "customer"))
	mux.HandleFunc("GET /api/payments/{id}", requireRoles(s.handleGetPayment, "admin", "customer"))
	mux.HandleFunc("POST /api/payments/{id}/transition", requireRoles(s.handleTransitionPayment, "admin"))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jw := &jsonStatusWriter{ResponseWriter: w}
		mux.ServeHTTP(jw, r)
	})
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
		log.Fatalf("database init failed: %v", err)
	}
	defer db.Close()

	srv := &Server{db: db}
	addr := ":" + port
	log.Printf("Orders service listening on %s (db=%s)", addr, dbPath)
	if err := http.ListenAndServe(addr, newRouter(srv)); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}

package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

type Role string

const (
	RoleAdmin    Role = "admin"
	RoleCustomer Role = "customer"
)

var apiKeys = map[string]Role{
	"admin-key-1":    RoleAdmin,
	"customer-key-1": RoleCustomer,
}

var validOrderStatuses = map[string]bool{
	"created":   true,
	"paid":      true,
	"shipped":   true,
	"delivered": true,
	"cancelled": true,
}

var validPaymentStatuses = map[string]bool{
	"pending":    true,
	"authorized": true,
	"captured":   true,
	"failed":     true,
	"refunded":   true,
}

// Domain Models

type Customer struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Product struct {
	ID         int64  `json:"id"`
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
	Stock      int64  `json:"stock"`
}

type OrderItem struct {
	ProductID      int64 `json:"product_id"`
	Qty            int64 `json:"qty"`
	UnitPriceCents int64 `json:"unit_price_cents"`
}

type Order struct {
	ID         int64       `json:"id"`
	CustomerID int64       `json:"customer_id"`
	Items      []OrderItem `json:"items"`
	TotalCents int64       `json:"total_cents"`
	Status     string      `json:"status"`
}

type Payment struct {
	ID          int64  `json:"id"`
	OrderID     int64  `json:"order_id"`
	AmountCents int64  `json:"amount_cents"`
	Status      string `json:"status"`
}

type ListResponse[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

// Server holds dependencies.
type Server struct {
	db *sql.DB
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
		log.Fatalf("failed to open database: %v", err)
	}
	defer db.Close()

	srv := &Server{db: db}
	handler := srv.routes()

	httpServer := &http.Server{
		Addr:              ":" + port,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Orders server listening on :%s (db=%s)", port, dbPath)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}

func openDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// Serialize access in-process to avoid SQLITE_BUSY under concurrent requests.
	db.SetMaxOpenConns(1)

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, fmt.Errorf("exec %q: %w", p, err)
		}
	}

	schema := `
CREATE TABLE IF NOT EXISTS customers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	email TEXT NOT NULL UNIQUE
);

CREATE TABLE IF NOT EXISTS products (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	sku TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	price_cents INTEGER NOT NULL,
	stock INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS orders (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	customer_id INTEGER NOT NULL,
	items TEXT NOT NULL,
	total_cents INTEGER NOT NULL,
	status TEXT NOT NULL,
	FOREIGN KEY (customer_id) REFERENCES customers(id)
);

CREATE TABLE IF NOT EXISTS payments (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	order_id INTEGER NOT NULL,
	amount_cents INTEGER NOT NULL,
	status TEXT NOT NULL,
	FOREIGN KEY (order_id) REFERENCES orders(id)
);
`
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate schema: %w", err)
	}
	return db, nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	// Public
	mux.HandleFunc("GET /health", s.handleHealth)

	// Customers
	mux.HandleFunc("POST /api/customers", s.requireRoles(s.handleCreateCustomer, RoleAdmin))
	mux.HandleFunc("GET /api/customers", s.requireRoles(s.handleListCustomers, RoleAdmin, RoleCustomer))
	mux.HandleFunc("GET /api/customers/{id}", s.requireRoles(s.handleGetCustomer, RoleAdmin, RoleCustomer))
	mux.HandleFunc("PUT /api/customers/{id}", s.requireRoles(s.handleUpdateCustomer, RoleAdmin))

	// Products
	mux.HandleFunc("POST /api/products", s.requireRoles(s.handleCreateProduct, RoleAdmin))
	mux.HandleFunc("GET /api/products", s.requireRoles(s.handleListProducts, RoleAdmin, RoleCustomer))
	mux.HandleFunc("GET /api/products/{id}", s.requireRoles(s.handleGetProduct, RoleAdmin, RoleCustomer))
	mux.HandleFunc("PUT /api/products/{id}", s.requireRoles(s.handleUpdateProduct, RoleAdmin))

	// Orders
	mux.HandleFunc("POST /api/orders", s.requireRoles(s.handleCreateOrder, RoleAdmin, RoleCustomer))
	mux.HandleFunc("GET /api/orders", s.requireRoles(s.handleListOrders, RoleAdmin, RoleCustomer))
	mux.HandleFunc("GET /api/orders/{id}", s.requireRoles(s.handleGetOrder, RoleAdmin, RoleCustomer))
	mux.HandleFunc("POST /api/orders/{id}/transition", s.requireRoles(s.handleTransitionOrder, RoleAdmin))

	// Payments
	mux.HandleFunc("POST /api/orders/{id}/payments", s.requireRoles(s.handleCreatePayment, RoleAdmin, RoleCustomer))
	mux.HandleFunc("GET /api/payments/{id}", s.requireRoles(s.handleGetPayment, RoleAdmin, RoleCustomer))
	mux.HandleFunc("POST /api/payments/{id}/transition", s.requireRoles(s.handleTransitionPayment, RoleAdmin))

	// Wrap mux so unmatched routes / method-not-allowed still return JSON errors.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern == "" {
			// Check if /api/* path without valid auth should return 401 first
			if strings.HasPrefix(r.URL.Path, "/api/") {
				if _, ok := apiKeys[r.Header.Get("X-API-Key")]; !ok {
					writeError(w, http.StatusUnauthorized, "missing or invalid API key")
					return
				}
			}
			// Determine whether it's 404 or 405 by letting ServeMux decide via a small recorder
			rec := &statusInterceptor{header: make(http.Header)}
			h.ServeHTTP(rec, r)
			if rec.code == http.StatusMethodNotAllowed {
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		mux.ServeHTTP(w, r)
	})
}

type statusInterceptor struct {
	header http.Header
	code   int
}

func (si *statusInterceptor) Header() http.Header         { return si.header }
func (si *statusInterceptor) WriteHeader(statusCode int)  { si.code = statusCode }
func (si *statusInterceptor) Write(b []byte) (int, error) { return len(b), nil }

// Auth middleware

func (s *Server) requireRoles(next http.HandlerFunc, allowed ...Role) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("X-API-Key")
		role, ok := apiKeys[key]
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or invalid API key")
			return
		}
		permitted := false
		for _, a := range allowed {
			if role == a {
				permitted = true
				break
			}
		}
		if !permitted {
			writeError(w, http.StatusForbidden, "forbidden for role "+string(role))
			return
		}
		next(w, r)
	}
}

// Helpers

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSONObject(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("empty request body")
	}
	raw, err := io.ReadAll(r.Body)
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
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return errors.New("unexpected trailing data in JSON body")
	}
	return nil
}

func parsePositiveID(r *http.Request) (int64, error) {
	raw := r.PathValue("id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("id must be a positive integer")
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

func isUniqueConstraintErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func hasWhitespace(s string) bool {
	for _, r := range s {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func validateName(raw *string) (string, error) {
	if raw == nil {
		return "", errors.New("name is required")
	}
	trimmed := strings.TrimSpace(*raw)
	n := utf8.RuneCountInString(trimmed)
	if n < 1 || n > 80 {
		return "", errors.New("name must be 1..80 characters (trimmed non-empty)")
	}
	return trimmed, nil
}

func validateEmail(raw *string) (string, error) {
	if raw == nil {
		return "", errors.New("email is required")
	}
	email := *raw
	if email == "" || hasWhitespace(email) {
		return "", errors.New("invalid email format")
	}
	if strings.Count(email, "@") != 1 {
		return "", errors.New("invalid email format")
	}
	local, domain, _ := strings.Cut(email, "@")
	if len(local) == 0 || len(domain) == 0 {
		return "", errors.New("invalid email format")
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", errors.New("invalid email format")
	}
	return email, nil
}

func validateSKU(raw *string) (string, error) {
	if raw == nil {
		return "", errors.New("sku is required")
	}
	sku := *raw
	n := utf8.RuneCountInString(sku)
	if n < 1 || n > 64 || hasWhitespace(sku) {
		return "", errors.New("sku must be 1..64 characters with no whitespace")
	}
	return sku, nil
}

// 1. Health

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// 2-5. Customers

type customerInput struct {
	Name  *string `json:"name"`
	Email *string `json:"email"`
}

func (s *Server) handleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	var in customerInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, err := validateName(in.Name)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	email, err := validateEmail(in.Email)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	res, err := s.db.Exec(`INSERT INTO customers (name, email) VALUES (?, ?)`, name, email)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "email already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create customer")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, Customer{ID: id, Name: name, Email: email})
}

func (s *Server) handleListCustomers(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := parsePagination(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var total int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM customers`).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count customers")
		return
	}

	rows, err := s.db.Query(`SELECT id, name, email FROM customers ORDER BY id ASC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list customers")
		return
	}
	defer rows.Close()

	items := make([]Customer, 0)
	for rows.Next() {
		var c Customer
		if err := rows.Scan(&c.ID, &c.Name, &c.Email); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan customer")
			return
		}
		items = append(items, c)
	}
	writeJSON(w, http.StatusOK, ListResponse[Customer]{Items: items, Total: total})
}

func (s *Server) handleGetCustomer(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var c Customer
	err = s.db.QueryRow(`SELECT id, name, email FROM customers WHERE id = ?`, id).Scan(&c.ID, &c.Name, &c.Email)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch customer")
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleUpdateCustomer(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var in customerInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, err := validateName(in.Name)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	email, err := validateEmail(in.Email)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	res, err := s.db.Exec(`UPDATE customers SET name = ?, email = ? WHERE id = ?`, name, email, id)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "email already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update customer")
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	writeJSON(w, http.StatusOK, Customer{ID: id, Name: name, Email: email})
}

// 6-9. Products

type productInput struct {
	SKU        *string `json:"sku"`
	Name       *string `json:"name"`
	PriceCents *int64  `json:"price_cents"`
	Stock      *int64  `json:"stock"`
}

func validateProductInput(in productInput) (string, string, int64, int64, error) {
	sku, err := validateSKU(in.SKU)
	if err != nil {
		return "", "", 0, 0, err
	}
	name, err := validateName(in.Name)
	if err != nil {
		return "", "", 0, 0, err
	}
	if in.PriceCents == nil || *in.PriceCents <= 0 {
		return "", "", 0, 0, errors.New("price_cents must be an integer > 0")
	}
	if in.Stock == nil || *in.Stock < 0 {
		return "", "", 0, 0, errors.New("stock must be an integer >= 0")
	}
	return sku, name, *in.PriceCents, *in.Stock, nil
}

func (s *Server) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var in productInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sku, name, price, stock, err := validateProductInput(in)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	res, err := s.db.Exec(
		`INSERT INTO products (sku, name, price_cents, stock) VALUES (?, ?, ?, ?)`,
		sku, name, price, stock,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "sku already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create product")
		return
	}
	id, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, Product{
		ID:         id,
		SKU:        sku,
		Name:       name,
		PriceCents: price,
		Stock:      stock,
	})
}

func (s *Server) handleListProducts(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := parsePagination(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var total int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count products")
		return
	}

	rows, err := s.db.Query(`SELECT id, sku, name, price_cents, stock FROM products ORDER BY id ASC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list products")
		return
	}
	defer rows.Close()

	items := make([]Product, 0)
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.PriceCents, &p.Stock); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan product")
			return
		}
		items = append(items, p)
	}
	writeJSON(w, http.StatusOK, ListResponse[Product]{Items: items, Total: total})
}

func (s *Server) handleGetProduct(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var p Product
	err = s.db.QueryRow(`SELECT id, sku, name, price_cents, stock FROM products WHERE id = ?`, id).
		Scan(&p.ID, &p.SKU, &p.Name, &p.PriceCents, &p.Stock)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch product")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleUpdateProduct(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var in productInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sku, name, price, stock, err := validateProductInput(in)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}

	res, err := s.db.Exec(
		`UPDATE products SET sku = ?, name = ?, price_cents = ?, stock = ? WHERE id = ?`,
		sku, name, price, stock, id,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "sku already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update product")
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}
	writeJSON(w, http.StatusOK, Product{
		ID:         id,
		SKU:        sku,
		Name:       name,
		PriceCents: price,
		Stock:      stock,
	})
}

// 10-13. Orders

type orderItemInput struct {
	ProductID *int64 `json:"product_id"`
	Qty       *int64 `json:"qty"`
}

type createOrderInput struct {
	CustomerID *int64           `json:"customer_id"`
	Items      []orderItemInput `json:"items"`
}

func (s *Server) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	var in createOrderInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.CustomerID == nil || *in.CustomerID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "customer_id must be > 0")
		return
	}
	if len(in.Items) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "items must be a non-empty array")
		return
	}
	for _, it := range in.Items {
		if it.ProductID == nil || *it.ProductID <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "each item product_id must be > 0")
			return
		}
		if it.Qty == nil || *it.Qty <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "each item qty must be > 0")
			return
		}
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to begin transaction")
		return
	}
	defer tx.Rollback()

	var existingCustomerID int64
	err = tx.QueryRow(`SELECT id FROM customers WHERE id = ?`, *in.CustomerID).Scan(&existingCustomerID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify customer")
		return
	}

	// Verify every referenced product exists first (so missing product always returns 404).
	for _, it := range in.Items {
		var pid int64
		err := tx.QueryRow(`SELECT id FROM products WHERE id = ?`, *it.ProductID).Scan(&pid)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, fmt.Sprintf("product %d not found", *it.ProductID))
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to verify product")
			return
		}
	}

	orderItems := make([]OrderItem, 0, len(in.Items))
	var totalCents int64

	for _, it := range in.Items {
		var priceCents, stock int64
		err := tx.QueryRow(`SELECT price_cents, stock FROM products WHERE id = ?`, *it.ProductID).
			Scan(&priceCents, &stock)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to read product stock")
			return
		}
		if stock < *it.Qty {
			writeError(w, http.StatusConflict, fmt.Sprintf("insufficient stock for product %d", *it.ProductID))
			return
		}
		if _, err := tx.Exec(`UPDATE products SET stock = stock - ? WHERE id = ?`, *it.Qty, *it.ProductID); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decrement stock")
			return
		}
		orderItems = append(orderItems, OrderItem{
			ProductID:      *it.ProductID,
			Qty:            *it.Qty,
			UnitPriceCents: priceCents,
		})
		totalCents += (*it.Qty) * priceCents
	}

	itemsJSON, err := json.Marshal(orderItems)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to serialize order items")
		return
	}

	res, err := tx.Exec(
		`INSERT INTO orders (customer_id, items, total_cents, status) VALUES (?, ?, ?, 'created')`,
		*in.CustomerID, string(itemsJSON), totalCents,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create order")
		return
	}
	orderID, _ := res.LastInsertId()

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit order")
		return
	}

	writeJSON(w, http.StatusCreated, Order{
		ID:         orderID,
		CustomerID: *in.CustomerID,
		Items:      orderItems,
		TotalCents: totalCents,
		Status:     "created",
	})
}

func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {
	limit, offset, err := parsePagination(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	q := r.URL.Query()
	var whereClauses []string
	var args []any

	if q.Has("status") {
		st := q.Get("status")
		if !validOrderStatuses[st] {
			writeError(w, http.StatusBadRequest, "invalid status filter")
			return
		}
		whereClauses = append(whereClauses, "status = ?")
		args = append(args, st)
	}
	if q.Has("customer_id") {
		cid, err := strconv.ParseInt(q.Get("customer_id"), 10, 64)
		if err != nil || cid <= 0 {
			writeError(w, http.StatusBadRequest, "invalid customer_id filter")
			return
		}
		whereClauses = append(whereClauses, "customer_id = ?")
		args = append(args, cid)
	}

	whereSQL := ""
	if len(whereClauses) > 0 {
		whereSQL = " WHERE " + strings.Join(whereClauses, " AND ")
	}

	var total int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM orders`+whereSQL, args...).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count orders")
		return
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(
		`SELECT id, customer_id, items, total_cents, status FROM orders`+whereSQL+` ORDER BY id ASC LIMIT ? OFFSET ?`,
		queryArgs...,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list orders")
		return
	}
	defer rows.Close()

	items := make([]Order, 0)
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan order")
			return
		}
		items = append(items, o)
	}
	writeJSON(w, http.StatusOK, ListResponse[Order]{Items: items, Total: total})
}

func (s *Server) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	row := s.db.QueryRow(`SELECT id, customer_id, items, total_cents, status FROM orders WHERE id = ?`, id)
	o, err := scanOrder(row)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch order")
		return
	}
	writeJSON(w, http.StatusOK, o)
}

type scanner interface {
	Scan(dest ...any) error
}

func scanOrder(sc scanner) (Order, error) {
	var o Order
	var itemsRaw string
	if err := sc.Scan(&o.ID, &o.CustomerID, &itemsRaw, &o.TotalCents, &o.Status); err != nil {
		return Order{}, err
	}
	if err := json.Unmarshal([]byte(itemsRaw), &o.Items); err != nil {
		return Order{}, err
	}
	if o.Items == nil {
		o.Items = make([]OrderItem, 0)
	}
	return o, nil
}

type transitionInput struct {
	Status *string `json:"status"`
}

func canTransitionOrderDirectly(from, to string) bool {
	switch from {
	case "created":
		// Note: created -> paid is ONLY allowed via payment capture.
		return to == "cancelled"
	case "paid":
		return to == "shipped" || to == "cancelled"
	case "shipped":
		return to == "delivered"
	default:
		return false
	}
}

func (s *Server) handleTransitionOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var in transitionInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Status == nil || !validOrderStatuses[*in.Status] {
		writeError(w, http.StatusUnprocessableEntity, "invalid order status")
		return
	}
	target := *in.Status

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to begin transaction")
		return
	}
	defer tx.Rollback()

	row := tx.QueryRow(`SELECT id, customer_id, items, total_cents, status FROM orders WHERE id = ?`, id)
	o, err := scanOrder(row)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch order")
		return
	}

	if !canTransitionOrderDirectly(o.Status, target) {
		writeError(w, http.StatusConflict, fmt.Sprintf("cannot transition order from %s to %s", o.Status, target))
		return
	}

	if _, err := tx.Exec(`UPDATE orders SET status = ? WHERE id = ?`, target, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update order status")
		return
	}

	if target == "cancelled" {
		for _, it := range o.Items {
			if _, err := tx.Exec(`UPDATE products SET stock = stock + ? WHERE id = ?`, it.Qty, it.ProductID); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to restore product stock")
				return
			}
		}
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit order transition")
		return
	}

	o.Status = target
	writeJSON(w, http.StatusOK, o)
}

// 14-16. Payments

type createPaymentInput struct {
	AmountCents *int64 `json:"amount_cents"`
}

func (s *Server) handleCreatePayment(w http.ResponseWriter, r *http.Request) {
	orderID, err := parsePositiveID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var in createPaymentInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var totalCents int64
	var orderStatus string
	err = s.db.QueryRow(`SELECT total_cents, status FROM orders WHERE id = ?`, orderID).
		Scan(&totalCents, &orderStatus)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch order")
		return
	}

	if orderStatus != "created" {
		writeError(w, http.StatusConflict, "order must be in created status to create payment")
		return
	}

	if in.AmountCents == nil || *in.AmountCents <= 0 || *in.AmountCents != totalCents {
		writeError(w, http.StatusUnprocessableEntity, "amount_cents must be > 0 and equal to order total_cents")
		return
	}

	res, err := s.db.Exec(
		`INSERT INTO payments (order_id, amount_cents, status) VALUES (?, ?, 'pending')`,
		orderID, *in.AmountCents,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create payment")
		return
	}
	payID, _ := res.LastInsertId()
	writeJSON(w, http.StatusCreated, Payment{
		ID:          payID,
		OrderID:     orderID,
		AmountCents: *in.AmountCents,
		Status:      "pending",
	})
}

func (s *Server) handleGetPayment(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var p Payment
	err = s.db.QueryRow(`SELECT id, order_id, amount_cents, status FROM payments WHERE id = ?`, id).
		Scan(&p.ID, &p.OrderID, &p.AmountCents, &p.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "payment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch payment")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func canTransitionPayment(from, to string) bool {
	switch from {
	case "pending":
		return to == "authorized"
	case "authorized":
		return to == "captured" || to == "failed"
	case "captured":
		return to == "refunded"
	default:
		return false
	}
}

func (s *Server) handleTransitionPayment(w http.ResponseWriter, r *http.Request) {
	id, err := parsePositiveID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var in transitionInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Status == nil || !validPaymentStatuses[*in.Status] {
		writeError(w, http.StatusUnprocessableEntity, "invalid payment status")
		return
	}
	target := *in.Status

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to begin transaction")
		return
	}
	defer tx.Rollback()

	var p Payment
	err = tx.QueryRow(`SELECT id, order_id, amount_cents, status FROM payments WHERE id = ?`, id).
		Scan(&p.ID, &p.OrderID, &p.AmountCents, &p.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "payment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch payment")
		return
	}

	if !canTransitionPayment(p.Status, target) {
		writeError(w, http.StatusConflict, fmt.Sprintf("cannot transition payment from %s to %s", p.Status, target))
		return
	}

	if target == "captured" {
		var orderStatus string
		err := tx.QueryRow(`SELECT status FROM orders WHERE id = ?`, p.OrderID).Scan(&orderStatus)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to fetch associated order")
			return
		}
		if orderStatus != "created" {
			writeError(w, http.StatusConflict, "associated order is no longer in created status")
			return
		}
		if _, err := tx.Exec(`UPDATE orders SET status = 'paid' WHERE id = ?`, p.OrderID); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to mark order as paid")
			return
		}
	}

	if _, err := tx.Exec(`UPDATE payments SET status = ? WHERE id = ?`, target, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update payment status")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit payment transition")
		return
	}

	p.Status = target
	writeJSON(w, http.StatusOK, p)
}

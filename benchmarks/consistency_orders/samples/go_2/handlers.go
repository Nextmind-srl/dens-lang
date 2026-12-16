package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type ctxKey string

const roleCtxKey ctxKey = "role"

var apiKeys = map[string]string{
	"admin-key-1":    "admin",
	"customer-key-1": "customer",
}

type Server struct {
	db  *sql.DB
	mux *http.ServeMux
}

func NewServer(db *sql.DB) *Server {
	s := &Server{
		db:  db,
		mux: http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		key := r.Header.Get("X-API-Key")
		role, ok := apiKeys[key]
		if !ok {
			writeError(w, http.StatusUnauthorized, "missing or invalid X-API-Key")
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), roleCtxKey, role))
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	s.mux.HandleFunc("GET /health", s.handleHealth)

	s.mux.HandleFunc("POST /api/customers", s.requireRoles(s.handleCreateCustomer, "admin"))
	s.mux.HandleFunc("GET /api/customers", s.requireRoles(s.handleListCustomers, "admin", "customer"))
	s.mux.HandleFunc("GET /api/customers/{id}", s.requireRoles(s.handleGetCustomer, "admin", "customer"))
	s.mux.HandleFunc("PUT /api/customers/{id}", s.requireRoles(s.handleUpdateCustomer, "admin"))

	s.mux.HandleFunc("POST /api/products", s.requireRoles(s.handleCreateProduct, "admin"))
	s.mux.HandleFunc("GET /api/products", s.requireRoles(s.handleListProducts, "admin", "customer"))
	s.mux.HandleFunc("GET /api/products/{id}", s.requireRoles(s.handleGetProduct, "admin", "customer"))
	s.mux.HandleFunc("PUT /api/products/{id}", s.requireRoles(s.handleUpdateProduct, "admin"))

	s.mux.HandleFunc("POST /api/orders", s.requireRoles(s.handleCreateOrder, "admin", "customer"))
	s.mux.HandleFunc("GET /api/orders", s.requireRoles(s.handleListOrders, "admin", "customer"))
	s.mux.HandleFunc("GET /api/orders/{id}", s.requireRoles(s.handleGetOrder, "admin", "customer"))
	s.mux.HandleFunc("POST /api/orders/{id}/transition", s.requireRoles(s.handleTransitionOrder, "admin"))
	s.mux.HandleFunc("POST /api/orders/{id}/payments", s.requireRoles(s.handleCreatePayment, "admin", "customer"))

	s.mux.HandleFunc("GET /api/payments/{id}", s.requireRoles(s.handleGetPayment, "admin", "customer"))
	s.mux.HandleFunc("POST /api/payments/{id}/transition", s.requireRoles(s.handleTransitionPayment, "admin"))

	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "endpoint not found")
	})
}

func (s *Server) requireRoles(next http.HandlerFunc, allowed ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role, _ := r.Context().Value(roleCtxKey).(string)
		for _, a := range allowed {
			if role == a {
				next(w, r)
				return
			}
		}
		writeError(w, http.StatusForbidden, "insufficient permissions for this endpoint")
	}
}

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
	if err := json.Unmarshal(trimmed, dst); err != nil {
		return errors.New("malformed JSON body")
	}
	return nil
}

func parsePositiveID(raw string) (int64, bool) {
	if raw == "" {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func parsePagination(r *http.Request) (int, int, string) {
	q := r.URL.Query()
	limit := 20
	offset := 0

	if q.Has("limit") {
		raw := q.Get("limit")
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 100 {
			return 0, 0, "limit must be an integer between 1 and 100"
		}
		limit = v
	}

	if q.Has("offset") {
		raw := q.Get("offset")
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			return 0, 0, "offset must be an integer >= 0"
		}
		offset = v
	}

	return limit, offset, ""
}

// 1. GET /health
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// 2. POST /api/customers
func (s *Server) handleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	var in CustomerInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, errMsg := validateName(in.Name)
	if errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}
	if errMsg := validateEmail(in.Email); errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}

	res, err := s.db.Exec("INSERT INTO customers (name, email) VALUES (?, ?)", name, in.Email)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "customer email already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create customer")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retrieve customer id")
		return
	}
	writeJSON(w, http.StatusCreated, Customer{
		ID:    id,
		Name:  name,
		Email: in.Email,
	})
}

// 3. GET /api/customers
func (s *Server) handleListCustomers(w http.ResponseWriter, r *http.Request) {
	limit, offset, errMsg := parsePagination(r)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM customers").Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count customers")
		return
	}

	rows, err := s.db.Query("SELECT id, name, email FROM customers ORDER BY id ASC LIMIT ? OFFSET ?", limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query customers")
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
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to iterate customers")
		return
	}

	writeJSON(w, http.StatusOK, ListResponse[Customer]{Items: items, Total: total})
}

// 4. GET /api/customers/{id}
func (s *Server) handleGetCustomer(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid customer id")
		return
	}

	var c Customer
	err := s.db.QueryRow("SELECT id, name, email FROM customers WHERE id = ?", id).Scan(&c.ID, &c.Name, &c.Email)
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

// 5. PUT /api/customers/{id}
func (s *Server) handleUpdateCustomer(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid customer id")
		return
	}

	var in CustomerInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, errMsg := validateName(in.Name)
	if errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}
	if errMsg := validateEmail(in.Email); errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}

	res, err := s.db.Exec("UPDATE customers SET name = ?, email = ? WHERE id = ?", name, in.Email, id)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "customer email already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update customer")
		return
	}
	affected, err := res.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check updated rows")
		return
	}
	if affected == 0 {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}

	writeJSON(w, http.StatusOK, Customer{
		ID:    id,
		Name:  name,
		Email: in.Email,
	})
}

// 6. POST /api/products
func (s *Server) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var in ProductInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if errMsg := validateSKU(in.SKU); errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}
	name, errMsg := validateName(in.Name)
	if errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}
	if in.PriceCents == nil || *in.PriceCents <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "price_cents is required and must be > 0")
		return
	}
	if in.Stock == nil || *in.Stock < 0 {
		writeError(w, http.StatusUnprocessableEntity, "stock is required and must be >= 0")
		return
	}

	res, err := s.db.Exec(
		"INSERT INTO products (sku, name, price_cents, stock) VALUES (?, ?, ?, ?)",
		in.SKU, name, *in.PriceCents, *in.Stock,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "product sku already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create product")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retrieve product id")
		return
	}

	writeJSON(w, http.StatusCreated, Product{
		ID:         id,
		SKU:        in.SKU,
		Name:       name,
		PriceCents: *in.PriceCents,
		Stock:      *in.Stock,
	})
}

// 7. GET /api/products
func (s *Server) handleListProducts(w http.ResponseWriter, r *http.Request) {
	limit, offset, errMsg := parsePagination(r)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM products").Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count products")
		return
	}

	rows, err := s.db.Query("SELECT id, sku, name, price_cents, stock FROM products ORDER BY id ASC LIMIT ? OFFSET ?", limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query products")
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
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to iterate products")
		return
	}

	writeJSON(w, http.StatusOK, ListResponse[Product]{Items: items, Total: total})
}

// 8. GET /api/products/{id}
func (s *Server) handleGetProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid product id")
		return
	}

	var p Product
	err := s.db.QueryRow("SELECT id, sku, name, price_cents, stock FROM products WHERE id = ?", id).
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

// 9. PUT /api/products/{id}
func (s *Server) handleUpdateProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid product id")
		return
	}

	var in ProductInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if errMsg := validateSKU(in.SKU); errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}
	name, errMsg := validateName(in.Name)
	if errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}
	if in.PriceCents == nil || *in.PriceCents <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "price_cents is required and must be > 0")
		return
	}
	if in.Stock == nil || *in.Stock < 0 {
		writeError(w, http.StatusUnprocessableEntity, "stock is required and must be >= 0")
		return
	}

	res, err := s.db.Exec(
		"UPDATE products SET sku = ?, name = ?, price_cents = ?, stock = ? WHERE id = ?",
		in.SKU, name, *in.PriceCents, *in.Stock, id,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "product sku already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to update product")
		return
	}
	affected, err := res.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check updated rows")
		return
	}
	if affected == 0 {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}

	writeJSON(w, http.StatusOK, Product{
		ID:         id,
		SKU:        in.SKU,
		Name:       name,
		PriceCents: *in.PriceCents,
		Stock:      *in.Stock,
	})
}

// 10. POST /api/orders
func (s *Server) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	var in OrderInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.CustomerID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "customer_id must be > 0")
		return
	}
	if len(in.Items) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "items must be a non-empty array")
		return
	}
	for _, it := range in.Items {
		if it.ProductID <= 0 || it.Qty <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "every item must have product_id > 0 and qty > 0")
			return
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	var custID int64
	err = tx.QueryRow("SELECT id FROM customers WHERE id = ?", in.CustomerID).Scan(&custID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to check customer")
		return
	}

	// Verify all referenced products exist and capture their current unit prices.
	prices := make(map[int64]int64, len(in.Items))
	for _, it := range in.Items {
		if _, seen := prices[it.ProductID]; seen {
			continue
		}
		var priceCents int64
		err := tx.QueryRow("SELECT price_cents FROM products WHERE id = ?", it.ProductID).Scan(&priceCents)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "product not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to fetch product")
			return
		}
		prices[it.ProductID] = priceCents
	}

	// Atomically decrement stock for every item (handles duplicate product_id cumulatively).
	orderItems := make([]OrderItem, 0, len(in.Items))
	var totalCents int64
	for _, it := range in.Items {
		res, err := tx.Exec(
			"UPDATE products SET stock = stock - ? WHERE id = ? AND stock >= ?",
			it.Qty, it.ProductID, it.Qty,
		)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decrement product stock")
			return
		}
		affected, err := res.RowsAffected()
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to check stock update")
			return
		}
		if affected == 0 {
			writeError(w, http.StatusConflict, "insufficient product stock")
			return
		}

		unitPrice := prices[it.ProductID]
		orderItems = append(orderItems, OrderItem{
			ProductID:      it.ProductID,
			Qty:            it.Qty,
			UnitPriceCents: unitPrice,
		})
		totalCents += it.Qty * unitPrice
	}

	itemsBytes, err := json.Marshal(orderItems)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode order items")
		return
	}

	res, err := tx.Exec(
		"INSERT INTO orders (customer_id, items_json, total_cents, status) VALUES (?, ?, ?, 'created')",
		in.CustomerID, string(itemsBytes), totalCents,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create order")
		return
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retrieve order id")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit order transaction")
		return
	}

	writeJSON(w, http.StatusCreated, Order{
		ID:         orderID,
		CustomerID: in.CustomerID,
		Items:      orderItems,
		TotalCents: totalCents,
		Status:     "created",
	})
}

// 11. GET /api/orders
func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {
	limit, offset, errMsg := parsePagination(r)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	q := r.URL.Query()
	var clauses []string
	var args []any

	if q.Has("status") {
		st := q.Get("status")
		if !validOrderStatuses[st] {
			writeError(w, http.StatusBadRequest, "invalid order status filter")
			return
		}
		clauses = append(clauses, "status = ?")
		args = append(args, st)
	}

	if q.Has("customer_id") {
		cid, ok := parsePositiveID(q.Get("customer_id"))
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid customer_id filter")
			return
		}
		clauses = append(clauses, "customer_id = ?")
		args = append(args, cid)
	}

	whereSQL := ""
	if len(clauses) > 0 {
		whereSQL = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM orders"+whereSQL, args...).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count orders")
		return
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(
		"SELECT id, customer_id, items_json, total_cents, status FROM orders"+whereSQL+" ORDER BY id ASC LIMIT ? OFFSET ?",
		queryArgs...,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to query orders")
		return
	}
	defer rows.Close()

	items := make([]Order, 0)
	for rows.Next() {
		var o Order
		var itemsJSON string
		if err := rows.Scan(&o.ID, &o.CustomerID, &itemsJSON, &o.TotalCents, &o.Status); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan order")
			return
		}
		if err := json.Unmarshal([]byte(itemsJSON), &o.Items); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode order items")
			return
		}
		if o.Items == nil {
			o.Items = make([]OrderItem, 0)
		}
		items = append(items, o)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to iterate orders")
		return
	}

	writeJSON(w, http.StatusOK, ListResponse[Order]{Items: items, Total: total})
}

// 12. GET /api/orders/{id}
func (s *Server) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid order id")
		return
	}

	var o Order
	var itemsJSON string
	err := s.db.QueryRow("SELECT id, customer_id, items_json, total_cents, status FROM orders WHERE id = ?", id).
		Scan(&o.ID, &o.CustomerID, &itemsJSON, &o.TotalCents, &o.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch order")
		return
	}
	if err := json.Unmarshal([]byte(itemsJSON), &o.Items); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decode order items")
		return
	}
	if o.Items == nil {
		o.Items = make([]OrderItem, 0)
	}

	writeJSON(w, http.StatusOK, o)
}

// 13. POST /api/orders/{id}/transition
func (s *Server) handleTransitionOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid order id")
		return
	}

	var in TransitionInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !validOrderStatuses[in.Status] {
		writeError(w, http.StatusUnprocessableEntity, "unknown order status")
		return
	}

	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	var o Order
	var itemsJSON string
	err = tx.QueryRow("SELECT id, customer_id, items_json, total_cents, status FROM orders WHERE id = ?", id).
		Scan(&o.ID, &o.CustomerID, &itemsJSON, &o.TotalCents, &o.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch order")
		return
	}
	if err := json.Unmarshal([]byte(itemsJSON), &o.Items); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decode order items")
		return
	}
	if o.Items == nil {
		o.Items = make([]OrderItem, 0)
	}

	// Direct transition to "paid" is forbidden; only payment capture marks an order paid.
	allowed := false
	switch o.Status {
	case "created":
		allowed = in.Status == "cancelled"
	case "paid":
		allowed = in.Status == "shipped" || in.Status == "cancelled"
	case "shipped":
		allowed = in.Status == "delivered"
	}
	if !allowed {
		writeError(w, http.StatusConflict, "invalid order status transition")
		return
	}

	if in.Status == "cancelled" {
		for _, it := range o.Items {
			if _, err := tx.Exec("UPDATE products SET stock = stock + ? WHERE id = ?", it.Qty, it.ProductID); err != nil {
				writeError(w, http.StatusInternalServerError, "failed to restore product stock")
				return
			}
		}
	}

	if _, err := tx.Exec("UPDATE orders SET status = ? WHERE id = ?", in.Status, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update order status")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit order transition")
		return
	}

	o.Status = in.Status
	writeJSON(w, http.StatusOK, o)
}

// 14. POST /api/orders/{id}/payments
func (s *Server) handleCreatePayment(w http.ResponseWriter, r *http.Request) {
	orderID, ok := parsePositiveID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid order id")
		return
	}

	var in PaymentInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.AmountCents == nil || *in.AmountCents <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "amount_cents is required and must be > 0")
		return
	}

	var totalCents int64
	var orderStatus string
	err := s.db.QueryRow("SELECT total_cents, status FROM orders WHERE id = ?", orderID).Scan(&totalCents, &orderStatus)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch order")
		return
	}

	if orderStatus != "created" {
		writeError(w, http.StatusConflict, "payments can only be created for orders in created status")
		return
	}
	if *in.AmountCents != totalCents {
		writeError(w, http.StatusUnprocessableEntity, "amount_cents must equal order total_cents")
		return
	}

	res, err := s.db.Exec(
		"INSERT INTO payments (order_id, amount_cents, status) VALUES (?, ?, 'pending')",
		orderID, *in.AmountCents,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create payment")
		return
	}
	payID, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retrieve payment id")
		return
	}

	writeJSON(w, http.StatusCreated, Payment{
		ID:          payID,
		OrderID:     orderID,
		AmountCents: *in.AmountCents,
		Status:      "pending",
	})
}

// 15. GET /api/payments/{id}
func (s *Server) handleGetPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid payment id")
		return
	}

	var p Payment
	err := s.db.QueryRow("SELECT id, order_id, amount_cents, status FROM payments WHERE id = ?", id).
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

// 16. POST /api/payments/{id}/transition
func (s *Server) handleTransitionPayment(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid payment id")
		return
	}

	var in TransitionInput
	if err := decodeJSONObject(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !validPaymentStatuses[in.Status] {
		writeError(w, http.StatusUnprocessableEntity, "unknown payment status")
		return
	}

	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	var p Payment
	err = tx.QueryRow("SELECT id, order_id, amount_cents, status FROM payments WHERE id = ?", id).
		Scan(&p.ID, &p.OrderID, &p.AmountCents, &p.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "payment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch payment")
		return
	}

	allowed := false
	switch p.Status {
	case "pending":
		allowed = in.Status == "authorized"
	case "authorized":
		allowed = in.Status == "captured" || in.Status == "failed"
	case "captured":
		allowed = in.Status == "refunded"
	}
	if !allowed {
		writeError(w, http.StatusConflict, "invalid payment status transition")
		return
	}

	if in.Status == "captured" {
		var orderStatus string
		err := tx.QueryRow("SELECT status FROM orders WHERE id = ?", p.OrderID).Scan(&orderStatus)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to fetch associated order")
			return
		}
		if orderStatus != "created" {
			writeError(w, http.StatusConflict, "order is no longer in created status")
			return
		}
		if _, err := tx.Exec("UPDATE orders SET status = 'paid' WHERE id = ?", p.OrderID); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to mark order as paid")
			return
		}
	}

	if _, err := tx.Exec("UPDATE payments SET status = ? WHERE id = ?", in.Status, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update payment status")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit payment transition")
		return
	}

	p.Status = in.Status
	writeJSON(w, http.StatusOK, p)
}

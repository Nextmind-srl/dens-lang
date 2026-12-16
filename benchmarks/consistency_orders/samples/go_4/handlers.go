package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type Server struct {
	db *sql.DB
}

func NewServer(db *sql.DB) *Server {
	return &Server{db: db}
}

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
	if len(bytes.TrimSpace(raw)) == 0 {
		return errors.New("empty request body")
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return errors.New("malformed JSON body")
	}
	return nil
}

func parseID(raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func parsePagination(r *http.Request) (limit, offset int, ok bool) {
	q := r.URL.Query()
	limit = 20
	offset = 0

	if q.Has("limit") {
		v, err := strconv.Atoi(q.Get("limit"))
		if err != nil || v < 1 || v > 100 {
			return 0, 0, false
		}
		limit = v
	}
	if q.Has("offset") {
		v, err := strconv.Atoi(q.Get("offset"))
		if err != nil || v < 0 {
			return 0, 0, false
		}
		offset = v
	}
	return limit, offset, true
}

func requireAdmin(w http.ResponseWriter, role string) bool {
	if role != "admin" {
		writeError(w, http.StatusForbidden, "admin role required")
		return false
	}
	return true
}

// ServeHTTP dispatches all 16 endpoints with consistent JSON error formatting.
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

	// Authentication for all /api/* endpoints
	key := r.Header.Get("X-API-Key")
	role, ok := apiKeys[key]
	if !ok {
		writeError(w, http.StatusUnauthorized, "missing or invalid X-API-Key")
		return
	}

	segs := strings.Split(strings.TrimPrefix(path, "/api/"), "/")

	switch segs[0] {
	case "customers":
		s.routeCustomers(w, r, role, segs)
	case "products":
		s.routeProducts(w, r, role, segs)
	case "orders":
		s.routeOrders(w, r, role, segs)
	case "payments":
		s.routePayments(w, r, role, segs)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

// --- Customers ---

func (s *Server) routeCustomers(w http.ResponseWriter, r *http.Request, role string, segs []string) {
	switch len(segs) {
	case 1: // /api/customers
		switch r.Method {
		case http.MethodPost:
			if !requireAdmin(w, role) {
				return
			}
			s.handleCreateCustomer(w, r)
		case http.MethodGet:
			s.handleListCustomers(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	case 2: // /api/customers/:id
		switch r.Method {
		case http.MethodGet:
			id, ok := parseID(segs[1])
			if !ok {
				writeError(w, http.StatusBadRequest, "invalid customer id")
				return
			}
			s.handleGetCustomer(w, r, id)
		case http.MethodPut:
			if !requireAdmin(w, role) {
				return
			}
			id, ok := parseID(segs[1])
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

type customerInput struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (s *Server) handleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	var in customerInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, ok := validateName(in.Name)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "name must be 1..80 non-whitespace characters")
		return
	}
	if !validateEmail(in.Email) {
		writeError(w, http.StatusUnprocessableEntity, "invalid email format")
		return
	}

	res, err := s.db.ExecContext(r.Context(),
		`INSERT INTO customers (name, email) VALUES (?, ?)`,
		name, in.Email,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "customer email already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusCreated, Customer{ID: id, Name: name, Email: in.Email})
}

func (s *Server) handleListCustomers(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := parsePagination(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid limit or offset")
		return
	}

	var total int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM customers`).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	rows, err := s.db.QueryContext(r.Context(),
		`SELECT id, name, email FROM customers ORDER BY id ASC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer rows.Close()

	items := make([]Customer, 0)
	for rows.Next() {
		var c Customer
		if err := rows.Scan(&c.ID, &c.Name, &c.Email); err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		items = append(items, c)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, ListResponse[Customer]{Items: items, Total: total})
}

func (s *Server) handleGetCustomer(w http.ResponseWriter, r *http.Request, id int64) {
	var c Customer
	err := s.db.QueryRowContext(r.Context(),
		`SELECT id, name, email FROM customers WHERE id = ?`, id,
	).Scan(&c.ID, &c.Name, &c.Email)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleUpdateCustomer(w http.ResponseWriter, r *http.Request, id int64) {
	var in customerInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, ok := validateName(in.Name)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "name must be 1..80 non-whitespace characters")
		return
	}
	if !validateEmail(in.Email) {
		writeError(w, http.StatusUnprocessableEntity, "invalid email format")
		return
	}

	res, err := s.db.ExecContext(r.Context(),
		`UPDATE customers SET name = ?, email = ? WHERE id = ?`,
		name, in.Email, id,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "customer email already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	affected, err := res.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if affected == 0 {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	writeJSON(w, http.StatusOK, Customer{ID: id, Name: name, Email: in.Email})
}

// --- Products ---

func (s *Server) routeProducts(w http.ResponseWriter, r *http.Request, role string, segs []string) {
	switch len(segs) {
	case 1: // /api/products
		switch r.Method {
		case http.MethodPost:
			if !requireAdmin(w, role) {
				return
			}
			s.handleCreateProduct(w, r)
		case http.MethodGet:
			s.handleListProducts(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	case 2: // /api/products/:id
		switch r.Method {
		case http.MethodGet:
			id, ok := parseID(segs[1])
			if !ok {
				writeError(w, http.StatusBadRequest, "invalid product id")
				return
			}
			s.handleGetProduct(w, r, id)
		case http.MethodPut:
			if !requireAdmin(w, role) {
				return
			}
			id, ok := parseID(segs[1])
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

type productInput struct {
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	PriceCents *int64 `json:"price_cents"`
	Stock      *int64 `json:"stock"`
}

func validateProductInput(in productInput) (name string, errMsg string) {
	if !validateSKU(in.SKU) {
		return "", "sku must be 1..64 characters with no whitespace"
	}
	n, ok := validateName(in.Name)
	if !ok {
		return "", "name must be 1..80 non-whitespace characters"
	}
	if in.PriceCents == nil || *in.PriceCents <= 0 {
		return "", "price_cents must be an integer > 0"
	}
	if in.Stock == nil || *in.Stock < 0 {
		return "", "stock must be an integer >= 0"
	}
	return n, ""
}

func (s *Server) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var in productInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, errMsg := validateProductInput(in)
	if errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}

	res, err := s.db.ExecContext(r.Context(),
		`INSERT INTO products (sku, name, price_cents, stock) VALUES (?, ?, ?, ?)`,
		in.SKU, name, *in.PriceCents, *in.Stock,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "product sku already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	id, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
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

func (s *Server) handleListProducts(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := parsePagination(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid limit or offset")
		return
	}

	var total int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM products`).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	rows, err := s.db.QueryContext(r.Context(),
		`SELECT id, sku, name, price_cents, stock FROM products ORDER BY id ASC LIMIT ? OFFSET ?`,
		limit, offset,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer rows.Close()

	items := make([]Product, 0)
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.PriceCents, &p.Stock); err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		items = append(items, p)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, ListResponse[Product]{Items: items, Total: total})
}

func (s *Server) handleGetProduct(w http.ResponseWriter, r *http.Request, id int64) {
	var p Product
	err := s.db.QueryRowContext(r.Context(),
		`SELECT id, sku, name, price_cents, stock FROM products WHERE id = ?`, id,
	).Scan(&p.ID, &p.SKU, &p.Name, &p.PriceCents, &p.Stock)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleUpdateProduct(w http.ResponseWriter, r *http.Request, id int64) {
	var in productInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, errMsg := validateProductInput(in)
	if errMsg != "" {
		writeError(w, http.StatusUnprocessableEntity, errMsg)
		return
	}

	res, err := s.db.ExecContext(r.Context(),
		`UPDATE products SET sku = ?, name = ?, price_cents = ?, stock = ? WHERE id = ?`,
		in.SKU, name, *in.PriceCents, *in.Stock, id,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			writeError(w, http.StatusConflict, "product sku already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	affected, err := res.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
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

// --- Orders ---

func (s *Server) routeOrders(w http.ResponseWriter, r *http.Request, role string, segs []string) {
	switch len(segs) {
	case 1: // /api/orders
		switch r.Method {
		case http.MethodPost:
			s.handleCreateOrder(w, r)
		case http.MethodGet:
			s.handleListOrders(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	case 2: // /api/orders/:id
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		id, ok := parseID(segs[1])
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid order id")
			return
		}
		s.handleGetOrder(w, r, id)
	case 3: // /api/orders/:id/transition or /api/orders/:id/payments
		switch segs[2] {
		case "transition":
			if r.Method != http.MethodPost {
				writeError(w, http.StatusMethodNotAllowed, "method not allowed")
				return
			}
			if !requireAdmin(w, role) {
				return
			}
			id, ok := parseID(segs[1])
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
			id, ok := parseID(segs[1])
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

type createOrderItemInput struct {
	ProductID int64 `json:"product_id"`
	Qty       int64 `json:"qty"`
}

type createOrderInput struct {
	CustomerID int64                  `json:"customer_id"`
	Items      []createOrderItemInput `json:"items"`
}

func (s *Server) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	var in createOrderInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.CustomerID <= 0 || len(in.Items) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "customer_id must be > 0 and items must be non-empty")
		return
	}
	for _, it := range in.Items {
		if it.ProductID <= 0 || it.Qty <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "every item must have product_id > 0 and qty > 0")
			return
		}
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer tx.Rollback()

	var custID int64
	if err := tx.QueryRowContext(r.Context(), `SELECT id FROM customers WHERE id = ?`, in.CustomerID).Scan(&custID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "customer not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	// Verify all products exist first, then atomically check and decrement stock.
	type prodInfo struct {
		priceCents int64
		stock      int64
	}
	prodCache := make(map[int64]*prodInfo, len(in.Items))
	for _, it := range in.Items {
		if _, exists := prodCache[it.ProductID]; exists {
			continue
		}
		var pi prodInfo
		err := tx.QueryRowContext(r.Context(),
			`SELECT price_cents, stock FROM products WHERE id = ?`, it.ProductID,
		).Scan(&pi.priceCents, &pi.stock)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "product not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		prodCache[it.ProductID] = &pi
	}

	orderItems := make([]OrderItem, 0, len(in.Items))
	var totalCents int64
	for _, it := range in.Items {
		pi := prodCache[it.ProductID]
		if pi.stock < it.Qty {
			writeError(w, http.StatusConflict, "insufficient product stock")
			return
		}
		pi.stock -= it.Qty
		if _, err := tx.ExecContext(r.Context(),
			`UPDATE products SET stock = stock - ? WHERE id = ?`,
			it.Qty, it.ProductID,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		orderItems = append(orderItems, OrderItem{
			ProductID:      it.ProductID,
			Qty:            it.Qty,
			UnitPriceCents: pi.priceCents,
		})
		totalCents += it.Qty * pi.priceCents
	}

	itemsJSON, err := json.Marshal(orderItems)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode items")
		return
	}

	res, err := tx.ExecContext(r.Context(),
		`INSERT INTO orders (customer_id, items, total_cents, status) VALUES (?, ?, ?, 'created')`,
		in.CustomerID, string(itemsJSON), totalCents,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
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

func (s *Server) handleListOrders(w http.ResponseWriter, r *http.Request) {
	limit, offset, ok := parsePagination(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid limit or offset")
		return
	}

	q := r.URL.Query()
	var conds []string
	var args []any

	if q.Has("status") {
		st := q.Get("status")
		if !isValidOrderStatus(st) {
			writeError(w, http.StatusBadRequest, "invalid status filter")
			return
		}
		conds = append(conds, "status = ?")
		args = append(args, st)
	}
	if q.Has("customer_id") {
		cid, ok := parseID(q.Get("customer_id"))
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid customer_id filter")
			return
		}
		conds = append(conds, "customer_id = ?")
		args = append(args, cid)
	}

	whereClause := ""
	if len(conds) > 0 {
		whereClause = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM orders`+whereClause, args...).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(r.Context(),
		`SELECT id, customer_id, items, total_cents, status FROM orders`+whereClause+` ORDER BY id ASC LIMIT ? OFFSET ?`,
		queryArgs...,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer rows.Close()

	items := make([]Order, 0)
	for rows.Next() {
		var o Order
		var itemsRaw string
		if err := rows.Scan(&o.ID, &o.CustomerID, &itemsRaw, &o.TotalCents, &o.Status); err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		if err := json.Unmarshal([]byte(itemsRaw), &o.Items); err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		if o.Items == nil {
			o.Items = make([]OrderItem, 0)
		}
		items = append(items, o)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, ListResponse[Order]{Items: items, Total: total})
}

func (s *Server) handleGetOrder(w http.ResponseWriter, r *http.Request, id int64) {
	var o Order
	var itemsRaw string
	err := s.db.QueryRowContext(r.Context(),
		`SELECT id, customer_id, items, total_cents, status FROM orders WHERE id = ?`, id,
	).Scan(&o.ID, &o.CustomerID, &itemsRaw, &o.TotalCents, &o.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if err := json.Unmarshal([]byte(itemsRaw), &o.Items); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if o.Items == nil {
		o.Items = make([]OrderItem, 0)
	}
	writeJSON(w, http.StatusOK, o)
}

type transitionInput struct {
	Status string `json:"status"`
}

func (s *Server) handleTransitionOrder(w http.ResponseWriter, r *http.Request, id int64) {
	var in transitionInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !isValidOrderStatus(in.Status) {
		writeError(w, http.StatusUnprocessableEntity, "unknown order status")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer tx.Rollback()

	var o Order
	var itemsRaw string
	err = tx.QueryRowContext(r.Context(),
		`SELECT id, customer_id, items, total_cents, status FROM orders WHERE id = ?`, id,
	).Scan(&o.ID, &o.CustomerID, &itemsRaw, &o.TotalCents, &o.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if err := json.Unmarshal([]byte(itemsRaw), &o.Items); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	if o.Items == nil {
		o.Items = make([]OrderItem, 0)
	}

	if !canTransitionOrderDirect(o.Status, in.Status) {
		writeError(w, http.StatusConflict, "invalid order status transition")
		return
	}

	if _, err := tx.ExecContext(r.Context(),
		`UPDATE orders SET status = ? WHERE id = ?`, in.Status, id,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	if in.Status == "cancelled" {
		for _, it := range o.Items {
			if _, err := tx.ExecContext(r.Context(),
				`UPDATE products SET stock = stock + ? WHERE id = ?`,
				it.Qty, it.ProductID,
			); err != nil {
				writeError(w, http.StatusInternalServerError, "database error")
				return
			}
		}
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	o.Status = in.Status
	writeJSON(w, http.StatusOK, o)
}

// --- Payments ---

func (s *Server) routePayments(w http.ResponseWriter, r *http.Request, role string, segs []string) {
	switch len(segs) {
	case 2: // /api/payments/:id
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		id, ok := parseID(segs[1])
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid payment id")
			return
		}
		s.handleGetPayment(w, r, id)
	case 3: // /api/payments/:id/transition
		if segs[2] != "transition" {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		if !requireAdmin(w, role) {
			return
		}
		id, ok := parseID(segs[1])
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid payment id")
			return
		}
		s.handleTransitionPayment(w, r, id)
	default:
		writeError(w, http.StatusNotFound, "not found")
	}
}

type createPaymentInput struct {
	AmountCents *int64 `json:"amount_cents"`
}

func (s *Server) handleCreatePayment(w http.ResponseWriter, r *http.Request, orderID int64) {
	var in createPaymentInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer tx.Rollback()

	var orderTotal int64
	var orderStatus string
	err = tx.QueryRowContext(r.Context(),
		`SELECT total_cents, status FROM orders WHERE id = ?`, orderID,
	).Scan(&orderTotal, &orderStatus)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	if orderStatus != "created" {
		writeError(w, http.StatusConflict, "order must be in created status to create payment")
		return
	}

	if in.AmountCents == nil || *in.AmountCents <= 0 || *in.AmountCents != orderTotal {
		writeError(w, http.StatusUnprocessableEntity, "amount_cents must be > 0 and equal to order total_cents")
		return
	}

	res, err := tx.ExecContext(r.Context(),
		`INSERT INTO payments (order_id, amount_cents, status) VALUES (?, ?, 'pending')`,
		orderID, *in.AmountCents,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	paymentID, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	writeJSON(w, http.StatusCreated, Payment{
		ID:          paymentID,
		OrderID:     orderID,
		AmountCents: *in.AmountCents,
		Status:      "pending",
	})
}

func (s *Server) handleGetPayment(w http.ResponseWriter, r *http.Request, id int64) {
	var p Payment
	err := s.db.QueryRowContext(r.Context(),
		`SELECT id, order_id, amount_cents, status FROM payments WHERE id = ?`, id,
	).Scan(&p.ID, &p.OrderID, &p.AmountCents, &p.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "payment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleTransitionPayment(w http.ResponseWriter, r *http.Request, id int64) {
	var in transitionInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !isValidPaymentStatus(in.Status) {
		writeError(w, http.StatusUnprocessableEntity, "unknown payment status")
		return
	}

	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}
	defer tx.Rollback()

	var p Payment
	err = tx.QueryRowContext(r.Context(),
		`SELECT id, order_id, amount_cents, status FROM payments WHERE id = ?`, id,
	).Scan(&p.ID, &p.OrderID, &p.AmountCents, &p.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "payment not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	if !canTransitionPayment(p.Status, in.Status) {
		writeError(w, http.StatusConflict, "invalid payment status transition")
		return
	}

	if in.Status == "captured" {
		var orderStatus string
		err = tx.QueryRowContext(r.Context(),
			`SELECT status FROM orders WHERE id = ?`, p.OrderID,
		).Scan(&orderStatus)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
		if orderStatus != "created" {
			writeError(w, http.StatusConflict, "order is no longer in created status")
			return
		}
		if _, err := tx.ExecContext(r.Context(),
			`UPDATE orders SET status = 'paid' WHERE id = ?`, p.OrderID,
		); err != nil {
			writeError(w, http.StatusInternalServerError, "database error")
			return
		}
	}

	if _, err := tx.ExecContext(r.Context(),
		`UPDATE payments SET status = ? WHERE id = ?`, in.Status, id,
	); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "database error")
		return
	}

	p.Status = in.Status
	writeJSON(w, http.StatusOK, p)
}

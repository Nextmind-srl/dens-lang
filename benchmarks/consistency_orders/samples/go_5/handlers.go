package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

type Server struct {
	db *sql.DB
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// --- Customers ---

func (s *Server) handleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	var req customerRequest
	if err := decodeJSONObject(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, msg := validateName(req.Name)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	email, msg := validateEmail(req.Email)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}

	res, err := s.db.Exec(`INSERT INTO customers (name, email) VALUES (?, ?)`, name, email)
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
		writeError(w, http.StatusInternalServerError, "failed to read created customer id")
		return
	}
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
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to iterate customers")
		return
	}

	writeJSON(w, http.StatusOK, ListResponse[Customer]{Items: items, Total: total})
}

func (s *Server) handleGetCustomer(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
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
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var req customerRequest
	if err := decodeJSONObject(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, msg := validateName(req.Name)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	email, msg := validateEmail(req.Email)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}

	res, err := s.db.Exec(`UPDATE customers SET name = ?, email = ? WHERE id = ?`, name, email, id)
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
		writeError(w, http.StatusInternalServerError, "failed to check customer update")
		return
	}
	if affected == 0 {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	writeJSON(w, http.StatusOK, Customer{ID: id, Name: name, Email: email})
}

// --- Products ---

func (s *Server) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var req productRequest
	if err := decodeJSONObject(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sku, msg := validateSKU(req.SKU)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	name, msg := validateName(req.Name)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	if req.PriceCents == nil || *req.PriceCents <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "price_cents must be an integer > 0")
		return
	}
	if req.Stock == nil || *req.Stock < 0 {
		writeError(w, http.StatusUnprocessableEntity, "stock must be an integer >= 0")
		return
	}

	res, err := s.db.Exec(
		`INSERT INTO products (sku, name, price_cents, stock) VALUES (?, ?, ?, ?)`,
		sku, name, *req.PriceCents, *req.Stock,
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
		writeError(w, http.StatusInternalServerError, "failed to read created product id")
		return
	}
	writeJSON(w, http.StatusCreated, Product{
		ID:         id,
		SKU:        sku,
		Name:       name,
		PriceCents: *req.PriceCents,
		Stock:      *req.Stock,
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
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to iterate products")
		return
	}

	writeJSON(w, http.StatusOK, ListResponse[Product]{Items: items, Total: total})
}

func (s *Server) handleGetProduct(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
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
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var req productRequest
	if err := decodeJSONObject(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sku, msg := validateSKU(req.SKU)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	name, msg := validateName(req.Name)
	if msg != "" {
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}
	if req.PriceCents == nil || *req.PriceCents <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "price_cents must be an integer > 0")
		return
	}
	if req.Stock == nil || *req.Stock < 0 {
		writeError(w, http.StatusUnprocessableEntity, "stock must be an integer >= 0")
		return
	}

	res, err := s.db.Exec(
		`UPDATE products SET sku = ?, name = ?, price_cents = ?, stock = ? WHERE id = ?`,
		sku, name, *req.PriceCents, *req.Stock, id,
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
		writeError(w, http.StatusInternalServerError, "failed to check product update")
		return
	}
	if affected == 0 {
		writeError(w, http.StatusNotFound, "product not found")
		return
	}
	writeJSON(w, http.StatusOK, Product{
		ID:         id,
		SKU:        sku,
		Name:       name,
		PriceCents: *req.PriceCents,
		Stock:      *req.Stock,
	})
}

// --- Orders ---

func (s *Server) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	var req createOrderRequest
	if err := decodeJSONObject(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.CustomerID == nil || *req.CustomerID <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "customer_id must be an integer > 0")
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "items must be a non-empty array")
		return
	}
	for _, it := range req.Items {
		if it.ProductID == nil || *it.ProductID <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "each item product_id must be an integer > 0")
			return
		}
		if it.Qty == nil || *it.Qty <= 0 {
			writeError(w, http.StatusUnprocessableEntity, "each item qty must be an integer > 0")
			return
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	var customerID int64
	if err := tx.QueryRow(`SELECT id FROM customers WHERE id = ?`, *req.CustomerID).Scan(&customerID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "customer not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to verify customer")
		return
	}

	orderItems := make([]OrderItem, 0, len(req.Items))
	var totalCents int64

	for _, it := range req.Items {
		var priceCents, stock int64
		err := tx.QueryRow(`SELECT price_cents, stock FROM products WHERE id = ?`, *it.ProductID).Scan(&priceCents, &stock)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "product not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to fetch product")
			return
		}
		if stock < *it.Qty {
			writeError(w, http.StatusConflict, "insufficient product stock")
			return
		}
		if _, err := tx.Exec(`UPDATE products SET stock = stock - ? WHERE id = ?`, *it.Qty, *it.ProductID); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decrement product stock")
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
		writeError(w, http.StatusInternalServerError, "failed to encode order items")
		return
	}

	res, err := tx.Exec(
		`INSERT INTO orders (customer_id, items_json, total_cents, status) VALUES (?, ?, ?, 'created')`,
		*req.CustomerID, string(itemsJSON), totalCents,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create order")
		return
	}
	orderID, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read created order id")
		return
	}

	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit order transaction")
		return
	}

	writeJSON(w, http.StatusCreated, Order{
		ID:         orderID,
		CustomerID: *req.CustomerID,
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
	var conds []string
	var args []any

	if q.Has("status") {
		st := q.Get("status")
		if !validOrderStatuses[st] {
			writeError(w, http.StatusBadRequest, "invalid status filter")
			return
		}
		conds = append(conds, "status = ?")
		args = append(args, st)
	}

	if q.Has("customer_id") {
		cidStr := q.Get("customer_id")
		cid, err := strconv.ParseInt(cidStr, 10, 64)
		if err != nil || cid <= 0 {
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
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM orders`+whereClause, args...).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count orders")
		return
	}

	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(
		`SELECT id, customer_id, items_json, total_cents, status FROM orders`+whereClause+` ORDER BY id ASC LIMIT ? OFFSET ?`,
		listArgs...,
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
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to iterate orders")
		return
	}

	writeJSON(w, http.StatusOK, ListResponse[Order]{Items: items, Total: total})
}

func (s *Server) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	row := s.db.QueryRow(`SELECT id, customer_id, items_json, total_cents, status FROM orders WHERE id = ?`, id)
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

func (s *Server) handleTransitionOrder(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var req transitionRequest
	if err := decodeJSONObject(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Status == nil || !validOrderStatuses[*req.Status] {
		writeError(w, http.StatusUnprocessableEntity, "invalid target order status")
		return
	}
	target := *req.Status

	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	row := tx.QueryRow(`SELECT id, customer_id, items_json, total_cents, status FROM orders WHERE id = ?`, id)
	o, err := scanOrder(row)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch order")
		return
	}

	if !orderDirectTransitions[o.Status][target] {
		writeError(w, http.StatusConflict, "invalid order status transition")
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

	if _, err := tx.Exec(`UPDATE orders SET status = ? WHERE id = ?`, target, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update order status")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to commit order transition")
		return
	}

	o.Status = target
	writeJSON(w, http.StatusOK, o)
}

// --- Payments ---

func (s *Server) handleCreatePayment(w http.ResponseWriter, r *http.Request) {
	orderID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var req createPaymentRequest
	if err := decodeJSONObject(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var totalCents int64
	var orderStatus string
	err = s.db.QueryRow(`SELECT total_cents, status FROM orders WHERE id = ?`, orderID).Scan(&totalCents, &orderStatus)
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
	if req.AmountCents == nil || *req.AmountCents <= 0 || *req.AmountCents != totalCents {
		writeError(w, http.StatusUnprocessableEntity, "amount_cents must be > 0 and equal to order total_cents")
		return
	}

	res, err := s.db.Exec(
		`INSERT INTO payments (order_id, amount_cents, status) VALUES (?, ?, 'pending')`,
		orderID, *req.AmountCents,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create payment")
		return
	}
	payID, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read created payment id")
		return
	}

	writeJSON(w, http.StatusCreated, Payment{
		ID:          payID,
		OrderID:     orderID,
		AmountCents: *req.AmountCents,
		Status:      "pending",
	})
}

func (s *Server) handleGetPayment(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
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

func (s *Server) handleTransitionPayment(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var req transitionRequest
	if err := decodeJSONObject(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Status == nil || !validPaymentStatuses[*req.Status] {
		writeError(w, http.StatusUnprocessableEntity, "invalid target payment status")
		return
	}
	target := *req.Status

	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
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

	if !paymentTransitions[p.Status][target] {
		writeError(w, http.StatusConflict, "invalid payment status transition")
		return
	}

	if target == "captured" {
		var orderStatus string
		err := tx.QueryRow(`SELECT status FROM orders WHERE id = ?`, p.OrderID).Scan(&orderStatus)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusConflict, "associated order not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to check order status")
			return
		}
		if orderStatus != "created" {
			writeError(w, http.StatusConflict, "order is no longer in created status")
			return
		}
		if _, err := tx.Exec(`UPDATE orders SET status = 'paid' WHERE id = ?`, p.OrderID); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to mark order paid")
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

// --- Scanning helper ---

type rowScanner interface {
	Scan(dest ...any) error
}

func scanOrder(sc rowScanner) (Order, error) {
	var o Order
	var itemsJSON string
	if err := sc.Scan(&o.ID, &o.CustomerID, &itemsJSON, &o.TotalCents, &o.Status); err != nil {
		return Order{}, err
	}
	o.Items = make([]OrderItem, 0)
	if err := json.Unmarshal([]byte(itemsJSON), &o.Items); err != nil {
		return Order{}, err
	}
	return o, nil
}

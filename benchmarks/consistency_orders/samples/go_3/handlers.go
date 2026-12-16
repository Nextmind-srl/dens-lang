package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

type Customer struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type customerInput struct {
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

type productInput struct {
	SKU        string `json:"sku"`
	Name       string `json:"name"`
	PriceCents *int64 `json:"price_cents"`
	Stock      *int64 `json:"stock"`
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

type orderItemInput struct {
	ProductID int64 `json:"product_id"`
	Qty       int64 `json:"qty"`
}

type orderInput struct {
	CustomerID int64            `json:"customer_id"`
	Items      []orderItemInput `json:"items"`
}

type Payment struct {
	ID          int64  `json:"id"`
	OrderID     int64  `json:"order_id"`
	AmountCents int64  `json:"amount_cents"`
	Status      string `json:"status"`
}

type paymentInput struct {
	AmountCents *int64 `json:"amount_cents"`
}

type transitionInput struct {
	Status string `json:"status"`
}

type listResponse[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

func isValidOrderStatus(s string) bool {
	switch s {
	case "created", "paid", "shipped", "delivered", "cancelled":
		return true
	default:
		return false
	}
}

func isValidPaymentStatus(s string) bool {
	switch s {
	case "pending", "authorized", "captured", "failed", "refunded":
		return true
	default:
		return false
	}
}

// --- Customers ---

func (s *Server) handleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	var in customerInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, ok := validateName(in.Name)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "name must be 1..80 non-empty characters")
		return
	}
	if !isValidEmail(in.Email) {
		writeError(w, http.StatusUnprocessableEntity, "invalid email format")
		return
	}

	res, err := s.db.Exec(`INSERT INTO customers (name, email) VALUES (?, ?)`, name, in.Email)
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
	writeJSON(w, http.StatusCreated, Customer{ID: id, Name: name, Email: in.Email})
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
	writeJSON(w, http.StatusOK, listResponse[Customer]{Items: items, Total: total})
}

func (s *Server) handleGetCustomer(w http.ResponseWriter, r *http.Request, id int64) {
	var c Customer
	err := s.db.QueryRow(`SELECT id, name, email FROM customers WHERE id = ?`, id).Scan(&c.ID, &c.Name, &c.Email)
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

func (s *Server) handleUpdateCustomer(w http.ResponseWriter, r *http.Request, id int64) {
	var in customerInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name, ok := validateName(in.Name)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "name must be 1..80 non-empty characters")
		return
	}
	if !isValidEmail(in.Email) {
		writeError(w, http.StatusUnprocessableEntity, "invalid email format")
		return
	}

	res, err := s.db.Exec(`UPDATE customers SET name = ?, email = ? WHERE id = ?`, name, in.Email, id)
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
		writeError(w, http.StatusInternalServerError, "failed to check update result")
		return
	}
	if affected == 0 {
		writeError(w, http.StatusNotFound, "customer not found")
		return
	}
	writeJSON(w, http.StatusOK, Customer{ID: id, Name: name, Email: in.Email})
}

// --- Products ---

func (s *Server) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	var in productInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !isValidSKU(in.SKU) {
		writeError(w, http.StatusUnprocessableEntity, "sku must be 1..64 characters with no whitespace")
		return
	}
	name, ok := validateName(in.Name)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "name must be 1..80 non-empty characters")
		return
	}
	if in.PriceCents == nil || *in.PriceCents <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "price_cents must be > 0")
		return
	}
	if in.Stock == nil || *in.Stock < 0 {
		writeError(w, http.StatusUnprocessableEntity, "stock must be >= 0")
		return
	}

	res, err := s.db.Exec(
		`INSERT INTO products (sku, name, price_cents, stock) VALUES (?, ?, ?, ?)`,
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
	writeJSON(w, http.StatusOK, listResponse[Product]{Items: items, Total: total})
}

func (s *Server) handleGetProduct(w http.ResponseWriter, r *http.Request, id int64) {
	var p Product
	err := s.db.QueryRow(`SELECT id, sku, name, price_cents, stock FROM products WHERE id = ?`, id).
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

func (s *Server) handleUpdateProduct(w http.ResponseWriter, r *http.Request, id int64) {
	var in productInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !isValidSKU(in.SKU) {
		writeError(w, http.StatusUnprocessableEntity, "sku must be 1..64 characters with no whitespace")
		return
	}
	name, ok := validateName(in.Name)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "name must be 1..80 non-empty characters")
		return
	}
	if in.PriceCents == nil || *in.PriceCents <= 0 {
		writeError(w, http.StatusUnprocessableEntity, "price_cents must be > 0")
		return
	}
	if in.Stock == nil || *in.Stock < 0 {
		writeError(w, http.StatusUnprocessableEntity, "stock must be >= 0")
		return
	}

	res, err := s.db.Exec(
		`UPDATE products SET sku = ?, name = ?, price_cents = ?, stock = ? WHERE id = ?`,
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
		writeError(w, http.StatusInternalServerError, "failed to check update result")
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

func (s *Server) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	var in orderInput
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
			writeError(w, http.StatusUnprocessableEntity, "each item must have product_id > 0 and qty > 0")
			return
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	var cid int64
	if err := tx.QueryRow(`SELECT id FROM customers WHERE id = ?`, in.CustomerID).Scan(&cid); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "customer not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to check customer")
		return
	}

	// Verify all referenced products exist first so missing product always returns 404.
	prices := make(map[int64]int64, len(in.Items))
	for _, it := range in.Items {
		if _, seen := prices[it.ProductID]; seen {
			continue
		}
		var priceCents int64
		err := tx.QueryRow(`SELECT price_cents FROM products WHERE id = ?`, it.ProductID).Scan(&priceCents)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "product not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to check product")
			return
		}
		prices[it.ProductID] = priceCents
	}

	// Atomically check and decrement stock for every item (handles duplicate product_id cumulatively).
	orderItems := make([]OrderItem, 0, len(in.Items))
	var totalCents int64
	for _, it := range in.Items {
		res, err := tx.Exec(
			`UPDATE products SET stock = stock - ? WHERE id = ? AND stock >= ?`,
			it.Qty, it.ProductID, it.Qty,
		)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to update product stock")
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

	itemsJSON, err := json.Marshal(orderItems)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode order items")
		return
	}

	res, err := tx.Exec(
		`INSERT INTO orders (customer_id, items_json, total_cents, status) VALUES (?, ?, ?, ?)`,
		in.CustomerID, string(itemsJSON), totalCents, "created",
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
		if !isValidOrderStatus(st) {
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

	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM orders`+where, args...).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count orders")
		return
	}

	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(
		`SELECT id, customer_id, items_json, total_cents, status FROM orders`+where+` ORDER BY id ASC LIMIT ? OFFSET ?`,
		listArgs...,
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list orders")
		return
	}
	defer rows.Close()

	items := make([]Order, 0)
	for rows.Next() {
		var o Order
		var itemsRaw string
		if err := rows.Scan(&o.ID, &o.CustomerID, &itemsRaw, &o.TotalCents, &o.Status); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to scan order")
			return
		}
		if err := json.Unmarshal([]byte(itemsRaw), &o.Items); err != nil {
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
	writeJSON(w, http.StatusOK, listResponse[Order]{Items: items, Total: total})
}

func (s *Server) handleGetOrder(w http.ResponseWriter, r *http.Request, id int64) {
	var o Order
	var itemsRaw string
	err := s.db.QueryRow(`SELECT id, customer_id, items_json, total_cents, status FROM orders WHERE id = ?`, id).
		Scan(&o.ID, &o.CustomerID, &itemsRaw, &o.TotalCents, &o.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch order")
		return
	}
	if err := json.Unmarshal([]byte(itemsRaw), &o.Items); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decode order items")
		return
	}
	if o.Items == nil {
		o.Items = make([]OrderItem, 0)
	}
	writeJSON(w, http.StatusOK, o)
}

func canTransitionOrderDirectly(from, to string) bool {
	switch from {
	case "created":
		// created -> paid is ONLY allowed via payment capture, never directly.
		return to == "cancelled"
	case "paid":
		return to == "shipped" || to == "cancelled"
	case "shipped":
		return to == "delivered"
	default:
		return false
	}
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

	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()

	var o Order
	var itemsRaw string
	err = tx.QueryRow(`SELECT id, customer_id, items_json, total_cents, status FROM orders WHERE id = ?`, id).
		Scan(&o.ID, &o.CustomerID, &itemsRaw, &o.TotalCents, &o.Status)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch order")
		return
	}
	if err := json.Unmarshal([]byte(itemsRaw), &o.Items); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to decode order items")
		return
	}
	if o.Items == nil {
		o.Items = make([]OrderItem, 0)
	}

	if !canTransitionOrderDirectly(o.Status, in.Status) {
		writeError(w, http.StatusConflict, "invalid order status transition")
		return
	}

	if _, err := tx.Exec(`UPDATE orders SET status = ? WHERE id = ?`, in.Status, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update order status")
		return
	}

	if in.Status == "cancelled" {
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

	o.Status = in.Status
	writeJSON(w, http.StatusOK, o)
}

// --- Payments ---

func (s *Server) handleCreatePayment(w http.ResponseWriter, r *http.Request, orderID int64) {
	var in paymentInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	var orderTotal int64
	var orderStatus string
	err := s.db.QueryRow(`SELECT total_cents, status FROM orders WHERE id = ?`, orderID).
		Scan(&orderTotal, &orderStatus)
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

	if in.AmountCents == nil || *in.AmountCents <= 0 || *in.AmountCents != orderTotal {
		writeError(w, http.StatusUnprocessableEntity, "amount_cents must be > 0 and equal order total_cents")
		return
	}

	res, err := s.db.Exec(
		`INSERT INTO payments (order_id, amount_cents, status) VALUES (?, ?, ?)`,
		orderID, *in.AmountCents, "pending",
	)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create payment")
		return
	}
	paymentID, err := res.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retrieve payment id")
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
	err := s.db.QueryRow(`SELECT id, order_id, amount_cents, status FROM payments WHERE id = ?`, id).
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

	if !canTransitionPayment(p.Status, in.Status) {
		writeError(w, http.StatusConflict, "invalid payment status transition")
		return
	}

	if in.Status == "captured" {
		var orderStatus string
		if err := tx.QueryRow(`SELECT status FROM orders WHERE id = ?`, p.OrderID).Scan(&orderStatus); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to fetch order for payment")
			return
		}
		if orderStatus != "created" {
			writeError(w, http.StatusConflict, "order is no longer in created status")
			return
		}
		if _, err := tx.Exec(`UPDATE orders SET status = ? WHERE id = ?`, "paid", p.OrderID); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to mark order paid")
			return
		}
	}

	if _, err := tx.Exec(`UPDATE payments SET status = ? WHERE id = ?`, in.Status, id); err != nil {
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

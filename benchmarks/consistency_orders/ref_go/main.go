package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

type Customer struct {
	Id    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Product struct {
	Id         int    `json:"id"`
	Sku        string `json:"sku"`
	Name       string `json:"name"`
	PriceCents int    `json:"price_cents"`
	Stock      int    `json:"stock"`
}

type OrderItem struct {
	ProductId      int `json:"product_id"`
	Qty            int `json:"qty"`
	UnitPriceCents int `json:"unit_price_cents"`
}

type Order struct {
	Id         int         `json:"id"`
	CustomerId int         `json:"customer_id"`
	Items      []OrderItem `json:"items"`
	TotalCents int         `json:"total_cents"`
	Status     string      `json:"status"`
}

type Payment struct {
	Id          int    `json:"id"`
	OrderId     int    `json:"order_id"`
	AmountCents int    `json:"amount_cents"`
	Status      string `json:"status"`
}

type apiErr struct {
	code int
	msg  string
}

func (e apiErr) Error() string { return e.msg }

var (
	db     *sql.DB
	mu     sync.Mutex
	apiKey = map[string]string{
		"admin-key-1":    "admin",
		"customer-key-1": "customer",
	}
	orderTrans = map[string][]string{
		"created":   {"paid", "cancelled"},
		"paid":      {"shipped", "cancelled"},
		"shipped":   {"delivered"},
		"delivered": {},
		"cancelled": {},
	}
	payTrans = map[string][]string{
		"pending":    {"authorized"},
		"authorized": {"captured", "failed"},
		"captured":   {"refunded"},
		"failed":     {},
		"refunded":   {},
	}
)

func canMove(m map[string][]string, from, to string) bool {
	for _, n := range m[from] {
		if n == to {
			return true
		}
	}
	return false
}

func validEmail(e string) bool {
	if strings.ContainsAny(e, " \t\n\r\v\f") || strings.Count(e, "@") != 1 {
		return false
	}
	at := strings.Index(e, "@")
	d := e[at+1:]
	return at > 0 && len(d) >= 3 && strings.Contains(d[1:len(d)-1], ".")
}

func openDB(path string) error {
	d, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	d.SetMaxOpenConns(1)
	db = d
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS customers (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, email TEXT NOT NULL UNIQUE)`,
		`CREATE TABLE IF NOT EXISTS products (id INTEGER PRIMARY KEY AUTOINCREMENT, sku TEXT NOT NULL UNIQUE, name TEXT NOT NULL, price_cents INTEGER NOT NULL, stock INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS orders (id INTEGER PRIMARY KEY AUTOINCREMENT, customer_id INTEGER NOT NULL, items TEXT NOT NULL, total_cents INTEGER NOT NULL, status TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS payments (id INTEGER PRIMARY KEY AUTOINCREMENT, order_id INTEGER NOT NULL, amount_cents INTEGER NOT NULL, status TEXT NOT NULL)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			return err
		}
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var ae apiErr
	if errors.As(err, &ae) {
		writeJSON(w, ae.code, map[string]string{"error": ae.msg})
		return
	}
	writeJSON(w, 500, map[string]string{"error": err.Error()})
}

func decodeBody(r *http.Request, dst any) error {
	b, err := io.ReadAll(r.Body)
	if err != nil || strings.TrimSpace(string(b)) == "" {
		return apiErr{400, "empty body"}
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return apiErr{400, "invalid JSON"}
	}
	return nil
}

func parseID(r *http.Request) (int, error) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id <= 0 {
		return 0, apiErr{400, "invalid id"}
	}
	return id, nil
}

func parsePage(r *http.Request) (int, int, error) {
	lim, off := 20, 0
	if ls := r.URL.Query().Get("limit"); ls != "" {
		n, err := strconv.Atoi(ls)
		if err != nil || n < 1 || n > 100 {
			return 0, 0, apiErr{400, "invalid limit"}
		}
		lim = n
	}
	if os := r.URL.Query().Get("offset"); os != "" {
		n, err := strconv.Atoi(os)
		if err != nil || n < 0 {
			return 0, 0, apiErr{400, "invalid offset"}
		}
		off = n
	}
	return lim, off, nil
}

func wrap(roles []string, code int, fn func(r *http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if len(roles) > 0 {
			role, ok := apiKey[r.Header.Get("X-API-Key")]
			if !ok {
				writeJSON(w, 401, map[string]string{"error": "unauthorized"})
				return
			}
			allowed := false
			for _, rl := range roles {
				if rl == role {
					allowed = true
				}
			}
			if !allowed {
				writeJSON(w, 403, map[string]string{"error": "forbidden"})
				return
			}
		}
		res, err := fn(r)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, code, res)
	}
}

func main() {
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "orders.db"
	}
	if err := openDB(dbPath); err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", wrap(nil, 200, func(r *http.Request) (any, error) {
		return map[string]string{"status": "ok"}, nil
	}))
	mux.HandleFunc("POST /api/customers", wrap([]string{"admin"}, 201, func(r *http.Request) (any, error) {
		var in Customer
		if err := decodeBody(r, &in); err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.Name) == "" || len(in.Name) > 80 {
			return nil, apiErr{422, "invalid name"}
		}
		if !validEmail(in.Email) {
			return nil, apiErr{422, "invalid email"}
		}
		res, err := db.Exec(`INSERT INTO customers (name, email) VALUES (?, ?)`, in.Name, in.Email)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return nil, apiErr{409, "duplicate email"}
			}
			return nil, err
		}
		id, _ := res.LastInsertId()
		in.Id = int(id)
		return in, nil
	}))
	mux.HandleFunc("GET /api/customers", wrap([]string{"admin", "customer"}, 200, func(r *http.Request) (any, error) {
		lim, off, err := parsePage(r)
		if err != nil {
			return nil, err
		}
		var total int
		_ = db.QueryRow(`SELECT COUNT(*) FROM customers`).Scan(&total)
		rows, err := db.Query(`SELECT id, name, email FROM customers ORDER BY id ASC LIMIT ? OFFSET ?`, lim, off)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []Customer{}
		for rows.Next() {
			var c Customer
			_ = rows.Scan(&c.Id, &c.Name, &c.Email)
			items = append(items, c)
		}
		return map[string]any{"items": items, "total": total}, nil
	}))
	mux.HandleFunc("GET /api/customers/{id}", wrap([]string{"admin", "customer"}, 200, func(r *http.Request) (any, error) {
		id, err := parseID(r)
		if err != nil {
			return nil, err
		}
		var c Customer
		if err := db.QueryRow(`SELECT id, name, email FROM customers WHERE id=?`, id).Scan(&c.Id, &c.Name, &c.Email); err != nil {
			return nil, apiErr{404, "customer not found"}
		}
		return c, nil
	}))
	mux.HandleFunc("PUT /api/customers/{id}", wrap([]string{"admin"}, 200, func(r *http.Request) (any, error) {
		id, err := parseID(r)
		if err != nil {
			return nil, err
		}
		var exists int
		if err := db.QueryRow(`SELECT id FROM customers WHERE id=?`, id).Scan(&exists); err != nil {
			return nil, apiErr{404, "customer not found"}
		}
		var in Customer
		if err := decodeBody(r, &in); err != nil {
			return nil, err
		}
		if strings.TrimSpace(in.Name) == "" || len(in.Name) > 80 {
			return nil, apiErr{422, "invalid name"}
		}
		if !validEmail(in.Email) {
			return nil, apiErr{422, "invalid email"}
		}
		if _, err := db.Exec(`UPDATE customers SET name=?, email=? WHERE id=?`, in.Name, in.Email, id); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return nil, apiErr{409, "duplicate email"}
			}
			return nil, err
		}
		in.Id = id
		return in, nil
	}))
	mux.HandleFunc("POST /api/products", wrap([]string{"admin"}, 201, func(r *http.Request) (any, error) {
		var in struct {
			Sku        string `json:"sku"`
			Name       string `json:"name"`
			PriceCents *int   `json:"price_cents"`
			Stock      *int   `json:"stock"`
		}
		if err := decodeBody(r, &in); err != nil {
			return nil, err
		}
		if len(in.Sku) < 1 || len(in.Sku) > 64 || strings.ContainsAny(in.Sku, " \t\n\r") {
			return nil, apiErr{422, "invalid sku"}
		}
		if strings.TrimSpace(in.Name) == "" || len(in.Name) > 80 {
			return nil, apiErr{422, "invalid name"}
		}
		if in.PriceCents == nil || *in.PriceCents <= 0 {
			return nil, apiErr{422, "invalid price_cents"}
		}
		if in.Stock == nil || *in.Stock < 0 {
			return nil, apiErr{422, "invalid stock"}
		}
		res, err := db.Exec(`INSERT INTO products (sku, name, price_cents, stock) VALUES (?, ?, ?, ?)`, in.Sku, in.Name, *in.PriceCents, *in.Stock)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return nil, apiErr{409, "duplicate sku"}
			}
			return nil, err
		}
		id, _ := res.LastInsertId()
		return Product{Id: int(id), Sku: in.Sku, Name: in.Name, PriceCents: *in.PriceCents, Stock: *in.Stock}, nil
	}))
	mux.HandleFunc("GET /api/products", wrap([]string{"admin", "customer"}, 200, func(r *http.Request) (any, error) {
		lim, off, err := parsePage(r)
		if err != nil {
			return nil, err
		}
		var total int
		_ = db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&total)
		rows, err := db.Query(`SELECT id, sku, name, price_cents, stock FROM products ORDER BY id ASC LIMIT ? OFFSET ?`, lim, off)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []Product{}
		for rows.Next() {
			var p Product
			_ = rows.Scan(&p.Id, &p.Sku, &p.Name, &p.PriceCents, &p.Stock)
			items = append(items, p)
		}
		return map[string]any{"items": items, "total": total}, nil
	}))
	mux.HandleFunc("GET /api/products/{id}", wrap([]string{"admin", "customer"}, 200, func(r *http.Request) (any, error) {
		id, err := parseID(r)
		if err != nil {
			return nil, err
		}
		var p Product
		if err := db.QueryRow(`SELECT id, sku, name, price_cents, stock FROM products WHERE id=?`, id).Scan(&p.Id, &p.Sku, &p.Name, &p.PriceCents, &p.Stock); err != nil {
			return nil, apiErr{404, "product not found"}
		}
		return p, nil
	}))
	mux.HandleFunc("PUT /api/products/{id}", wrap([]string{"admin"}, 200, func(r *http.Request) (any, error) {
		id, err := parseID(r)
		if err != nil {
			return nil, err
		}
		var exists int
		if err := db.QueryRow(`SELECT id FROM products WHERE id=?`, id).Scan(&exists); err != nil {
			return nil, apiErr{404, "product not found"}
		}
		var in struct {
			Sku        string `json:"sku"`
			Name       string `json:"name"`
			PriceCents *int   `json:"price_cents"`
			Stock      *int   `json:"stock"`
		}
		if err := decodeBody(r, &in); err != nil {
			return nil, err
		}
		if len(in.Sku) < 1 || len(in.Sku) > 64 || strings.ContainsAny(in.Sku, " \t\n\r") {
			return nil, apiErr{422, "invalid sku"}
		}
		if strings.TrimSpace(in.Name) == "" || len(in.Name) > 80 {
			return nil, apiErr{422, "invalid name"}
		}
		if in.PriceCents == nil || *in.PriceCents <= 0 {
			return nil, apiErr{422, "invalid price_cents"}
		}
		if in.Stock == nil || *in.Stock < 0 {
			return nil, apiErr{422, "invalid stock"}
		}
		if _, err := db.Exec(`UPDATE products SET sku=?, name=?, price_cents=?, stock=? WHERE id=?`, in.Sku, in.Name, *in.PriceCents, *in.Stock, id); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				return nil, apiErr{409, "duplicate sku"}
			}
			return nil, err
		}
		return Product{Id: id, Sku: in.Sku, Name: in.Name, PriceCents: *in.PriceCents, Stock: *in.Stock}, nil
	}))
	mux.HandleFunc("POST /api/orders", wrap([]string{"admin", "customer"}, 201, func(r *http.Request) (any, error) {
		var in struct {
			CustomerId int `json:"customer_id"`
			Items      []struct {
				ProductId int `json:"product_id"`
				Qty       int `json:"qty"`
			} `json:"items"`
		}
		if err := decodeBody(r, &in); err != nil {
			return nil, err
		}
		if in.CustomerId <= 0 || len(in.Items) == 0 {
			return nil, apiErr{422, "invalid order input"}
		}
		for _, it := range in.Items {
			if it.ProductId <= 0 || it.Qty <= 0 {
				return nil, apiErr{422, "invalid item"}
			}
		}
		tx, err := db.Begin()
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		var cid int
		if err := tx.QueryRow(`SELECT id FROM customers WHERE id=?`, in.CustomerId).Scan(&cid); err != nil {
			return nil, apiErr{404, "customer not found"}
		}
		var orderItems []OrderItem
		total := 0
		for _, it := range in.Items {
			var price, stock int
			if err := tx.QueryRow(`SELECT price_cents, stock FROM products WHERE id=?`, it.ProductId).Scan(&price, &stock); err != nil {
				return nil, apiErr{404, "product not found"}
			}
			if stock < it.Qty {
				return nil, apiErr{409, "insufficient stock"}
			}
			if _, err := tx.Exec(`UPDATE products SET stock = stock - ? WHERE id = ?`, it.Qty, it.ProductId); err != nil {
				return nil, err
			}
			orderItems = append(orderItems, OrderItem{ProductId: it.ProductId, Qty: it.Qty, UnitPriceCents: price})
			total += price * it.Qty
		}
		itemsJSON, _ := json.Marshal(orderItems)
		res, err := tx.Exec(`INSERT INTO orders (customer_id, items, total_cents, status) VALUES (?, ?, ?, 'created')`, in.CustomerId, string(itemsJSON), total)
		if err != nil {
			return nil, err
		}
		id, _ := res.LastInsertId()
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return Order{Id: int(id), CustomerId: in.CustomerId, Items: orderItems, TotalCents: total, Status: "created"}, nil
	}))
	mux.HandleFunc("GET /api/orders", wrap([]string{"admin", "customer"}, 200, func(r *http.Request) (any, error) {
		lim, off, err := parsePage(r)
		if err != nil {
			return nil, err
		}
		st := r.URL.Query().Get("status")
		if st != "" {
			if _, ok := orderTrans[st]; !ok {
				return nil, apiErr{400, "invalid status"}
			}
		}
		var clauses []string
		var args []any
		if st != "" {
			clauses = append(clauses, "status=?")
			args = append(args, st)
		}
		if cs := r.URL.Query().Get("customer_id"); cs != "" {
			cid, err := strconv.Atoi(cs)
			if err != nil || cid <= 0 {
				return nil, apiErr{400, "invalid customer_id"}
			}
			clauses = append(clauses, "customer_id=?")
			args = append(args, cid)
		}
		where := ""
		if len(clauses) > 0 {
			where = " WHERE " + strings.Join(clauses, " AND ")
		}
		var total int
		_ = db.QueryRow(`SELECT COUNT(*) FROM orders`+where, args...).Scan(&total)
		qArgs := append(append([]any{}, args...), lim, off)
		rows, err := db.Query(`SELECT id, customer_id, items, total_cents, status FROM orders`+where+` ORDER BY id ASC LIMIT ? OFFSET ?`, qArgs...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		items := []Order{}
		for rows.Next() {
			var o Order
			var raw string
			_ = rows.Scan(&o.Id, &o.CustomerId, &raw, &o.TotalCents, &o.Status)
			_ = json.Unmarshal([]byte(raw), &o.Items)
			items = append(items, o)
		}
		return map[string]any{"items": items, "total": total}, nil
	}))
	mux.HandleFunc("GET /api/orders/{id}", wrap([]string{"admin", "customer"}, 200, func(r *http.Request) (any, error) {
		id, err := parseID(r)
		if err != nil {
			return nil, err
		}
		var o Order
		var raw string
		if err := db.QueryRow(`SELECT id, customer_id, items, total_cents, status FROM orders WHERE id=?`, id).Scan(&o.Id, &o.CustomerId, &raw, &o.TotalCents, &o.Status); err != nil {
			return nil, apiErr{404, "order not found"}
		}
		_ = json.Unmarshal([]byte(raw), &o.Items)
		return o, nil
	}))
	mux.HandleFunc("POST /api/orders/{id}/transition", wrap([]string{"admin"}, 200, func(r *http.Request) (any, error) {
		id, err := parseID(r)
		if err != nil {
			return nil, err
		}
		var in struct {
			Status string `json:"status"`
		}
		if err := decodeBody(r, &in); err != nil {
			return nil, err
		}
		if _, ok := orderTrans[in.Status]; !ok {
			return nil, apiErr{422, "unknown status"}
		}
		if in.Status == "paid" {
			return nil, apiErr{409, "paid transition only allowed via payment capture"}
		}
		tx, err := db.Begin()
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		var o Order
		var raw string
		if err := tx.QueryRow(`SELECT id, customer_id, items, total_cents, status FROM orders WHERE id=?`, id).Scan(&o.Id, &o.CustomerId, &raw, &o.TotalCents, &o.Status); err != nil {
			return nil, apiErr{404, "order not found"}
		}
		_ = json.Unmarshal([]byte(raw), &o.Items)
		if !canMove(orderTrans, o.Status, in.Status) {
			return nil, apiErr{409, "invalid order transition"}
		}
		if in.Status == "cancelled" {
			for _, it := range o.Items {
				if _, err := tx.Exec(`UPDATE products SET stock = stock + ? WHERE id = ?`, it.Qty, it.ProductId); err != nil {
					return nil, err
				}
			}
		}
		if _, err := tx.Exec(`UPDATE orders SET status=? WHERE id=?`, in.Status, id); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		o.Status = in.Status
		return o, nil
	}))
	mux.HandleFunc("POST /api/orders/{id}/payments", wrap([]string{"admin", "customer"}, 201, func(r *http.Request) (any, error) {
		oid, err := parseID(r)
		if err != nil {
			return nil, err
		}
		var in struct {
			AmountCents int `json:"amount_cents"`
		}
		if err := decodeBody(r, &in); err != nil {
			return nil, err
		}
		var total int
		var st string
		if err := db.QueryRow(`SELECT total_cents, status FROM orders WHERE id=?`, oid).Scan(&total, &st); err != nil {
			return nil, apiErr{404, "order not found"}
		}
		if st != "created" {
			return nil, apiErr{409, "order is not in created status"}
		}
		if in.AmountCents <= 0 || in.AmountCents != total {
			return nil, apiErr{422, "amount_cents must equal order total_cents"}
		}
		res, err := db.Exec(`INSERT INTO payments (order_id, amount_cents, status) VALUES (?, ?, 'pending')`, oid, in.AmountCents)
		if err != nil {
			return nil, err
		}
		id, _ := res.LastInsertId()
		return Payment{Id: int(id), OrderId: oid, AmountCents: in.AmountCents, Status: "pending"}, nil
	}))
	mux.HandleFunc("GET /api/payments/{id}", wrap([]string{"admin", "customer"}, 200, func(r *http.Request) (any, error) {
		id, err := parseID(r)
		if err != nil {
			return nil, err
		}
		var p Payment
		if err := db.QueryRow(`SELECT id, order_id, amount_cents, status FROM payments WHERE id=?`, id).Scan(&p.Id, &p.OrderId, &p.AmountCents, &p.Status); err != nil {
			return nil, apiErr{404, "payment not found"}
		}
		return p, nil
	}))
	mux.HandleFunc("POST /api/payments/{id}/transition", wrap([]string{"admin"}, 200, func(r *http.Request) (any, error) {
		id, err := parseID(r)
		if err != nil {
			return nil, err
		}
		var in struct {
			Status string `json:"status"`
		}
		if err := decodeBody(r, &in); err != nil {
			return nil, err
		}
		if _, ok := payTrans[in.Status]; !ok {
			return nil, apiErr{422, "unknown payment status"}
		}
		tx, err := db.Begin()
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		var p Payment
		if err := tx.QueryRow(`SELECT id, order_id, amount_cents, status FROM payments WHERE id=?`, id).Scan(&p.Id, &p.OrderId, &p.AmountCents, &p.Status); err != nil {
			return nil, apiErr{404, "payment not found"}
		}
		if !canMove(payTrans, p.Status, in.Status) {
			return nil, apiErr{409, "invalid payment transition"}
		}
		if in.Status == "captured" {
			var ost string
			if err := tx.QueryRow(`SELECT status FROM orders WHERE id=?`, p.OrderId).Scan(&ost); err != nil || ost != "created" {
				return nil, apiErr{409, "order is not in created status"}
			}
			if _, err := tx.Exec(`UPDATE orders SET status='paid' WHERE id=?`, p.OrderId); err != nil {
				return nil, err
			}
		}
		if _, err := tx.Exec(`UPDATE payments SET status=? WHERE id=?`, in.Status, id); err != nil {
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		p.Status = in.Status
		return p, nil
	}))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	fmt.Println("ref_go listening on :" + port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

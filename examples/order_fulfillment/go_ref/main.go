package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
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

type OrderStatus string

const (
	Pending   OrderStatus = "Pending"
	Paid      OrderStatus = "Paid"
	Shipped   OrderStatus = "Shipped"
	Delivered OrderStatus = "Delivered"
	Cancelled OrderStatus = "Cancelled"
	Refunded  OrderStatus = "Refunded"
)

var validTransitions = map[OrderStatus][]OrderStatus{
	Pending:   {Paid, Cancelled},
	Paid:      {Shipped, Refunded},
	Shipped:   {Delivered},
	Delivered: {},
	Cancelled: {},
	Refunded:  {},
}

func (s OrderStatus) Valid() bool {
	_, ok := validTransitions[s]
	return ok
}

func (s OrderStatus) CanTransition(to OrderStatus) error {
	for _, next := range validTransitions[s] {
		if next == to {
			return nil
		}
	}
	return fmt.Errorf("CONFLICT: invalid OrderStatus transition: %s -> %s", s, to)
}

type Product struct {
	Id         int    `json:"id"`
	Sku        string `json:"sku"`
	Name       string `json:"name"`
	PriceCents int    `json:"price_cents"`
	Stock      int    `json:"stock"`
}

type Order struct {
	Id            int         `json:"id"`
	CustomerEmail string      `json:"customer_email"`
	ProductId     int         `json:"product_id"`
	Quantity      int         `json:"quantity"`
	TotalCents    int         `json:"total_cents"`
	Status        OrderStatus `json:"status"`
	PaymentRef    string      `json:"payment_ref"`
	TrackingCode  string      `json:"tracking_code"`
}

type OrderEvent struct {
	Id         int    `json:"id"`
	OrderId    int    `json:"order_id"`
	FromStatus string `json:"from_status"`
	ToStatus   string `json:"to_status"`
	Note       string `json:"note"`
}

type OrderSummary struct {
	Status     string `json:"status"`
	Count      int    `json:"count"`
	TotalCents int    `json:"total_cents"`
}

type TokenIn struct {
	Username string `json:"username"`
}

type ProductIn struct {
	Sku        string `json:"sku"`
	Name       string `json:"name"`
	PriceCents int    `json:"price_cents"`
	Stock      *int   `json:"stock"`
}

type OrderIn struct {
	CustomerEmail string `json:"customer_email"`
	ProductId     int    `json:"product_id"`
	Quantity      int    `json:"quantity"`
}

type PayIn struct {
	PaymentRef string `json:"payment_ref"`
}

type ShipIn struct {
	TrackingCode string `json:"tracking_code"`
}

type httpErr struct {
	status int
	msg    string
}

func (e httpErr) Error() string { return e.msg }

var (
	db        *sql.DB
	mu        sync.RWMutex
	jwtSecret = "dev-secret"
)

func init() {
	if s := os.Getenv("JWT_SECRET"); s != "" {
		jwtSecret = s
	}
}

func openDB(path string) error {
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	if path == ":memory:" {
		dsn = "file::memory:?cache=shared"
	}
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	d.SetMaxOpenConns(1)
	db = d
	schema := []string{
		`CREATE TABLE IF NOT EXISTS products (id INTEGER PRIMARY KEY AUTOINCREMENT, sku TEXT NOT NULL, name TEXT NOT NULL, price_cents INTEGER NOT NULL, stock INTEGER NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS orders (id INTEGER PRIMARY KEY AUTOINCREMENT, customer_email TEXT NOT NULL, product_id INTEGER NOT NULL, quantity INTEGER NOT NULL, total_cents INTEGER NOT NULL, status TEXT NOT NULL, payment_ref TEXT NOT NULL, tracking_code TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS order_events (id INTEGER PRIMARY KEY AUTOINCREMENT, order_id INTEGER NOT NULL, from_status TEXT NOT NULL, to_status TEXT NOT NULL, note TEXT NOT NULL)`,
	}
	for _, stmt := range schema {
		if _, err := db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

func signToken(uid string) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payBytes, _ := json.Marshal(map[string]string{"sub": uid, "role": "USER"})
	pay := base64.RawURLEncoding.EncodeToString(payBytes)
	mac := hmac.New(sha256.New, []byte(jwtSecret))
	mac.Write([]byte(hdr + "." + pay))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return hdr + "." + pay + "." + sig
}

func verifyAuth(r *http.Request) (string, error) {
	h := r.Header.Get("Authorization")
	var tok string
	if strings.HasPrefix(h, "Bearer ") {
		tok = strings.TrimPrefix(h, "Bearer ")
	} else if strings.HasPrefix(h, "Token ") {
		tok = strings.TrimPrefix(h, "Token ")
	} else {
		return "", httpErr{401, "missing authorization token"}
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return "", httpErr{401, "invalid token"}
	}
	mac := hmac.New(sha256.New, []byte(jwtSecret))
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return "", httpErr{401, "invalid token signature"}
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", httpErr{401, "invalid token payload"}
	}
	var claims map[string]string
	if err := json.Unmarshal(raw, &claims); err != nil || claims["sub"] == "" {
		return "", httpErr{401, "invalid token claims"}
	}
	return claims["sub"], nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status != http.StatusNoContent {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func writeErr(w http.ResponseWriter, err error) {
	var he httpErr
	if errors.As(err, &he) {
		writeJSON(w, he.status, map[string]string{"error": he.msg})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
}

func decodeJSON(r *http.Request, dst any) error {
	raw, err := io.ReadAll(r.Body)
	s := strings.TrimSpace(string(raw))
	if err != nil || s == "" || !strings.HasPrefix(s, "{") {
		return httpErr{400, "body: must be a JSON object"}
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return httpErr{400, "body: invalid JSON"}
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return httpErr{400, "body: trailing data"}
	}
	return nil
}

func parseNote(r *http.Request) (string, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return "", httpErr{400, "body: read error"}
	}
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return "", nil
	}
	if !strings.HasPrefix(s, "{") {
		return "", httpErr{400, "body: must be a JSON object"}
	}
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(s))
	if err := dec.Decode(&m); err != nil {
		return "", httpErr{400, "body: invalid JSON"}
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return "", httpErr{400, "body: trailing data"}
	}
	for k := range m {
		if k != "note" {
			return "", httpErr{400, "body: unknown field"}
		}
	}
	v, hasNote := m["note"]
	if !hasNote {
		return "", nil
	}
	note, ok := v.(string)
	if !ok {
		return "", httpErr{400, "note: must be a string"}
	}
	if len(note) > 200 {
		return "", httpErr{400, "note: max 200 chars"}
	}
	return note, nil
}

func parseId(r *http.Request) (int, error) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 || id > 1000000 {
		return 0, httpErr{400, "id: must be an integer in 1..1000000"}
	}
	return id, nil
}

func noSpace(v string, maxLen int) bool {
	return len(v) > 0 && len(v) <= maxLen && !strings.ContainsAny(v, " \t\n\r\v\f")
}

func validEmail(e string) bool {
	if strings.ContainsAny(e, " \t\n\r\v\f") || strings.Count(e, "@") != 1 {
		return false
	}
	at := strings.Index(e, "@")
	d := e[at+1:]
	return at > 0 && len(d) >= 3 && strings.Contains(d[1:len(d)-1], ".")
}

func getProductDB(id int) (Product, error) {
	var p Product
	err := db.QueryRow(`SELECT id, sku, name, price_cents, stock FROM products WHERE id = ?`, id).
		Scan(&p.Id, &p.Sku, &p.Name, &p.PriceCents, &p.Stock)
	return p, err
}

func saveProductTx(tx *sql.Tx, p Product) (Product, error) {
	if p.Id == 0 {
		res, err := tx.Exec(`INSERT INTO products (sku, name, price_cents, stock) VALUES (?, ?, ?, ?)`, p.Sku, p.Name, p.PriceCents, p.Stock)
		if err != nil {
			return p, err
		}
		id, _ := res.LastInsertId()
		p.Id = int(id)
		return p, nil
	}
	_, err := tx.Exec(`UPDATE products SET sku=?, name=?, price_cents=?, stock=? WHERE id=?`, p.Sku, p.Name, p.PriceCents, p.Stock, p.Id)
	return p, err
}

func getOrderDB(id int) (Order, error) {
	var o Order
	err := db.QueryRow(`SELECT id, customer_email, product_id, quantity, total_cents, status, payment_ref, tracking_code FROM orders WHERE id = ?`, id).
		Scan(&o.Id, &o.CustomerEmail, &o.ProductId, &o.Quantity, &o.TotalCents, &o.Status, &o.PaymentRef, &o.TrackingCode)
	return o, err
}

func saveOrderTx(tx *sql.Tx, o Order) (Order, error) {
	if o.Id == 0 {
		res, err := tx.Exec(`INSERT INTO orders (customer_email, product_id, quantity, total_cents, status, payment_ref, tracking_code) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			o.CustomerEmail, o.ProductId, o.Quantity, o.TotalCents, string(o.Status), o.PaymentRef, o.TrackingCode)
		if err != nil {
			return o, err
		}
		id, _ := res.LastInsertId()
		o.Id = int(id)
		return o, nil
	}
	_, err := tx.Exec(`UPDATE orders SET customer_email=?, product_id=?, quantity=?, total_cents=?, status=?, payment_ref=?, tracking_code=? WHERE id=?`,
		o.CustomerEmail, o.ProductId, o.Quantity, o.TotalCents, string(o.Status), o.PaymentRef, o.TrackingCode, o.Id)
	return o, err
}

func saveEventTx(tx *sql.Tx, ev OrderEvent) error {
	_, err := tx.Exec(`INSERT INTO order_events (order_id, from_status, to_status, note) VALUES (?, ?, ?, ?)`,
		ev.OrderId, ev.FromStatus, ev.ToStatus, ev.Note)
	return err
}

func wrap(auth bool, isRead bool, status int, fn func(r *http.Request, uid string) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if isRead {
			mu.RLock()
			defer mu.RUnlock()
		} else {
			mu.Lock()
			defer mu.Unlock()
		}
		uid := ""
		if auth {
			u, err := verifyAuth(r)
			if err != nil {
				writeErr(w, err)
				return
			}
			uid = u
		}
		res, err := fn(r, uid)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, status, res)
	}
}

func issueToken(r *http.Request, _ string) (any, error) {
	var in TokenIn
	if err := decodeJSON(r, &in); err != nil {
		return nil, err
	}
	if !noSpace(in.Username, 64) {
		return nil, httpErr{422, "username: required without whitespace (max 64)"}
	}
	return map[string]string{"token": signToken(in.Username)}, nil
}

func createProduct(r *http.Request, _ string) (any, error) {
	var in ProductIn
	if err := decodeJSON(r, &in); err != nil {
		return nil, err
	}
	if !noSpace(in.Sku, 64) {
		return nil, httpErr{422, "sku: no whitespace, max 64 chars"}
	}
	if strings.TrimSpace(in.Name) == "" || len(in.Name) > 120 {
		return nil, httpErr{422, "name: required, max 120 chars"}
	}
	if in.PriceCents < 1 || in.PriceCents > 100000000 {
		return nil, httpErr{422, "price_cents: out of range"}
	}
	if in.Stock == nil || *in.Stock < 0 || *in.Stock > 1000000 {
		return nil, httpErr{422, "stock: out of range"}
	}
	res, err := db.Exec(`INSERT INTO products (sku, name, price_cents, stock) VALUES (?, ?, ?, ?)`, in.Sku, in.Name, in.PriceCents, *in.Stock)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return Product{Id: int(id), Sku: in.Sku, Name: in.Name, PriceCents: in.PriceCents, Stock: *in.Stock}, nil
}

func listProducts(_ *http.Request, _ string) (any, error) {
	rows, err := db.Query(`SELECT id, sku, name, price_cents, stock FROM products ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Product{}
	for rows.Next() {
		var p Product
		if err := rows.Scan(&p.Id, &p.Sku, &p.Name, &p.PriceCents, &p.Stock); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func getProduct(r *http.Request, _ string) (any, error) {
	id, err := parseId(r)
	if err != nil {
		return nil, err
	}
	p, err := getProductDB(id)
	if err != nil {
		return nil, httpErr{404, "product: not found"}
	}
	return p, nil
}

func createOrder(r *http.Request, uid string) (any, error) {
	var in OrderIn
	if err := decodeJSON(r, &in); err != nil {
		return nil, err
	}
	if !validEmail(in.CustomerEmail) || len(in.CustomerEmail) > 120 || in.ProductId < 1 || in.ProductId > 1000000 || in.Quantity < 1 || in.Quantity > 1000 {
		return nil, httpErr{422, "order: invalid fields"}
	}
	p, err := getProductDB(in.ProductId)
	if err != nil {
		return nil, httpErr{404, "product: not found"}
	}
	if p.Stock < in.Quantity {
		return nil, httpErr{409, "product: insufficient stock"}
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	p.Stock -= in.Quantity
	if _, err := saveProductTx(tx, p); err != nil {
		return nil, err
	}
	o := Order{CustomerEmail: in.CustomerEmail, ProductId: p.Id, Quantity: in.Quantity, TotalCents: p.PriceCents * in.Quantity, Status: Pending}
	created, err := saveOrderTx(tx, o)
	if err != nil {
		return nil, err
	}
	if err := saveEventTx(tx, OrderEvent{OrderId: created.Id, FromStatus: "", ToStatus: string(Pending), Note: "order created by " + uid}); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

func listOrders(r *http.Request, _ string) (any, error) {
	q := r.URL.Query()
	st := q.Get("status")
	_, hasSt := q["status"]
	if hasSt && !OrderStatus(st).Valid() {
		return nil, httpErr{400, "status: invalid order status"}
	}
	rows, err := db.Query(`SELECT id, customer_email, product_id, quantity, total_cents, status, payment_ref, tracking_code FROM orders ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		var o Order
		if err := rows.Scan(&o.Id, &o.CustomerEmail, &o.ProductId, &o.Quantity, &o.TotalCents, &o.Status, &o.PaymentRef, &o.TrackingCode); err != nil {
			return nil, err
		}
		if st == "" || o.Status == OrderStatus(st) {
			out = append(out, o)
		}
	}
	return out, nil
}

func getOrder(r *http.Request, _ string) (any, error) {
	id, err := parseId(r)
	if err != nil {
		return nil, err
	}
	o, err := getOrderDB(id)
	if err != nil {
		return nil, httpErr{404, "order: not found"}
	}
	rows, err := db.Query(`SELECT id, order_id, from_status, to_status, note FROM order_events WHERE order_id = ? ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	evs := []OrderEvent{}
	for rows.Next() {
		var ev OrderEvent
		if err := rows.Scan(&ev.Id, &ev.OrderId, &ev.FromStatus, &ev.ToStatus, &ev.Note); err != nil {
			return nil, err
		}
		evs = append(evs, ev)
	}
	return map[string]any{"order": o, "events": evs}, nil
}

func transitionOrder(id int, target OrderStatus, payRef, trackCode, note string, restoreStock bool) (Order, error) {
	o, err := getOrderDB(id)
	if err != nil {
		return o, httpErr{404, "order: not found"}
	}
	if err := o.Status.CanTransition(target); err != nil {
		return o, httpErr{409, err.Error()}
	}
	var prod Product
	if restoreStock {
		prod, err = getProductDB(o.ProductId)
		if err != nil {
			return o, err
		}
	}
	from := string(o.Status)
	o.Status = target
	if payRef != "" {
		o.PaymentRef = payRef
	}
	if trackCode != "" {
		o.TrackingCode = trackCode
	}
	tx, err := db.Begin()
	if err != nil {
		return o, err
	}
	defer tx.Rollback()
	if restoreStock {
		prod.Stock += o.Quantity
		if _, err := saveProductTx(tx, prod); err != nil {
			return o, err
		}
	}
	updated, err := saveOrderTx(tx, o)
	if err != nil {
		return o, err
	}
	if err := saveEventTx(tx, OrderEvent{OrderId: updated.Id, FromStatus: from, ToStatus: string(target), Note: note}); err != nil {
		return o, err
	}
	if err := tx.Commit(); err != nil {
		return o, err
	}
	return updated, nil
}

func payOrder(r *http.Request, _ string) (any, error) {
	id, err := parseId(r)
	if err != nil {
		return nil, err
	}
	var in PayIn
	if err := decodeJSON(r, &in); err != nil {
		return nil, err
	}
	if !noSpace(in.PaymentRef, 64) {
		return nil, httpErr{422, "payment_ref: required without whitespace (max 64)"}
	}
	return transitionOrder(id, Paid, in.PaymentRef, "", "paid: "+in.PaymentRef, false)
}

func shipOrder(r *http.Request, _ string) (any, error) {
	id, err := parseId(r)
	if err != nil {
		return nil, err
	}
	var in ShipIn
	if err := decodeJSON(r, &in); err != nil {
		return nil, err
	}
	if !noSpace(in.TrackingCode, 64) {
		return nil, httpErr{422, "tracking_code: required without whitespace (max 64)"}
	}
	return transitionOrder(id, Shipped, "", in.TrackingCode, "shipped: "+in.TrackingCode, false)
}

func deliverOrder(r *http.Request, _ string) (any, error) {
	id, err := parseId(r)
	if err != nil {
		return nil, err
	}
	note, err := parseNote(r)
	if err != nil {
		return nil, err
	}
	return transitionOrder(id, Delivered, "", "", note, false)
}

func cancelOrder(r *http.Request, _ string) (any, error) {
	id, err := parseId(r)
	if err != nil {
		return nil, err
	}
	note, err := parseNote(r)
	if err != nil {
		return nil, err
	}
	return transitionOrder(id, Cancelled, "", "", note, true)
}

func refundOrder(r *http.Request, _ string) (any, error) {
	id, err := parseId(r)
	if err != nil {
		return nil, err
	}
	note, err := parseNote(r)
	if err != nil {
		return nil, err
	}
	return transitionOrder(id, Refunded, "", "", note, true)
}

func reportSummary(_ *http.Request, _ string) (any, error) {
	rows, err := db.Query(`SELECT status, COUNT(*), COALESCE(SUM(total_cents), 0) FROM orders GROUP BY status ORDER BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byStatus := []OrderSummary{}
	totalOrders, totalCents := 0, 0
	for rows.Next() {
		var s OrderSummary
		if err := rows.Scan(&s.Status, &s.Count, &s.TotalCents); err != nil {
			return nil, err
		}
		byStatus = append(byStatus, s)
		totalOrders += s.Count
		totalCents += s.TotalCents
	}
	return map[string]any{"by_status": byStatus, "total_orders": totalOrders, "total_cents": totalCents}, nil
}

func registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/token", wrap(false, false, 200, issueToken))
	mux.HandleFunc("POST /api/products", wrap(true, false, 201, createProduct))
	mux.HandleFunc("GET /api/products", wrap(false, true, 200, listProducts))
	mux.HandleFunc("GET /api/products/{id}", wrap(false, true, 200, getProduct))
	mux.HandleFunc("POST /api/orders", wrap(true, false, 201, createOrder))
	mux.HandleFunc("GET /api/orders", wrap(true, true, 200, listOrders))
	mux.HandleFunc("GET /api/orders/{id}", wrap(true, true, 200, getOrder))
	mux.HandleFunc("POST /api/orders/{id}/pay", wrap(true, false, 200, payOrder))
	mux.HandleFunc("POST /api/orders/{id}/ship", wrap(true, false, 200, shipOrder))
	mux.HandleFunc("POST /api/orders/{id}/deliver", wrap(true, false, 200, deliverOrder))
	mux.HandleFunc("POST /api/orders/{id}/cancel", wrap(true, false, 200, cancelOrder))
	mux.HandleFunc("POST /api/orders/{id}/refund", wrap(true, false, 200, refundOrder))
	mux.HandleFunc("GET /api/reports/summary", wrap(true, true, 200, reportSummary))
}

func main() {
	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = ":memory:"
	}
	if err := openDB(dbPath); err != nil {
		log.Fatal(err)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8086"
	}
	mux := http.NewServeMux()
	registerRoutes(mux)
	fmt.Println("order_fulfillment (go) listening on :" + port)
	log.Fatal(http.ListenAndServe(":"+port, mux))
}

package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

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

// Validation helpers

func validateName(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(trimmed)
	if n < 1 || n > 80 {
		return "", false
	}
	return trimmed, true
}

func validateEmail(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) {
			return false
		}
	}
	parts := strings.Split(s, "@")
	if len(parts) != 2 {
		return false
	}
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
	if strings.Contains(domain, "..") {
		return false
	}
	return true
}

func validateSKU(s string) bool {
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

// Order FSM

var validOrderStatuses = map[string]bool{
	"created":   true,
	"paid":      true,
	"shipped":   true,
	"delivered": true,
	"cancelled": true,
}

func isValidOrderStatus(s string) bool {
	return validOrderStatuses[s]
}

// canTransitionOrderDirect checks transitions allowed via POST /api/orders/:id/transition.
// Note: created -> paid is forbidden here and happens ONLY via payment capture.
func canTransitionOrderDirect(from, to string) bool {
	switch from {
	case "created":
		return to == "cancelled"
	case "paid":
		return to == "shipped" || to == "cancelled"
	case "shipped":
		return to == "delivered"
	default:
		return false
	}
}

// Payment FSM

var validPaymentStatuses = map[string]bool{
	"pending":    true,
	"authorized": true,
	"captured":   true,
	"failed":     true,
	"refunded":   true,
}

func isValidPaymentStatus(s string) bool {
	return validPaymentStatuses[s]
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

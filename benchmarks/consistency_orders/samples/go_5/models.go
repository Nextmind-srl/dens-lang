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

type customerRequest struct {
	Name  *string `json:"name"`
	Email *string `json:"email"`
}

type productRequest struct {
	SKU        *string `json:"sku"`
	Name       *string `json:"name"`
	PriceCents *int64  `json:"price_cents"`
	Stock      *int64  `json:"stock"`
}

type createOrderItemRequest struct {
	ProductID *int64 `json:"product_id"`
	Qty       *int64 `json:"qty"`
}

type createOrderRequest struct {
	CustomerID *int64                   `json:"customer_id"`
	Items      []createOrderItemRequest `json:"items"`
}

type transitionRequest struct {
	Status *string `json:"status"`
}

type createPaymentRequest struct {
	AmountCents *int64 `json:"amount_cents"`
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

// orderDirectTransitions defines allowed transitions via POST /api/orders/:id/transition.
// Note: created -> paid is intentionally excluded (must happen via payment capture).
var orderDirectTransitions = map[string]map[string]bool{
	"created": {
		"cancelled": true,
	},
	"paid": {
		"shipped":   true,
		"cancelled": true,
	},
	"shipped": {
		"delivered": true,
	},
}

var paymentTransitions = map[string]map[string]bool{
	"pending": {
		"authorized": true,
	},
	"authorized": {
		"captured": true,
		"failed":   true,
	},
	"captured": {
		"refunded": true,
	},
}

func hasWhitespace(s string) bool {
	for _, r := range s {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func validateName(name *string) (string, string) {
	if name == nil {
		return "", "name is required"
	}
	trimmed := strings.TrimSpace(*name)
	n := utf8.RuneCountInString(trimmed)
	if n < 1 || n > 80 {
		return "", "name must be 1..80 non-empty characters"
	}
	return trimmed, ""
}

func validateEmail(email *string) (string, string) {
	if email == nil {
		return "", "email is required"
	}
	e := *email
	if e == "" || hasWhitespace(e) {
		return "", "email must be a valid email address"
	}
	parts := strings.Split(e, "@")
	if len(parts) != 2 {
		return "", "email must contain exactly one @"
	}
	local, domain := parts[0], parts[1]
	if local == "" || domain == "" {
		return "", "email must have non-empty local and domain parts"
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "", "email domain must contain a dot not at start or end"
	}
	return e, ""
}

func validateSKU(sku *string) (string, string) {
	if sku == nil {
		return "", "sku is required"
	}
	s := *sku
	n := utf8.RuneCountInString(s)
	if n < 1 || n > 64 || hasWhitespace(s) {
		return "", "sku must be 1..64 characters with no whitespace"
	}
	return s, ""
}

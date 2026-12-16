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

type CustomerInput struct {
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

type ProductInput struct {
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

type OrderItemInput struct {
	ProductID int64 `json:"product_id"`
	Qty       int64 `json:"qty"`
}

type OrderInput struct {
	CustomerID int64            `json:"customer_id"`
	Items      []OrderItemInput `json:"items"`
}

type Payment struct {
	ID          int64  `json:"id"`
	OrderID     int64  `json:"order_id"`
	AmountCents int64  `json:"amount_cents"`
	Status      string `json:"status"`
}

type PaymentInput struct {
	AmountCents *int64 `json:"amount_cents"`
}

type TransitionInput struct {
	Status string `json:"status"`
}

type ListResponse[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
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

func containsWhitespace(s string) bool {
	for _, r := range s {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func validateName(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(trimmed)
	if n < 1 || n > 80 {
		return "", "name must be between 1 and 80 characters"
	}
	return trimmed, ""
}

func validateEmail(email string) string {
	if email == "" || containsWhitespace(email) {
		return "email must be a valid non-empty email address without whitespace"
	}
	if strings.Count(email, "@") != 1 {
		return "email must contain exactly one @"
	}
	parts := strings.SplitN(email, "@", 2)
	local, domain := parts[0], parts[1]
	if local == "" || domain == "" {
		return "email must have non-empty local and domain parts"
	}
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return "email domain must contain a valid dot"
	}
	return ""
}

func validateSKU(sku string) string {
	if sku == "" || containsWhitespace(sku) {
		return "sku must be non-empty and contain no whitespace"
	}
	if utf8.RuneCountInString(sku) > 64 {
		return "sku must be at most 64 characters"
	}
	return ""
}

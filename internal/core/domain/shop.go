// Package shop defines the domain and the storage contract.
package shop

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"
)

var (
	ErrInvalid       = errors.New("invalid input")
	ErrNotFound      = errors.New("not found")
	ErrStock         = errors.New("insufficient stock")
	ErrConflict      = errors.New("idempotency key already used with different items")
	ErrProductExists = errors.New("product already exists")
	ErrLease         = errors.New("event lease lost")
)

type Product struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Price int64  `json:"price_cents"`
	Stock int    `json:"stock"`
}

type Item struct {
	ProductID string `json:"product_id" validate:"required,max=80"`
	Quantity  int    `json:"quantity" validate:"min=1,max=1000"`
}

type Line struct {
	Item
	UnitPrice int64 `json:"unit_price_cents"`
}

type Order struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	Items     []Line    `json:"items"`
	Total     int64     `json:"total_cents"`
	CreatedAt time.Time `json:"created_at"`
}

type Event struct {
	ID         string `json:"id"`
	OrderID    string `json:"order_id"`
	Attempts   int    `json:"attempts"`
	LeaseToken string `json:"-"`
}

type Stats struct {
	Pending    int `json:"pending"`
	Processing int `json:"processing"`
	Delivered  int `json:"delivered"`
	Dead       int `json:"dead"`
}

type Store interface {
	ListProducts(context.Context) ([]Product, error)
	CreateProduct(context.Context, Product) error
	Cart(context.Context, string) ([]Item, error)
	SetCart(context.Context, string, Item) error
	CreateOrder(
		ctx context.Context,
		userID string,
		key string,
		fingerprint string,
		items []Item,
	) (Order, bool, error)
	GetOrder(context.Context, string, string) (Order, error)
	Claim(context.Context, time.Duration, int) (Event, bool, error)
	Deliver(context.Context, Event) error
	Fail(context.Context, Event, time.Duration, int) error
	Stats(context.Context) (Stats, error)
	Ping(context.Context) error
}

func ID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func ValidateProduct(p Product) error {
	if len(p.ID) == 0 || len(p.ID) > 80 ||
		len(p.Name) == 0 || len(p.Name) > 200 ||
		p.Price < 1 || p.Price > 1000000000 ||
		p.Stock < 0 || p.Stock > 1000000 {
		return ErrInvalid
	}
	return nil
}

// Normalize rejects invalid items, merges duplicate products, and sorts IDs for deterministic locking and hashing.
func Normalize(items []Item) ([]Item, string, error) {
	if len(items) == 0 || len(items) > 100 {
		return nil, "", ErrInvalid
	}
	quantities := make(map[string]int)
	for _, item := range items {
		if len(item.ProductID) == 0 || len(item.ProductID) > 80 || item.Quantity < 1 || item.Quantity > 1000 {
			return nil, "", ErrInvalid
		}
		quantities[item.ProductID] += item.Quantity
		if quantities[item.ProductID] > 1000 {
			return nil, "", ErrInvalid
		}
	}
	out := make([]Item, 0, len(quantities))
	for id, quantity := range quantities {
		out = append(out, Item{ProductID: id, Quantity: quantity})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ProductID < out[j].ProductID
	})
	b, err := json.Marshal(out)
	if err != nil {
		return nil, "", fmt.Errorf("hash items: %w", err)
	}
	h := sha256.Sum256(b)
	return out, hex.EncodeToString(h[:]), nil
}

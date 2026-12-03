package service

import (
	"context"

	shop "github.com/viktoriakarta/golang-flashcart/internal/core/domain"
)

type Repository interface {
	Cart(context.Context, string) ([]shop.Item, error)
	SetCart(context.Context, string, shop.Item) error
}

type Service struct {
	repo Repository
}

func New(repo Repository) Service {
	return Service{repo: repo}
}

func (s Service) Get(ctx context.Context, userID string) ([]shop.Item, error) {
	return s.repo.Cart(ctx, userID)
}

func (s Service) Set(ctx context.Context, userID string, item shop.Item) error {
	if item.Quantity < 0 || item.Quantity > 1000 || item.ProductID == "" || len(item.ProductID) > 80 {
		return shop.ErrInvalid
	}
	return s.repo.SetCart(ctx, userID, item)
}

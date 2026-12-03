package service

import (
	"context"
	"strings"

	shop "github.com/viktoriakarta/golang-flashcart/internal/core/domain"
)

type Repository interface {
	CreateOrder(
		ctx context.Context,
		userID string,
		key string,
		fingerprint string,
		items []shop.Item,
	) (shop.Order, bool, error)
	GetOrder(context.Context, string, string) (shop.Order, error)
}

type Service struct {
	repo Repository
}

func New(repo Repository) Service {
	return Service{repo: repo}
}

func (s Service) Create(
	ctx context.Context,
	userID string,
	key string,
	items []shop.Item,
) (shop.Order, bool, error) {
	key = strings.TrimSpace(key)
	if len(key) == 0 || len(key) > 128 {
		return shop.Order{}, false, shop.ErrInvalid
	}
	normalized, fingerprint, err := shop.Normalize(items)
	if err != nil {
		return shop.Order{}, false, err
	}
	return s.repo.CreateOrder(ctx, userID, key, fingerprint, normalized)
}

func (s Service) Get(ctx context.Context, userID, id string) (shop.Order, error) {
	return s.repo.GetOrder(ctx, userID, id)
}

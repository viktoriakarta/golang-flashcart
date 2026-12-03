package service

import (
	"context"

	shop "github.com/viktoriakarta/golang-flashcart/internal/core/domain"
)

type Repository interface {
	ListProducts(context.Context) ([]shop.Product, error)
	CreateProduct(context.Context, shop.Product) error
}

type Service struct {
	repo Repository
}

func New(repo Repository) Service {
	return Service{repo: repo}
}

func (s Service) List(ctx context.Context) ([]shop.Product, error) {
	return s.repo.ListProducts(ctx)
}

func (s Service) Create(ctx context.Context, product shop.Product) error {
	if err := shop.ValidateProduct(product); err != nil {
		return err
	}
	return s.repo.CreateProduct(ctx, product)
}

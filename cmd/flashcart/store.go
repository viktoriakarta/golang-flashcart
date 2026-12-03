package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/viktoriakarta/golang-flashcart/internal/core/repository/postgres"
)

func openStore(ctx context.Context, databaseURL string) (*postgres.Store, func(), error) {
	if strings.TrimSpace(databaseURL) == "" {
		return nil, nil, fmt.Errorf("DATABASE_URL must not be empty")
	}

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("parse database URL: %w", err)
	}

	poolConfig.MaxConns = 20
	poolConfig.MinConns = 0
	poolConfig.MaxConnLifetime = 30 * time.Minute

	db, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, nil, fmt.Errorf("open database: %w", err)
	}

	store := postgres.New(db)
	if err := store.Ping(ctx); err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("ping database: %w", err)
	}

	var ready bool
	err = db.QueryRow(ctx, `
        SELECT to_regclass('products') IS NOT NULL
           AND to_regclass('outbox') IS NOT NULL
    `).Scan(&ready)
	if err != nil {
		db.Close()
		return nil, nil, fmt.Errorf("check database schema: %w", err)
	}
	if !ready {
		db.Close()
		return nil, nil, fmt.Errorf("database schema unavailable: run make migrate-up")
	}

	return store, db.Close, nil
}

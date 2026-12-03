// Package postgres stores orders, stock and outbox records in one database transaction.
package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/viktoriakarta/golang-flashcart/internal/core/domain"
)

type Store struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Store {
	return &Store{db: db}
}

func (s *Store) Ping(ctx context.Context) error {
	return s.db.Ping(ctx)
}

func (s *Store) ListProducts(ctx context.Context) ([]shop.Product, error) {
	rows, err := s.db.Query(ctx, `SELECT id,name,price,stock FROM products ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []shop.Product{}
	for rows.Next() {
		var product shop.Product
		if err = rows.Scan(&product.ID, &product.Name, &product.Price, &product.Stock); err != nil {
			return nil, err
		}
		out = append(out, product)
	}
	return out, rows.Err()
}

func (s *Store) CreateProduct(ctx context.Context, product shop.Product) error {
	result, err := s.db.Exec(
		ctx,
		`
			INSERT INTO products (id, name, price, stock)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING
		`,
		product.ID,
		product.Name,
		product.Price,
		product.Stock,
	)
	if err != nil {
		return err
	}
	affectedRows := result.RowsAffected()
	if affectedRows == 0 {
		return shop.ErrProductExists
	}
	return nil
}

func (s *Store) Cart(ctx context.Context, userID string) ([]shop.Item, error) {
	rows, err := s.db.Query(
		ctx,
		`SELECT product_id,quantity FROM cart WHERE user_id=$1 ORDER BY product_id`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []shop.Item{}
	for rows.Next() {
		var item shop.Item
		if err = rows.Scan(&item.ProductID, &item.Quantity); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) SetCart(ctx context.Context, userID string, item shop.Item) error {
	if item.Quantity == 0 {
		_, err := s.db.Exec(ctx, `DELETE FROM cart WHERE user_id=$1 AND product_id=$2`, userID, item.ProductID)
		return err
	}
	result, err := s.db.Exec(
		ctx,
		`
			INSERT INTO cart (user_id, product_id, quantity)
			SELECT $1, id, $3 FROM products WHERE id = $2
			ON CONFLICT (user_id, product_id)
			DO UPDATE SET quantity = EXCLUDED.quantity
		`,
		userID,
		item.ProductID,
		item.Quantity,
	)
	if err != nil {
		return err
	}
	affectedRows := result.RowsAffected()
	if affectedRows == 0 {
		return shop.ErrNotFound
	}
	return nil
}

func (s *Store) CreateOrder(
	ctx context.Context,
	userID string,
	key string,
	fingerprint string,
	items []shop.Item,
) (shop.Order, bool, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return shop.Order{}, false, err
	}
	defer rollback(tx)

	// Serialize only identical (user,key) requests across all API instances. Hash collisions only cause extra waiting.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, userID, key); err != nil {
		return shop.Order{}, false, err
	}

	var order shop.Order
	var existingFingerprint string
	var itemsJSON []byte
	err = tx.QueryRow(
		ctx,
		`
			SELECT id, user_id, fingerprint, items, total, created_at
			FROM orders
			WHERE user_id = $1 AND idem_key = $2
		`,
		userID,
		key,
	).Scan(
		&order.ID,
		&order.UserID,
		&existingFingerprint,
		&itemsJSON,
		&order.Total,
		&order.CreatedAt,
	)
	if err == nil {
		if existingFingerprint != fingerprint {
			return shop.Order{}, false, shop.ErrConflict
		}
		if err = json.Unmarshal(itemsJSON, &order.Items); err != nil {
			return shop.Order{}, false, err
		}
		order.CreatedAt = order.CreatedAt.UTC()
		return order, true, tx.Commit(ctx)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return shop.Order{}, false, err
	}

	id, err := shop.ID()
	if err != nil {
		return shop.Order{}, false, err
	}
	eventID, err := shop.ID()
	if err != nil {
		return shop.Order{}, false, err
	}
	order = shop.Order{
		ID:        id,
		UserID:    userID,
		CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}

	// The caller supplies normalized items sorted by product ID. Consistent lock ordering avoids cyclic waits.
	for _, item := range items {
		var price int64
		var stock int
		err = tx.QueryRow(
			ctx,
			`SELECT price, stock FROM products WHERE id = $1 FOR UPDATE`,
			item.ProductID,
		).Scan(&price, &stock)
		if errors.Is(err, pgx.ErrNoRows) {
			return shop.Order{}, false, shop.ErrNotFound
		}
		if err != nil {
			return shop.Order{}, false, err
		}
		if stock < item.Quantity {
			return shop.Order{}, false, shop.ErrStock
		}
		if _, err = tx.Exec(
			ctx,
			`UPDATE products SET stock=stock-$2 WHERE id=$1`,
			item.ProductID,
			item.Quantity,
		); err != nil {
			return shop.Order{}, false, err
		}
		order.Items = append(order.Items, shop.Line{Item: item, UnitPrice: price})
		order.Total += price * int64(item.Quantity)
	}

	itemsJSON, err = json.Marshal(order.Items)
	if err != nil {
		return shop.Order{}, false, err
	}
	if _, err = tx.Exec(
		ctx,
		`
			INSERT INTO orders (id, user_id, idem_key, fingerprint, items, total, created_at)
			VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7)
		`,
		id,
		userID,
		key,
		fingerprint,
		string(itemsJSON),
		order.Total,
		order.CreatedAt,
	); err != nil {
		return shop.Order{}, false, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO outbox(id,order_id,status) VALUES($1,$2,'pending')`, eventID, id); err != nil {
		return shop.Order{}, false, err
	}

	if err = tx.Commit(ctx); err != nil {
		return shop.Order{}, false, err
	}
	return order, false, nil
}

func (s *Store) GetOrder(ctx context.Context, userID, id string) (shop.Order, error) {
	var order shop.Order
	var itemsJSON []byte
	err := s.db.QueryRow(
		ctx,
		`
			SELECT id, user_id, items, total, created_at
			FROM orders
			WHERE id = $1 AND user_id = $2
		`,
		id,
		userID,
	).Scan(
		&order.ID,
		&order.UserID,
		&itemsJSON,
		&order.Total,
		&order.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return order, shop.ErrNotFound
	}
	if err != nil {
		return order, err
	}
	order.CreatedAt = order.CreatedAt.UTC()
	if err := json.Unmarshal(itemsJSON, &order.Items); err != nil {
		return shop.Order{}, err
	}
	return order, nil
}

func (s *Store) Claim(ctx context.Context, lease time.Duration, maxAttempts int) (shop.Event, bool, error) {
	if _, err := s.db.Exec(
		ctx,
		`
			UPDATE outbox
			SET status = 'dead'
			WHERE status = 'processing'
			  AND lease_until <= now()
			  AND attempts >= $1
		`,
		maxAttempts,
	); err != nil {
		return shop.Event{}, false, err
	}
	token, err := shop.ID()
	if err != nil {
		return shop.Event{}, false, err
	}
	var event shop.Event
	event.LeaseToken = token
	err = s.db.QueryRow(
		ctx,
		`
			WITH picked AS (
			    SELECT id
			    FROM outbox
			    WHERE (
			        (status = 'pending' AND next_at <= now())
			        OR (status = 'processing' AND lease_until <= now())
			    ) AND attempts < $3
			    ORDER BY next_at, id
			    FOR UPDATE SKIP LOCKED
			    LIMIT 1
			)
			UPDATE outbox o
			SET status = 'processing',
			    attempts = o.attempts + 1,
			    lease_token = $1,
			    lease_until = now() + $2::double precision * interval '1 millisecond'
			FROM picked
			WHERE o.id = picked.id
			RETURNING o.id, o.order_id, o.attempts
		`,
		token,
		lease.Milliseconds(),
		maxAttempts,
	).Scan(
		&event.ID,
		&event.OrderID,
		&event.Attempts,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return event, false, nil
	}
	return event, err == nil, err
}

func (s *Store) Deliver(ctx context.Context, event shop.Event) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer rollback(tx)
	result, err := tx.Exec(
		ctx,
		`
			UPDATE outbox
			SET status = 'delivered'
			WHERE id = $1 AND lease_token = $2
			  AND status = 'processing' AND lease_until > now()
		`,
		event.ID,
		event.LeaseToken,
	)
	if err != nil {
		return err
	}
	affectedRows := result.RowsAffected()
	if affectedRows != 1 {
		return shop.ErrLease
	}
	if _, err = tx.Exec(
		ctx,
		`INSERT INTO notifications(event_id,order_id) VALUES($1,$2) ON CONFLICT DO NOTHING`,
		event.ID,
		event.OrderID,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) Fail(ctx context.Context, event shop.Event, delay time.Duration, maxAttempts int) error {
	status := "pending"
	if event.Attempts >= maxAttempts {
		status = "dead"
	}
	result, err := s.db.Exec(
		ctx,
		`
			UPDATE outbox
			SET status = $3,
			    next_at = now() + $4::double precision * interval '1 millisecond'
			WHERE id = $1 AND lease_token = $2
			  AND status = 'processing' AND lease_until > now()
		`,
		event.ID,
		event.LeaseToken,
		status,
		delay.Milliseconds(),
	)
	if err != nil {
		return err
	}
	affectedRows := result.RowsAffected()
	if affectedRows != 1 {
		return shop.ErrLease
	}
	return nil
}

func (s *Store) Stats(ctx context.Context) (shop.Stats, error) {
	var stats shop.Stats
	err := s.db.QueryRow(
		ctx,
		`
			SELECT
			    count(*) FILTER (WHERE status = 'pending'),
			    count(*) FILTER (WHERE status = 'processing'),
			    count(*) FILTER (WHERE status = 'delivered'),
			    count(*) FILTER (WHERE status = 'dead')
			FROM outbox
		`,
	).Scan(
		&stats.Pending,
		&stats.Processing,
		&stats.Delivered,
		&stats.Dead,
	)
	if err != nil {
		return stats, fmt.Errorf("outbox stats: %w", err)
	}
	return stats, nil
}

var _ shop.Store = (*Store)(nil)

func rollback(tx pgx.Tx) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

# FlashCart

REST API for a small online store written in Go. Includes a product catalog, shopping cart, orders and background processing of order events.

## Stack

Go, PostgreSQL, pgx, net/http, Zap, envconfig, validator, Docker Compose, Make, GitHub Actions.

## Run locally

Requirements: Go 1.23.2+, Docker Compose and Make.

```bash
cp .env.example .env
make deps
make migrate-up
make run
```

API: http://localhost:8080. PostgreSQL uses local port 55433. The initial migration adds three sample products.

Alternatively, run everything with `make deploy`. Stop containers with `make env-down`.

## API

| Method | Path | Description |
|---|---|---|
| GET | /healthz | Health check |
| GET | /api/v1/products | Product catalog |
| POST | /api/v1/products | Create product (admin) |
| GET | /api/v1/cart | View cart |
| PUT | /api/v1/cart/{id} | Set quantity (0 removes item) |
| POST | /api/v1/orders | Create order |
| GET | /api/v1/orders/{id} | Get order |
| GET | /api/v1/admin/outbox | Event statistics (admin) |

See [requests.http](requests.http) for request examples.

## Order processing

- PostgreSQL transactions and SELECT FOR UPDATE prevent overselling.
- Repeating a request with the same idempotency key and items returns the existing order. A different payload returns HTTP 409.
- Orders and outbox events are saved in one transaction. A worker pool processes events with SKIP LOCKED, leases and retries.
- Graceful shutdown stops the HTTP server and workers before closing database connections.

The application uses HTTP, service and repository layers. PostgreSQL is the only storage backend.

## Tests

```bash
make test
make vet
make loadtest
```

The load test requires a running API. It creates a product with 20 units and sends 100 concurrent orders. Expected result: 20 successful orders and 80 stock conflicts.

Integration tests require a disposable PostgreSQL database configured via TEST_DATABASE_URL. Run them with `make test-postgres`. CI uses a PostgreSQL service.

## Limitations

Learning project. Authentication uses local demo tokens (demo-user and demo-admin), not JWT. Notifications are stored in the database; no email is sent. Checkout accepts an explicit item list and does not clear the cart. Prices are stored as integer cents.

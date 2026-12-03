BEGIN;
CREATE TABLE IF NOT EXISTS products (
    id text PRIMARY KEY,
    name text NOT NULL,
    price bigint NOT NULL CHECK(price>0),
    stock integer NOT NULL CHECK(stock>=0)
);
CREATE TABLE IF NOT EXISTS cart (
    user_id text NOT NULL,
    product_id text NOT NULL REFERENCES products(id),
    quantity integer NOT NULL CHECK(quantity BETWEEN 1 AND 1000),
    PRIMARY KEY(user_id, product_id)
);
CREATE TABLE IF NOT EXISTS orders (
    id text PRIMARY KEY,
    user_id text NOT NULL,
    idem_key text NOT NULL,
    fingerprint text NOT NULL,
    items jsonb NOT NULL,
    total bigint NOT NULL,
    created_at timestamptz NOT NULL,
    UNIQUE(user_id,idem_key)
);
CREATE TABLE IF NOT EXISTS outbox (
    id text PRIMARY KEY,
    order_id text NOT NULL REFERENCES orders(id),
    status text NOT NULL CHECK(status IN ('pending','processing','delivered','dead')),
    attempts integer NOT NULL DEFAULT 0,
    next_at timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    lease_token text
);
CREATE INDEX IF NOT EXISTS outbox_pending ON outbox(next_at) WHERE status='pending';
CREATE INDEX IF NOT EXISTS outbox_processing ON outbox(lease_until) WHERE status='processing';
CREATE TABLE IF NOT EXISTS notifications (
    event_id text PRIMARY KEY REFERENCES outbox(id),
    order_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO products(id,name,price,stock)
VALUES
    ('keyboard','Mechanical keyboard',7990,10),
    ('mouse','Wireless mouse',3490,25),
    ('headphones','Studio headphones',12990,5)
ON CONFLICT DO NOTHING;
COMMIT;

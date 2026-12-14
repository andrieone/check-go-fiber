-- Users who can place orders (no authentication, seeded only).
CREATE TABLE users (
    id         BIGSERIAL   PRIMARY KEY,
    name       TEXT        NOT NULL,
    email      TEXT        NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Products with available stock. Prices are whole rupiah (no floats).
CREATE TABLE products (
    id         BIGSERIAL   PRIMARY KEY,
    name       TEXT        NOT NULL CHECK (btrim(name) <> ''),
    price      BIGINT      NOT NULL CHECK (price >= 0),
    stock      INTEGER     NOT NULL DEFAULT 0 CHECK (stock >= 0), -- safety net: never negative
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE orders (
    id           BIGSERIAL   PRIMARY KEY,
    user_id      BIGINT      NOT NULL REFERENCES users (id),
    status       TEXT        NOT NULL DEFAULT 'COMPLETED'
                             CHECK (status IN ('COMPLETED', 'CANCELLED')),
    total_amount BIGINT      NOT NULL CHECK (total_amount >= 0),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    cancelled_at TIMESTAMPTZ,
    -- cancelled_at is set exactly when the order is cancelled
    CHECK ((status = 'CANCELLED') = (cancelled_at IS NOT NULL))
);

CREATE INDEX idx_orders_user_id    ON orders (user_id);
CREATE INDEX idx_orders_created_at ON orders (created_at DESC);

-- One row per product in an order. unit_price is the price at purchase time,
-- so later price changes do not alter historical orders.
CREATE TABLE order_items (
    id         BIGSERIAL PRIMARY KEY,
    order_id   BIGINT    NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    product_id BIGINT    NOT NULL REFERENCES products (id),
    quantity   INTEGER   NOT NULL CHECK (quantity > 0),
    unit_price BIGINT    NOT NULL CHECK (unit_price >= 0),
    UNIQUE (order_id, product_id) -- also serves as the index for lookups by order_id
);

CREATE INDEX idx_order_items_product_id ON order_items (product_id);

-- A small online shop, with the kinds of rules that real schemas have.
CREATE TYPE customer_tier AS ENUM ('free', 'plus', 'pro');

CREATE TABLE customers (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    email       varchar(255) NOT NULL,
    full_name   text NOT NULL,
    tier        customer_tier NOT NULL DEFAULT 'free',
    referred_by bigint REFERENCES customers (id),
    settings    jsonb NOT NULL DEFAULT '{}',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX customers_email_key ON customers (lower(email));

CREATE TABLE products (
    id    serial PRIMARY KEY,
    sku   varchar(12) NOT NULL UNIQUE,
    name  text NOT NULL,
    price numeric(8, 2) NOT NULL CHECK (price > 0),
    stock integer NOT NULL CHECK (stock BETWEEN 0 AND 500)
);

CREATE TABLE orders (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    customer_id bigint NOT NULL REFERENCES customers (id),
    status      varchar(20) NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending', 'paid', 'shipped', 'cancelled')),
    total       numeric(10, 2) NOT NULL CHECK (total >= 0),
    tax         numeric(10, 2) GENERATED ALWAYS AS (total * 0.18) STORED,
    placed_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX orders_customer_id_idx ON orders (customer_id);

CREATE TABLE order_items (
    order_id   uuid NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    product_id integer NOT NULL REFERENCES products (id),
    quantity   smallint NOT NULL CHECK (quantity BETWEEN 1 AND 20),
    PRIMARY KEY (order_id, product_id)
);

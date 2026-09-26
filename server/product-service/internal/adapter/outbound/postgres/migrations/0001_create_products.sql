CREATE TABLE products (
    id          UUID PRIMARY KEY,
    sku         TEXT        NOT NULL,
    name        TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    stock       INTEGER     NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL,

    -- The last line of defence. Even a future bug that writes stock directly
    -- cannot leave the table in a state the business does not allow.
    CONSTRAINT products_stock_non_negative CHECK (stock >= 0)
);

-- SKU is upper-cased in the domain, so a plain unique index is enough.
CREATE UNIQUE INDEX products_sku_key ON products (sku);

CREATE INDEX products_created_at_idx ON products (created_at DESC, id DESC);

CREATE TABLE stock_movements (
    id          UUID PRIMARY KEY,
    product_id  UUID        NOT NULL REFERENCES products (id) ON DELETE CASCADE,
    kind        TEXT        NOT NULL CHECK (kind IN ('in', 'out')),
    quantity    INTEGER     NOT NULL CHECK (quantity > 0),
    stock_after INTEGER     NOT NULL CHECK (stock_after >= 0),
    note        TEXT        NOT NULL DEFAULT '',
    actor_id    UUID        NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL
);

CREATE INDEX stock_movements_product_idx
    ON stock_movements (product_id, created_at DESC, id DESC);

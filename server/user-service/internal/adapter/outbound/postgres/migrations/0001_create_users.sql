CREATE TABLE users (
    id            UUID PRIMARY KEY,
    email         TEXT        NOT NULL,
    name          TEXT        NOT NULL,
    password_hash TEXT        NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL
);

-- Email is normalized to lower case in the domain, so a plain unique index is
-- enough to enforce one account per address.
CREATE UNIQUE INDEX users_email_key ON users (email);

CREATE INDEX users_created_at_idx ON users (created_at DESC, id DESC);

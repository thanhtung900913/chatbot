CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    email VARCHAR(255) NOT NULL,
    password_hash TEXT,

    full_name VARCHAR(255),

    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    email_verified_at TIMESTAMPTZ,

    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);

-- Email unique, case-insensitive.
CREATE UNIQUE INDEX idx_users_email_unique
    ON users (LOWER(email))
    WHERE deleted_at IS NULL;

CREATE INDEX idx_users_created_at
    ON users (created_at DESC);

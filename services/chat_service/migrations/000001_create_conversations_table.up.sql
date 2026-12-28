CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE conversations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL,
    title VARCHAR(255) NOT NULL,
    is_pinned BOOLEAN NOT NULL DEFAULT FALSE,
    pinned_at TIMESTAMPTZ,
    is_archived BOOLEAN NOT NULL DEFAULT FALSE,
    archived_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ
);

CREATE INDEX idx_conversations_user_active_order
    ON conversations (user_id, is_pinned DESC, pinned_at DESC NULLS LAST, updated_at DESC, id DESC)
    WHERE deleted_at IS NULL AND is_archived = FALSE;

CREATE INDEX idx_conversations_user_archived_order
    ON conversations (user_id, archived_at DESC NULLS LAST, updated_at DESC, id DESC)
    WHERE deleted_at IS NULL AND is_archived = TRUE;

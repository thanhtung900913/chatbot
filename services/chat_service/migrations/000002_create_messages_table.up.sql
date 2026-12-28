CREATE TABLE messages (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    conversation_id UUID NOT NULL,
    role VARCHAR(20) NOT NULL,
    content TEXT NOT NULL,
    feedback VARCHAR(20),
    feedback_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,

    CONSTRAINT fk_messages_conversation
        FOREIGN KEY (conversation_id)
        REFERENCES conversations(id)
        ON DELETE CASCADE,

    CONSTRAINT chk_messages_role
        CHECK (role IN ('user', 'assistant', 'system')),

    CONSTRAINT chk_messages_feedback
        CHECK (feedback IS NULL OR feedback IN ('like', 'dislike'))
);

CREATE INDEX idx_messages_conversation_cursor
    ON messages (conversation_id, created_at DESC, id DESC)
    WHERE deleted_at IS NULL;

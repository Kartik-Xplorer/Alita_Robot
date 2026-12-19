-- Persistent group Hall-of-Fame quotes for /quote.
CREATE TABLE IF NOT EXISTS group_quotes (
    id BIGSERIAL PRIMARY KEY,
    chat_id BIGINT NOT NULL,
    author_name VARCHAR(255) NOT NULL DEFAULT '',
    quote_text TEXT NOT NULL,
    saved_by VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_group_quotes_chat_id ON group_quotes (chat_id);

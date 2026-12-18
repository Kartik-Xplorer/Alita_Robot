-- Per-chat /cleancmd switch: automatically deletes user-sent /command
-- messages after a short delay to keep group chats clean.
-- A chat without a row is off by default.

CREATE TABLE IF NOT EXISTS cleancmd_settings (
    chat_id BIGINT PRIMARY KEY,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    delay_sec INTEGER NOT NULL DEFAULT 2,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM information_schema.table_constraints WHERE constraint_name = 'fk_cleancmd_settings_chat') THEN
        ALTER TABLE cleancmd_settings DROP CONSTRAINT fk_cleancmd_settings_chat;
    END IF;

    IF EXISTS (SELECT 1 FROM information_schema.tables WHERE table_name = 'chats') THEN
        ALTER TABLE cleancmd_settings
        ADD CONSTRAINT fk_cleancmd_settings_chat
        FOREIGN KEY (chat_id) REFERENCES chats(chat_id) ON DELETE CASCADE ON UPDATE CASCADE;
    END IF;
END $$;

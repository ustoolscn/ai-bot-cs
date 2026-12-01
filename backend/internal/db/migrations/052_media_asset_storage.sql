ALTER TABLE qq_media_assets
    ADD COLUMN IF NOT EXISTS media_kind integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS content_type text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS storage_key text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS size_bytes bigint NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_messages_conversation_event_id
    ON messages(conversation_id, event_at DESC, created_at DESC, id DESC);

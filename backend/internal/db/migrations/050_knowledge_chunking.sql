ALTER TABLE knowledge_bases
  ADD COLUMN IF NOT EXISTS chunk_settings jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE knowledge_candidates
  ADD COLUMN IF NOT EXISTS target_entry_id uuid REFERENCES knowledge_entries(id) ON DELETE SET NULL,
  ADD COLUMN IF NOT EXISTS merge_action text NOT NULL DEFAULT 'create',
  ADD COLUMN IF NOT EXISTS merge_reason text NOT NULL DEFAULT '';

ALTER TABLE knowledge_entries
  ADD COLUMN IF NOT EXISTS revision_history jsonb NOT NULL DEFAULT '[]';

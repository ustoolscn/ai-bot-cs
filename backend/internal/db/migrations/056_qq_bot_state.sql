-- Keep group-specific QQ observations separate from local reply policy.
ALTER TABLE conversations ADD COLUMN IF NOT EXISTS qq_bot_state jsonb NOT NULL DEFAULT '{}';
ALTER TABLE conversations ADD COLUMN IF NOT EXISTS welcome_enabled boolean NOT NULL DEFAULT false;
ALTER TABLE conversation_members ADD COLUMN IF NOT EXISTS last_welcome_at timestamptz;

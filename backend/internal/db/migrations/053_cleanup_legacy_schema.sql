-- 053: 彻底清理已下线功能残留的物理表、视图、触发器、单图列与历史占位消息。
-- 前置保障：db.Migrate 已引入 schema_migrations 版本记录表，本迁移仅执行一次，后续重启不再重放 001~052。

-- 1. 清理历史遗留的 ARK 处理中卡片占位消息与撤回表（外键均为 ON DELETE CASCADE / SET NULL）
DELETE FROM messages WHERE event_type = 'PROCESSING_ACK';
DROP TABLE IF EXISTS message_retractions;
DROP INDEX IF EXISTS chat_history_page;
CREATE INDEX IF NOT EXISTS chat_history_page ON messages(conversation_id, event_at DESC, id DESC);

-- 2. 清理已彻底合并入 bot_services 的旧性格预设、旧智能体与旧视图
DROP VIEW IF EXISTS conversation_support_config;
ALTER TABLE bot_services DROP COLUMN IF EXISTS agent_id;
DROP TABLE IF EXISTS support_agents;
DROP TABLE IF EXISTS personality_presets;

-- 3. 清理已被 memory_subjects 取代的二代记忆旧表
DROP TABLE IF EXISTS user_profiles;

-- 4. 清理知识库问答旧单图列与双向同步触发器（先停触发器，若存在未迁入多素材列的旧单图则先无损迁入，再删函数与旧列）
DROP TRIGGER IF EXISTS sync_materials ON knowledge_entries;
DROP TRIGGER IF EXISTS sync_materials ON knowledge_candidates;

DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema() AND table_name = 'knowledge_entries' AND column_name = 'image_data'
  ) THEN
    UPDATE knowledge_entries
    SET material_meta = jsonb_build_array(jsonb_build_object(
          'id', gen_random_uuid(),
          'kind', 'image',
          'mime', image_mime,
          'filename', CASE image_mime WHEN 'image/png' THEN '演示.png' ELSE '演示.jpg' END,
          'sizeBytes', octet_length(image_data)
        )),
        material_data = ARRAY[image_data]
    WHERE image_data IS NOT NULL AND (material_meta IS NULL OR material_meta = '[]'::jsonb);
  END IF;

  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema() AND table_name = 'knowledge_candidates' AND column_name = 'image_data'
  ) THEN
    UPDATE knowledge_candidates
    SET material_meta = jsonb_build_array(jsonb_build_object(
          'id', gen_random_uuid(),
          'kind', 'image',
          'mime', image_mime,
          'filename', CASE image_mime WHEN 'image/png' THEN '演示.png' ELSE '演示.jpg' END,
          'sizeBytes', octet_length(image_data)
        )),
        material_data = ARRAY[image_data]
    WHERE image_data IS NOT NULL AND (material_meta IS NULL OR material_meta = '[]'::jsonb);
  END IF;
END $$;

DROP FUNCTION IF EXISTS sync_reply_materials();
ALTER TABLE knowledge_entries DROP COLUMN IF EXISTS image_mime, DROP COLUMN IF EXISTS image_data;
ALTER TABLE knowledge_candidates DROP COLUMN IF EXISTS image_mime, DROP COLUMN IF EXISTS image_data;

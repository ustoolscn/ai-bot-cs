-- 054: 取消单个 QQ 机器人绑定多个 AI 客服，收敛为严格 1:1 关系（一个机器人唯一对应一个 AI 客服）。

-- 1. 存量数据收敛：若同一机器人存在多个 bot_services，保留引用最多/配置最完整的一条，清理其余记录。
DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM information_schema.columns
    WHERE table_schema = current_schema() AND table_name = 'conversations' AND column_name = 'service_id'
  ) THEN
    WITH ranked AS (
      SELECT s.id,
        row_number() OVER (
          PARTITION BY s.bot_id
          ORDER BY
            (SELECT count(*) FROM conversations c WHERE c.service_id = s.id AND NOT c.bot_removed) DESC,
            (SELECT count(*) FROM conversations c WHERE c.service_id = s.id) DESC,
            (s.settings <> '{}'::jsonb) DESC,
            (s.chat_profile_id IS NOT NULL) DESC,
            (coalesce(s.instructions, '') <> '') DESC,
            s.id ASC
        ) AS rn
      FROM bot_services s
    )
    DELETE FROM bot_services WHERE id IN (SELECT id FROM ranked WHERE rn > 1);
  ELSE
    WITH ranked AS (
      SELECT s.id,
        row_number() OVER (
          PARTITION BY s.bot_id
          ORDER BY
            (s.settings <> '{}'::jsonb) DESC,
            (s.chat_profile_id IS NOT NULL) DESC,
            (coalesce(s.instructions, '') <> '') DESC,
            s.id ASC
        ) AS rn
      FROM bot_services s
    )
    DELETE FROM bot_services WHERE id IN (SELECT id FROM ranked WHERE rn > 1);
  END IF;
END $$;

-- 2. 为尚未创建 AI 客服的机器人自动补建唯一默认客服。
INSERT INTO bot_services(bot_id, name)
SELECT b.id, b.name
FROM bots b
WHERE NOT EXISTS (SELECT 1 FROM bot_services s WHERE s.bot_id = b.id);

-- 3. 物理约束：确保每个机器人至多且唯一拥有一条 AI 客服配置。
DO $$
BEGIN
  ALTER TABLE bot_services ADD CONSTRAINT bot_services_bot_id_key UNIQUE (bot_id);
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

-- 4. 更新知识归属函数与定时发送视图，改为按 bot_id 1:1 关联唯一客服，并彻底清理废弃的 service_id 冗余列。
CREATE OR REPLACE FUNCTION conversation_learning_base(cid uuid) RETURNS uuid LANGUAGE sql STABLE AS $$
 WITH config AS (
   SELECT COALESCE(s.settings->'knowledgeBaseIds', g.value->'knowledgeBaseIds') AS ids
   FROM conversations c LEFT JOIN bot_services s ON s.bot_id=c.bot_id
   LEFT JOIN system_settings g ON g.key='agent_settings' WHERE c.id=cid
 ), bindings AS (
   SELECT DISTINCT value AS id FROM config,
     jsonb_array_elements_text(CASE WHEN jsonb_typeof(ids)='array' THEN ids ELSE '[]' END)
   UNION
   SELECT ck.knowledge_base_id::text FROM conversation_knowledge_bases ck,config
   WHERE ck.conversation_id=cid AND jsonb_typeof(ids) IS DISTINCT FROM 'array'
 )
 SELECT id FROM knowledge_bases WHERE id::text=(SELECT min(id) FROM bindings HAVING count(*)=1)
$$;

DROP VIEW IF EXISTS schedule_recipients;
CREATE VIEW schedule_recipients AS
 SELECT s.id AS schedule_id, c.id AS conversation_id, c.bot_id
 FROM scheduled_posts s
 JOIN conversations c ON c.type='group'
 JOIN bots b ON b.id=c.bot_id
 LEFT JOIN schedule_targets t ON t.schedule_id=s.id AND t.conversation_id=c.id
 WHERE (s.all_groups OR t.conversation_id IS NOT NULL) AND b.enabled AND c.enabled AND NOT c.bot_removed;

ALTER TABLE conversations DROP CONSTRAINT IF EXISTS conversation_bot_service;
ALTER TABLE conversations DROP COLUMN IF EXISTS service_id;
ALTER TABLE scheduled_posts DROP COLUMN IF EXISTS service_id;
ALTER TABLE schedule_targets DROP COLUMN IF EXISTS service_id;
ALTER TABLE bot_services DROP CONSTRAINT IF EXISTS bot_services_bot_id_id_key;

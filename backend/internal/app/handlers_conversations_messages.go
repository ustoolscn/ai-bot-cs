package app

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const conversationIdentity = `coalesce(
 CASE WHEN c.type='private' THEN (SELECT coalesce(nullif(nullif(display_name,''),platform_user_id),nullif(nullif(qq_username,''),platform_user_id)) FROM conversation_members WHERE conversation_id=c.id AND platform_user_id=c.platform_id) END,
 CASE WHEN c.name NOT IN ('',c.platform_id) AND c.name NOT LIKE 'QQ 群聊 · %' AND c.name NOT LIKE 'QQ 用户 · %' THEN c.name END,
 nullif(c.qq_group_info->>'group_name',''),CASE WHEN c.type='group' THEN 'QQ 群聊' ELSE 'QQ 用户' END) AS name,
 coalesce(CASE WHEN c.type='private' THEN (SELECT qq_avatar FROM conversation_members WHERE conversation_id=c.id AND platform_user_id=c.platform_id) ELSE c.qq_group_info->>'group_avatar' END,'') AS avatar`

func (a *App) listConversations(c *gin.Context) {
	queryList(c, a, `SELECT c.image_daily_limit AS "imageDailyLimit",c.id::text,c.bot_id::text AS "botId",c.service_id::text AS "serviceId",c.channel,c.platform_id AS "platformId",c.type,`+conversationIdentity+`,c.enabled,c.trigger_mode AS "triggerMode",c.context_limit AS "contextLimit",c.system_prompt AS "systemPrompt",c.chat_profile_id::text AS "chatProfileId",b.name AS "botName",ARRAY(SELECT ck.knowledge_base_id::text FROM conversation_knowledge_bases ck WHERE ck.conversation_id=c.id) AS "knowledgeBaseIds",c.updated_at AS "updatedAt",latest.preview AS "lastMessage",COALESCE(ms.message_count,0) AS "messageCount",CASE WHEN c.type='private' THEN GREATEST(COALESCE(cm.member_count,0),1) ELSE COALESCE(cm.member_count,0) END AS "memberCount",COALESCE(ms.has_full_message_events,false) AS "hasFullMessageEvents" FROM conversations c JOIN bots b ON b.id=c.bot_id LEFT JOIN LATERAL (SELECT count(*) AS message_count,bool_or(event_type='GROUP_MESSAGE_CREATE') AS has_full_message_events FROM messages WHERE conversation_id=c.id) ms ON true LEFT JOIN LATERAL (SELECT count(*) AS member_count FROM conversation_members WHERE conversation_id=c.id AND active) cm ON true LEFT JOIN LATERAL (SELECT m.event_at,jsonb_build_object('content',left(m.content,200),'direction',m.direction,'senderName',coalesce(nullif(m.sender_name,''),CASE WHEN m.direction='outbound' THEN b.name ELSE 'QQ用户' END),'at',m.event_at,'mentionNames',message_mention_names(m,left(m.content,200))) AS preview FROM messages m WHERE m.conversation_id=c.id ORDER BY m.event_at DESC,m.id DESC LIMIT 1) latest ON true WHERE NOT c.bot_removed ORDER BY latest.event_at DESC NULLS LAST,c.updated_at DESC`)
}

func (a *App) getConversation(c *gin.Context) {
	rows, err := a.db.Query(c, `SELECT c.image_daily_limit AS "imageDailyLimit",c.id::text,c.bot_id::text AS "botId",c.service_id::text AS "serviceId",c.channel,c.platform_id AS "platformId",c.type,`+conversationIdentity+`,c.enabled,c.trigger_mode AS "triggerMode",c.context_limit AS "contextLimit",c.system_prompt AS "systemPrompt",c.chat_profile_id::text AS "chatProfileId",COALESCE(json_agg(ck.knowledge_base_id::text) FILTER(WHERE ck.knowledge_base_id IS NOT NULL),'[]') AS "knowledgeBaseIds" FROM conversations c LEFT JOIN conversation_knowledge_bases ck ON ck.conversation_id=c.id WHERE c.id=$1 GROUP BY c.id`, c.Param("id"))
	if err != nil {
		fail(c, 500, "database_error", "读取失败")
		return
	}
	data, _ := rowsJSON(rows)
	if len(data) == 0 {
		fail(c, 404, "not_found", "会话不存在")
		return
	}
	ok(c, data[0])
}

func (a *App) updateConversation(c *gin.Context) {
	var in struct {
		ImageDailyLimit  json.RawMessage `json:"imageDailyLimit"`
		Name             string          `json:"name"`
		TriggerMode      string          `json:"triggerMode"`
		SystemPrompt     string          `json:"systemPrompt"`
		ChatProfileID    string          `json:"chatProfileId"`
		Enabled          bool            `json:"enabled"`
		ContextLimit     int             `json:"contextLimit"`
		KnowledgeBaseIDs []string        `json:"knowledgeBaseIds"`
		ServiceID        *string         `json:"serviceId"`
	}
	if c.ShouldBindJSON(&in) != nil || in.ContextLimit < 1 || in.ContextLimit > 100 {
		fail(c, 400, "invalid_request", "会话配置无效")
		return
	}
	var limit *int32
	if in.ImageDailyLimit != nil && (json.Unmarshal(in.ImageDailyLimit, &limit) != nil || (limit != nil && *limit < 0)) {
		fail(c, 400, "invalid_request", "生图限额无效")
		return
	}
	if in.TriggerMode != "mention_only" && in.TriggerMode != "always" && in.TriggerMode != "smart" {
		fail(c, 400, "invalid_request", "触发模式无效")
		return
	}
	tx, err := a.db.Begin(c)
	if err != nil {
		fail(c, 500, "database_error", "更新失败")
		return
	}
	defer tx.Rollback(c)
	var profile any = nil
	if in.ChatProfileID != "" {
		profile = in.ChatProfileID
	}
	_, err = tx.Exec(c, "UPDATE conversations SET image_daily_limit=CASE WHEN $9 THEN $10::int ELSE image_daily_limit END,name=$1,enabled=$2,trigger_mode=$3,context_limit=$4,system_prompt=$5,chat_profile_id=$6,service_id=CASE WHEN $8::text IS NULL THEN service_id ELSE NULLIF($8,'')::uuid END,updated_at=now() WHERE id=$7", in.Name, in.Enabled, in.TriggerMode, in.ContextLimit, in.SystemPrompt, profile, c.Param("id"), in.ServiceID, in.ImageDailyLimit != nil, limit)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.ConstraintName == "conversation_bot_service" || pgErr.Code == "22P02") {
		fail(c, 400, "invalid_reference", "请选择当前机器人的客服")
		return
	}
	if err == nil {
		_, err = tx.Exec(c, "DELETE FROM conversation_knowledge_bases WHERE conversation_id=$1", c.Param("id"))
	}
	for _, id := range in.KnowledgeBaseIDs {
		if err == nil {
			_, err = tx.Exec(c, "INSERT INTO conversation_knowledge_bases VALUES($1,$2)", c.Param("id"), id)
		}
	}
	if err != nil || tx.Commit(c) != nil {
		fail(c, 500, "database_error", "更新失败")
		return
	}
	ok(c, gin.H{"id": c.Param("id")})
}

const messageUsageJoin = `LEFT JOIN LATERAL (
	SELECT sum(input_tokens) AS inputs,sum(output_tokens) AS outputs,sum(cached_input_tokens) AS reads,sum(cache_write_tokens) AS writes,
	sum(cost) AS cost
	FROM priced_model_calls WHERE message_id=m.id) usage ON true`

const messageUsageColumns = `coalesce(usage.inputs,0) AS "inputTokens",coalesce(usage.outputs,0) AS "outputTokens",
	coalesce(usage.reads,0) AS "cachedInputTokens",coalesce(usage.writes,0) AS "cacheWriteTokens",
	coalesce(usage.reads::float8/nullif(usage.inputs,0),0) AS "cacheHitRate",usage.cost AS "estimatedCost"`

const messageMentionText = `concat_ws(' ',m.content,(SELECT string_agg(x.content,' ') FROM messages x WHERE x.conversation_id=m.conversation_id AND x.direction='outbound' AND x.reply_to_message_id=m.platform_message_id))`

const messageSenderColumns = `m.bot_id::text AS "botId",m.conversation_id::text AS "conversationId",
 c.type AS "conversationType",m.sender_id AS "senderId",
 COALESCE((SELECT jsonb_agg(bu.id::text ORDER BY bu.id) FROM blocked_users bu
 WHERE bu.bot_id=m.bot_id AND bu.platform_user_id=m.sender_id
 AND (bu.conversation_id IS NULL OR bu.conversation_id=m.conversation_id)), '[]'::jsonb) AS "senderBlockedIds"`

func (a *App) listMessages(c *gin.Context) {
	limit := 50
	if v, _ := strconv.Atoi(c.DefaultQuery("limit", "50")); v > 0 && v <= 200 {
		limit = v
	}
	statusFilter := strings.TrimSpace(c.Query("status"))
	where := `(t.id IS NOT NULL OR EXISTS(SELECT FROM group_reviews WHERE message_id=m.id))`
	if statusFilter == "failed" {
		where = `(` + where + `) AND (
			t.status='failed'
			OR ar.status='failed'
			OR ot.status='failed'
			OR (ot.status='expired' AND COALESCE(ot.last_error,'') NOT IN ('blacklisted or excluded','operator removed'))
			OR m.status='failed'
		)`
	}
	query := `SELECT message_mention_names(m,` + messageMentionText + `) AS "mentionNames",` + messageSenderColumns + `,m.id::text,m.content AS question,m.parts,` + memberDisplayNameSQL + ` AS "senderName",m.event_type AS "eventType",m.event_at AS "eventAt",
		m.platform_message_id AS "platformMessageId",c.name AS "conversationName",b.name AS "botName",
		COALESCE((SELECT string_agg(x.content, E'\n\n' ORDER BY x.event_at) FROM messages x WHERE x.conversation_id=m.conversation_id AND x.direction='outbound' AND x.event_type IN ('AI_RESPONSE','HUMAN_REPLY') AND x.status<>'merged' AND x.reply_to_message_id=m.platform_message_id),'') AS answer,om.id::text AS "answerId",COALESCE(om.parts,'[]'::jsonb) AS "answerParts",COALESCE((SELECT jsonb_agg(jsonb_build_object('id',x.id::text,'parts',x.parts) ORDER BY x.created_at ASC,x.event_at ASC,x.id ASC) FROM messages x WHERE x.conversation_id=m.conversation_id AND x.direction='outbound' AND x.status<>'merged' AND x.reply_to_message_id=m.platform_message_id),'[]'::jsonb) AS "answerReplies",` + handoffStatusColumns + `, COALESCE(CASE WHEN t.status='merged' THEN t.status END,hs.state,ar.status,t.status,(SELECT status FROM group_reviews WHERE message_id=m.id)) AS status,
		COALESCE(mp.name,mp.model,'') AS model,` + messageUsageColumns + `,
		COALESCE(mc.latency_ms,0) AS "modelLatencyMs",COALESCE(ar.context_latency_ms,0) AS "contextLatencyMs",
		COALESCE(ar.retrieval_latency_ms,0) AS "retrievalLatencyMs",CASE WHEN jsonb_typeof(ar.retrieved_chunks)='array' THEN jsonb_array_length(ar.retrieved_chunks) ELSE 0 END AS "knowledgeHits",
		COALESCE(ot.status,CASE WHEN om.id IS NULL THEN 'pending' ELSE om.status END,'pending') AS "deliveryStatus",
		COALESCE(ot.last_error,'') AS "deliveryError",
		COALESCE(GREATEST(EXTRACT(EPOCH FROM (ot.updated_at-ot.created_at))*1000,0),0)::bigint AS "deliveryLatencyMs",
		COALESCE(GREATEST(EXTRACT(EPOCH FROM (COALESCE(ot.updated_at,ar.completed_at,t.updated_at)-t.created_at))*1000,0),0)::bigint AS "latencyMs",
		m.id::text AS "traceId"
	FROM messages m LEFT JOIN inbox_tasks t ON t.message_id=m.id
	JOIN conversations c ON c.id=m.conversation_id
	JOIN bots b ON b.id=m.bot_id
	LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id
 ` + handoffStatusJoin + `
 LEFT JOIN LATERAL (SELECT * FROM agent_runs WHERE message_id=m.id ORDER BY started_at DESC LIMIT 1) ar ON true
	` + messageUsageJoin + `
 LEFT JOIN LATERAL (SELECT * FROM model_calls WHERE agent_run_id=ar.id ORDER BY (kind='chat') DESC,created_at DESC LIMIT 1) mc ON true
	LEFT JOIN model_profiles mp ON mp.id=mc.profile_id
	LEFT JOIN LATERAL (SELECT * FROM messages WHERE conversation_id=m.conversation_id AND direction='outbound' AND status<>'merged' AND reply_to_message_id=m.platform_message_id ORDER BY created_at ASC,event_at ASC,id ASC LIMIT 1) om ON true
	LEFT JOIN outbox_tasks ot ON ot.message_id=om.id
	WHERE ` + where + `
 ORDER BY m.event_at DESC LIMIT $1`
	rows, err := a.db.Query(c, query, limit)
	if err != nil {
		fail(c, 500, "database_error", "读取消息记录失败")
		return
	}
	items, err := rowsJSON(rows)
	if err != nil {
		fail(c, 500, "database_error", "读取消息记录失败")
		return
	}
	for _, item := range items {
		decorateMessageParts(item)
	}
	ok(c, items)
}

func (a *App) getMessage(c *gin.Context) {
	var msg map[string]any
	rows, err := a.db.Query(c, `SELECT message_mention_names(m,concat_ws(' ',`+messageMentionText+`,(SELECT string_agg(r.context_messages::text,' ') FROM agent_runs r WHERE r.message_id=m.id))) AS "mentionNames",`+messageSenderColumns+`,message_timeline(m) AS timeline,m.id::text,m.content AS question,m.parts,`+memberDisplayNameSQL+` AS "senderName",m.event_type AS "eventType",m.event_at AS "eventAt",m.raw_event AS "rawEvent",
		m.platform_message_id AS "platformMessageId",c.name AS "conversationName",b.name AS "botName",
		COALESCE((SELECT string_agg(x.content, E'\n\n' ORDER BY x.event_at) FROM messages x WHERE x.conversation_id=m.conversation_id AND x.direction='outbound' AND x.event_type IN ('AI_RESPONSE','HUMAN_REPLY') AND x.status<>'merged' AND x.reply_to_message_id=m.platform_message_id),'') AS answer,om.id::text AS "answerId",COALESCE(om.parts,'[]'::jsonb) AS "answerParts",COALESCE((SELECT jsonb_agg(jsonb_build_object('id',x.id::text,'parts',x.parts) ORDER BY x.created_at ASC,x.event_at ASC,x.id ASC) FROM messages x WHERE x.conversation_id=m.conversation_id AND x.direction='outbound' AND x.status<>'merged' AND x.reply_to_message_id=m.platform_message_id),'[]'::jsonb) AS "answerReplies",`+handoffStatusColumns+`, COALESCE(CASE WHEN t.status='merged' THEN t.status END,hs.state,ar.status,t.status,(SELECT status FROM group_reviews WHERE message_id=m.id)) AS status,
		COALESCE(mp.name,mp.model,'') AS model,`+messageUsageColumns+`,
		COALESCE(mc.latency_ms,0) AS "modelLatencyMs",COALESCE(ar.context_latency_ms,0) AS "contextLatencyMs",
		COALESCE(ar.retrieval_latency_ms,0) AS "retrievalLatencyMs",CASE WHEN jsonb_typeof(ar.retrieved_chunks)='array' THEN jsonb_array_length(ar.retrieved_chunks) ELSE 0 END AS "knowledgeHits",
		COALESCE(ot.status,CASE WHEN om.id IS NULL THEN 'pending' ELSE om.status END,'pending') AS "deliveryStatus",
		COALESCE(ot.last_error,'') AS "deliveryError",
		COALESCE(GREATEST(EXTRACT(EPOCH FROM (ot.updated_at-ot.created_at))*1000,0),0)::bigint AS "deliveryLatencyMs",
		COALESCE(GREATEST(EXTRACT(EPOCH FROM (COALESCE(ot.updated_at,ar.completed_at,t.updated_at)-t.created_at))*1000,0),0)::bigint AS "latencyMs",
		m.id::text AS "traceId"
	FROM messages m LEFT JOIN inbox_tasks t ON t.message_id=m.id
	JOIN conversations c ON c.id=m.conversation_id
	JOIN bots b ON b.id=m.bot_id
	LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id
 `+handoffStatusJoin+`
 LEFT JOIN LATERAL (SELECT * FROM agent_runs WHERE message_id=m.id ORDER BY started_at DESC LIMIT 1) ar ON true
	`+messageUsageJoin+`
 LEFT JOIN LATERAL (SELECT * FROM model_calls WHERE agent_run_id=ar.id ORDER BY (kind='chat') DESC,created_at DESC LIMIT 1) mc ON true
	LEFT JOIN model_profiles mp ON mp.id=mc.profile_id
	LEFT JOIN LATERAL (SELECT * FROM messages WHERE conversation_id=m.conversation_id AND direction='outbound' AND status<>'merged' AND reply_to_message_id=m.platform_message_id ORDER BY created_at ASC,event_at ASC,id ASC LIMIT 1) om ON true
	LEFT JOIN outbox_tasks ot ON ot.message_id=om.id
	WHERE m.id=$1`, c.Param("id"))
	if err == nil {
		d, _ := rowsJSON(rows)
		if len(d) > 0 {
			msg = d[0]
		}
	}
	if msg == nil {
		fail(c, 404, "not_found", "消息不存在")
		return
	}
	decorateMessageParts(msg)
	runs, _ := a.db.Query(c, `SELECT r.id::text,r.status,r.context_messages AS "contextMessages",r.rewritten_query AS "rewrittenQuery",r.steps,r.evaluation,r.retrieved_chunks AS "retrievedChunks",
		r.perception,r.recalled_memories AS "recalledMemories",r.director_notes AS "directorNotes",
		r.context_latency_ms AS "contextLatencyMs",r.retrieval_latency_ms AS "retrievalLatencyMs",r.error,r.started_at AS "startedAt",r.completed_at AS "completedAt",
		COALESCE(json_agg(json_build_object('kind',mc.kind,'profileName',COALESCE(mp.name,mp.model,''),'model',COALESCE(mp.model,''),'inputTokens',mc.input_tokens,'outputTokens',mc.output_tokens,'cachedInputTokens',mc.cached_input_tokens,'cacheWriteTokens',mc.cache_write_tokens,'cacheHitRate',coalesce(mc.cached_input_tokens::float8/nullif(mc.input_tokens,0),0),'images',mc.images,'estimatedCost',mc.cost,'latencyMs',mc.latency_ms,'error',mc.error) ORDER BY mc.created_at) FILTER(WHERE mc.id IS NOT NULL),'[]') AS calls
	FROM agent_runs r LEFT JOIN priced_model_calls mc ON mc.agent_run_id=r.id LEFT JOIN model_profiles mp ON mp.id=mc.profile_id
	WHERE r.message_id=$1 GROUP BY r.id ORDER BY r.started_at DESC`, c.Param("id"))
	rd, _ := rowsJSON(runs)
	msg["agentRuns"] = rd
	fb, _ := a.db.Query(c, `SELECT f.id::text,f.is_read AS "read",f.source,f.rating,f.comment,f.corrected_answer AS "correctedAnswer",f.created_at AS "createdAt" FROM message_feedback f JOIN messages o ON o.id=f.message_id
		JOIN messages i ON i.conversation_id=o.conversation_id AND i.platform_message_id=o.reply_to_message_id WHERE i.id=$1 ORDER BY f.created_at DESC`, c.Param("id"))
	fd, _ := rowsJSON(fb)
	msg["feedback"] = fd
	var replies []map[string]any
	if rr, err := a.db.Query(c, `SELECT x.id::text,x.event_type AS "eventType",x.content,x.parts,x.status,x.event_at AS "eventAt" FROM messages i JOIN messages x ON x.conversation_id=i.conversation_id AND x.reply_to_message_id=i.platform_message_id AND x.direction='outbound' WHERE i.id=$1 ORDER BY x.event_at`, c.Param("id")); err == nil {
		replies, _ = rowsJSON(rr)
		for _, reply := range replies {
			if rid, _ := reply["id"].(string); rid != "" {
				reply["parts"] = publicContentParts(rid, reply["parts"])
			}
		}
	}
	msg["replies"] = replies
	var senderStaff bool
	_ = a.db.QueryRow(c, `SELECT COALESCE(cm.is_staff,false) FROM messages m LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id WHERE m.id=$1`, c.Param("id")).Scan(&senderStaff)
	msg["senderIsStaff"] = senderStaff
	ok(c, msg)
}

func (a *App) deleteMessage(c *gin.Context) {
	id := c.Param("id")
	if parseUUID(id) != nil {
		fail(c, 400, "invalid_id", "消息编号无效")
		return
	}
	tx, err := a.db.Begin(c)
	if err != nil {
		fail(c, 500, "database_error", "删除消息失败")
		return
	}
	defer tx.Rollback(c)

	var convID, platformMsgID, direction string
	err = tx.QueryRow(c, `SELECT conversation_id::text, COALESCE(platform_message_id, ''), direction FROM messages WHERE id=$1`, id).Scan(&convID, &platformMsgID, &direction)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(c, 404, "not_found", "消息不存在")
		return
	}
	if err != nil {
		fail(c, 500, "database_error", "删除消息失败")
		return
	}

	if direction == "inbound" && platformMsgID != "" {
		if _, err = tx.Exec(c, `DELETE FROM messages WHERE conversation_id=$1 AND direction='outbound' AND reply_to_message_id=$2`, convID, platformMsgID); err != nil {
			fail(c, 500, "database_error", "清理关联回复失败")
			return
		}
	}
	if _, err = tx.Exec(c, `DELETE FROM messages WHERE id=$1`, id); err != nil {
		fail(c, 500, "database_error", "删除消息失败")
		return
	}
	if err = tx.Commit(c); err != nil {
		fail(c, 500, "database_error", "删除消息失败")
		return
	}
	a.events.publish("messages")
	ok(c, gin.H{"deleted": true})
}

package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/qq"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

func (a *App) qqWebhook(c *gin.Context) {
	botID := c.Param("botId")
	body, err := c.GetRawData()
	if err != nil {
		fail(c, 400, "invalid_body", "无法读取请求")
		return
	}
	var appID, secretEnc string
	if err = a.db.QueryRow(c, "SELECT app_id,app_secret_enc FROM bots WHERE id=$1 AND enabled", botID).Scan(&appID, &secretEnc); err != nil {
		fail(c, 404, "bot_not_found", "机器人不存在或已停用")
		return
	}
	secret, err := a.cipher.Decrypt(secretEnc)
	if err != nil {
		fail(c, 500, "secret_error", "机器人凭证不可用")
		return
	}
	env, msg, err := qq.Parse(body, botID)
	if err != nil {
		fail(c, 400, "invalid_event", err.Error())
		return
	}
	if env.Op == 13 {
		if headerAppID := c.GetHeader("X-Bot-Appid"); headerAppID != "" && headerAppID != appID {
			fail(c, 401, "invalid_app_id", "机器人 AppID 不匹配")
			return
		}
		var d qq.Validation
		_ = json.Unmarshal(env.D, &d)
		c.JSON(200, qq.ValidationResponse(secret, d))
		return
	}
	ts := c.GetHeader("X-Signature-Timestamp")
	sig := c.GetHeader("X-Signature-Ed25519")
	if !qq.VerifySignature(secret, ts, sig, body) {
		fail(c, 401, "invalid_signature", "签名校验失败")
		return
	}
	if err = a.persistInbound(c, botID, env, msg, body); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		a.log.Error("persist QQ event", "error", err)
		fail(c, 500, "database_error", "事件入库失败")
		return
	}
	c.JSON(200, gin.H{"op": 12})
}

func (a *App) persistInbound(ctx context.Context, botID string, env qq.Envelope, msg *domain.InboundMessage, raw []byte) error {
	settings, err := a.runtimeSettings(ctx)
	if err != nil {
		return fmt.Errorf("读取运行时设置失败: %w", err)
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, "INSERT INTO webhook_events(channel,bot_id,platform_event_id,event_type,raw_event) VALUES('qq',$1,$2,$3,$4::jsonb) ON CONFLICT DO NOTHING", botID, env.ID, env.T, string(raw))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return tx.Commit(ctx)
	}
	_, _ = tx.Exec(ctx, "UPDATE bots SET last_event_at=now(),status='online' WHERE id=$1", botID)
	if msg == nil {
		if env.T == "INTERACTION_CREATE" {
			var interaction struct {
				ID   string
				Type int
			}
			if json.Unmarshal(env.D, &interaction) == nil && interaction.ID != "" && (interaction.Type == 11 || interaction.Type == 12) {
				if _, err = tx.Exec(ctx, `INSERT INTO agent_jobs(kind,payload,dedupe_key) VALUES('qq_interaction_ack',jsonb_build_object('bot',$1::text,'interaction',$2::text),$3) ON CONFLICT DO NOTHING`, botID, interaction.ID, "qq_ack:"+botID+":"+interaction.ID); err != nil {
					return err
				}
			}
		}
		if err := a.persistQQGroupEvent(ctx, tx, botID, env, settings.DefaultContextLimit); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	conversationName := inboundConversationName(msg)
	var conversationEnabled, guardEnabled bool
	var cid, triggerMode string
	err = tx.QueryRow(ctx, `INSERT INTO conversations(channel,bot_id,platform_id,type,name,context_limit,membership_event_at,trigger_mode) VALUES('qq',$1,$2,$3,$4,$5,CASE WHEN $3='group' THEN $6::timestamptz END,CASE WHEN $3='group' THEN 'smart' ELSE 'mention_only' END) ON CONFLICT(channel,bot_id,platform_id) DO UPDATE SET updated_at=now(),
		bot_removed=conversations.bot_removed AND conversations.membership_event_at>EXCLUDED.membership_event_at,
		membership_event_at=GREATEST(conversations.membership_event_at,EXCLUDED.membership_event_at),
		name=CASE WHEN conversations.name='' OR conversations.name=conversations.platform_id OR conversations.name LIKE 'QQ 群聊 · %' OR conversations.name LIKE 'QQ 用户 · %' THEN EXCLUDED.name ELSE conversations.name END RETURNING id::text,trigger_mode,enabled AND NOT bot_removed,enabled AND NOT bot_removed AND COALESCE((guard_policy->>'enabled')::bool,false)`, msg.BotID, msg.ConversationID, msg.ConversationType, conversationName, settings.DefaultContextLimit, msg.EventTime).Scan(&cid, &triggerMode, &conversationEnabled, &guardEnabled)
	if err != nil {
		return err
	}
	if msg.ConversationType == "group" {
		_, err = tx.Exec(ctx, `INSERT INTO agent_jobs(kind,payload,dedupe_key) SELECT 'qq_group_identity',jsonb_build_object('conversationId',c.id),'qq_group_identity:'||c.id::text FROM conversations c WHERE c.id=$1 AND NOT c.bot_removed AND `+needsGroupInfo+` ON CONFLICT DO NOTHING`, cid)
		if err != nil {
			return err
		}
	}
	if msg.SenderID != "" {
		_, err = tx.Exec(ctx, `INSERT INTO conversation_members(conversation_id,platform_user_id,display_name,active,last_seen_at,qq_avatar,qq_union_id) VALUES($1,$2,$3,true,$4,COALESCE($5::jsonb#>>'{d,author,avatar}',''),COALESCE($5::jsonb#>>'{d,author,union_openid}','')) ON CONFLICT(conversation_id,platform_user_id) DO UPDATE SET qq_avatar=COALESCE(NULLIF(EXCLUDED.qq_avatar,''),conversation_members.qq_avatar),qq_union_id=COALESCE(NULLIF(EXCLUDED.qq_union_id,''),conversation_members.qq_union_id),display_name=CASE WHEN EXCLUDED.display_name<>'' THEN EXCLUDED.display_name ELSE conversation_members.display_name END,active=true,membership_updated_at=clock_timestamp(),last_seen_at=EXCLUDED.last_seen_at`, cid, msg.SenderID, msg.SenderName, msg.EventTime, string(msg.Raw))
		if err != nil {
			return err
		}
		var rawUnion struct {
			D struct {
				Author struct {
					UnionOpenID string `json:"union_openid"`
				} `json:"author"`
			} `json:"d"`
		}
		_ = json.Unmarshal(msg.Raw, &rawUnion)
		if strings.TrimSpace(rawUnion.D.Author.UnionOpenID) != "" {
			if _, err = a.resolveSubjectTx(ctx, tx, msg.BotID, cid, msg.ConversationType, msg.SenderID, msg.SenderName, rawUnion.D.Author.UnionOpenID); err != nil {
				return err
			}
		}
	}
	parts, _ := json.Marshal(msg.Parts)
	var mid string
	err = tx.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,platform_message_id,event_type,content,parts,raw_event,event_at,reply_deadline)
		VALUES('qq',$1,$2,'inbound',$3,$4,$5,$6,$7,$8::jsonb,$9::jsonb,$10,$11)
		ON CONFLICT(channel,bot_id,platform_message_id) WHERE platform_message_id IS NOT NULL DO UPDATE SET
			event_type=CASE WHEN EXCLUDED.event_type='GROUP_AT_MESSAGE_CREATE' OR ($12 AND messages.event_type<>'GROUP_AT_MESSAGE_CREATE') THEN EXCLUDED.event_type ELSE messages.event_type END,
			content=CASE WHEN EXCLUDED.event_type='GROUP_AT_MESSAGE_CREATE' OR ($12 AND messages.event_type<>'GROUP_AT_MESSAGE_CREATE') THEN EXCLUDED.content ELSE messages.content END,
			parts=CASE
                WHEN messages.parts @> '[{"type":"image"}]'::jsonb THEN messages.parts
                WHEN EXCLUDED.parts @> '[{"type":"image"}]'::jsonb OR EXCLUDED.event_type='GROUP_AT_MESSAGE_CREATE' OR ($12 AND messages.event_type<>'GROUP_AT_MESSAGE_CREATE') THEN EXCLUDED.parts
                ELSE messages.parts END,
			raw_event=CASE WHEN EXCLUDED.event_type='GROUP_AT_MESSAGE_CREATE' OR ($12 AND messages.event_type<>'GROUP_AT_MESSAGE_CREATE') THEN EXCLUDED.raw_event ELSE messages.raw_event END,
			reply_deadline=CASE WHEN EXCLUDED.event_type='GROUP_AT_MESSAGE_CREATE' OR ($12 AND messages.event_type<>'GROUP_AT_MESSAGE_CREATE') THEN EXCLUDED.reply_deadline ELSE messages.reply_deadline END
		RETURNING id::text`, msg.BotID, cid, msg.SenderID, msg.SenderName, msg.PlatformMessageID, msg.EventType, msg.Text, string(parts), string(msg.Raw), msg.EventTime, msg.ReplyDeadline, msg.MentionsBot).Scan(&mid)
	if err != nil {
		return err
	}
	if index := qq.ReferenceIndex(msg.Raw); index != "" {
		if _, err = tx.Exec(ctx, "UPDATE messages SET qq_ref_idx=$2 WHERE id=$1 AND qq_ref_idx=''", mid, index); err != nil {
			return err
		}
	}
	var senderIsStaff bool
	if msg.ConversationType == "group" && msg.SenderID != "" {
		_ = tx.QueryRow(ctx, "SELECT is_staff FROM conversation_members WHERE conversation_id=$1 AND platform_user_id=$2", cid, msg.SenderID).Scan(&senderIsStaff)
	}
	var blocked bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM blocked_users WHERE bot_id=$1 AND platform_user_id=$2 AND (conversation_id IS NULL OR conversation_id=$3))`, msg.BotID, msg.SenderID, cid).Scan(&blocked); err != nil {
		return err
	}
	if blocked {
		if _, err = tx.Exec(ctx, `UPDATE messages SET context_excluded=true,context_exclusion_reason='blacklist' WHERE id=$1`, mid); err != nil {
			return err
		}
		if msg.ConversationType == "group" {
			if err = a.queueBlockedKick(ctx, tx, msg.BotID, cid, msg.SenderID); err != nil {
				return err
			}
		}
	}
	commitInbound := func() error {
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		if hasUncachedImage(msg.Parts) {
			a.enqueueJob(ctx, "cache_message_images", map[string]any{"messageId": mid}, "cache_images:"+mid)
		}
		return nil
	}
	if !blocked {
		handled, e := a.operatorCommand(ctx, tx, msg, cid, mid)
		if e != nil {
			return e
		}
		if handled {
			return commitInbound()
		}
	}
	needsReview := !blocked && guardEnabled && msg.ConversationType == "group"
	queue := qq.ShouldQueue(msg.EventType, triggerMode, msg.MentionsBot)
	if conversationEnabled && !blocked && !needsReview {
		linked, e := linkHandoffTurn(ctx, tx, msg.BotID, cid, msg.SenderID, msg.SenderName, mid, "", 0)
		if e != nil {
			return e
		}
		if linked {
			_, e = tx.Exec(ctx, "INSERT INTO inbox_tasks(message_id,status) VALUES($1,'handoff') ON CONFLICT DO NOTHING", mid)
			if e != nil {
				return e
			}
			return commitInbound()
		}
	}
	if !blocked && conversationEnabled {
		queue, err = joinReplyWindow(ctx, tx, cid, msg.SenderID, mid, queue)
		if err != nil {
			return err
		}
	}
	if needsReview {
		err = a.queueReview(ctx, tx, mid, queue)
		if err == nil {
			_, err = tx.Exec(ctx, "UPDATE messages SET context_excluded=true,context_exclusion_reason='pending_review' WHERE id=$1 AND NOT context_excluded AND EXISTS(SELECT 1 FROM group_reviews WHERE message_id=$1 AND status='pending')", mid)
		}
	} else if !blocked && queue {
		_, err = tx.Exec(ctx, "INSERT INTO inbox_tasks(message_id) VALUES($1) ON CONFLICT DO NOTHING", mid)
	}
	if err != nil {
		return err
	}
	if err = commitInbound(); err != nil {
		return err
	}
	if !blocked && !needsReview && senderIsStaff && (strings.TrimSpace(msg.Text) != "" || hasContentPart(msg.Parts, "image") || hasContentPart(msg.Parts, "video")) {
		a.enqueueJob(ctx, "staff_answer", map[string]any{"messageId": mid}, "staff_answer:"+mid)
	}
	return nil
}

func inboundConversationName(msg *domain.InboundMessage) string {
	if name := strings.TrimSpace(msg.ConversationName); name != "" {
		return name
	}
	prefix := "QQ 群聊 · "
	if msg.ConversationType == "private" {
		prefix = "QQ 用户 · "
	}
	return prefix + shortPlatformID(msg.ConversationID)
}

func shortPlatformID(id string) string {
	runes := []rune(id)
	if len(runes) > 6 {
		runes = runes[len(runes)-6:]
	}
	return string(runes)
}

func (a *App) persistQQGroupEvent(ctx context.Context, tx pgx.Tx, botID string, env qq.Envelope, contextLimit int) error {
	if env.T == "GROUP_JOIN_REQUEST" {
		return a.queueJoinApproval(ctx, tx, botID, env.D)
	}
	switch env.T {
	case qq.ProactiveChange, qq.ReceiveScopeChange, qq.MemberRoleChange, qq.PermissionChange:
		return persistQQBotChange(ctx, tx, botID, env, contextLimit)
	case "GROUP_ADD_ROBOT", "GROUP_DEL_ROBOT", "GROUP_MEMBER_ADD", "GROUP_MEMBER_REMOVE", "GROUP_MSG_RECEIVE", "GROUP_MSG_REJECT":
	default:
		return nil
	}
	var event struct {
		Timestamp    int64  `json:"timestamp"`
		Union        string `json:"union_group_openid"`
		User         string `json:"user_openid"`
		GroupOpenID  string `json:"group_openid"`
		MemberOpenID string `json:"member_openid"`
		OpMemberID   string `json:"op_member_openid"`
	}
	if err := json.Unmarshal(env.D, &event); err != nil || event.GroupOpenID == "" {
		return err
	}
	var conversationID string
	err := tx.QueryRow(ctx, `INSERT INTO conversations(channel,bot_id,platform_id,type,name,context_limit,trigger_mode) VALUES('qq',$1,$2,'group',$3,$4,'smart') ON CONFLICT(channel,bot_id,platform_id) DO UPDATE SET updated_at=now() RETURNING id::text`, botID, event.GroupOpenID, "QQ 群聊 · "+shortPlatformID(event.GroupOpenID), contextLimit).Scan(&conversationID)
	if err != nil {
		return err
	}
	occurred := time.Now()
	if event.Timestamp > 0 {
		occurred = time.Unix(event.Timestamp, 0)
	}
	if event.Union != "" {
		if _, err = tx.Exec(ctx, "UPDATE conversations SET qq_group_info=qq_group_info||jsonb_build_object('union_group_openid',$2::text) WHERE id=$1", conversationID, event.Union); err != nil {
			return err
		}
	}
	if env.T == "GROUP_DEL_ROBOT" || env.T == "GROUP_ADD_ROBOT" {
		removed := env.T == "GROUP_DEL_ROBOT"
		_, err = tx.Exec(ctx, `UPDATE conversations SET bot_removed=$2,membership_event_at=$3,
			qq_bot_state=CASE WHEN bot_removed<>$2 THEN jsonb_build_object('since',$4::bigint) ELSE qq_bot_state END
			WHERE id=$1 AND (membership_event_at IS NULL OR membership_event_at<=$3)`, conversationID, removed, occurred, occurred.Unix())
		return err
	}
	memberID := event.MemberOpenID
	if memberID == "" && (env.T == "GROUP_MEMBER_ADD" || env.T == "GROUP_MEMBER_REMOVE") {
		memberID = event.User
		if memberID == "" {
			memberID = event.OpMemberID
		}
	}
	if memberID != "" {
		active := env.T != "GROUP_MEMBER_REMOVE"
		_, err = tx.Exec(ctx, `INSERT INTO conversation_members(conversation_id,platform_user_id,active,last_seen_at,membership_updated_at,qq_joined_at) VALUES($1,$2,$3,$4,$4,CASE WHEN $5 THEN $4::timestamptz END) ON CONFLICT(conversation_id,platform_user_id) DO UPDATE SET active=EXCLUDED.active,membership_updated_at=EXCLUDED.membership_updated_at,last_seen_at=GREATEST(conversation_members.last_seen_at,EXCLUDED.last_seen_at),qq_joined_at=COALESCE(EXCLUDED.qq_joined_at,conversation_members.qq_joined_at) WHERE conversation_members.membership_updated_at<=EXCLUDED.membership_updated_at`, conversationID, memberID, active, occurred, env.T == "GROUP_MEMBER_ADD")
	}
	if err == nil && env.T == "GROUP_MEMBER_ADD" && event.MemberOpenID != "" {
		err = a.queueBlockedKick(ctx, tx, botID, conversationID, memberID)
		if err == nil && event.Timestamp > 0 {
			err = queueWelcome(ctx, tx, conversationID, memberID, occurred)
		}
	}
	return err
}

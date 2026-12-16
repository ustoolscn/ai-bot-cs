package app

import (
	"context"
	"errors"
	"time"

	"ai-bot/backend/internal/qq"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

// Missing pointers / map entries are unknown. An explicit false is a QQ decision.
type qqBotState struct {
	MemberOpenID string          `json:"memberOpenId,omitempty"`
	JoinedAt     *time.Time      `json:"joinedAt,omitempty"`
	Proactive    *bool           `json:"allowProactiveMsg,omitempty"`
	ReceiveScope string          `json:"recvMsgSetting,omitempty"`
	Role         string          `json:"memberRole,omitempty"`
	Permissions  map[string]bool `json:"adminPermissions,omitempty"`
	UpdatedAt    time.Time       `json:"updatedAt"`
	SyncedAt     *time.Time      `json:"syncedAt,omitempty"`
}

// A snapshot may race a webhook. Permissions also change independently. Keep
// per-field timestamps private and expose only the merged state to the admin UI.
type qqBotStateCache struct {
	State  qqBotState       `json:"state"`
	Clocks map[string]int64 `json:"clocks"`
	Since  int64            `json:"since,omitempty"`
}

func (cache *qqBotStateCache) merge(update qq.BotState, at time.Time, snapshot bool) bool {
	// Event timestamps have second precision. Give a webhook precedence
	// over a competing refresh that started during that same second.
	ts := at.UnixMicro()
	if !snapshot {
		ts = (at.Unix()+1)*1_000_000 - 1
	}
	if at.Unix() < cache.Since {
		return false
	}
	state := &cache.State
	if state.MemberOpenID != "" && state.MemberOpenID != update.MemberOpenID {
		if !snapshot || at.Before(state.UpdatedAt) {
			return false
		}
		*cache = qqBotStateCache{Since: at.Unix()}
	}
	if cache.Clocks == nil {
		cache.Clocks = make(map[string]int64)
	}
	changed := false
	accept := func(key string) bool {
		if ts < cache.Clocks[key] {
			return false
		}
		cache.Clocks[key] = ts
		changed = true
		return true
	}
	if snapshot && accept("snapshot") {
		state.SyncedAt = &at
		state.JoinedAt = update.JoinedAt
	}
	if update.Proactive != nil && accept("proactive") {
		state.Proactive = update.Proactive
	}
	if update.ReceiveScope != "" && accept("scope") {
		state.ReceiveScope = update.ReceiveScope
	}
	// A new role invalidates grants from the previous role. QQ can omit the
	// snapshot on promotion. Never infer a grant or a refusal from an omission.
	if update.Role != "" && accept("role") {
		if !snapshot || state.Role != update.Role || update.Permissions != nil {
			for _, key := range []string{qq.RemoveMember, qq.RecallOthers, qq.MentionAll} {
				if accept(key) {
					delete(state.Permissions, key)
				}
			}
		}
		state.Role = update.Role
	}
	for _, grant := range update.Permissions {
		switch grant.Permission {
		case qq.RemoveMember, qq.RecallOthers, qq.MentionAll:
			if grant.Authorized != nil && accept(grant.Permission) {
				if state.Permissions == nil {
					state.Permissions = make(map[string]bool)
				}
				state.Permissions[grant.Permission] = *grant.Authorized
			}
		}
	}
	if changed {
		state.MemberOpenID = update.MemberOpenID
		if at.After(state.UpdatedAt) {
			state.UpdatedAt = at
		}
	}
	return changed
}

func saveQQBotState(ctx context.Context, tx pgx.Tx, id string, update qq.BotState, at time.Time, snapshot bool) (qqBotState, error) {
	var cache qqBotStateCache
	err := tx.QueryRow(ctx, `SELECT qq_bot_state FROM conversations
        WHERE id=$1 AND channel='qq' AND type='group' AND NOT bot_removed FOR UPDATE`, id).Scan(&cache)
	if err != nil {
		return qqBotState{}, err
	}
	if cache.merge(update, at.UTC(), snapshot) {
		_, err = tx.Exec(ctx, `UPDATE conversations SET qq_bot_state=$2,updated_at=now() WHERE id=$1`, id, cache)
	}
	return cache.State, err
}

func persistQQBotChange(ctx context.Context, tx pgx.Tx, botID string, env qq.Envelope, contextLimit int) error {
	change, valid := qq.ParseBotStateChange(env)
	if !valid {
		return nil
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO conversations(channel,bot_id,platform_id,type,name,context_limit,trigger_mode)
        VALUES('qq',$1,$2,'group',$3,$4,'smart') ON CONFLICT(channel,bot_id,platform_id)
        DO UPDATE SET updated_at=now() WHERE conversations.type='group' AND NOT conversations.bot_removed
        RETURNING id::text`, botID, change.Group, "QQ 群聊 · "+shortPlatformID(change.Group), contextLimit).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = saveQQBotState(ctx, tx, id, change.BotState, time.Unix(change.Timestamp, 0), false)
	return err
}

func (a *App) refreshQQBotState(c *gin.Context, client *qq.Client, group string) {
	ctx := c.Request.Context()
	started := time.Now()
	state, err := client.GroupBotState(ctx, group)
	if err != nil {
		failQQRead(c, "qq_bot_state", err)
		return
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		fail(c, 500, "database_error", "读取群内状态失败")
		return
	}
	defer tx.Rollback(ctx)
	saved, err := saveQQBotState(ctx, tx, c.Param("id"), state, started, true)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(c, 404, "not_found", "机器人已退群或群聊不存在")
		return
	}
	if err != nil || tx.Commit(ctx) != nil {
		fail(c, 500, "database_error", "保存群内状态失败")
		return
	}
	ok(c, saved)
}

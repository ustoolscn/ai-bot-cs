package app

import (
	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/qq"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"strings"
	"time"
)

type qqTurnContext struct {
	Text            string
	RawContent      string
	DisplayContent  string
	MentionNames    map[string]string
	Mentions        []qq.MentionTarget
	HasQuote        bool
	QuoteTargetRole string // bot | staff | member | self | unknown | ""
	QuoteTargetName string
}

func parseQQTime(s string) *time.Time {
	v, e := time.Parse(time.RFC3339, s)
	if e != nil {
		return nil
	}
	return &v
}

func (a *App) qqContext(ctx context.Context, j inboxJob) (string, error) {
	info, err := a.qqMessageContext(ctx, j, "")
	if err != nil {
		return "", err
	}
	return info.Text, nil
}

func (a *App) qqMessageContext(ctx context.Context, j inboxJob, currentSenderID string) (qqTurnContext, error) {
	var raw, namesRaw []byte
	var rawContent string
	if err := a.db.QueryRow(ctx, "SELECT m.raw_event, COALESCE(m.content,''), message_mention_names(m, COALESCE(m.content,'')) FROM messages m WHERE m.id=$1", j.MessageID).Scan(&raw, &rawContent, &namesRaw); err != nil {
		return qqTurnContext{}, err
	}
	out := qqTurnContext{
		RawContent:     rawContent,
		DisplayContent: j.Content,
	}
	if len(namesRaw) > 0 {
		_ = json.Unmarshal(namesRaw, &out.MentionNames)
	}
	details := qq.DescribeEvent(raw)
	out.Mentions = details.Mentions
	out.HasQuote = details.Reference != "" || details.IsQuote
	if details.Reference != "" {
		var who, direction, eventType, quotedSenderID, body string
		var quotedIsStaff, hidden bool
		err := a.db.QueryRow(ctx, `SELECT
			CASE WHEN m.direction='outbound' AND COALESCE(m.event_type,'')<>'HUMAN_REPLY' THEN '机器人' ELSE `+memberDisplayNameSQL+` END,
			m.direction, COALESCE(m.event_type,''), COALESCE(m.sender_id,''), COALESCE(cm.is_staff,false), COALESCE(m.content,''), NOT (`+visibleContextSQL+`)
			FROM messages m
			LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id
			WHERE m.conversation_id=$1 AND m.qq_ref_idx=$2 AND m.id<>$3
			ORDER BY m.created_at DESC LIMIT 1`, j.ConversationID, details.Reference, j.MessageID).Scan(&who, &direction, &eventType, &quotedSenderID, &quotedIsStaff, &body, &hidden)
		switch {
		case err == nil && hidden:
			details.Elements = "引用内容不可用"
			out.QuoteTargetRole = "unknown"
		case err == nil:
			if direction != "outbound" || eventType == "HUMAN_REPLY" {
				who = speakerDisplayName(who, quotedSenderID)
			}
			if strings.TrimSpace(body) == "" {
				body = details.Elements
			}
			details.Elements = fmt.Sprintf("%s：%s", who, body)
			switch {
			case direction == "outbound" && eventType != "HUMAN_REPLY":
				out.QuoteTargetRole = "bot"
				out.QuoteTargetName = "机器人"
			case eventType == "HUMAN_REPLY" || quotedIsStaff:
				out.QuoteTargetRole = "staff"
				out.QuoteTargetName = who
			case currentSenderID != "" && quotedSenderID != "" && quotedSenderID == currentSenderID:
				out.QuoteTargetRole = "self"
				out.QuoteTargetName = who
			default:
				out.QuoteTargetRole = "member"
				out.QuoteTargetName = who
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return qqTurnContext{}, err
		default:
			out.QuoteTargetRole = "unknown"
			if details.Elements == "" {
				details.Elements = "未取得原文"
			}
		}
	} else if details.IsQuote {
		out.QuoteTargetRole = "unknown"
	}
	parts := []string{j.Content}
	if details.Elements != "" {
		label := "消息元素"
		if details.Reference != "" || details.IsQuote {
			label = "用户引用的原文"
		}
		parts = append(parts, label+"："+agent.TruncateRunes(details.Elements, 4000))
	}
	if extra := dedupeMentionExtra(j.Content, details.Mentions, details.Extra); extra != "" {
		parts = append(parts, agent.TruncateRunes(extra, 1600))
	}
	out.Text = strings.TrimSpace(strings.Join(parts, "\n"))
	return out, nil
}

// dedupeMentionExtra drops redundant "@name" annotations when display_mentions already rendered
// that mention in the visible message body, keeping only stripped mentions or special markers.
func dedupeMentionExtra(display string, mentions []qq.MentionTarget, fallback string) string {
	if len(mentions) == 0 {
		return strings.TrimSpace(fallback)
	}
	lowerDisplay := strings.ToLower(display)
	var extra []string
	for _, m := range mentions {
		if m.Scope == "all" {
			if !strings.Contains(lowerDisplay, "@全体成员") && !strings.Contains(lowerDisplay, "@所有人") && !strings.Contains(lowerDisplay, "@all") {
				extra = append(extra, "@全体成员")
			}
			continue
		}
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = strings.TrimSpace(m.ID)
		}
		if name == "" {
			continue
		}
		alreadyVisible := strings.Contains(lowerDisplay, "@"+strings.ToLower(name))
		if alreadyVisible && !m.Bot {
			continue
		}
		label := name
		if m.Bot {
			label += "（机器人）"
		}
		extra = append(extra, strings.TrimSpace("@"+label+" "+m.Role))
	}
	return strings.Join(extra, " ")
}

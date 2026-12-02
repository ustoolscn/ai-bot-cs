package app

import (
	"fmt"
	"strings"
	"time"

	"ai-bot/backend/internal/agent"
)

// memberDisplayNameSQL resolves a human-readable member display name by preferring
// the current conversation_members nickname/QQ username before falling back to
// the historical messages.sender_name snapshot (ignoring raw openid echoes).
const memberDisplayNameSQL = `COALESCE(NULLIF(NULLIF(cm.display_name,''),m.sender_id),NULLIF(NULLIF(m.sender_name,''),m.sender_id),NULLIF(NULLIF(cm.qq_username,''),m.sender_id),'')`

func memberDisplayNameSQLFor(msgAlias, memberAlias string) string {
	return fmt.Sprintf(
		`COALESCE(NULLIF(NULLIF(%s.display_name,''),%s.sender_id),NULLIF(NULLIF(%s.sender_name,''),%s.sender_id),NULLIF(NULLIF(%s.qq_username,''),%s.sender_id),'')`,
		memberAlias, msgAlias, msgAlias, msgAlias, memberAlias, msgAlias,
	)
}

func isOpaquePlatformID(s string) bool {
	if len(s) < 16 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// speakerDisplayName turns a raw nickname + sender ID pair into a concise,
// human- and LLM-distinguishable speaker label without leaking long opaque
// QQ openids as raw 32-char hashes.
func speakerDisplayName(name, senderID string) string {
	n := strings.TrimSpace(name)
	id := strings.TrimSpace(senderID)
	if n != "" && n != id && !isOpaquePlatformID(n) {
		return n
	}
	if id != "" {
		if isOpaquePlatformID(id) {
			return "成员_" + shortPlatformID(id)
		}
		return id
	}
	return n
}

func shortSpeakerTag(senderID string) string {
	runes := []rune(strings.TrimSpace(senderID))
	if len(runes) > 4 {
		runes = runes[len(runes)-4:]
	}
	return string(runes)
}

// speakerRegistry assigns a single, collision-free label to every participant
// within one turn's context so history turns, history images, assistant reply
// targets, and the current user message all refer to the same person identically.
type speakerRegistry struct {
	conversationType string
	currentSenderID  string
	currentName      string
	byID             map[string]string
	nameOwners       map[string]map[string]bool
}

func newSpeakerRegistry(conversationType, currentSenderID, currentSenderName string, turns []agent.Turn, imgs contextImageBundle) *speakerRegistry {
	r := &speakerRegistry{
		conversationType: conversationType,
		currentSenderID:  strings.TrimSpace(currentSenderID),
		currentName:      strings.TrimSpace(currentSenderName),
		byID:             map[string]string{},
		nameOwners:       map[string]map[string]bool{},
	}
	for _, t := range turns {
		if t.Role == "user" {
			r.observe(t.SenderID, t.Name)
		} else {
			r.observe(t.ReplyToSender, t.ReplyToName)
		}
	}
	for _, it := range imgs.Earlier {
		if it.Ref.Direction != "outbound" {
			r.observe(it.Ref.SenderID, it.Ref.Sender)
		}
	}
	for _, list := range imgs.ByMessage {
		for _, it := range list {
			if it.Ref.Direction != "outbound" {
				r.observe(it.Ref.SenderID, it.Ref.Sender)
			}
		}
	}
	for _, it := range imgs.Current {
		if it.Ref.Direction != "outbound" {
			r.observe(it.Ref.SenderID, it.Ref.Sender)
		}
	}
	r.observe(currentSenderID, currentSenderName)
	r.finalize()
	return r
}

func (r *speakerRegistry) observe(senderID, name string) {
	id := strings.TrimSpace(senderID)
	n := strings.TrimSpace(name)
	if id == "" {
		return
	}
	cleanName := ""
	if n != "" && n != id && !isOpaquePlatformID(n) {
		cleanName = n
	}
	if cleanName != "" {
		r.byID[id] = cleanName
	} else if _, exists := r.byID[id]; !exists {
		r.byID[id] = speakerDisplayName("", id)
	}
}

func (r *speakerRegistry) finalize() {
	for id, base := range r.byID {
		key := strings.ToLower(strings.TrimSpace(base))
		if key == "" {
			continue
		}
		if r.nameOwners[key] == nil {
			r.nameOwners[key] = map[string]bool{}
		}
		r.nameOwners[key][id] = true
	}
}

func (r *speakerRegistry) label(senderID, name string) string {
	id := strings.TrimSpace(senderID)
	base := ""
	if id != "" {
		base = r.byID[id]
	}
	if base == "" {
		base = speakerDisplayName(name, id)
	}
	if base == "" {
		return ""
	}
	if id != "" && r.conversationType == "group" {
		if owners := r.nameOwners[strings.ToLower(strings.TrimSpace(base))]; len(owners) > 1 {
			if tag := shortSpeakerTag(id); tag != "" {
				return fmt.Sprintf("%s(#%s)", base, tag)
			}
		}
	}
	return base
}

func (r *speakerRegistry) currentSpeaker() string {
	if lbl := r.label(r.currentSenderID, r.currentName); lbl != "" {
		return lbl
	}
	if r.conversationType == "group" {
		return "当前群友"
	}
	return ""
}

func (r *speakerRegistry) isCurrentSpeaker(senderID, name string) bool {
	id := strings.TrimSpace(senderID)
	if r.currentSenderID != "" && id != "" {
		return id == r.currentSenderID
	}
	// If either side has a concrete senderID while the other does not, do not
	// guess identity by display name alone when another ID is known.
	if r.currentSenderID != "" || id != "" {
		return false
	}
	cur := strings.TrimSpace(r.currentName)
	other := strings.TrimSpace(name)
	return cur != "" && other != "" && strings.EqualFold(cur, other)
}

func formatTurnTimePrefix(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return "[" + at.In(chinaLocation).Format("15:04") + "] "
}

func formatCurrentGroupMessage(
	speaker string,
	isStaff bool,
	content string,
	currentImgs []numberedImage,
	hasFallbackImages bool,
	hasHistoryImages bool,
	priorImage bool,
) string {
	name := firstNonEmpty(strings.TrimSpace(speaker), "当前群友")
	speakerTag := name
	if isStaff {
		speakerTag = "【官方客服】" + name
	}
	headerParts := []string{
		"当前待回复群消息",
		"发言人：" + speakerTag,
	}
	switch {
	case len(currentImgs) > 0:
		ids := make([]string, 0, len(currentImgs))
		for _, it := range currentImgs {
			ids = append(ids, it.Ref.ID)
		}
		if priorImage {
			headerParts = append(headerParts, "关联该发言人上一条未答附图："+strings.Join(ids, ", "))
		} else {
			headerParts = append(headerParts, "本轮附带图片："+strings.Join(ids, ", "))
		}
	case hasFallbackImages:
		if priorImage {
			headerParts = append(headerParts, "关联该发言人上一条未答附图")
		} else {
			headerParts = append(headerParts, "本轮附带图片")
		}
	case hasHistoryImages:
		headerParts = append(headerParts, "本轮未附带图片")
	}
	return fmt.Sprintf("【%s】\n%s: %s", strings.Join(headerParts, "｜"), speakerTag, strings.TrimSpace(content))
}

func formatRewriteTranscript(conversationType, currentSenderID, currentSenderName string, turns []agent.Turn, query string) string {
	reg := newSpeakerRegistry(conversationType, currentSenderID, currentSenderName, turns, contextImageBundle{})
	var b strings.Builder
	for _, t := range turns {
		if t.Role == "assistant" {
			role := "客服"
			if conversationType == "group" {
				if replyTo := reg.label(t.ReplyToSender, t.ReplyToName); replyTo != "" {
					role = "客服（回复 " + replyTo + "）"
				}
			}
			fmt.Fprintf(&b, "%s：%s\n", role, agent.TruncateRunes(t.Content, 300))
			continue
		}
		role := "用户"
		if conversationType == "group" {
			speaker := firstNonEmpty(reg.label(t.SenderID, t.Name), "群友")
			if t.Staff {
				speaker = "【官方客服】" + speaker
			}
			if reg.isCurrentSpeaker(t.SenderID, t.Name) {
				speaker += "（当前发言人）"
			}
			role = speaker
		}
		fmt.Fprintf(&b, "%s：%s\n", role, agent.TruncateRunes(t.Content, 300))
	}
	if conversationType == "group" {
		fmt.Fprintf(&b, "当前发言人（%s）最新一句：%s", reg.currentSpeaker(), query)
	} else {
		fmt.Fprintf(&b, "用户最新一句：%s", query)
	}
	return b.String()
}

func formatPerceptionRecent(conversationType, currentSenderID, currentSenderName string, turns []agent.Turn) ([]string, string) {
	reg := newSpeakerRegistry(conversationType, currentSenderID, currentSenderName, turns, contextImageBundle{})
	out := make([]string, 0, len(turns))
	for _, t := range turns {
		if t.Role == "assistant" {
			who := "你"
			if conversationType == "group" {
				if replyTo := reg.label(t.ReplyToSender, t.ReplyToName); replyTo != "" {
					who = "你（回复 " + replyTo + "）"
				}
			}
			out = append(out, who+"："+agent.TruncateRunes(t.Content, 160))
			continue
		}
		who := "用户"
		if conversationType == "group" {
			speaker := firstNonEmpty(reg.label(t.SenderID, t.Name), "群友")
			if t.Staff {
				speaker = "【官方客服】" + speaker
			}
			if reg.isCurrentSpeaker(t.SenderID, t.Name) {
				speaker += "（当前发言人）"
			}
			who = speaker
		}
		out = append(out, who+"："+agent.TruncateRunes(t.Content, 160))
	}
	return out, reg.currentSpeaker()
}

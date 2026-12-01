package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
)

// TurnPerception captures pre-reply intent, addressee judgment, emotional valence, sarcasm, and memory focus.
type TurnPerception struct {
	Reply               *bool    `json:"reply,omitempty"`
	Addressee           string   `json:"addressee,omitempty"`           // bot | other | everyone | unclear
	ReplyConfidence     *float64 `json:"replyConfidence,omitempty"`     // 0.0 - 1.0 raw confidence that this turn needs our reply
	WeightDelta         float64  `json:"weightDelta,omitempty"`         // deterministic addressee weight adjustment
	WeightedScore       *float64 `json:"weightedScore,omitempty"`       // clamp(replyConfidence + weightDelta, 0, 1)
	WeightBlockedReason string   `json:"weightBlockedReason,omitempty"` // populated when addressee weighting suppresses a reply
	ReplyMode           string   `json:"replyMode,omitempty"`           // help | empathy | banter | brief_ack
	SocialOnly          bool     `json:"socialOnly,omitempty"`
	NeedsWebSearch      bool     `json:"needsWebSearch,omitempty"`
	IsChimeIn           bool     `json:"isChimeIn,omitempty"`
	UserMood            string   `json:"userMood,omitempty"`
	MoodIntensity       float64  `json:"moodIntensity,omitempty"`
	Valence             float64  `json:"valence,omitempty"`
	Sarcasm             bool     `json:"sarcasm,omitempty"`
	NeedEmpathyFirst    bool     `json:"needEmpathyFirst,omitempty"`
	MemoryFocus         string   `json:"memoryFocus,omitempty"` // facts | episodes | inside_jokes | issues | all | none
	TopicHint           string   `json:"topicHint,omitempty"`
	SuggestHandoff      bool     `json:"suggestHandoff,omitempty"`
}

func (p *TurnPerception) normalize(fallbackSocial bool) {
	switch strings.ToLower(strings.TrimSpace(p.Addressee)) {
	case "bot", "other", "everyone", "unclear":
		p.Addressee = strings.ToLower(strings.TrimSpace(p.Addressee))
	default:
		p.Addressee = ""
	}
	if p.ReplyConfidence != nil {
		v := clampUnit(*p.ReplyConfidence)
		p.ReplyConfidence = &v
	}
	switch p.ReplyMode {
	case "help", "empathy", "banter", "brief_ack":
	default:
		if p.SocialOnly || fallbackSocial {
			p.ReplyMode = "banter"
		} else {
			p.ReplyMode = "help"
		}
	}
	if p.UserMood == "" {
		p.UserMood = "平静"
	}
	if p.MoodIntensity < 0 {
		p.MoodIntensity = 0
	} else if p.MoodIntensity > 1 {
		p.MoodIntensity = 1
	}
	if p.Valence < -1 {
		p.Valence = -1
	} else if p.Valence > 1 {
		p.Valence = 1
	}
	switch p.MemoryFocus {
	case "facts", "episodes", "inside_jokes", "issues", "all", "none":
	default:
		if p.ReplyMode == "banter" || p.ReplyMode == "empathy" {
			p.MemoryFocus = "episodes"
		} else {
			p.MemoryFocus = "all"
		}
	}
	p.TopicHint = agent.TruncateRunes(strings.TrimSpace(p.TopicHint), 30)
}

func inQuietHours(startStr, endStr string, now time.Time) bool {
	if startStr == "" || endStr == "" || startStr == endStr {
		return false
	}
	parseMin := func(s string) (int, bool) {
		parts := strings.Split(strings.TrimSpace(s), ":")
		if len(parts) != 2 {
			return 0, false
		}
		h, err1 := strconv.Atoi(parts[0])
		m, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
			return 0, false
		}
		return h*60 + m, true
	}
	sMin, ok1 := parseMin(startStr)
	eMin, ok2 := parseMin(endStr)
	if !ok1 || !ok2 {
		return false
	}
	cur := now.In(chinaLocation).Hour()*60 + now.In(chinaLocation).Minute()
	if sMin < eMin {
		return cur >= sMin && cur < eMin
	}
	// Overnight window such as 01:00 -> 08:00 or 23:00 -> 07:30
	return cur >= sMin || cur < eMin
}

func isChimeInBlocked(s agent.Settings, lastChimeAt *time.Time, lastSenderIsBot bool, now time.Time) (bool, string) {
	if !s.Companion.Enabled || s.Companion.GroupChimeIn == "" || s.Companion.GroupChimeIn == "off" {
		return true, "chime_in_disabled"
	}
	if lastSenderIsBot {
		return true, "last_message_from_bot"
	}
	if inQuietHours(s.Companion.QuietHoursStart, s.Companion.QuietHoursEnd, now) {
		return true, "quiet_hours"
	}
	cooldown := time.Duration(s.Companion.ChimeInCooldownMinutes) * time.Minute
	switch s.Companion.GroupChimeIn {
	case "restrained":
		cooldown = max(cooldown, 15*time.Minute)
	case "active":
		cooldown = min(cooldown, 5*time.Minute)
	}
	if lastChimeAt != nil && now.Sub(*lastChimeAt) < cooldown {
		return true, "cooldown_active"
	}
	return false, ""
}

const privatePerceptionPrompt = `你是对话情绪与社交意图前置感知器。只分析“当前消息”并结合近期对话判断用户此刻情绪与回应模式。
输出 JSON（不要输出其它内容）：
{
  "replyMode": "help|empathy|banter|brief_ack",
  "socialOnly": true/false,
  "userMood": "开心|兴奋|平静|调侃|困惑|委屈|焦虑|不满|愤怒|疲惫",
  "moodIntensity": 0.0-1.0,
  "valence": -1.0到1.0,
  "sarcasm": true/false,
  "needEmpathyFirst": true/false,
  "memoryFocus": "facts|episodes|inside_jokes|issues|all|none",
  "topicHint": "15字以内话题摘要",
  "suggestHandoff": true/false
}
多段合并消息规则（非常重要）：
- 若“当前消息”由同一用户连续分段合并而成（或入参包含“合并分段消息”），必须综合全部各段判断：情绪（userMood / moodIntensity / valence / needEmpathyFirst / sarcasm）以各段中最强烈、最负面的那一段为准（峰值原则），严禁因最后一段是简短追问（如“美元吗”“？”）或“@某人”就把前段的强烈不满、愤怒或质疑稀释成“平静”。
- 只要任意分段包含明确业务提问、价格质疑、报错排障或操作请求，replyMode 必须为 "help" 且 socialOnly 为 false（若同时带有强烈不满/质疑，标记对应负面 userMood 且 needEmpathyFirst:true）。
replyMode 判定标准：
- help：明确提出新业务问题、报价查询、价格质疑、故障排障、追问细节，或要求执行具体操作/工具任务（如生图、画图、做图、查状态、生成网页，包括承接前文确认执行如“你生成吧”“帮我画一个”）（socialOnly:false）。
- empathy：纯倾诉、发牢骚、抱怨肉疼，没有提出新业务问题、价格质疑或操作请求（socialOnly:true）。
- banter：日常闲聊、接梗、开玩笑，没有提出新业务问题或操作请求（socialOnly:true）。
- brief_ack：简短附和、感慨、收尾（如“好的”“收到”“得把算力钱搞回来”），即使含业务词但未提问也未要求执行操作时填 brief_ack 且 socialOnly:true。
发现用户说反话/阴阳怪气时 sarcasm 为 true。`

// perceivePrivateTurn performs a fast, non-blocking pre-reply emotion and intent prediction for DMs.
func (a *App) perceivePrivateTurn(ctx context.Context, s agent.Settings, profileID, messageID, content string, recent []agent.Turn, images ...domain.ChatContentPart) TurnPerception {
	p, _ := a.perceiveTurnEmotion(ctx, s, profileID, messageID, content, recent, nil, images...)
	return p
}

// perceiveTurnEmotion runs pre-reply emotion and intent perception with optional merged segment metadata.
// The boolean return distinguishes a valid model prediction from a timeout/error fallback.
func (a *App) perceiveTurnEmotion(ctx context.Context, s agent.Settings, profileID, messageID, content string, recent []agent.Turn, mergedSegments []string, images ...domain.ChatContentPart) (TurnPerception, bool) {
	var p TurnPerception
	p.SocialOnly = socialOnly(content)
	p.normalize(p.SocialOnly)
	if !s.Companion.Enabled || !s.Companion.RealTimeEmotion || (strings.TrimSpace(content) == "" && len(images) == 0) {
		return p, false
	}
	cl, pid, err := a.auxModel(ctx, s, profileID)
	if err != nil {
		return p, false
	}
	var recentText []string
	start := max(0, len(recent)-4)
	for _, t := range recent[start:] {
		who := "用户"
		if t.Role == "assistant" {
			who = "你"
		}
		recentText = append(recentText, who+"："+agent.TruncateRunes(t.Content, 160))
	}
	reqMap := map[string]any{
		"近期对话": recentText,
		"当前消息": agent.TruncateRunes(content, 1000),
		"含图片":  len(images) > 0,
	}
	if len(mergedSegments) > 1 {
		trimmed := make([]string, 0, len(mergedSegments))
		for _, seg := range mergedSegments {
			if s := strings.TrimSpace(seg); s != "" {
				trimmed = append(trimmed, agent.TruncateRunes(s, 300))
			}
		}
		if len(trimmed) > 1 {
			reqMap["合并分段数"] = len(trimmed)
			reqMap["合并分段消息"] = trimmed
		}
	}
	payload, _ := json.Marshal(reqMap)
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	started := time.Now()
	res, err := cl.ChatWith(pctx, []domain.ChatMessage{
		{Role: "system", Content: privatePerceptionPrompt},
		{Role: "user", Content: string(payload), Parts: images},
	}, domain.ChatOptions{DisableWebSearch: true})
	a.recordModelCall(ctx, "", messageID, pid, "emotion_perception", res, time.Since(started).Milliseconds(), err)
	if err != nil {
		return p, false
	}
	raw := agent.ExtractJSON(res.Content)
	if raw == "" {
		return p, false
	}
	var parsed TurnPerception
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return p, false
	}
	parsed.normalize(p.SocialOnly)
	return parsed, true
}

func hasEmotionSignal(p TurnPerception) bool {
	if strings.TrimSpace(p.TopicHint) != "" || p.MoodIntensity > 0 || p.Valence != 0 || p.NeedEmpathyFirst || p.Sarcasm {
		return true
	}
	mood := strings.TrimSpace(p.UserMood)
	return mood != "" && mood != "平静"
}

func isNegativePerception(p TurnPerception) bool {
	return isNegativeMoodString(p.UserMood) || p.Valence <= -0.3 || p.NeedEmpathyFirst
}

func isClearlyPositiveTurn(p TurnPerception) bool {
	if p.Valence >= 0.35 {
		return true
	}
	switch p.UserMood {
	case "开心", "兴奋":
		return p.MoodIntensity >= 0.4 && p.Valence >= 0
	}
	return false
}

func emotionPriorityScore(p TurnPerception) float64 {
	score := p.MoodIntensity + math.Abs(p.Valence)*0.5
	if isNegativePerception(p) {
		score += 1.0
	}
	if p.NeedEmpathyFirst {
		score += 0.3
	}
	if p.Sarcasm {
		score += 0.15
	}
	return score
}

func selectPeakPriorPerception(priors []TurnPerception) (TurnPerception, bool) {
	var best TurnPerception
	bestScore := -1.0
	found := false
	for _, p := range priors {
		if !hasEmotionSignal(p) {
			continue
		}
		sc := emotionPriorityScore(p)
		if !found || sc >= bestScore {
			best = p
			bestScore = sc
			found = true
		}
	}
	return best, found
}

// mergePriorPerceptions preserves strong emotional signals captured by earlier merged segments
// so a short follow-up (e.g. "美元吗") or an emotion-model timeout never flattens prior frustration into "平静".
func mergePriorPerceptions(current TurnPerception, currentHasEmotion bool, priors []TurnPerception) TurnPerception {
	peak, ok := selectPeakPriorPerception(priors)
	if !ok {
		return current
	}
	out := current
	if !currentHasEmotion {
		if peak.UserMood != "" {
			out.UserMood = peak.UserMood
		}
		out.MoodIntensity = peak.MoodIntensity
		out.Valence = peak.Valence
		out.Sarcasm = out.Sarcasm || peak.Sarcasm
		out.NeedEmpathyFirst = out.NeedEmpathyFirst || peak.NeedEmpathyFirst
		if strings.TrimSpace(out.TopicHint) == "" {
			out.TopicHint = peak.TopicHint
		}
		if (out.MemoryFocus == "" || out.MemoryFocus == "all") && peak.MemoryFocus != "" {
			out.MemoryFocus = peak.MemoryFocus
		}
		if peak.SuggestHandoff {
			out.SuggestHandoff = true
		}
		return out
	}

	if isNegativePerception(peak) && !isClearlyPositiveTurn(out) {
		if !isNegativePerception(out) {
			if peak.UserMood != "" && peak.UserMood != "平静" {
				out.UserMood = peak.UserMood
			}
		} else if peak.MoodIntensity > out.MoodIntensity && isNegativeMoodString(peak.UserMood) {
			out.UserMood = peak.UserMood
		}
		if peak.MoodIntensity > out.MoodIntensity {
			out.MoodIntensity = peak.MoodIntensity
		}
		if peak.Valence < out.Valence {
			out.Valence = peak.Valence
		}
		out.NeedEmpathyFirst = out.NeedEmpathyFirst || peak.NeedEmpathyFirst
		out.Sarcasm = out.Sarcasm || peak.Sarcasm
		if peak.SuggestHandoff {
			out.SuggestHandoff = true
		}
		return out
	}

	// Preserve non-negative strong emotion if the combined tail collapsed to flat neutral.
	if peak.MoodIntensity >= 0.55 && out.UserMood == "平静" && out.MoodIntensity < 0.3 && math.Abs(out.Valence) < 0.2 {
		out.UserMood = peak.UserMood
		out.MoodIntensity = peak.MoodIntensity
		out.Valence = peak.Valence
	}
	return out
}

func formatPriorEmotionHint(p TurnPerception) string {
	if !hasEmotionSignal(p) {
		return ""
	}
	var parts []string
	parts = append(parts, firstNonEmpty(p.UserMood, "平静"))
	if p.MoodIntensity > 0 {
		parts = append(parts, fmt.Sprintf("强度%.2f", p.MoodIntensity))
	}
	if p.NeedEmpathyFirst {
		parts = append(parts, "需优先共情")
	}
	if p.Sarcasm {
		parts = append(parts, "疑似反话")
	}
	if strings.TrimSpace(p.TopicHint) != "" {
		parts = append(parts, "话题："+strings.TrimSpace(p.TopicHint))
	}
	return strings.Join(parts, "，")
}

func (a *App) loadMergedPriorPerceptions(ctx context.Context, anchorMessageID string) []TurnPerception {
	if a == nil || a.db == nil || anchorMessageID == "" {
		return nil
	}
	rows, err := a.db.Query(ctx, `SELECT r.perception
		FROM messages anchor
		JOIN messages m ON m.reply_batch=anchor.reply_batch AND m.id<>anchor.id
		JOIN inbox_tasks t ON t.message_id=m.id AND t.status='merged'
		JOIN LATERAL (
			SELECT perception FROM agent_runs
			WHERE message_id=m.id AND perception IS NOT NULL AND perception<>'{}'::jsonb
			ORDER BY started_at DESC LIMIT 1
		) r ON true
		WHERE anchor.id=$1 AND `+visibleContextSQL+`
		ORDER BY m.event_at ASC, m.created_at ASC, m.id ASC`, anchorMessageID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []TurnPerception
	for rows.Next() {
		var raw []byte
		if rows.Scan(&raw) == nil && len(raw) > 2 {
			var p TurnPerception
			if json.Unmarshal(raw, &p) == nil {
				p.normalize(false)
				out = append(out, p)
			}
		}
	}
	return out
}

// updateMoodInertia smooths emotional state across turns so sudden neutral replies
// right after strong frustration do not reset the affective context immediately.
func updateMoodInertia(prev userMoodState, p TurnPerception, now time.Time) userMoodState {
	next := prev
	valence := p.Valence
	intensity := p.MoodIntensity
	mood := p.UserMood
	if mood == "" {
		mood = "平静"
	}

	if prev.UpdatedAt != nil && now.Sub(*prev.UpdatedAt) <= 2*time.Hour {
		if prev.Valence <= -0.4 && math.Abs(valence) < 0.15 && intensity < 0.35 {
			valence = prev.Valence * 0.6
			intensity = math.Max(intensity, prev.Intensity*0.6)
			if prev.CurrentMood != "" {
				mood = prev.CurrentMood
			}
		} else {
			valence = 0.35*prev.Valence + 0.65*valence
		}
	}

	if valence <= -0.25 || isNegativeMoodString(mood) {
		next.NegativeStreak = prev.NegativeStreak + 1
	} else if valence >= 0.2 {
		next.NegativeStreak = 0
	}

	next.CurrentMood = mood
	next.Intensity = math.Round(intensity*100) / 100
	next.Valence = math.Round(valence*100) / 100
	t := now.UTC()
	next.UpdatedAt = &t
	next.History = append(next.History, moodSnapshot{
		Mood:      mood,
		Valence:   next.Valence,
		Intensity: next.Intensity,
		At:        t,
	})
	if len(next.History) > 8 {
		next.History = next.History[len(next.History)-8:]
	}
	return next
}

func isNegativeMoodString(mood string) bool {
	switch mood {
	case "愤怒", "不满", "委屈", "焦虑", "着急", "沮丧", "难过", "烦躁":
		return true
	}
	return false
}

// applyTurnEmotionAndMood updates the subject's mood inertia and the bot's mild mood state.
func (a *App) applyTurnEmotionAndMood(ctx context.Context, subjectID, scopeKey string, p TurnPerception, now time.Time) {
	if subjectID != "" {
		var moodRaw []byte
		if err := a.db.QueryRow(ctx, "SELECT mood_state FROM memory_subjects WHERE id=$1", subjectID).Scan(&moodRaw); err == nil {
			var prev userMoodState
			_ = json.Unmarshal(moodRaw, &prev)
			next := updateMoodInertia(prev, p, now)
			b, _ := json.Marshal(next)
			_, _ = a.db.Exec(ctx, "UPDATE memory_subjects SET mood_state=$2::jsonb,updated_at=now() WHERE id=$1", subjectID, string(b))
		}
	}
	if scopeKey != "" {
		var curMood string
		var energy, val float64
		if err := a.db.QueryRow(ctx, "SELECT mood,energy,valence FROM bot_mood_states WHERE scope_key=$1", scopeKey).Scan(&curMood, &energy, &val); err != nil {
			curMood, energy, val = "轻松", 0.7, 0.3
		}
		// Gently drift bot mood toward steady positive baseline; stay calm if user was negative.
		delta := p.Valence * 0.12
		if delta < -0.15 {
			delta = -0.15
		}
		val = math.Max(-0.4, math.Min(0.8, 0.75*val+0.25*0.3+delta))
		newMood := "轻松"
		switch {
		case p.Valence <= -0.4:
			newMood = "关切"
		case val >= 0.55:
			newMood = "愉快"
		case val <= 0.05:
			newMood = "沉稳"
		}
		_, _ = a.db.Exec(ctx, `INSERT INTO bot_mood_states(scope_key,mood,energy,valence,updated_at) VALUES($1,$2,$3,$4,now())
			ON CONFLICT(scope_key) DO UPDATE SET mood=EXCLUDED.mood,energy=EXCLUDED.energy,valence=EXCLUDED.valence,updated_at=now()`,
			scopeKey, newMood, energy, val)
	}
}

func (a *App) loadBotMood(ctx context.Context, scopeKey string) agent.BotMoodContext {
	var out agent.BotMoodContext
	if scopeKey == "" {
		return agent.BotMoodContext{Mood: "轻松", Energy: 0.7, Valence: 0.3}
	}
	if err := a.db.QueryRow(ctx, "SELECT mood,energy,valence FROM bot_mood_states WHERE scope_key=$1", scopeKey).Scan(&out.Mood, &out.Energy, &out.Valence); err != nil {
		return agent.BotMoodContext{Mood: "轻松", Energy: 0.7, Valence: 0.3}
	}
	return out
}

func botMoodScope(convID string, botID string) string {
	if convID != "" {
		return "conv:" + convID
	}
	return "bot:" + botID
}

func formatPerceptionFinish(p TurnPerception, personaName string, styleLen, recentLen int) string {
	decisionText := "需要回复"
	if p.Reply != nil && !*p.Reply {
		decisionText = "无需回复"
	} else if p.IsChimeIn {
		decisionText = "群聊搭茬"
	}
	detail := fmt.Sprintf("%s/%s", p.ReplyMode, p.UserMood)
	if p.WeightBlockedReason != "" {
		detail = p.WeightBlockedReason + "，" + detail
	} else if p.WeightedScore != nil && p.WeightDelta != 0 {
		detail = fmt.Sprintf("加权%.2f，%s", *p.WeightedScore, detail)
	}
	return fmt.Sprintf("%s（%s），客服 %s，性格 %d 字，近期群聊 %d 条",
		decisionText, detail, personaName, styleLen, recentLen)
}

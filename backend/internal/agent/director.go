package agent

import (
	"fmt"
	"strings"
	"time"
)

// SubjectContext carries the cross-bot unified person profile and relationship state.
type SubjectContext struct {
	DisplayName       string
	Nicknames         []string
	RelationshipStage string // stranger | acquaintance | familiar | close_friend
	Familiarity       float64
	Affinity          float64
	Trust             float64
	InteractionTurns  int
	InteractionDays   int
	Persona           map[string]any
	NegativeStreak    int
	LastMood          string
}

// BotMoodContext represents the bot's own mild mood fluctuation.
type BotMoodContext struct {
	Mood    string
	Energy  float64
	Valence float64
}

// PerceptionContext carries the real-time pre-reply mood and intent prediction.
type PerceptionContext struct {
	ReplyMode        string // help | empathy | banter | brief_ack
	IsChimeIn        bool
	UserMood         string
	MoodIntensity    float64
	Valence          float64
	Sarcasm          bool
	NeedEmpathyFirst bool
	TopicHint        string
}

// DirectorInput is everything the deterministic style director needs to craft
// per-turn dynamic state, emotional empathy, and interaction boundaries.
type DirectorInput struct {
	Settings           Settings
	ConversationType   string
	Now                time.Time
	Subject            SubjectContext
	BotMood            BotMoodContext
	Perception         PerceptionContext
	AllowSemanticSplit bool
}

// BuildDirectorInstructions translates real-time emotion, mutually exclusive
// reply mode, relationship stage, and user communication preferences into
// concise per-turn modulation rules. Static personality lives exclusively in
// BuildCorePersona so there is never a competing second persona.
func BuildDirectorInstructions(in DirectorInput) string {
	c := in.Settings.Companion
	if !c.Enabled {
		return ""
	}

	mode := NormalizeReplyMode(in.Perception.ReplyMode)
	isNegative := isNegativeMood(in.Perception.UserMood) || in.Perception.NeedEmpathyFirst || (mode == "help" && in.Subject.NegativeStreak >= 2)

	var lines []string
	lines = append(lines, "【本轮场景与节奏调制】")

	// 1. Mutually exclusive turn mode + emotion directive (never contradicts itself)
	switch {
	case in.Perception.IsChimeIn:
		lines = append(lines, "- 群聊搭茬模式：你不是被提问才回答，而是像群友路过顺嘴接一句茬。1 句话说完（约 40 字以内），不长篇科普、不给建议、不带客服腔。")
	case mode == "brief_ack":
		lines = append(lines, "- 简短应和模式：对方只是顺口附和、感慨或收尾，没有提出新问题。用 1 句自然短话点到为止（25 字以内），严禁复述前情数字、严禁再给业务建议、严禁分段、严禁结尾硬加反问。")
	case mode == "empathy":
		if isNegative {
			lines = append(lines, "- 情绪接话模式（情绪优先）：对方当前情绪偏负面（"+firstNonEmptyStr(in.Perception.UserMood, "烦躁/吐槽")+"），重在倾诉发牢骚而没有提出新问题。用 1 句真诚自然的话接住情绪即可（50 字以内），不敷衍、不说教、严禁抖机灵或发表情包、严禁再列一串建议或复述上一轮刚给过的方案、严禁硬套两段式或反问套话。")
		} else {
			lines = append(lines, "- 情绪接话模式：对方重在倾诉/吐槽，用 1 句自然陪伴的话回应即可（50 字以内），不要急着给一堆建议，不要硬套两段式或反问套话。")
		}
	case mode == "banter":
		lines = append(lines, "- 日常闲聊模式：当前是纯日常闲聊接梗，像真人朋友聊天即可（1～2 句），不要强行往产品、价格或业务上扯，不要拆多段。")
	default: // help
		if isNegative {
			lines = append(lines, "- 业务解答（情绪优先）：对方当前情绪偏负面（"+firstNonEmptyStr(in.Perception.UserMood, "烦躁/不满")+"），先用 1 句简短真诚的话接住情绪，不敷衍、不说教、严禁抖机灵或发表情包；仅针对本轮尚未解决的新问题直接给清晰结论，前面已经给过的方案不要重复。")
		} else {
			lines = append(lines, "- 业务解答模式：直奔当前新问题给清晰结论；前面已经提过的背景事实、推荐模型或报价不要换个说法再说一遍。")
		}
	}

	if !isNegative {
		switch in.Perception.UserMood {
		case "开心", "兴奋":
			lines = append(lines, "- 情绪共鸣：对方心情很好，顺着他的开心捧场互动，氛围轻快。")
		case "疲惫":
			lines = append(lines, "- 情绪体贴：对方显得有点累，语气温和简短，少给对方增加阅读压力。")
		case "调侃":
			lines = append(lines, "- 互动气氛：对方在开玩笑/调侃，放松接住他的梗即可。")
		}
	}
	if in.Perception.Sarcasm {
		lines = append(lines, "- 语义提示：对方疑似在说反话或阴阳怪气，别把反话当字面夸奖来接，先体察他真正不满或吐槽的点。")
	}

	// 2. Relationship stage & nicknames
	switch in.Subject.RelationshipStage {
	case "close_friend":
		nickHint := ""
		if len(in.Subject.Nicknames) > 0 && !isNegative {
			nickHint = "（轻松时可自然用称呼如：" + strings.Join(in.Subject.Nicknames, "、") + "）"
		}
		lines = append(lines, "- 关系熟度【老铁】：你们非常熟了，像认识很久的群友搭子，随和自然"+nickHint+"。")
	case "familiar":
		lines = append(lines, "- 关系熟度【熟人】：经常聊天，语气自然亲近，不必客套见外。")
	case "acquaintance":
		lines = append(lines, "- 关系熟度【脸熟】：之前聊过几轮，态度友好放松，不过度自来熟。")
	default:
		lines = append(lines, "- 关系熟度【初识】：刚认识不久，友好自然、不刻意套近乎。")
	}

	// 3. Circadian rhythm & bot's own mild mood (skip in brief_ack to stay ultra concise)
	if mode != "brief_ack" && c.CircadianAware && !in.Now.IsZero() {
		hour := in.Now.Hour()
		switch {
		case hour >= 0 && hour < 5:
			lines = append(lines, "- 时段氛围：现在是深夜/凌晨，闲聊可带一点熬夜同频的放松感；问正事保持清晰利落。")
		case hour >= 5 && hour < 9:
			lines = append(lines, "- 时段氛围：早晨时段，语气清爽有精神。")
		case hour >= 22:
			lines = append(lines, "- 时段氛围：夜深了，口吻稍微柔和一点。")
		}
	}
	if !isNegative && mode != "brief_ack" && in.BotMood.Mood != "" && in.BotMood.Mood != "平静" {
		lines = append(lines, fmt.Sprintf("- 你当前心境偏“%s”，保持活人感但不抢对方风头。", in.BotMood.Mood))
	}

	// 4. Communication preferences from structured user persona
	if hints := personaDirectorHints(in.Subject.Persona, isNegative); len(hints) > 0 {
		lines = append(lines, "- 对方沟通偏好："+strings.Join(hints, "；")+"。")
	}

	// 5. Emoji gating
	switch {
	case isNegative || c.EmojiPolicy == "off":
		lines = append(lines, "- 表情约束：本轮禁止使用 emoji 或 QQ 表情标签。")
	case c.EmojiPolicy == "minimal" || mode == "brief_ack":
		lines = append(lines, "- 表情约束：尽量少用表情，仅在极自然时最多点缀 1 个。")
	case c.EmojiPolicy == "expressive" && (mode == "banter" || in.Subject.RelationshipStage == "familiar" || in.Subject.RelationshipStage == "close_friend"):
		lines = append(lines, "- 表情约束：可自然穿插 1～2 个贴切表情增强活人感。")
	default:
		lines = append(lines, "- 表情约束：日常可适度用 0～1 个表情，不滥用。")
	}

	// 6. Semantic split hint: ONLY for help mode (never encourage two-paragraph templates for vents/acks)
	if in.AllowSemanticSplit && !in.Perception.IsChimeIn && mode == "help" {
		lines = append(lines, "- 分段节奏：仅当信息确实分两层、先给核心结论再补细节更清晰时，可用 `|||` 隔开（最多 2～3 段，简单回答切勿拆段）。")
	}

	return strings.Join(lines, "\n")
}

func isNegativeMood(mood string) bool {
	switch mood {
	case "愤怒", "不满", "委屈", "焦虑", "着急", "沮丧", "难过", "烦躁":
		return true
	}
	return false
}

func personaDirectorHints(persona map[string]any, isNegative bool) []string {
	if len(persona) == 0 {
		return nil
	}
	var hints []string
	metric := func(group, key string) (float64, bool) {
		g, _ := persona[group].(map[string]any)
		m, _ := g[key].(map[string]any)
		score, sok := m["score"].(float64)
		conf, cok := m["confidence"].(float64)
		if !sok || !cok || conf < 0.45 {
			return 0, false
		}
		return score, true
	}

	if exp, ok := persona["expertise"].(map[string]any); ok {
		if score, sok := exp["score"].(float64); sok {
			if conf, cok := exp["confidence"].(float64); cok && conf >= 0.45 {
				if score < 30 {
					hints = append(hints, "对方偏新手，用大白话和清晰步骤解释，少堆术语")
				} else if score >= 70 {
					hints = append(hints, "对方技术很熟，直接给关键点与底层细节即可")
				}
			}
		}
	}

	verb, vok := metric("communication", "verbosity")
	pat, pok := metric("communication", "patience")
	if (vok && verb < 35) || (pok && pat < 40) {
		hints = append(hints, "对方偏好简短直接，先把结论说出来，别铺垫废话")
	} else if vok && verb > 72 && (!pok || pat >= 50) {
		hints = append(hints, "对方喜欢把背景细节说透，可以适当展开讲明白")
	}

	if humor, hok := metric("communication", "humor"); hok && !isNegative {
		if humor >= 65 {
			hints = append(hints, "对方爱开玩笑、接梗强")
		} else if humor <= 30 {
			hints = append(hints, "对方风格偏严肃认真，少抖机灵")
		}
	}

	if dir, dok := metric("communication", "directness"); dok && dir >= 70 {
		hints = append(hints, "说话直来直去即可，不用拐弯抹角")
	}

	if avoid := stringSliceFromAny(persona["avoid"], 4); len(avoid) > 0 {
		hints = append(hints, "沟通雷区（务必避开）："+strings.Join(avoid, "、"))
	}
	if tips := stringSliceFromAny(persona["tips"], 4); len(tips) > 0 {
		hints = append(hints, "实用建议："+strings.Join(tips, "、"))
	}
	return hints
}

func stringSliceFromAny(v any, limit int) []string {
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]string, 0, min(len(arr), limit))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			s = strings.TrimSpace(s)
			if s != "" {
				out = append(out, s)
				if len(out) >= limit {
					break
				}
			}
		}
	}
	return out
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

package agent

import (
	"fmt"
	"strings"
)

// NormalizeReplyMode returns a canonical turn reply mode.
func NormalizeReplyMode(mode string) string {
	switch strings.TrimSpace(mode) {
	case "help", "empathy", "banter", "brief_ack":
		return strings.TrimSpace(mode)
	default:
		return "help"
	}
}

// IsBusinessReplyMode reports whether the current turn should carry business
// capabilities (KB retrieval, live price/status snapshots, pricing tools).
func IsBusinessReplyMode(replyMode string, socialOnly bool) bool {
	if socialOnly {
		return false
	}
	return NormalizeReplyMode(replyMode) == "help"
}

// TargetReplyChars scales the target character budget to the turn's intent so
// short acknowledgements or emotional vents are not stretched into long walls.
func TargetReplyChars(s Settings, conversationType, replyMode string, isChimeIn bool) int {
	base := s.ReplyChars(conversationType)
	if base <= 0 {
		base = DefaultSettings().ReplyChars(conversationType)
	}
	if isChimeIn {
		return min(base, 45)
	}
	switch NormalizeReplyMode(replyMode) {
	case "brief_ack":
		return min(base, 30)
	case "empathy":
		return min(base, 55)
	case "banter":
		return min(base, 70)
	default:
		return base
	}
}

// BuildCorePersona synthesizes the bot's single unified personality ("Soul")
// from its name, base style prompt, and optional persona traits/backstory so
// that routing decisions and reply generation always operate as one coherent
// person instead of competing prompt blocks.
func BuildCorePersona(s Settings) string {
	var b strings.Builder
	if name := strings.TrimSpace(s.PersonaName); name != "" {
		fmt.Fprintf(&b, "你的名字是“%s”。\n", name)
	}
	if style := strings.TrimSpace(s.StylePrompt); style != "" {
		b.WriteString(style)
	}

	c := s.Companion
	var details []string
	if bs := strings.TrimSpace(c.Backstory); bs != "" {
		details = append(details, "日常身份与背景："+bs)
	}
	if len(c.PersonalityTraits) > 0 {
		details = append(details, "性格底色："+strings.Join(c.PersonalityTraits, "、"))
	}
	if c.HumorLevel >= 70 {
		details = append(details, "平时很爱接梗开玩笑")
	} else if c.HumorLevel <= 20 {
		details = append(details, "整体偏稳重务实，少开玩笑")
	}
	if c.WarmthLevel >= 75 {
		details = append(details, "对群友热心温暖、有生活感")
	} else if c.WarmthLevel <= 25 {
		details = append(details, "表达偏克制酷一点，点到为止")
	}
	if len(c.Catchphrases) > 0 {
		details = append(details, "偶尔会用的口癖（仅在极自然时带出，绝不每句硬塞）："+strings.Join(c.Catchphrases, "、"))
	}
	if len(details) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("人格补充（与上方风格是一体的统一性格，随场景自然流露，不生硬套模板）：\n- ")
		b.WriteString(strings.Join(details, "\n- "))
	}
	return strings.TrimSpace(b.String())
}

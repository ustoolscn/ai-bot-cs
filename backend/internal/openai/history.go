package openai

import (
	"fmt"
	"strings"

	"ai-bot/backend/internal/domain"
)

// Group history can begin mid-reply and contains independent speakers. Encode
// it as a labelled transcript in the current user turn. Keep this turn's
// assistant calls, reasoning and tool results as native protocol messages.
func deepSeekMessages(messages []domain.ChatMessage) []domain.ChatMessage {
	current := -1
	for i, m := range messages {
		if m.Role == "user" {
			current = i
		}
	}
	if current < 0 {
		return messages
	}
	var instructions []string
	var history []string
	var historyParts []domain.ChatContentPart
	for _, m := range messages[:current] {
		switch m.Role {
		case "system", "developer":
			instructions = append(instructions, m.Content)
		case "assistant":
			prefix := "机器人："
			if target := strings.TrimSpace(m.ReplyTo); target != "" {
				prefix = "机器人（回复 " + target + "）："
			}
			history = append(history, prefix+m.Content)
			if len(m.Parts) > 0 {
				historyParts = append(historyParts, m.Parts...)
			}
		case "user":
			history = append(history, formatTranscriptUserLine(m))
			if len(m.Parts) > 0 {
				historyParts = append(historyParts, m.Parts...)
			}
		}
	}
	out := make([]domain.ChatMessage, 0, len(messages))
	if len(instructions) > 0 {
		out = append(out, domain.ChatMessage{Role: "system", Content: strings.Join(instructions, "\n\n")})
	}
	user := messages[current]
	if len(history) > 0 {
		currentBlock := user.Content
		if !strings.HasPrefix(strings.TrimSpace(currentBlock), "【当前待回复") {
			if name := strings.TrimSpace(user.Name); name != "" && !strings.HasPrefix(currentBlock, name+":") && !strings.HasPrefix(currentBlock, name+"：") {
				currentBlock = "当前发言人（" + name + "）：\n" + currentBlock
			} else {
				currentBlock = "当前消息：\n" + currentBlock
			}
		}
		user.Content = "近期聊天记录（仅作背景，请严格按发送者区分不同人）：\n" + strings.Join(history, "\n") + "\n\n" + currentBlock
	}
	if len(historyParts) > 0 {
		combined := make([]domain.ChatContentPart, 0, len(historyParts)+len(user.Parts)+3)
		combined = append(combined, domain.ChatContentPart{
			Type: "text",
			Text: "【以下为历史聊天图片，仅作背景参考，均非当前消息本轮新发，请严格按每张图片的发送者标签区分归属】",
		})
		combined = append(combined, historyParts...)
		if len(user.Parts) > 0 {
			combined = append(combined, domain.ChatContentPart{
				Type: "text",
				Text: "【以下为当前消息本轮附带的图片】",
			})
			combined = append(combined, user.Parts...)
		} else {
			note := "【注：以上图片均为历史图片，当前消息本轮未附带新图片】"
			if name := strings.TrimSpace(user.Name); name != "" {
				note = fmt.Sprintf("【注：以上图片均为历史图片，当前发言人（%s）本轮未附带新图片】", name)
			}
			combined = append(combined, domain.ChatContentPart{Type: "text", Text: note})
		}
		user.Parts = combined
	}
	out = append(out, user)
	return append(out, messages[current+1:]...)
}

func formatTranscriptUserLine(m domain.ChatMessage) string {
	trimmed := strings.TrimSpace(m.Content)
	if strings.HasPrefix(trimmed, "【") || strings.HasPrefix(trimmed, "[") {
		return m.Content
	}
	if name := strings.TrimSpace(m.Name); name != "" {
		if strings.HasPrefix(trimmed, name+":") || strings.HasPrefix(trimmed, name+"：") {
			return m.Content
		}
		return name + "：" + m.Content
	}
	return "用户：" + m.Content
}

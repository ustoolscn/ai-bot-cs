package app

import (
	"fmt"
	"strings"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
)

func formatImageTags(items []numberedImage) string {
	if len(items) == 0 {
		return ""
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.Ref.ID)
	}
	return "[图片 " + strings.Join(ids, ", ") + "]"
}

func formatImageOwnerLabel(ref imageAssetRef, reg *speakerRegistry, isCurrentTurn, priorImage bool) string {
	if ref.Direction == "outbound" {
		return "机器人"
	}
	convType := ""
	if reg != nil {
		convType = reg.conversationType
	}
	who := ""
	if reg != nil {
		who = reg.label(ref.SenderID, ref.Sender)
	} else {
		who = speakerDisplayName(ref.Sender, ref.SenderID)
	}
	if convType == "group" {
		if who == "" {
			who = "群友"
		}
		if ref.IsStaff {
			who = "【官方客服】" + who
		}
		switch {
		case isCurrentTurn && priorImage:
			return who + "（当前发言人上一条未答附图）"
		case isCurrentTurn:
			return who + "（当前发言人本轮发送）"
		case reg != nil && reg.isCurrentSpeaker(ref.SenderID, ref.Sender):
			return who + "（当前发言人历史发送）"
		default:
			return who + "（其他群友历史发送，非当前发言人）"
		}
	}
	if who == "" {
		who = "用户"
	}
	switch {
	case isCurrentTurn && priorImage:
		return who + "（上一条未答附图）"
	case isCurrentTurn:
		return who + "（本轮发送）"
	default:
		return who + "（历史发送）"
	}
}

func formatImagePartLabel(ref imageAssetRef, reg *speakerRegistry, isCurrentTurn, priorImage bool) string {
	owner := formatImageOwnerLabel(ref, reg, isCurrentTurn, priorImage)
	if !ref.EventAt.IsZero() {
		return fmt.Sprintf("[图片 %s｜发送者：%s｜%s]", ref.ID, owner, ref.EventAt.In(chinaLocation).Format("15:04"))
	}
	return fmt.Sprintf("[图片 %s｜发送者：%s]", ref.ID, owner)
}

func buildLabeledImageParts(items []numberedImage, reg *speakerRegistry, isCurrentTurn, priorImage bool) []domain.ChatContentPart {
	if len(items) == 0 {
		return nil
	}
	parts := make([]domain.ChatContentPart, 0, len(items)*2)
	for _, it := range items {
		parts = append(parts,
			domain.ChatContentPart{Type: "text", Text: formatImagePartLabel(it.Ref, reg, isCurrentTurn, priorImage)},
			it.Part,
		)
	}
	return parts
}

func replaceImagePlaceholder(content string, items []numberedImage) string {
	tag := formatImageTags(items)
	if tag == "" {
		return content
	}
	if strings.Contains(content, "[图片]") {
		return strings.Replace(content, "[图片]", tag, 1)
	}
	return strings.TrimSpace(content + " " + tag)
}

func historyMessagesWithImages(turns []agent.Turn, imgs contextImageBundle, conversationType string, reg *speakerRegistry) []domain.ChatMessage {
	if reg == nil {
		reg = newSpeakerRegistry(conversationType, "", "", turns, imgs)
	}
	out := make([]domain.ChatMessage, 0, len(turns)+1)
	if len(imgs.Earlier) > 0 {
		var lines []string
		lines = append(lines, "【24小时内更早的历史图片档案（仅作历史参考，均非当前轮新发；请严格核对每张图片的发送者，切勿把其他群友的历史图片误当成本轮当前发言人发送的图片）】")
		for _, it := range imgs.Earlier {
			who := formatImageOwnerLabel(it.Ref, reg, false, false)
			atPrefix := formatTurnTimePrefix(it.Ref.EventAt)
			caption := agent.TruncateRunes(it.Ref.Caption, 60)
			if caption != "" {
				lines = append(lines, fmt.Sprintf("- %s%s：%s [图片 %s]", atPrefix, who, caption, it.Ref.ID))
			} else {
				lines = append(lines, fmt.Sprintf("- %s%s：[图片 %s]", atPrefix, who, it.Ref.ID))
			}
		}
		out = append(out, domain.ChatMessage{
			Role:    "user",
			Name:    earlierImagesMessageName,
			Content: strings.Join(lines, "\n"),
			Parts:   buildLabeledImageParts(imgs.Earlier, reg, false, false),
		})
	}
	currentByMsg := map[string][]numberedImage{}
	for _, it := range imgs.Current {
		if it.Ref.MessageID != "" {
			currentByMsg[it.Ref.MessageID] = append(currentByMsg[it.Ref.MessageID], it)
		}
	}
	for _, t := range turns {
		attached := imgs.ByMessage[t.ID]
		if t.Role == "assistant" {
			text := replaceImagePlaceholder(t.Content, attached)
			replyTo := ""
			if conversationType == "group" {
				replyTo = reg.label(t.ReplyToSender, t.ReplyToName)
			}
			out = append(out, domain.ChatMessage{
				Role:    "assistant",
				ReplyTo: replyTo,
				Content: text,
				Parts:   buildLabeledImageParts(attached, reg, false, false),
			})
			continue
		}
		content := replaceImagePlaceholder(t.Content, attached)
		if len(attached) == 0 {
			if promoted := currentByMsg[t.ID]; len(promoted) > 0 {
				ids := make([]string, 0, len(promoted))
				for _, it := range promoted {
					ids = append(ids, it.Ref.ID)
				}
				tag := "[图片 " + strings.Join(ids, ", ") + "（已附于当前消息）]"
				if strings.Contains(content, "[图片]") {
					content = strings.Replace(content, "[图片]", tag, 1)
				}
			}
		}
		speaker := reg.label(t.SenderID, t.Name)
		if conversationType == "group" {
			display := firstNonEmpty(speaker, "群友")
			tag := display
			if t.Staff {
				tag = "【官方客服】" + display
			}
			if reg.isCurrentSpeaker(t.SenderID, t.Name) {
				tag += "（当前发言人）"
			}
			content = formatTurnTimePrefix(t.EventAt) + tag + ": " + content
		} else if t.Staff {
			content = "【官方客服】" + firstNonEmpty(speaker, "客服") + ": " + content
		}
		out = append(out, domain.ChatMessage{
			Role:    "user",
			Name:    speaker,
			Content: content,
			Parts:   buildLabeledImageParts(attached, reg, false, false),
		})
	}
	return out
}

// buildAgentInitialMessages assembles the complete system, historical, and
// current-turn ChatMessage slice with unified speaker attribution.
func buildAgentInitialMessages(in agentInput, live string, skills []agent.SkillPrompt, toolsAvailable, requireSearch bool) []domain.ChatMessage {
	rt := in.rt
	reg := newSpeakerRegistry(rt.conversationType, rt.senderID, rt.senderName, in.history, in.imageContext)
	currSpeaker := reg.currentSpeaker()
	currImageCount := len(in.imageContext.Current)
	var currImageIDs []string
	for _, it := range in.imageContext.Current {
		if it.Ref.ID != "" {
			currImageIDs = append(currImageIDs, it.Ref.ID)
		}
	}
	if currImageCount == 0 && len(in.imageParts) > 0 {
		currImageCount = len(in.imageParts)
	}
	systems := agent.BuildSystemPrompt(agent.PromptInput{
		Settings: rt.settings, ConversationType: rt.conversationType, ReplyMode: in.replyMode, IsChimeIn: in.isChimeIn, SocialOnly: in.socialOnly,
		BusinessPrompt: in.businessPrompt, DirectorNotes: in.directorNotes, SenderName: currSpeaker, SenderIsStaff: in.senderIsStaff,
		Now: time.Now().In(chinaLocation), Summary: in.summary, Memories: in.memories,
		GroupMemories: in.groupMemories, GroupVibe: in.groupVibe, Knowledge: in.knowledge, LiveSnapshot: live, Skills: skills,
		ToolsAvailable: toolsAvailable, WebSearchAvailable: in.client.HasWebSearch(),
		ContextImageCount: in.imageContext.TotalCount, CurrentImageCount: currImageCount, CurrentImageIDs: currImageIDs,
		HistoryImageCount: in.imageContext.HistoryCount, PriorImageAttached: in.priorImage,
	})
	var extraRules []string
	if rt.recentStatus {
		extraRules = append(extraRules, "本群已有近期网站状态答复。若被追问状态，简短提示查看群里的状态消息。不要重复指标、发状态图、调用状态技能或用联网搜索重新查状态。其他问题照常回答。")
	}
	if requireSearch {
		extraRules = append(extraRules, "当前消息需要公开实时信息。本轮请使用已开启的联网搜索，依据实际检索结果回答当前问题。")
	}
	if len(extraRules) > 0 && len(systems) > 0 {
		systems[len(systems)-1] = strings.TrimSpace(systems[len(systems)-1] + "\n\n" + strings.Join(extraRules, "\n"))
	}
	messages := make([]domain.ChatMessage, 0, len(systems)+len(in.history)+2)
	for _, sp := range systems {
		messages = append(messages, domain.ChatMessage{Role: "system", Content: sp})
	}
	messages = append(messages, historyMessagesWithImages(in.history, in.imageContext, rt.conversationType, reg)...)
	currContent := in.userContent
	currParts := in.imageParts
	if len(in.imageContext.Current) > 0 {
		currParts = buildLabeledImageParts(in.imageContext.Current, reg, true, in.priorImage)
		tag := formatImageTags(in.imageContext.Current)
		if tag != "" && !strings.Contains(currContent, tag) {
			currContent = strings.TrimSpace(currContent + " " + tag)
		}
	}
	if rt.conversationType == "group" {
		currContent = formatCurrentGroupMessage(currSpeaker, in.senderIsStaff, currContent, in.imageContext.Current, len(currParts) > 0, in.imageContext.HistoryCount > 0, in.priorImage)
	}
	return append(messages, domain.ChatMessage{Role: "user", Name: currSpeaker, Content: currContent, Parts: currParts})
}

// stripHistoryImages drops historical image attachments while keeping the
// current user turn intact, allowing text-only or strict chat models to
// recover automatically if they reject multimodal history payloads.
func stripHistoryImages(messages []domain.ChatMessage) ([]domain.ChatMessage, bool) {
	lastUser := -1
	for i, m := range messages {
		if m.Role == "user" {
			lastUser = i
		}
	}
	changed := false
	out := make([]domain.ChatMessage, 0, len(messages))
	for i, m := range messages {
		if i == lastUser {
			out = append(out, m)
			continue
		}
		if m.Role == "user" && m.Name == earlierImagesMessageName {
			changed = true
			continue
		}
		if len(m.Parts) > 0 {
			m.Parts = nil
			changed = true
		}
		out = append(out, m)
	}
	return out, changed
}

func isMultimodalHistoryRejected(err error) bool {
	if openai.IsHTTPStatus(err, 413) {
		return true
	}
	if !openai.IsHTTPStatus(err, 400) && !openai.IsHTTPStatus(err, 422) {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range []string{"image", "vision", "multimodal", "input_image", "image_url", "too large", "payload", "media", "unsupported"} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}

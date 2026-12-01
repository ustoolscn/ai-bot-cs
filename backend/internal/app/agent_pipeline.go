package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"sort"
	"strings"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
)

// Use the delivery time for sent replies. A reply still in the outbox also
// reserves its spot, so two adjacent turns do not enqueue the same report.
const recentStatusSQL = `SELECT EXISTS(SELECT FROM messages m JOIN outbox_tasks o ON o.message_id=m.id
 WHERE m.conversation_id=$1 AND m.contains_site_status AND NOT m.context_excluded
 AND ((m.status='sent' AND o.status='sent' AND o.updated_at>now()-interval '5 minutes')
 OR (m.status='pending' AND o.status IN ('pending','processing')
 AND m.event_at>now()-interval '5 minutes' AND (m.reply_deadline IS NULL OR m.reply_deadline>now()))))`

// agentStep is one recorded step of an agent run (shown in the admin UI).
type agentStep struct {
	moderated error
	Type      string `json:"type"` // rewrite | model | tool
	Name      string `json:"name,omitempty"`
	Input     string `json:"input,omitempty"`
	Output    string `json:"output,omitempty"`
	Error     string `json:"error,omitempty"`
	LatencyMs int64  `json:"latencyMs"`
}

func (a *App) processInbox(ctx context.Context) error {
	j, err := a.claimInbox(ctx)
	if err != nil {
		return err
	}
	return a.handleInbox(ctx, j)
}

func (a *App) handleInbox(ctx context.Context, j inboxJob) error {
	finishCheck := a.startStage(ctx, j.MessageID, "接单检查")
	if !j.Enabled || (j.Deadline != nil && time.Now().After(*j.Deadline)) {
		finishCheck("会话停用或回复已过期", nil)
		if err := a.finishInbox(ctx, j.TaskID, "skipped", nil); err != nil {
			return err
		}
		return a.scheduleProcessingAckRetraction(ctx, j.BotID, j.ConversationID, j.PlatformMessageID)
	}
	if excluded, e := a.messageExcluded(ctx, j.MessageID); e != nil {
		finishCheck("", e)
		return a.retryInbox(ctx, j, e)
	} else if excluded {
		finishCheck("消息已隔离", nil)
		return a.finishInbox(ctx, j.TaskID, "skipped", nil)
	}
	settings, instructions, profileID, err := a.conversationAgent(ctx, j.ConversationID, a.agentSettings(ctx))
	if err != nil {
		finishCheck("", err)
		return a.retryInbox(ctx, j, err)
	}

	var senderID, senderName, botName string
	var eventAt time.Time
	var isStaff, alreadyReplied bool
	err = a.db.QueryRow(ctx, `SELECT m.sender_id,m.sender_name,m.event_at,COALESCE(cm.is_staff,false),b.name,`+alreadyAnsweredSQL+` FROM messages m JOIN bots b ON b.id=m.bot_id LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id WHERE m.id=$1`, j.MessageID).Scan(&senderID, &senderName, &eventAt, &isStaff, &botName, &alreadyReplied)
	if err != nil {
		finishCheck("", err)
		return a.retryInbox(ctx, j, err)
	}

	if alreadyReplied {
		finishCheck("当前消息已有客服答复", nil)
		return a.finishInbox(ctx, j.TaskID, "skipped", nil)
	}

	// A user handed off to a human is left to the human while the pause lasts.
	paused, err := a.handoffTurn(ctx, j.BotID, j.ConversationID, senderID, senderName, j.MessageID, "", 0)
	if err != nil {
		finishCheck("", err)
		return a.retryInbox(ctx, j, err)
	}
	if paused {
		finishCheck("人工接管中", nil)
		if err := a.finishInbox(ctx, j.TaskID, "handoff", nil); err != nil {
			return err
		}
		return a.scheduleProcessingAckRetraction(ctx, j.BotID, j.ConversationID, j.PlatformMessageID)
	}

	segments, err := a.replySegments(ctx, j.MessageID)
	if err != nil {
		finishCheck("", err)
		return a.retryInbox(ctx, j, err)
	}
	if len(segments) == 0 {
		finishCheck("无有效消息内容", nil)
		return a.finishInbox(ctx, j.TaskID, "skipped", nil)
	}
	originalQuestion := segmentText(segments)
	var recentStatus bool
	if j.ConversationType == "group" {
		if err = a.db.QueryRow(ctx, recentStatusSQL, j.ConversationID).Scan(&recentStatus); err != nil {
			finishCheck("", err)
			return a.retryInbox(ctx, j, err)
		}
		if recentStatus && len(segments) == 1 && explicitStatusQuestion(originalQuestion) {
			finishCheck("本群近期已有网站状态回复", nil)
			if err = a.finishInbox(ctx, j.TaskID, "skipped", nil); err != nil {
				return err
			}
			return a.scheduleProcessingAckRetraction(ctx, j.BotID, j.ConversationID, j.PlatformMessageID)
		}
	}
	var descriptions, imageIDs []string
	segContexts := make([]qqTurnContext, 0, len(segments))
	for _, part := range segments {
		sub := j
		sub.MessageID, sub.Content = part.ID, part.Content
		segCtx, e := a.qqMessageContext(ctx, sub, senderID)
		if e != nil {
			finishCheck("", e)
			return a.retryInbox(ctx, j, e)
		}
		segContexts = append(segContexts, segCtx)
		if segCtx.Text != "" {
			descriptions = append(descriptions, segCtx.Text)
		}
		if part.HasImage {
			imageIDs = append(imageIDs, part.ID)
		}
		j.MentionsBot = j.MentionsBot || part.Mention
	}
	j.Content = strings.Join(descriptions, "\n")
	j.HasImage = len(imageIDs) > 0
	if j.ConversationType == "group" && j.TriggerMode == "mention_only" && !j.MentionsBot && j.EventType == "GROUP_MESSAGE_CREATE" {
		finishCheck("未提及机器人，跳过", nil)
		return a.finishInbox(ctx, j.TaskID, "skipped", nil)
	}
	finishCheck("会话可接待", nil)
	var imageParts []domain.ChatContentPart
	imageID := j.MessageID
	if !j.HasImage && senderID != "" && strings.TrimSpace(j.Content) != "" {
		// A short follow-up can refer to the same user's preceding unanswered image.
		err = a.db.QueryRow(ctx, `SELECT prev.id::text FROM (
      SELECT m.id,m.parts,m.platform_message_id, (`+visibleContextSQL+`) AS visible FROM messages m
      WHERE m.conversation_id=$1 AND m.sender_id=$2 AND m.direction='inbound'
      AND (m.event_at,m.created_at,m.id)<(SELECT event_at,created_at,id FROM messages WHERE id=$3)
      AND m.event_at >= $4::timestamptz-interval '10 minutes'
      ORDER BY m.event_at DESC,m.created_at DESC,m.id DESC LIMIT 1
   ) prev WHERE prev.visible AND prev.parts @> '[{"type":"image"}]'::jsonb
   AND NOT EXISTS (SELECT FROM messages reply WHERE reply.conversation_id=$1
      AND reply.direction='outbound' AND reply.reply_to_message_id=prev.platform_message_id
      AND reply.event_type IN ('AI_RESPONSE','HUMAN_REPLY'))`, j.ConversationID, senderID, j.MessageID, eventAt).Scan(&imageID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return a.retryInbox(ctx, j, err)
		}
	}
	priorImage := imageID != j.MessageID
	if priorImage {
		imageIDs = append(imageIDs, imageID)
	}
	if len(imageIDs) > 0 {
		finish := a.startStage(ctx, j.MessageID, "图片读取")
		for _, id := range imageIDs {
			var parts []domain.ChatContentPart
			parts, err = a.prepareMessageImages(ctx, id)
			if err != nil {
				break
			}
			imageParts = append(imageParts, parts[:min(len(parts), maxInboundImages-len(imageParts))]...)
			if len(imageParts) == maxInboundImages {
				break
			}
		}
		finish(fmt.Sprintf("%d 张图片", len(imageParts)), err)
		if err != nil {
			return a.retryInbox(ctx, j, err)
		}
	}
	// Stage A (BEFORE reply decision): Working memory & conversation summary loading.
	contextStarted := time.Now()
	finishContext := a.startStage(ctx, j.MessageID, "上下文构建")
	scope := threadScope(j.ConversationType, senderID, settings)
	turns, oldestKept, dropped := a.loadHistory(ctx, j.ConversationID, j.MessageID, eventAt, scope, settings, contextHistoryLimit(j.ContextLimit))
	var summary string
	if settings.SummaryEnabled {
		if dropped > 0 {
			_ = a.db.QueryRow(ctx, "SELECT summary FROM conversation_summaries WHERE conversation_id=$1 AND scope_key=$2", j.ConversationID, scope).Scan(&summary)
			if !oldestKept.IsZero() && profileID != "" {
				a.enqueueJob(ctx, "summarize", map[string]any{"conversationId": j.ConversationID, "scope": scope, "until": oldestKept, "botId": j.BotID, "profileId": profileID}, "summarize:"+j.ConversationID+":"+scope)
			}
		}
	}
	finishContext(formatContextStageDetail(len(turns), strings.TrimSpace(summary) != ""), nil)

	// Stage B (BEFORE reply decision): Fast DB-only subject identity, cognitive memories & group episodic recall.
	var bundle subjectContextBundle
	if (settings.MemoryEnabled && senderID != "") || j.ConversationType == "group" {
		finishMemory := a.startStage(ctx, j.MessageID, "记忆召回")
		if settings.MemoryEnabled && senderID != "" {
			bundle = a.loadSubjectContextFast(ctx, settings, j.BotID, j.ConversationID, j.ConversationType, senderID, senderName)
		} else if j.ConversationType == "group" {
			bundle.GroupMemories, bundle.GroupVibe = a.loadGroupMemories(ctx, j.ConversationID, 5)
		}
		finishMemory(formatMemoryStageDetail(bundle), nil)
	}
	botMood := a.loadBotMood(ctx, botMoodScope(j.ConversationID, j.BotID))
	contextLatency := time.Since(contextStarted).Milliseconds()

	requireWebSearch := false
	skipKB := len(imageParts) == 0 && socialOnly(j.Content)
	var perception TurnPerception
	perception.SocialOnly = skipKB
	perception.normalize(skipKB)
	var priorPerceptions []TurnPerception
	var priorPeak TurnPerception
	var hasPriorPeak bool
	if len(segments) > 1 {
		priorPerceptions = a.loadMergedPriorPerceptions(ctx, j.MessageID)
		priorPeak, hasPriorPeak = selectPeakPriorPerception(priorPerceptions)
	}
	mergedSegmentTexts := make([]string, 0, len(segments))
	if len(segments) > 1 {
		for _, part := range segments {
			if s := strings.TrimSpace(part.Content); s != "" {
				mergedSegmentTexts = append(mergedSegmentTexts, agent.TruncateRunes(s, 600))
			}
		}
	}
	ranGroupDecision := false
	unifiedPersona := agent.BuildCorePersona(settings)
	if j.ConversationType == "group" && (j.TriggerMode == "smart" || j.TriggerMode == "always") {
		ranGroupDecision = true
		finish := a.startStage(ctx, j.MessageID, "判断是否回复")
		recent, err := a.decisionHistory(ctx, j, senderID)
		if err != nil {
			finish("", err)
			return a.retryInbox(ctx, j, err)
		}
		var lastChimeAt *time.Time
		_ = a.db.QueryRow(ctx, "SELECT last_chime_in_at FROM conversations WHERE id=$1", j.ConversationID).Scan(&lastChimeAt)
		lastSenderIsBot := len(recent) > 0 && recent[len(recent)-1].Role == "机器人"
		chimeBlocked, _ := isChimeInBlocked(settings, lastChimeAt, lastSenderIsBot, time.Now())
		personaName := firstNonEmpty(strings.TrimSpace(settings.PersonaName), botName, agent.DefaultSettings().PersonaName)
		roster := a.groupAddresseeRoster(ctx, j.ConversationID, recent, segmentsNeedRosterLookup(segContexts, j.Content))
		addressee := analyzeAddressee(addresseeInput{
			Segments:    segContexts,
			EventType:   j.EventType,
			MentionsBot: j.MentionsBot,
			SenderID:    senderID,
			SenderName:  senderName,
			SelfNames:   []string{settings.PersonaName, botName, personaName},
			MemberNames: roster.MemberNames,
			StaffIDs:    roster.StaffIDs,
			StaffNames:  roster.StaffNames,
		})
		mentioned := addressee.MentionsBot
		weight := evaluateAddresseeWeight(addressee)

		// Only override a negative judgment for an unambiguous call in the user's own text.
		// Quotes, mentions of others and other QQ elements stay with the contextual judge.
		calledByName := false
		if !addressee.MentionsOther && !addressee.MentionsOtherBot && addressee.QuoteTargetRole != "member" {
			if j.Content == strings.TrimSpace(originalQuestion) && directNameCall(originalQuestion, recent, settings.PersonaName, botName) {
				calledByName = true
			} else if len(segments) > 1 {
				for _, part := range segments {
					if directNameCall(part.Content, recent, settings.PersonaName, botName) {
						calledByName = true
						break
					}
				}
			}
		}
		decisionPayload := map[string]any{
			"客服称呼":       personaName,
			"QQ机器人名称":    botName,
			"人设性格":       unifiedPersona,
			"命中直接点名短句":   calledByName,
			"允许主动搭茬":     !chimeBlocked && !mentioned && !calledByName && !weight.SuppressChimeIn,
			"搭茬活跃度":      settings.Companion.GroupChimeIn,
			"客服职责":       instructions,
			"群说明":        j.SystemPrompt,
			"近期群聊":       recent,
			"当前消息":       agent.TruncateRunes(j.Content, 3000),
			"当前消息时间":     eventAt,
			"当前发言人":      agent.TruncateRunes(firstNonEmpty(senderName, senderID), 48),
			"当前发言人是人工客服": isStaff,
			"被直接提及":      mentioned,
			"提及了其他成员":    addressee.MentionsOther,
			"含图片附件":      len(imageParts) > 0,
			"图片来自同一用户上一条未答的消息": priorImage,
		}
		if len(segments) > 1 {
			decisionPayload["合并分段数"] = len(segments)
			if len(mergedSegmentTexts) > 0 {
				decisionPayload["合并分段消息"] = mergedSegmentTexts
			}
		}
		if hasPriorPeak {
			if hint := formatPriorEmotionHint(priorPeak); hint != "" {
				decisionPayload["前序分段已识别情绪"] = hint
			}
		}
		if addressee.MentionsStaff {
			decisionPayload["提及了人工客服或群主"] = true
			if len(addressee.MentionedStaff) > 0 {
				decisionPayload["被提及的人工客服或群主"] = addressee.MentionedStaff
			}
		}
		if len(addressee.MentionedOthers) > 0 {
			decisionPayload["被提及的其他成员"] = addressee.MentionedOthers
		}
		if addressee.LeadingMentionOther {
			decisionPayload["句首点名其他成员"] = true
		}
		if addressee.MentionsOtherBot {
			decisionPayload["提及了其他机器人"] = true
		}
		if addressee.MentionsAll {
			decisionPayload["提及了全体成员"] = true
		}
		if roleLabel := quoteRoleLabel(addressee.QuoteTargetRole); roleLabel != "" {
			decisionPayload["引用对象身份"] = roleLabel
			if addressee.QuoteTargetName != "" {
				decisionPayload["引用对象昵称"] = addressee.QuoteTargetName
			}
		}
		if weight.Summary != "" {
			decisionPayload["回复指向权重提示"] = weight.Summary
		}
		if weight.WeightDelta < 0 {
			decisionPayload["回复所需置信度门槛"] = weight.RequiredConfidence
		}
		if strings.TrimSpace(summary) != "" {
			decisionPayload["更早对话摘要"] = summary
		}
		if strings.TrimSpace(bundle.GroupVibe) != "" {
			decisionPayload["本群氛围"] = bundle.GroupVibe
		}
		if bundle.Subject.RelationshipStage != "" {
			decisionPayload["发言人关系阶段"] = bundle.Subject.RelationshipStage
		}
		if bundle.Subject.MoodState.CurrentMood != "" {
			decisionPayload["发言人近期情绪"] = bundle.Subject.MoodState.CurrentMood
		}
		if memBrief := decisionMemorySummary(bundle.Memories); len(memBrief) > 0 {
			decisionPayload["发言人精简背景"] = memBrief
		}
		input, _ := json.Marshal(decisionPayload)
		err = a.auxJSON(ctx, settings, profileID, "", j.MessageID, "reply_decision", replyDecisionPrompt, string(input), &perception, imageParts...)
		if err == nil && perception.Reply == nil {
			err = fmt.Errorf("回复判断缺少 reply 字段")
		}
		decisionHasEmotion := false
		if err == nil {
			perception.normalize(skipKB)
			decisionHasEmotion = hasEmotionSignal(perception)
			if decisionHasEmotion && len(priorPerceptions) > 0 {
				perception = mergePriorPerceptions(perception, true, priorPerceptions)
			}
			if calledByName {
				*perception.Reply = true
				perception.IsChimeIn = false
			}
			if mentioned {
				perception.IsChimeIn = false
			}
			if perception.Reply != nil && *perception.Reply && perception.IsChimeIn && chimeBlocked {
				*perception.Reply = false
			}
			applyAddresseeDecisionGate(&perception, addressee, weight)
		} else {
			perception.normalize(skipKB)
		}
		stagePerception := perception
		if !decisionHasEmotion && len(priorPerceptions) > 0 {
			stagePerception = mergePriorPerceptions(perception, false, priorPerceptions)
		}
		stageDetail := formatPerceptionFinish(stagePerception, personaName, len([]rune(unifiedPersona)), len(recent))
		if len(segments) > 1 {
			stageDetail += fmt.Sprintf("，合并 %d 段", len(segments))
		}
		finish(stageDetail, err)
		requireWebSearch = perception.NeedsWebSearch
		if openai.IsHTTPStatus(err, 403) {
			return a.excludeModeratedMessage(ctx, j, err)
		}
		if err != nil {
			return a.retryInbox(ctx, j, err)
		}
		skipKB = skipKB || (perception.SocialOnly && len(imageParts) == 0) || !agent.IsBusinessReplyMode(perception.ReplyMode, false)
		if !*perception.Reply {
			_, err = a.db.Exec(ctx, `WITH recovered AS (`+clearModerationStreakSQL+`)
              UPDATE inbox_tasks SET status='skipped',last_error=NULL,updated_at=now() WHERE id=$2 AND status='processing'`, j.ConversationID, j.TaskID)
			return err
		}
		if a.isInboxMerged(ctx, j.TaskID) {
			a.saveMergedPerception(ctx, j.MessageID, stagePerception)
			return nil
		}
		// If a binary decision model (such as typesafe) handled routing, optionally enrich emotion via aux chat.
		enrichedEmotion := false
		if !decisionHasEmotion && settings.Companion.RealTimeEmotion && settings.DecisionProfileID != "" {
			if cl, _, e := a.auxJSONModel(ctx, settings, profileID, "reply_decision", len(imageParts) > 0); e == nil && cl.Provider == "typesafe" {
				finishEmotion := a.startStage(ctx, j.MessageID, "情绪与意图感知")
				rich, ok := a.perceiveTurnEmotion(ctx, settings, profileID, j.MessageID, j.Content, turns, mergedSegmentTexts, imageParts...)
				if len(segments) > 1 && len(priorPerceptions) == 0 {
					priorPerceptions = a.loadMergedPriorPerceptions(ctx, j.MessageID)
				}
				rich = mergePriorPerceptions(rich, ok, priorPerceptions)
				rich.Reply = perception.Reply
				rich.Addressee = perception.Addressee
				rich.ReplyConfidence = perception.ReplyConfidence
				rich.WeightDelta = perception.WeightDelta
				rich.WeightedScore = perception.WeightedScore
				rich.WeightBlockedReason = perception.WeightBlockedReason
				rich.NeedsWebSearch = perception.NeedsWebSearch
				rich.IsChimeIn = perception.IsChimeIn
				if perception.SocialOnly && (!ok || rich.ReplyMode != "help") {
					rich.SocialOnly = true
				}
				perception = rich
				enrichedEmotion = true
				skipKB = skipKB || (perception.SocialOnly && len(imageParts) == 0) || !agent.IsBusinessReplyMode(perception.ReplyMode, false)
				finishEmotion(formatEmotionStageDetail(perception, skipKB), nil)
			}
		}
		if !decisionHasEmotion && !enrichedEmotion && len(priorPerceptions) > 0 {
			perception = mergePriorPerceptions(perception, false, priorPerceptions)
		}
		if a.isInboxMerged(ctx, j.TaskID) {
			a.saveMergedPerception(ctx, j.MessageID, perception)
			return nil
		}
	}
	if profileID == "" {
		return a.retryInbox(ctx, j, fmt.Errorf("no chat model configured"))
	}
	if a.isInboxMerged(ctx, j.TaskID) {
		a.saveMergedPerception(ctx, j.MessageID, perception)
		return nil
	}
	client, _, err := a.loadModel(ctx, profileID)
	if err != nil {
		return a.retryInbox(ctx, j, err)
	}
	initialPerceptionJSON, _ := json.Marshal(perception)
	var runID string
	if err = a.db.QueryRow(ctx, "INSERT INTO agent_runs(message_id,perception) VALUES($1,$2::jsonb) RETURNING id::text", j.MessageID, string(initialPerceptionJSON)).Scan(&runID); err != nil {
		return a.retryInbox(ctx, j, err)
	}

	ctx = context.WithValue(ctx, usageScopeKey{}, usageScope{run: runID, message: j.MessageID, conversation: j.ConversationID})
	rt := &turnRuntime{recentStatus: recentStatus, chatProfileID: profileID, question: originalQuestion, settings: settings, botID: j.BotID, conversationID: j.ConversationID, conversationType: j.ConversationType,
		senderID: senderID, senderName: senderName, messageID: j.MessageID, runID: runID, subjectID: bundle.SubjectID, isChimeIn: perception.IsChimeIn}
	rt.knowledgeBases = a.conversationKnowledgeBases(ctx, j.ConversationID)
	if settings.KnowledgeBaseIDs != nil {
		rt.knowledgeBases = settings.KnowledgeBaseIDs
	}

	// Stage C (private or mention-only turns): Real-time emotion & social intent perception using already-assembled history.
	if !ranGroupDecision && settings.Companion.Enabled && settings.Companion.RealTimeEmotion && (strings.TrimSpace(j.Content) != "" || len(imageParts) > 0) {
		finishEmotion := a.startStage(ctx, j.MessageID, "情绪与意图感知")
		rich, ok := a.perceiveTurnEmotion(ctx, settings, profileID, j.MessageID, j.Content, turns, mergedSegmentTexts, imageParts...)
		if len(segments) > 1 && len(priorPerceptions) == 0 {
			priorPerceptions = a.loadMergedPriorPerceptions(ctx, j.MessageID)
		}
		perception = mergePriorPerceptions(rich, ok, priorPerceptions)
		skipKB = skipKB || (perception.SocialOnly && len(imageParts) == 0) || !agent.IsBusinessReplyMode(perception.ReplyMode, false)
		finishEmotion(formatEmotionStageDetail(perception, skipKB), nil)
		if pJSON, e := json.Marshal(perception); e == nil {
			_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET perception=$1::jsonb WHERE id=$2", string(pJSON), runID)
		}
		if a.isInboxMerged(ctx, j.TaskID) {
			_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET status='skipped',completed_at=now() WHERE id=$1", runID)
			return nil
		}
	} else if !ranGroupDecision && len(priorPerceptions) > 0 {
		perception = mergePriorPerceptions(perception, false, priorPerceptions)
		if pJSON, e := json.Marshal(perception); e == nil {
			_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET perception=$1::jsonb WHERE id=$2", string(pJSON), runID)
		}
	}
	businessMode := agent.IsBusinessReplyMode(perception.ReplyMode, skipKB)
	if !businessMode {
		rt.knowledgeBases = nil
	} else {
		rt.snapshot, rt.snapshotStale, rt.snapshotOK = a.liveSnapshot(ctx, settings)
	}

	// Refine memories with semantic query ranking on business turns, then deduplicate against recent chat turns.
	if settings.MemoryEnabled && senderID != "" && businessMode && strings.TrimSpace(j.Content) != "" {
		refined := a.loadSubjectContextOpts(ctx, settings, j.BotID, j.ConversationID, j.ConversationType, senderID, senderName, j.Content, perception.MemoryFocus, &rt.embeddings, true, false)
		if refined.SubjectID != "" {
			bundle = refined
			rt.subjectID = bundle.SubjectID
		}
	}
	memories := dedupeMemoriesForPrompt(bundle.Memories, turns, perception.ReplyMode)
	a.recordMemoryRecall(ctx, memories)

	// Build dynamic per-turn modulation instructions (static persona is already unified in BuildCorePersona).
	allowSemanticSplit := businessMode && !perception.IsChimeIn && settings.Companion.DynamicTypingDelay && settings.SplitLongReplies && settings.MaxReplyParts >= 2 && len(segments) == 1
	directorNotes := agent.BuildDirectorInstructions(agent.DirectorInput{
		Settings:         settings,
		ConversationType: j.ConversationType,
		Now:              time.Now().In(chinaLocation),
		Subject: agent.SubjectContext{
			DisplayName:       firstNonEmpty(bundle.Subject.DisplayName, senderName),
			Nicknames:         bundle.Subject.Nicknames,
			RelationshipStage: bundle.Subject.RelationshipStage,
			Familiarity:       bundle.Subject.Familiarity,
			Affinity:          bundle.Subject.Affinity,
			Trust:             bundle.Subject.Trust,
			InteractionTurns:  bundle.Subject.InteractionTurns,
			InteractionDays:   bundle.Subject.InteractionDays,
			Persona:           bundle.Subject.Persona,
			NegativeStreak:    bundle.Subject.MoodState.NegativeStreak,
			LastMood:          bundle.Subject.MoodState.CurrentMood,
		},
		BotMood: botMood,
		Perception: agent.PerceptionContext{
			ReplyMode:        perception.ReplyMode,
			IsChimeIn:        perception.IsChimeIn,
			UserMood:         perception.UserMood,
			MoodIntensity:    perception.MoodIntensity,
			Valence:          perception.Valence,
			Sarcasm:          perception.Sarcasm,
			NeedEmpathyFirst: perception.NeedEmpathyFirst,
			TopicHint:        perception.TopicHint,
		},
		AllowSemanticSplit: allowSemanticSplit,
	})
	if j.ConversationType == "private" && settings.Companion.TypingIndicator && settings.Companion.Enabled {
		go a.sendPrivateTyping(ctx, j.BotID, j.PlatformConversationID, j.PlatformMessageID, 8)
	}

	// Understand: rewrite the question using recent context.
	var steps []agentStep
	query := strings.TrimSpace(j.Content)
	if settings.RewriteQuery && len(rt.knowledgeBases) > 0 && len(turns) > 0 && needsRetrievalContext(originalQuestion) {
		finish := a.startStage(ctx, j.MessageID, "问题改写")
		rewritten, step := a.rewriteQuery(ctx, settings, profileID, runID, turns, query)
		if step.moderated != nil {
			finish("", step.moderated)
			return a.excludeModeratedMessage(ctx, j, step.moderated)
		}
		var cause error
		if step.Error != "" {
			cause = errors.New(step.Error)
		}
		finish("", cause)
		if rewritten != "" {
			query = rewritten
			steps = append(steps, step)
		} else if step.Error != "" {
			steps = append(steps, step)
		}
	}

	retrievalStarted := time.Now()
	var kbContext string
	if query != "" && len(rt.knowledgeBases) > 0 {
		var hits []map[string]any
		finish := a.startStage(ctx, j.MessageID, "知识库检索")
		kbContext, hits, err = a.retrieve(ctx, rt.knowledgeBases, query, &rt.embeddings)
		parentCount := 0
		for _, h := range hits {
			if pc, _ := h["parent_content"].(string); pc != "" {
				parentCount++
			}
		}
		kbDetail := fmt.Sprintf("查询 %d 个知识库，召回 %d 个片段", len(rt.knowledgeBases), len(hits))
		if parentCount > 0 {
			kbDetail = fmt.Sprintf("查询 %d 个知识库，召回 %d 个片段（父块回溯 %d）", len(rt.knowledgeBases), len(hits), parentCount)
		}
		finish(kbDetail, err)
		if err != nil {
			a.log.Warn("knowledge retrieval failed", "message", j.MessageID, "error", err)
		}
		if len(hits) > 0 {
			checkpoint, _ := json.Marshal(hits)
			_, err = a.db.Exec(ctx, "UPDATE agent_runs SET retrieved_chunks=$1 WHERE id=$2", checkpoint, runID)
			if err != nil {
				return a.retryInbox(ctx, j, err)
			}
		}
		rt.hits = append(rt.hits, hits...)
	}
	if len(segments) > 1 && len(rt.knowledgeBases) > 0 {
		var prior string
		err = a.db.QueryRow(ctx, `SELECT coalesce(string_agg(content,E'\n'),'') FROM (
		SELECT DISTINCT c.id,left(c.content,2000) content FROM messages anchor
		JOIN messages m ON m.reply_batch=anchor.reply_batch JOIN inbox_tasks t ON t.message_id=m.id AND t.status='merged'
		JOIN agent_runs r ON r.message_id=m.id CROSS JOIN LATERAL jsonb_array_elements(
		CASE WHEN jsonb_typeof(r.retrieved_chunks)='array' THEN r.retrieved_chunks ELSE '[]'::jsonb END) hit
		JOIN knowledge_chunks c ON c.id::text=hit->>'id' LEFT JOIN knowledge_entries e ON e.id=c.entry_id
		WHERE anchor.id=$1 AND `+visibleContextSQL+` AND c.knowledge_base_id::text=ANY($2)
		AND (c.entry_id IS NULL OR e.status='published') LIMIT 5) saved`, j.MessageID, rt.knowledgeBases).Scan(&prior)
		if err != nil {
			return a.retryInbox(ctx, j, err)
		}
		if prior != "" {
			kbContext += "\n前序提问已检索的参考资料：\n" + prior
		}
	}
	retrievalLatency := time.Since(retrievalStarted).Milliseconds()

	userContent := strings.TrimSpace(j.Content)
	if len(segments) > 1 {
		var draft string
		err = a.db.QueryRow(ctx, `SELECT coalesce(left(string_agg(o.content,E'\n' ORDER BY o.created_at,o.id),2400),'')
		FROM messages anchor JOIN messages m ON m.reply_batch=anchor.reply_batch
		JOIN messages o ON o.conversation_id=m.conversation_id AND o.reply_to_message_id=m.platform_message_id
		WHERE anchor.id=$1 AND o.event_type='AI_RESPONSE' AND o.context_exclusion_reason='reply_merged' AND `+visibleContextSQL, j.MessageID).Scan(&draft)
		if err != nil {
			return a.retryInbox(ctx, j, err)
		}
		if draft != "" {
			userContent += "\n（以下是此前未发送的草稿，仅供参考，请结合全部提问重新作答。）\n" + draft
		}
	}
	if priorImage {
		userContent += "\n（附图来自这位用户上一条尚未得到答复的消息。）"
	}
	if userContent == "" && len(imageParts) > 0 {
		userContent = "请分析用户发送的图片并回答。"
	}
	if a.isInboxMerged(ctx, j.TaskID) {
		_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET status='skipped',completed_at=now() WHERE id=$1", runID)
		return nil
	}
	imgCtx := a.loadConversationImageContext(ctx, j.ConversationID, j.MessageID, eventAt, turns, imageIDs)
	if imgCtx.HistoryCount > 0 {
		finishHistImg := a.startStage(ctx, j.MessageID, "历史图片读取")
		finishHistImg(fmt.Sprintf("24小时内历史 %d 张，共 %d 张", imgCtx.HistoryCount, imgCtx.TotalCount), nil)
	}
	rt.imageCatalog = imgCtx.Catalog
	rt.imageOrder = imgCtx.Order
	in := agentInput{rt: rt, client: client, profileID: profileID, replyMode: perception.ReplyMode, isChimeIn: perception.IsChimeIn, socialOnly: skipKB,
		businessPrompt: strings.TrimSpace(instructions + "\n" + j.SystemPrompt), directorNotes: directorNotes, senderIsStaff: isStaff,
		summary: summary, memories: memories, groupMemories: bundle.GroupMemories, groupVibe: bundle.GroupVibe, knowledge: kbContext, history: turns, requireWebSearch: requireWebSearch, userContent: userContent, imageParts: imageParts, imageContext: imgCtx, deadline: j.Deadline}
	out := a.runAgent(ctx, in)
	steps = append(steps, out.steps...)
	contextJSON, _ := json.Marshal(out.messages)
	stepsJSON, _ := json.Marshal(steps)
	perceptionJSON, _ := json.Marshal(perception)
	recalledJSON, _ := json.Marshal(memories)
	_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET context_latency_ms=$1,retrieval_latency_ms=$2,context_messages=$3::jsonb,rewritten_query=$4,steps=$5::jsonb,perception=$6::jsonb,recalled_memories=$7::jsonb,director_notes=$8 WHERE id=$9", contextLatency, retrievalLatency, string(contextJSON), rewrittenOrEmpty(query, j.Content), string(stepsJSON), string(perceptionJSON), string(recalledJSON), directorNotes, runID)
	if out.err != nil {
		_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET status='failed',error=$1,completed_at=now() WHERE id=$2", out.err.Error(), runID)
		if openai.IsHTTPStatus(out.err, 403) {
			return a.excludeModeratedMessage(ctx, j, out.err)
		}
		return a.retryInbox(ctx, j, out.err)
	}

	finishShape := a.startStage(ctx, j.MessageID, "回复整理与分段")
	cleaned, imageID := selectedKnowledgeImage(out.content, rt.hits)
	caption, attached := extractOutboundImage(cleaned)
	var faqMaterials bool
	if imageID != "" && !rt.handoff && rt.screenshot == nil && rt.statusImage == nil {
		var entry string
		for _, hit := range rt.hits {
			if hit["id"] == imageID {
				entry, _ = hit["entry_id"].(string)
				break
			}
		}
		if entry != "" {
			items, e := loadMaterials(ctx, a.db, "knowledge_entries", entry, false)
			if e != nil {
				return a.retryInbox(ctx, j, e)
			}
			attached, e = a.storeMaterials(ctx, items)
			if e != nil {
				return a.retryInbox(ctx, j, e)
			}
			faqMaterials = len(items) > 0
		} else {
			part, e := a.prepareKnowledgeImage(ctx, imageID)
			if e == nil {
				attached = []domain.ContentPart{part}
			} else {
				a.log.Warn("knowledge image unavailable", "chunk", imageID, "error", e)
			}
		}
	}
	if !faqMaterials && rt.screenshot == nil && rt.statusImage == nil && len(attached) > 0 {
		hadAttached := len(attached) > 0
		attached = a.prepareOutboundImages(ctx, attached)
		if hadAttached && len(attached) == 0 && strings.TrimSpace(caption) == "" {
			caption = "图片暂时无法加载，请稍后再试。"
		}
	}
	if len(segments) > 1 || !businessMode || perception.IsChimeIn {
		settings.SplitLongReplies = false
	}
	replyParts := a.shapeReply(settings, j.ConversationType, caption)
	finishShape(fmt.Sprintf("生成 %d 段回复", len(replyParts)), nil)
	hitsJSON, _ := json.Marshal(rt.hits)
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return a.retryInbox(ctx, j, err)
	}
	defer tx.Rollback(ctx)
	var extended bool
	if err = tx.QueryRow(ctx, "SELECT qq_extended_replies FROM conversations WHERE id=$1 FOR UPDATE", j.ConversationID).Scan(&extended); err != nil {
		return a.retryInbox(ctx, j, err)
	}
	var merged bool
	if err = tx.QueryRow(ctx, "SELECT status='merged' FROM inbox_tasks WHERE id=$1", j.TaskID).Scan(&merged); err != nil {
		return err
	}
	if merged {
		if _, err = tx.Exec(ctx, "UPDATE agent_runs SET status='skipped',completed_at=now() WHERE id=$1", runID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	// A background job may have isolated this message during generation.
	// Check under the same lock used to quarantine its existing AI replies.
	var visible bool
	if err = tx.QueryRow(ctx, `SELECT `+visibleContextSQL+`, `+alreadyAnsweredSQL+` FROM messages m WHERE m.id=$1`, j.MessageID).Scan(&visible, &alreadyReplied); err != nil {
		return a.retryInbox(ctx, j, err)
	}
	containsStatus := !rt.handoff && (rt.statusMetricsUsed || (rt.statusImage != nil && rt.screenshot == nil))
	var duplicateStatus bool
	if containsStatus && j.ConversationType == "group" {
		if err = tx.QueryRow(ctx, recentStatusSQL, j.ConversationID).Scan(&duplicateStatus); err != nil {
			return a.retryInbox(ctx, j, err)
		}
	}
	if !visible || alreadyReplied || duplicateStatus {
		_, err = tx.Exec(ctx, `WITH closed AS (UPDATE agent_runs SET status='skipped',completed_at=now() WHERE id=$2)
            UPDATE inbox_tasks SET status='skipped',updated_at=now() WHERE id=$1`, j.TaskID, runID)
		if err != nil {
			_ = tx.Rollback(ctx)
			return a.retryInbox(ctx, j, err)
		}
		return tx.Commit(ctx)
	}
	if _, err = tx.Exec(ctx, clearModerationStreakSQL, j.ConversationID); err != nil {
		return a.retryInbox(ctx, j, err)
	}
	var firstSeq int
	if err = tx.QueryRow(ctx, `SELECT COALESCE(max(t.msg_seq),0)+1 FROM outbox_tasks t JOIN messages m ON m.id=t.message_id WHERE m.bot_id=$1 AND m.reply_to_message_id=$2`, j.BotID, j.PlatformMessageID).Scan(&firstSeq); err != nil {
		return a.retryInbox(ctx, j, err)
	}
	available := qqReplyLimit(j.ConversationType, extended) - firstSeq + 1
	if available <= 0 && !faqMaterials {
		_, err = tx.Exec(ctx, `UPDATE inbox_tasks SET status='skipped',last_error='QQ 被动回复次数已用完' WHERE id=$1`, j.TaskID)
		if err == nil {
			_, err = tx.Exec(ctx, "UPDATE agent_runs SET status='completed',completed_at=now() WHERE id=$1", runID)
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			return a.retryInbox(ctx, j, err)
		}
		return tx.Commit(ctx)
	}
	if faqMaterials {
		replyParts = []string{strings.Join(replyParts, "\n")}
		for i := 1; i < len(attached); i++ {
			replyParts = append(replyParts, "")
		}
	} else if len(replyParts) > available {
		replyParts = append(replyParts[:available-1], strings.Join(replyParts[available-1:], "\n"))
	}
	if j.ConversationType == "private" && len(segments) > 1 {
		rt.quoteTarget = j.MessageID
	}
	var remainingDeadline time.Duration
	if j.Deadline != nil {
		remainingDeadline = time.Until(*j.Deadline)
	}
	replyDelays := agent.ReplyDelays(replyParts, settings.Companion.Enabled && settings.Companion.DynamicTypingDelay, remainingDeadline)
	var batchAt time.Time
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&batchAt); err != nil {
		_ = tx.Rollback(ctx)
		return a.retryInbox(ctx, j, err)
	}
	for i, part := range replyParts {
		if err != nil {
			break
		}
		var mediaParts []domain.ContentPart
		if faqMaterials {
			mediaParts = attached[i : i+1]
		} else if i == 0 {
			mediaParts = attached
		}
		if i == 0 && rt.screenshot != nil {
			mediaParts = []domain.ContentPart{*rt.screenshot}
		} else if i == 0 && rt.statusImage != nil {
			mediaParts = []domain.ContentPart{*rt.statusImage}
		}
		partsJSON, _ := json.Marshal(mediaParts)
		partAt := batchAt.Add(time.Duration(i) * time.Millisecond)
		var outID string
		err = tx.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,event_type,content,parts,reply_to_message_id,status,event_at,created_at,reply_deadline,contains_site_status,handoff_id) VALUES('qq',$1,$2,'outbound','AI_RESPONSE',$3,$4::jsonb,$5,'pending',$6,$6,$7,$9,(SELECT id FROM handoffs WHERE message_id=$8 ORDER BY created_at DESC LIMIT 1)) RETURNING id::text`, j.BotID, j.ConversationID, part, string(partsJSON), j.PlatformMessageID, partAt, j.Deadline, j.MessageID, containsStatus && (rt.statusMetricsUsed || i == 0)).Scan(&outID)
		if err == nil && faqMaterials {
			_, err = tx.Exec(ctx, "UPDATE messages SET material_batch=$1,material_index=$2 WHERE id=$3", runID, i, outID)
		}
		if err == nil && i == 0 && rt.quoteTarget != "" {
			_, err = tx.Exec(ctx, "UPDATE messages SET qq_quote_target=$2 WHERE id=$1", outID, rt.quoteTarget)
		}
		if err == nil {
			delay := time.Duration(0)
			if i < len(replyDelays) {
				delay = replyDelays[i]
			}
			_, err = tx.Exec(ctx, "INSERT INTO outbox_tasks(message_id,msg_seq,next_attempt_at,created_at) VALUES($1,$2,$3,$4)", outID, firstSeq+i, batchAt.Add(delay), partAt)
		}
	}
	if err == nil && rt.isChimeIn {
		_, err = tx.Exec(ctx, "UPDATE conversations SET last_chime_in_at=now() WHERE id=$1", j.ConversationID)
	}
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE agent_runs SET status='completed',retrieved_chunks=$1::jsonb,completed_at=now() WHERE id=$2", string(hitsJSON), runID)
	}
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE inbox_tasks SET status='completed',updated_at=now() WHERE id=$1", j.TaskID)
	}
	if err != nil {
		_ = tx.Rollback(ctx)
		return a.retryInbox(ctx, j, err)
	}
	if settings.EvaluationEnabled || settings.MemoryEnabled {
		_, err = tx.Exec(ctx, `INSERT INTO agent_jobs(kind,payload,dedupe_key) VALUES('evaluate',jsonb_build_object('runId',$1::text,'messageId',$2::text,'profileId',$3::text,'subjectId',$4::text,'perception',$5::jsonb,'isChimeIn',$6::bool),'evaluate:'||$1::text)`,
			runID, j.MessageID, profileID, rt.subjectID, string(perceptionJSON), rt.isChimeIn)
		if err != nil {
			_ = tx.Rollback(ctx)
			return a.retryInbox(ctx, j, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	a.recordEntryHits(ctx, rt.hits)

	return nil
}

// Mention-only conversations bypass the routing judge. Recognize direct lookup
// requests there too; for less explicit questions the native tool remains available.
func explicitlyRequestsWebSearch(text string) bool {
	q := strings.ToLower(strings.TrimSpace(text))
	for _, prefix := range []string{"请联网查", "帮我联网查", "联网查", "请上网查", "帮我上网查", "上网查", "search the web for", "look online for"} {
		if strings.HasPrefix(q, prefix) {
			return true
		}
	}
	return false
}

// Only spend a model round trip on a retrieval query that refers back to a turn.
func needsRetrievalContext(question string) bool {
	q := strings.ToLower(strings.TrimSpace(question))
	for _, word := range []string{"这个", "那个", "这些", "那些", "刚才", "上面", "前面", "刚说", "它", "他呢", "那价格", "那怎么", "那如果", "那要", "what about", "how about", "that one", "this one", "it cost"} {
		if strings.Contains(q, word) {
			return true
		}
	}
	return strings.HasSuffix(strings.TrimRight(q, "？?。！!"), "呢")
}

func (a *App) isInboxMerged(ctx context.Context, taskID string) bool {
	if a == nil || a.db == nil || taskID == "" {
		return false
	}
	var merged bool
	return a.db.QueryRow(ctx, "SELECT status='merged' FROM inbox_tasks WHERE id=$1", taskID).Scan(&merged) == nil && merged
}

// saveMergedPerception records an already-computed perception onto a skipped agent_run
// so the newer anchor message in the same reply_batch can immediately inherit peak emotion.
func (a *App) saveMergedPerception(ctx context.Context, messageID string, p TurnPerception) {
	if a == nil || a.db == nil || messageID == "" || !hasEmotionSignal(p) {
		return
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return
	}
	_, _ = a.db.Exec(ctx, "INSERT INTO agent_runs(message_id,status,perception,completed_at) VALUES($1,'skipped',$2::jsonb,now())", messageID, string(raw))
}

func rewrittenOrEmpty(query, original string) string {
	if strings.TrimSpace(query) == strings.TrimSpace(original) {
		return ""
	}
	return query
}

// shapeReply applies style post-processing and splits long replies.
func (a *App) shapeReply(s agent.Settings, conversationType, content string) []string {
	text := strings.TrimSpace(content)
	if s.SanitizeMarkdown {
		text = agent.SanitizeReply(text)
	}
	if text == "" {
		text = strings.TrimSpace(content)
	}
	text = agent.PlainLinks(text)
	if !s.SplitLongReplies {
		return []string{strings.ReplaceAll(text, "|||", "\n")}
	}
	parts := agent.SplitSemanticReply(text, s.ReplyChars(conversationType), s.MaxReplyParts)
	if len(parts) == 0 {
		return []string{text}
	}
	return parts
}

// Group context is shared; personal memory is scoped separately by sender ID.
func threadScope(conversationType, senderID string, s agent.Settings) string {
	return ""
}

type historyRow struct {
	id, direction, senderID, senderName, content, eventType, platformID, replyTo string
	parts                                                                        []domain.ContentPart
	staff                                                                        bool
	at                                                                           time.Time
}

// loadHistory returns working-memory turns (chronological) for the thread,
// the timestamp of the oldest kept turn, and how many older thread turns were
// dropped because of the token budget.
func (a *App) loadHistory(ctx context.Context, conversationID, currentMessageID string, before time.Time, scope string, s agent.Settings, maxTurns int) ([]agent.Turn, time.Time, int) {
	if maxTurns <= 0 {
		return nil, time.Time{}, 0
	}
	fetch := maxTurns * 4
	if fetch < 40 {
		fetch = 40
	}
	if fetch > 400 {
		fetch = 400
	}
	if before.IsZero() {
		before = time.Now().Add(time.Minute)
	}
	rows, err := a.db.Query(ctx, `SELECT m.id::text,m.direction,m.sender_id,m.sender_name,display_mentions(m,m.content),m.parts,m.event_type,COALESCE(m.platform_message_id,''),COALESCE(m.reply_to_message_id,''),COALESCE(cm.is_staff,false),m.event_at
		FROM messages m LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id
        LEFT JOIN messages cur ON cur.id=$2
        WHERE m.conversation_id=$1 AND `+visibleContextSQL+` AND (m.reply_batch IS NULL OR m.reply_batch IS DISTINCT FROM cur.reply_batch)
        AND (cur.id IS NULL OR (m.event_at,m.created_at,m.id)<(cur.event_at,cur.created_at,cur.id))
        AND (m.direction='inbound' OR m.status='sent') AND m.event_at<=$3 AND m.event_type NOT IN ('PROCESSING_ACK')
		AND (m.content<>'' OR m.parts::text LIKE '%"image"%')
		ORDER BY m.event_at DESC,m.created_at DESC,m.id DESC LIMIT $4`, conversationID, currentMessageID, before, fetch)
	if err != nil {
		a.log.Warn("load history failed", "error", err)
		return nil, time.Time{}, 0
	}
	var hs []historyRow
	for rows.Next() {
		var h historyRow
		var partsRaw []byte
		if rows.Scan(&h.id, &h.direction, &h.senderID, &h.senderName, &h.content, &partsRaw, &h.eventType, &h.platformID, &h.replyTo, &h.staff, &h.at) == nil {
			_ = json.Unmarshal(partsRaw, &h.parts)
			hs = append(hs, h)
		}
	}
	rows.Close()
	// chronological
	for i, k := 0, len(hs)-1; i < k; i, k = i+1, k-1 {
		hs[i], hs[k] = hs[k], hs[i]
	}
	if scope != "" {
		mine := map[string]bool{}
		for _, h := range hs {
			if h.direction == "inbound" && h.senderID == scope && h.platformID != "" {
				mine[h.platformID] = true
			}
		}
		filtered := hs[:0]
		for _, h := range hs {
			switch {
			case h.direction == "inbound" && (h.senderID == scope || h.staff):
				filtered = append(filtered, h)
			case h.direction == "outbound" && mine[h.replyTo]:
				filtered = append(filtered, h)
			}
		}
		hs = filtered
	}
	turns := make([]agent.Turn, 0, len(hs))
	for _, h := range hs {
		content := strings.TrimSpace(h.content)
		if hasContentPart(h.parts, "image") {
			content = strings.TrimSpace(content + " [图片]")
		}
		t := agent.Turn{ID: h.id, Role: "user", Name: firstNonEmpty(h.senderName, h.senderID), Content: content, Staff: h.staff, EventAt: h.at}
		if h.direction == "outbound" {
			t = agent.Turn{ID: h.id, Role: "assistant", Content: content, EventAt: h.at}
		}
		turns = append(turns, t)
	}
	kept, dropped := agent.FitHistory(turns, s.HistoryTokenBudget, maxTurns)
	var oldest time.Time
	if len(kept) > 0 {
		oldest = hs[len(hs)-len(kept)].at
	}
	return kept, oldest, dropped
}

func historyMessages(turns []agent.Turn, conversationType string) []domain.ChatMessage {
	out := make([]domain.ChatMessage, 0, len(turns))
	for _, t := range turns {
		if t.Role == "assistant" {
			out = append(out, domain.ChatMessage{Role: "assistant", Content: t.Content})
			continue
		}
		content := t.Content
		switch {
		case t.Staff:
			content = "【官方客服】" + firstNonEmpty(t.Name, "客服") + ": " + content
		case t.Name != "" && conversationType == "group":
			content = t.Name + ": " + content
		}
		out = append(out, domain.ChatMessage{Role: "user", Name: t.Name, Content: content})
	}
	return out
}

func (a *App) rewriteQuery(ctx context.Context, s agent.Settings, profileID, runID string, turns []agent.Turn, query string) (string, agentStep) {
	step := agentStep{Type: "rewrite", Name: "问题改写", Input: query}
	cl, auxID, err := a.auxModel(ctx, s, profileID)
	if err != nil {
		if openai.IsHTTPStatus(err, 403) {
			step.moderated = err
		}
		step.Error = err.Error()
		return "", step
	}
	recent := turns
	if len(recent) > 6 {
		recent = recent[len(recent)-6:]
	}
	var b strings.Builder
	for _, t := range recent {
		role := "用户"
		if t.Role == "assistant" {
			role = "客服"
		}
		fmt.Fprintf(&b, "%s：%s\n", role, agent.TruncateRunes(t.Content, 300))
	}
	fmt.Fprintf(&b, "用户最新一句：%s", query)
	rctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	started := time.Now()
	res, err := cl.ChatWith(rctx, []domain.ChatMessage{{Role: "system", Content: agent.RewritePrompt}, {Role: "user", Content: b.String()}}, domain.ChatOptions{DisableWebSearch: true})
	step.LatencyMs = time.Since(started).Milliseconds()
	a.recordModelCall(ctx, runID, "", auxID, "rewrite", res, step.LatencyMs, err)
	if err != nil {
		if openai.IsHTTPStatus(err, 403) {
			step.moderated = err
		}
		step.Error = err.Error()
		return "", step
	}
	out := strings.TrimSpace(strings.Trim(strings.TrimSpace(res.Content), "\"“”"))
	if out == "" || len([]rune(out)) > 300 {
		return "", step
	}
	step.Output = out
	return out, step
}

func (a *App) recordModelCall(ctx context.Context, runID, messageID, profileID, kind string, res domain.ChatResult, latency int64, err error) {
	if a.db == nil {
		return
	}
	scope, _ := ctx.Value(usageScopeKey{}).(usageScope)
	images := 0
	if kind == "image" && err == nil {
		images = 1
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, recordErr := a.db.Exec(writeCtx, `INSERT INTO model_calls(agent_run_id,profile_id,kind,input_tokens,output_tokens,latency_ms,error,cached_input_tokens,cache_write_tokens,message_id,images,conversation_id)
 SELECT nullif($1,'')::uuid,nullif($2,'')::uuid,$3,$4,$5,$6,$7,$8,$9,coalesce(nullif($10,'')::uuid,(SELECT message_id FROM agent_runs WHERE id=nullif($1,'')::uuid)),$11,nullif($12,'')::uuid`, firstNonEmpty(runID, scope.run), profileID, kind, res.InputTokens, res.OutputTokens, latency, errorText(err), res.CachedInputTokens, res.CacheWriteTokens, firstNonEmpty(messageID, scope.message), images, scope.conversation)
	if recordErr != nil {
		a.log.Error("record model usage", "kind", kind, "error", recordErr)
	}
}

type agentInput struct {
	rt               *turnRuntime
	client           *openai.Client
	profileID        string
	replyMode        string
	isChimeIn        bool
	socialOnly       bool
	businessPrompt   string
	directorNotes    string
	senderIsStaff    bool
	requireWebSearch bool
	summary          string
	memories         []agent.Memory
	groupMemories    []agent.GroupMemoryItem
	groupVibe        string
	knowledge        string
	history          []agent.Turn
	userContent      string
	imageParts       []domain.ChatContentPart
	imageContext     contextImageBundle
	deadline         *time.Time
}

type agentOutput struct {
	content  string
	messages []domain.ChatMessage
	steps    []agentStep
	err      error
}

// runAgent builds the prompt and runs the model/tool loop.
func (a *App) runAgent(ctx context.Context, in agentInput) agentOutput {
	rt := in.rt
	if rt.question == "" {
		rt.question = in.userContent
	}
	s := rt.settings
	businessActive := agent.IsBusinessReplyMode(in.replyMode, in.socialOnly)
	var tools []domain.ToolSpec
	custom := map[string]customTool{}
	requireSearch := in.client.HasWebSearch() && (in.requireWebSearch || explicitlyRequestsWebSearch(rt.question))
	if s.ToolsEnabled && !requireSearch {
		if businessActive {
			tools, custom = a.availableTools(ctx, rt)
		} else if !in.isChimeIn {
			tools = a.casualTools(rt)
		}
	}
	var skills []agent.SkillPrompt
	if businessActive && s.ToolsEnabled {
		skills = a.enabledSkills(ctx, s.SkillIDs)
	}
	live := ""
	if businessActive && rt.snapshotOK && s.LiveData.InjectSnapshot {
		live = rt.snapshot.PromptSummary(rt.snapshotStale)
	}
	if businessActive && !rt.dryRun && s.ToolsEnabled && explicitStatusQuestion(rt.question) && (toolSelected(rt, "get_service_status") || toolSelected(rt, "get_group_status")) {
		if s.LiveData.Enabled {
			status, err := a.turnStatus(ctx, rt)
			if err == nil && status.ServiceStatus["hour"] != nil && toolSelected(rt, "get_service_status") {
				rt.statusMetricsUsed = true
				w := status.ServiceStatus["hour"]
				live += "\n本次查询的全站小时统计：" + jsonString(map[string]any{"generated_at": w.GeneratedAt, "overall": w.Overall.ServiceMetrics})
			} else {
				live += "\n请通过本轮启用的状态工具核实指标，缺少数据时说明暂不可用。"
			}
		}
		if statusPageTool(rt, "get_service_status") {
			finish := a.startStage(ctx, rt.messageID, "状态图")
			err := a.attachStatusPage(ctx, rt, "")
			finish("", err)
			if err == nil {
				live += "\n本轮已准备好管理员配置的状态图，将随回复发送。"
			} else {
				live += "\n本轮状态图读取失败，不要声称已发送截图。"
			}
		}
	}
	systems := agent.BuildSystemPrompt(agent.PromptInput{Settings: s, ConversationType: rt.conversationType, ReplyMode: in.replyMode, IsChimeIn: in.isChimeIn, SocialOnly: in.socialOnly, BusinessPrompt: in.businessPrompt,
		DirectorNotes: in.directorNotes, SenderName: rt.senderName, SenderIsStaff: in.senderIsStaff, Now: time.Now().In(chinaLocation), Summary: in.summary, Memories: in.memories,
		GroupMemories: in.groupMemories, GroupVibe: in.groupVibe, Knowledge: in.knowledge, LiveSnapshot: live, Skills: skills, ToolsAvailable: len(tools) > 0, WebSearchAvailable: in.client.HasWebSearch(), ContextImageCount: in.imageContext.TotalCount})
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
	messages = append(messages, historyMessagesWithImages(in.history, in.imageContext, rt.conversationType)...)
	currContent := in.userContent
	currParts := in.imageParts
	if len(in.imageContext.Current) > 0 {
		currParts = buildLabeledImageParts(in.imageContext.Current)
		tag := formatImageTags(in.imageContext.Current)
		if tag != "" && !strings.Contains(currContent, tag) {
			currContent = strings.TrimSpace(currContent + " " + tag)
		}
	}
	messages = append(messages, domain.ChatMessage{Role: "user", Name: firstNonEmpty(rt.senderName, rt.senderID), Content: currContent, Parts: currParts})

	out := agentOutput{}
	opts := domain.ChatOptions{RequireWebSearch: requireSearch, Tools: tools, MaxOutputTokens: s.MaxOutputTokens}
	for step := 0; ; step++ {
		final := len(opts.Tools) == 0 || step >= s.MaxToolSteps
		if in.deadline != nil && time.Until(*in.deadline) < 45*time.Second {
			final = true
		}
		callOpts := opts
		if final {
			callOpts.Tools = nil
		}
		started := time.Now()
		finish := a.startStage(ctx, rt.messageID, fmt.Sprintf("模型生成 · 第 %d 轮", step+1))
		res, err := in.client.ChatWith(ctx, messages, callOpts)
		if err != nil && step == 0 && in.imageContext.HistoryCount > 0 && isMultimodalHistoryRejected(err) {
			if stripped, ok := stripHistoryImages(messages); ok {
				if a.log != nil {
					a.log.Warn("model rejected historical images, retrying without history images", "model", in.client.Model, "error", err)
				}
				messages = stripped
				started = time.Now()
				res, err = in.client.ChatWith(ctx, messages, callOpts)
			}
		}
		latency := time.Since(started).Milliseconds()
		detail := in.client.Model
		if res.Searched {
			detail += fmt.Sprintf("，已联网检索，%d 个来源", len(res.Sources))
		}
		finish(detail, err)
		a.recordModelCall(ctx, rt.runID, rt.messageID, in.profileID, "chat", res, latency, err)
		ms := agentStep{Type: "model", Name: fmt.Sprintf("第 %d 次模型调用", step+1), Output: agent.TruncateRunes(res.Content, 500), LatencyMs: latency}
		if err != nil {
			ms.Error = err.Error()
			out.steps = append(out.steps, ms)
			out.err = err
			out.messages = messages
			return out
		}
		out.steps = append(out.steps, ms)
		if final || len(res.ToolCalls) == 0 {
			out.content = res.Content
			if res.Searched && len(res.Sources) > 0 && !strings.Contains(out.content, res.Sources[0].URL) && strings.TrimSpace(out.content) != "" {
				out.content = strings.TrimSpace(out.content) + "\n来源：" + res.Sources[0].URL
			}
			if rt.publishedURL != "" && !strings.Contains(out.content, rt.publishedURL) {
				out.content = strings.TrimSpace(out.content + "\n" + rt.publishedURL)
			}
			if strings.TrimSpace(out.content) == "" && rt.statusImage != nil {
				out.content = "当前服务状态见图。"
			}
			if strings.TrimSpace(out.content) == "" && rt.handoff {
				out.content = "已经帮你转给人工客服了，请稍等一下～"
			}
			if strings.TrimSpace(out.content) == "" {
				out.err = fmt.Errorf("模型返回空回复")
			}
			out.messages = messages
			return out
		}
		for i := range res.ToolCalls {
			if res.ToolCalls[i].ID == "" {
				res.ToolCalls[i].ID = fmt.Sprintf("call_%d_%d", step, i)
			}
		}
		messages = append(messages, domain.ChatMessage{Role: "assistant", Content: res.Content, ToolCalls: res.ToolCalls, CompletionState: res.CompletionState})
		for _, call := range res.ToolCalls {
			started := time.Now()
			finish := a.startStage(ctx, rt.messageID, "工具 · "+call.Name)
			result, terr := a.executeTool(ctx, rt, call, custom)
			lat := time.Since(started).Milliseconds()
			finish("", terr)
			ts := agentStep{Type: "tool", Name: call.Name, Input: call.Arguments, Output: agent.TruncateRunes(result, 800), LatencyMs: lat}
			if terr != nil {
				ts.Error = terr.Error()
				result = jsonString(map[string]any{"error": terr.Error()})
			}
			out.steps = append(out.steps, ts)
			if !rt.dryRun && rt.runID != "" {
				var resultJSON any
				if json.Valid([]byte(result)) {
					resultJSON = result
				} else {
					resultJSON = jsonString(map[string]any{"text": result})
				}
				args := call.Arguments
				if !json.Valid([]byte(args)) {
					args = "{}"
				}
				_, _ = a.db.Exec(ctx, "INSERT INTO tool_calls(agent_run_id,tool_name,arguments,result,error) VALUES($1,$2,$3::jsonb,$4::jsonb,$5)", rt.runID, call.Name, args, resultJSON, errorText(terr))
			}
			messages = append(messages, domain.ChatMessage{Role: "tool", ToolCallID: call.ID, Content: agent.TruncateRunes(result, 6000)})
			if closed, ok := terr.(hoursClosed); ok {
				out.content = closed.Error()
				out.messages = messages
				return out
			}
			if quota, ok := terr.(imageLimitError); ok {
				out.content = quota.Error()
				out.messages = messages
				return out
			}
			if rt.handoff && terr == nil && !rt.dryRun {
				out.content = "已转人工，请稍等客服接单。"
				out.messages = messages
				return out
			}
			if rt.screenshot != nil {
				out.content = "内容已整理成图片。"
				out.messages = messages
				return out
			}
		}
	}
}

var chinaLocation = time.FixedZone("CST", 8*3600)

func (a *App) conversationKnowledgeBases(ctx context.Context, conversationID string) []string {
	rows, err := a.db.Query(ctx, `SELECT knowledge_base_id::text FROM conversation_knowledge_bases WHERE conversation_id=$1`, conversationID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// retrieve searches document chunks and FAQ entries of the given knowledge bases.
func (a *App) retrieve(ctx context.Context, kbIDs []string, query string, embeddings *queryEmbeddings) (string, []map[string]any, error) {
	var all []map[string]any
	var lastErr error
	for _, kbID := range kbIDs {
		var pid *string
		if err := a.db.QueryRow(ctx, `SELECT embedding_profile_id::text FROM knowledge_bases WHERE id=$1 AND EXISTS (
			SELECT FROM knowledge_chunks c LEFT JOIN knowledge_entries e ON e.id=c.entry_id
			WHERE c.knowledge_base_id=$1 AND (c.entry_id IS NULL OR e.status='published'))`, kbID).Scan(&pid); err != nil || pid == nil {
			continue
		}
		cl, _, e := a.loadModel(ctx, *pid)
		if e != nil {
			lastErr = e
			continue
		}
		v, e := embeddings.get(a, ctx, cl, *pid, query)
		if e != nil {
			lastErr = e
			continue
		}
		rs, e := a.db.Query(ctx, `SELECT c.id::text,c.document_id::text,c.entry_id::text AS entry_id,c.knowledge_base_id::text AS "knowledgeBaseId",kb.name AS "knowledgeBaseName",coalesce(kd.name,e.question,'') AS "sourceName",c.content,COALESCE(c.metadata->>'parentContent','') AS parent_content,COALESCE(c.metadata->>'parentIndex','') AS parent_index,COALESCE(c.metadata->>'heading','') AS heading,(coalesce(jsonb_array_length(e.material_meta),0)>0 OR EXISTS(SELECT FROM knowledge_chunk_images ci WHERE ci.chunk_id=c.id)) AS "hasImage",COALESCE(e.updated_at,kd.updated_at,c.created_at) AS updated_at,1-(c.embedding <=> $1::vector) AS score
			FROM knowledge_chunks c JOIN knowledge_bases kb ON kb.id=c.knowledge_base_id LEFT JOIN knowledge_documents kd ON kd.id=c.document_id LEFT JOIN knowledge_entries e ON e.id=c.entry_id
			WHERE c.knowledge_base_id=$2 AND EXISTS(SELECT FROM knowledge_bases WHERE id=$2 AND embedding_profile_id=$3) AND (c.entry_id IS NULL OR e.status='published')
			ORDER BY c.embedding <=> $1::vector LIMIT 12`, vectorLiteral(v), kbID, *pid)
		if e != nil {
			lastErr = e
			continue
		}
		d, _ := rowsJSON(rs)
		all = append(all, d...)
	}
	sort.SliceStable(all, func(i, j int) bool { return hitScore(all[i]) > hitScore(all[j]) })
	// 父子分段命中同一父块时去重合并，保留最高相似度子块并用完整父块内容注入给模型
	seenParents := map[string]bool{}
	deduped := make([]map[string]any, 0, len(all))
	for _, h := range all {
		docID, _ := h["document_id"].(string)
		pContent, _ := h["parent_content"].(string)
		pIndex, _ := h["parent_index"].(string)
		if docID != "" && pContent != "" {
			pKey := docID + ":" + pIndex
			if seenParents[pKey] {
				continue
			}
			seenParents[pKey] = true
		}
		deduped = append(deduped, h)
		if len(deduped) >= 5 {
			break
		}
	}
	all = deduped
	var b strings.Builder
	for i, h := range all {
		ctxText := h["content"]
		if pContent, _ := h["parent_content"].(string); pContent != "" {
			ctxText = pContent
		}
		timePrefix := ""
		if updatedAt, ok := h["updated_at"].(time.Time); ok && !updatedAt.IsZero() {
			timePrefix = fmt.Sprintf("（更新于 %s）", updatedAt.In(chinaLocation).Format("2006-01-02 15:04"))
		}
		fmt.Fprintf(&b, "[%d]%s %v\n", i+1, timePrefix, ctxText)
		if h["hasImage"] == true && h["entry_id"] != nil {
			fmt.Fprintf(&b, "这条问答附有一组有序演示素材。采用这条答案时，在答复末尾加一次 [[kb-image:%s]]，系统会按顺序发送整组。\n", h["id"])
		} else if h["hasImage"] == true {
			fmt.Fprintf(&b, "本段附图。如回答实际使用本段且配图能帮助用户，请在答复末尾加 [[kb-image:%s]]。每次最多一张。\n", h["id"])
		}
	}
	if len(all) == 0 && lastErr != nil {
		return "", nil, lastErr
	}
	return b.String(), all, nil
}

func (a *App) recordEntryHits(ctx context.Context, hits []map[string]any) {
	seen := map[string]bool{}
	for _, h := range hits {
		id, _ := h["entry_id"].(string)
		if id == "" || seen[id] || hitScore(h) < 0.5 {
			continue
		}
		seen[id] = true
		_, _ = a.db.Exec(ctx, "UPDATE knowledge_entries SET hit_count=hit_count+1,last_hit_at=now() WHERE id=$1", id)
	}
}

func (a *App) enabledSkills(ctx context.Context, ids []string) []agent.SkillPrompt {
	rows, err := a.db.Query(ctx, "SELECT name,description,instructions FROM skills WHERE enabled AND ($1::text[] IS NULL OR id::text=ANY($1)) ORDER BY sort_order,name", ids)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []agent.SkillPrompt
	for rows.Next() {
		var s agent.SkillPrompt
		if rows.Scan(&s.Name, &s.Description, &s.Instructions) == nil {
			out = append(out, s)
		}
	}
	return out
}

func formatContextStageDetail(turns int, hasSummary bool) string {
	if hasSummary {
		return fmt.Sprintf("历史 %d 条，含会话摘要", turns)
	}
	return fmt.Sprintf("历史 %d 条", turns)
}

func formatEmotionStageDetail(p TurnPerception, skipKB bool) string {
	parts := []string{firstNonEmpty(p.UserMood, "平静"), firstNonEmpty(p.ReplyMode, "help")}
	if skipKB {
		parts = append(parts, "纯寒暄跳过检索")
	}
	if p.TopicHint != "" {
		parts = append(parts, p.TopicHint)
	}
	return strings.Join(parts, " · ")
}

func formatMemoryStageDetail(b subjectContextBundle) string {
	detail := fmt.Sprintf("人物记忆 %d 条，群情景 %d 条", len(b.Memories), len(b.GroupMemories))
	switch b.Subject.RelationshipStage {
	case "stranger":
		detail += " · 初识"
	case "acquaintance":
		detail += " · 相识"
	case "familiar":
		detail += " · 熟络"
	case "close_friend":
		detail += " · 挚友"
	}
	return detail
}

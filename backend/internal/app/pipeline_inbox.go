package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
	"github.com/jackc/pgx/v5"
)

// Use the delivery time for sent replies. A reply still in the outbox also
// reserves its spot, so two adjacent turns do not enqueue the same report.
const recentStatusSQL = `SELECT EXISTS(SELECT FROM messages m JOIN outbox_tasks o ON o.message_id=m.id
 WHERE m.conversation_id=$1 AND m.contains_site_status AND NOT m.context_excluded
 AND ((m.status='sent' AND o.status='sent' AND o.updated_at>now()-interval '5 minutes')
 OR (m.status='pending' AND o.status IN ('pending','processing')
 AND m.event_at>now()-interval '5 minutes' AND (m.reply_deadline IS NULL OR m.reply_deadline>now()))))`

// inboxTurn 承载单条入站消息在 8 个流水线阶段之间流转的状态。
type inboxTurn struct {
	job              inboxJob
	settings         agent.Settings
	instructions     string
	profileID        string
	senderID         string
	senderName       string
	botName          string
	eventAt          time.Time
	isStaff          bool
	segments         []replySegment
	segContexts      []qqTurnContext
	originalQuestion string
	recentStatus     bool
	imageIDs         []string
	imageParts       []domain.ChatContentPart
	priorImage       bool

	scope          string
	turns          []agent.Turn
	summary        string
	bundle         subjectContextBundle
	botMood        agent.BotMoodContext
	contextLatency int64

	requireWebSearch   bool
	skipKB             bool
	perception         TurnPerception
	priorPerceptions   []TurnPerception
	priorPeak          TurnPerception
	hasPriorPeak       bool
	mergedSegmentTexts []string
	ranGroupDecision   bool
	unifiedPersona     string

	client        *openai.Client
	runID         string
	rt            *turnRuntime
	businessMode  bool
	memories      []agent.Memory
	directorNotes string

	steps            []agentStep
	query            string
	kbContext        string
	retrievalLatency int64
	out              agentOutput
	perceptionJSON   []byte
}

func (a *App) processInbox(ctx context.Context) error {
	j, err := a.claimInbox(ctx)
	if err != nil {
		return err
	}
	return a.handleInbox(ctx, j)
}

// handleInbox 按 8 个显式阶段编排单条入站消息的完整处理流程。
func (a *App) handleInbox(ctx context.Context, j inboxJob) error {
	t := &inboxTurn{job: j}

	if stop, err := a.stagePrecheckAndSegments(ctx, t); stop || err != nil {
		return err
	}
	if err := a.stageLoadInboundImages(ctx, t); err != nil {
		return err
	}
	a.stageAssembleContextAndMemory(ctx, t)
	if stop, err := a.stageGroupReplyDecision(ctx, t); stop || err != nil {
		return err
	}
	ctx, stop, err := a.stageInitAgentRun(ctx, t)
	if stop || err != nil {
		return err
	}
	if stop, err := a.stagePrivateEmotionAndMemoryRefine(ctx, t); stop || err != nil {
		return err
	}
	if stop, err := a.stageRetrieveAndRunAgent(ctx, t); stop || err != nil {
		return err
	}
	return a.stageShapeAndDispatch(ctx, t)
}

// Stage 1: 接单检查、隔离与人工静默检查、状态回复防重及合并分段解析。
func (a *App) stagePrecheckAndSegments(ctx context.Context, t *inboxTurn) (bool, error) {
	j := &t.job
	finishCheck := a.startStage(ctx, j.MessageID, "接单检查")
	if !j.Enabled || (j.Deadline != nil && time.Now().After(*j.Deadline)) {
		finishCheck("会话停用或回复已过期", nil)
		return true, a.finishInbox(ctx, j.TaskID, "skipped")
	}
	if excluded, e := a.messageExcluded(ctx, j.MessageID); e != nil {
		finishCheck("", e)
		return true, a.retryInbox(ctx, *j, e)
	} else if excluded {
		finishCheck("消息已隔离", nil)
		return true, a.finishInbox(ctx, j.TaskID, "skipped")
	}
	settings, instructions, profileID, err := a.conversationAgent(ctx, j.ConversationID, a.agentSettings(ctx))
	if err != nil {
		finishCheck("", err)
		return true, a.retryInbox(ctx, *j, err)
	}
	t.settings, t.instructions, t.profileID = settings, instructions, profileID

	var alreadyReplied bool
	err = a.db.QueryRow(ctx, `SELECT m.sender_id,`+memberDisplayNameSQL+`,m.event_at,COALESCE(cm.is_staff,false),b.name,`+alreadyAnsweredSQL+` FROM messages m JOIN bots b ON b.id=m.bot_id LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id WHERE m.id=$1`, j.MessageID).Scan(&t.senderID, &t.senderName, &t.eventAt, &t.isStaff, &t.botName, &alreadyReplied)
	if err != nil {
		finishCheck("", err)
		return true, a.retryInbox(ctx, *j, err)
	}
	if alreadyReplied {
		finishCheck("当前消息已有客服答复", nil)
		return true, a.finishInbox(ctx, j.TaskID, "skipped")
	}

	// A user handed off to a human is left to the human while the pause lasts.
	paused, err := a.handoffTurn(ctx, j.BotID, j.ConversationID, t.senderID, t.senderName, j.MessageID, "", 0)
	if err != nil {
		finishCheck("", err)
		return true, a.retryInbox(ctx, *j, err)
	}
	if paused {
		finishCheck("人工接管中", nil)
		return true, a.finishInbox(ctx, j.TaskID, "handoff")
	}

	segments, err := a.replySegments(ctx, j.MessageID)
	if err != nil {
		finishCheck("", err)
		return true, a.retryInbox(ctx, *j, err)
	}
	if len(segments) == 0 {
		finishCheck("无有效消息内容", nil)
		return true, a.finishInbox(ctx, j.TaskID, "skipped")
	}
	t.segments = segments
	t.originalQuestion = segmentText(segments)

	if j.ConversationType == "group" {
		if err = a.db.QueryRow(ctx, recentStatusSQL, j.ConversationID).Scan(&t.recentStatus); err != nil {
			finishCheck("", err)
			return true, a.retryInbox(ctx, *j, err)
		}
		if t.recentStatus && len(segments) == 1 && explicitStatusQuestion(t.originalQuestion) {
			finishCheck("本群近期已有网站状态回复", nil)
			return true, a.finishInbox(ctx, j.TaskID, "skipped")
		}
	}

	var descriptions []string
	t.segContexts = make([]qqTurnContext, 0, len(segments))
	for _, part := range segments {
		sub := *j
		sub.MessageID, sub.Content = part.ID, part.Content
		segCtx, e := a.qqMessageContext(ctx, sub, t.senderID)
		if e != nil {
			finishCheck("", e)
			return true, a.retryInbox(ctx, *j, e)
		}
		t.segContexts = append(t.segContexts, segCtx)
		if segCtx.Text != "" {
			descriptions = append(descriptions, segCtx.Text)
		}
		if part.HasImage {
			t.imageIDs = append(t.imageIDs, part.ID)
		}
		j.MentionsBot = j.MentionsBot || part.Mention
	}
	j.Content = strings.Join(descriptions, "\n")
	j.HasImage = len(t.imageIDs) > 0
	if j.ConversationType == "group" && j.TriggerMode == "mention_only" && !j.MentionsBot && j.EventType == "GROUP_MESSAGE_CREATE" {
		finishCheck("未提及机器人，跳过", nil)
		return true, a.finishInbox(ctx, j.TaskID, "skipped")
	}
	finishCheck("会话可接待", nil)
	return false, nil
}

// Stage 2: 关联同用户 10 分钟前序未答附图，并下载准备多模态图片输入。
func (a *App) stageLoadInboundImages(ctx context.Context, t *inboxTurn) error {
	j := t.job
	imageID := j.MessageID
	if !j.HasImage && t.senderID != "" && strings.TrimSpace(j.Content) != "" {
		// A short follow-up can refer to the same user's preceding unanswered image.
		err := a.db.QueryRow(ctx, `SELECT prev.id::text FROM (
      SELECT m.id,m.parts,m.platform_message_id, (`+visibleContextSQL+`) AS visible FROM messages m
      WHERE m.conversation_id=$1 AND m.sender_id=$2 AND m.direction='inbound'
      AND (m.event_at,m.created_at,m.id)<(SELECT event_at,created_at,id FROM messages WHERE id=$3)
      AND m.event_at >= $4::timestamptz-interval '10 minutes'
      ORDER BY m.event_at DESC,m.created_at DESC,m.id DESC LIMIT 1
   ) prev WHERE prev.visible AND prev.parts @> '[{"type":"image"}]'::jsonb
   AND NOT EXISTS (SELECT FROM messages reply WHERE reply.conversation_id=$1
      AND reply.direction='outbound' AND reply.reply_to_message_id=prev.platform_message_id
      AND reply.event_type IN ('AI_RESPONSE','HUMAN_REPLY'))`, j.ConversationID, t.senderID, j.MessageID, t.eventAt).Scan(&imageID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return a.retryInbox(ctx, j, err)
		}
	}
	t.priorImage = imageID != j.MessageID
	if t.priorImage {
		t.imageIDs = append(t.imageIDs, imageID)
	}
	if len(t.imageIDs) == 0 {
		return nil
	}
	finish := a.startStage(ctx, j.MessageID, "图片读取")
	var err error
	for _, id := range t.imageIDs {
		var parts []domain.ChatContentPart
		parts, err = a.prepareMessageImages(ctx, id)
		if err != nil {
			break
		}
		t.imageParts = append(t.imageParts, parts[:min(len(parts), maxInboundImages-len(t.imageParts))]...)
		if len(t.imageParts) == maxInboundImages {
			break
		}
	}
	finish(fmt.Sprintf("%d 张图片", len(t.imageParts)), err)
	if err != nil {
		return a.retryInbox(ctx, j, err)
	}
	return nil
}

// Stage 3: 决策前上下文、滚动摘要、快速认知记忆与情绪基线装配。
func (a *App) stageAssembleContextAndMemory(ctx context.Context, t *inboxTurn) {
	j := t.job
	contextStarted := time.Now()
	finishContext := a.startStage(ctx, j.MessageID, "上下文构建")
	t.scope = threadScope(j.ConversationType, t.senderID, t.settings)
	var oldestKept time.Time
	var dropped int
	t.turns, oldestKept, dropped = a.loadHistory(ctx, j.ConversationID, j.MessageID, t.eventAt, t.scope, t.settings, contextHistoryLimit(j.ContextLimit))
	if t.settings.SummaryEnabled && dropped > 0 {
		_ = a.db.QueryRow(ctx, "SELECT summary FROM conversation_summaries WHERE conversation_id=$1 AND scope_key=$2", j.ConversationID, t.scope).Scan(&t.summary)
		if !oldestKept.IsZero() && t.profileID != "" {
			a.enqueueJob(ctx, "summarize", map[string]any{"conversationId": j.ConversationID, "scope": t.scope, "until": oldestKept, "botId": j.BotID, "profileId": t.profileID}, "summarize:"+j.ConversationID+":"+t.scope)
		}
	}
	finishContext(formatContextStageDetail(len(t.turns), strings.TrimSpace(t.summary) != ""), nil)

	if (t.settings.MemoryEnabled && t.senderID != "") || j.ConversationType == "group" {
		finishMemory := a.startStage(ctx, j.MessageID, "记忆召回")
		if t.settings.MemoryEnabled && t.senderID != "" {
			t.bundle = a.loadSubjectContextFast(ctx, t.settings, j.BotID, j.ConversationID, j.ConversationType, t.senderID, t.senderName)
		} else if j.ConversationType == "group" {
			t.bundle.GroupMemories, t.bundle.GroupVibe = a.loadGroupMemories(ctx, j.ConversationID, 5)
		}
		finishMemory(formatMemoryStageDetail(t.bundle), nil)
	}
	t.botMood = a.loadBotMood(ctx, botMoodScope(j.ConversationID, j.BotID))
	t.contextLatency = time.Since(contextStarted).Milliseconds()

	t.skipKB = len(t.imageParts) == 0 && socialOnly(j.Content)
	t.perception.SocialOnly = t.skipKB
	t.perception.normalize(t.skipKB)
	if len(t.segments) > 1 {
		t.priorPerceptions = a.loadMergedPriorPerceptions(ctx, j.MessageID)
		t.priorPeak, t.hasPriorPeak = selectPeakPriorPerception(t.priorPerceptions)
		t.mergedSegmentTexts = make([]string, 0, len(t.segments))
		for _, part := range t.segments {
			if s := strings.TrimSpace(part.Content); s != "" {
				t.mergedSegmentTexts = append(t.mergedSegmentTexts, agent.TruncateRunes(s, 600))
			}
		}
	}
	t.unifiedPersona = agent.BuildCorePersona(t.settings)
}

// Stage 4: 群聊智能/始终模式下的回复决策、受众权重门控与二次情绪感知。
func (a *App) stageGroupReplyDecision(ctx context.Context, t *inboxTurn) (bool, error) {
	j := t.job
	if j.ConversationType != "group" || (j.TriggerMode != "smart" && j.TriggerMode != "always") {
		return false, nil
	}
	t.ranGroupDecision = true
	finish := a.startStage(ctx, j.MessageID, "判断是否回复")
	recent, err := a.decisionHistory(ctx, j, t.senderID)
	if err != nil {
		finish("", err)
		return true, a.retryInbox(ctx, j, err)
	}
	var lastChimeAt *time.Time
	_ = a.db.QueryRow(ctx, "SELECT last_chime_in_at FROM conversations WHERE id=$1", j.ConversationID).Scan(&lastChimeAt)
	lastSenderIsBot := len(recent) > 0 && recent[len(recent)-1].Role == "机器人"
	chimeBlocked, _ := isChimeInBlocked(t.settings, lastChimeAt, lastSenderIsBot, time.Now())
	personaName := firstNonEmpty(strings.TrimSpace(t.settings.PersonaName), t.botName, agent.DefaultSettings().PersonaName)
	roster := a.groupAddresseeRoster(ctx, j.ConversationID, recent, segmentsNeedRosterLookup(t.segContexts, j.Content))
	addressee := analyzeAddressee(addresseeInput{
		Segments:    t.segContexts,
		EventType:   j.EventType,
		MentionsBot: j.MentionsBot,
		SenderID:    t.senderID,
		SenderName:  t.senderName,
		SelfNames:   []string{t.settings.PersonaName, t.botName, personaName},
		MemberNames: roster.MemberNames,
		StaffIDs:    roster.StaffIDs,
		StaffNames:  roster.StaffNames,
	})
	mentioned := addressee.MentionsBot
	weight := evaluateAddresseeWeight(addressee)

	calledByName := false
	if !addressee.MentionsOther && !addressee.MentionsOtherBot && addressee.QuoteTargetRole != "member" {
		if j.Content == strings.TrimSpace(t.originalQuestion) && directNameCall(t.originalQuestion, recent, t.settings.PersonaName, t.botName) {
			calledByName = true
		} else if len(t.segments) > 1 {
			for _, part := range t.segments {
				if directNameCall(part.Content, recent, t.settings.PersonaName, t.botName) {
					calledByName = true
					break
				}
			}
		}
	}

	decisionPayload := buildGroupDecisionPayload(t, personaName, recent, addressee, weight, mentioned, calledByName, chimeBlocked)
	input, _ := json.Marshal(decisionPayload)
	err = a.auxJSON(ctx, t.settings, t.profileID, "", j.MessageID, "reply_decision", replyDecisionPrompt, string(input), &t.perception, t.imageParts...)
	if err == nil && t.perception.Reply == nil {
		err = fmt.Errorf("回复判断缺少 reply 字段")
	}
	decisionHasEmotion := false
	if err == nil {
		t.perception.normalize(t.skipKB)
		decisionHasEmotion = hasEmotionSignal(t.perception)
		if decisionHasEmotion && len(t.priorPerceptions) > 0 {
			t.perception = mergePriorPerceptions(t.perception, true, t.priorPerceptions)
		}
		if calledByName {
			*t.perception.Reply = true
			t.perception.IsChimeIn = false
		}
		if mentioned {
			t.perception.IsChimeIn = false
		}
		if t.perception.Reply != nil && *t.perception.Reply && t.perception.IsChimeIn && chimeBlocked {
			*t.perception.Reply = false
		}
		applyAddresseeDecisionGate(&t.perception, addressee, weight)
	} else {
		t.perception.normalize(t.skipKB)
	}
	stagePerception := t.perception
	if !decisionHasEmotion && len(t.priorPerceptions) > 0 {
		stagePerception = mergePriorPerceptions(t.perception, false, t.priorPerceptions)
	}
	stageDetail := formatPerceptionFinish(stagePerception, personaName, len([]rune(t.unifiedPersona)), len(recent))
	if len(t.segments) > 1 {
		stageDetail += fmt.Sprintf("，合并 %d 段", len(t.segments))
	}
	finish(stageDetail, err)
	t.requireWebSearch = t.perception.NeedsWebSearch
	if openai.IsHTTPStatus(err, 403) {
		return true, a.excludeModeratedMessage(ctx, j, err)
	}
	if err != nil {
		return true, a.retryInbox(ctx, j, err)
	}
	t.skipKB = t.skipKB || (t.perception.SocialOnly && len(t.imageParts) == 0) || !agent.IsBusinessReplyMode(t.perception.ReplyMode, false)
	if !*t.perception.Reply {
		_, err = a.db.Exec(ctx, `WITH recovered AS (`+clearModerationStreakSQL+`)
              UPDATE inbox_tasks SET status='skipped',last_error=NULL,updated_at=now() WHERE id=$2 AND status='processing'`, j.ConversationID, j.TaskID)
		return true, err
	}
	if a.isInboxMerged(ctx, j.TaskID) {
		a.saveMergedPerception(ctx, j.MessageID, stagePerception)
		return true, nil
	}

	enrichedEmotion := false
	if !decisionHasEmotion && t.settings.Companion.RealTimeEmotion && t.settings.DecisionProfileID != "" {
		if cl, _, e := a.auxJSONModel(ctx, t.settings, t.profileID, "reply_decision", len(t.imageParts) > 0); e == nil && cl.Provider == "typesafe" {
			finishEmotion := a.startStage(ctx, j.MessageID, "情绪与意图感知")
			rich, ok := a.perceiveTurnEmotion(ctx, t.settings, t.profileID, j.MessageID, j.ConversationType, t.senderID, t.senderName, j.Content, t.turns, t.mergedSegmentTexts, t.imageParts...)
			if len(t.segments) > 1 && len(t.priorPerceptions) == 0 {
				t.priorPerceptions = a.loadMergedPriorPerceptions(ctx, j.MessageID)
			}
			rich = mergePriorPerceptions(rich, ok, t.priorPerceptions)
			rich.Reply = t.perception.Reply
			rich.Addressee = t.perception.Addressee
			rich.ReplyConfidence = t.perception.ReplyConfidence
			rich.WeightDelta = t.perception.WeightDelta
			rich.WeightedScore = t.perception.WeightedScore
			rich.WeightBlockedReason = t.perception.WeightBlockedReason
			rich.NeedsWebSearch = t.perception.NeedsWebSearch
			rich.IsChimeIn = t.perception.IsChimeIn
			if t.perception.SocialOnly && (!ok || rich.ReplyMode != "help") {
				rich.SocialOnly = true
			}
			t.perception = rich
			enrichedEmotion = true
			t.skipKB = t.skipKB || (t.perception.SocialOnly && len(t.imageParts) == 0) || !agent.IsBusinessReplyMode(t.perception.ReplyMode, false)
			finishEmotion(formatEmotionStageDetail(t.perception, t.skipKB), nil)
		}
	}
	if !decisionHasEmotion && !enrichedEmotion && len(t.priorPerceptions) > 0 {
		t.perception = mergePriorPerceptions(t.perception, false, t.priorPerceptions)
	}
	if a.isInboxMerged(ctx, j.TaskID) {
		a.saveMergedPerception(ctx, j.MessageID, t.perception)
		return true, nil
	}
	return false, nil
}

func buildGroupDecisionPayload(
	t *inboxTurn,
	personaName string,
	recent []decisionTurn,
	addressee addresseeSignals,
	weight addresseeWeightResult,
	mentioned, calledByName, chimeBlocked bool,
) map[string]any {
	j := t.job
	payload := map[string]any{
		"客服称呼":            personaName,
		"QQ机器人名称":         t.botName,
		"人设性格":            t.unifiedPersona,
		"命中直接点名短句":        calledByName,
		"允许主动搭茬":          !chimeBlocked && !mentioned && !calledByName && !weight.SuppressChimeIn,
		"搭茬活跃度":           t.settings.Companion.GroupChimeIn,
		"客服职责":            t.instructions,
		"群说明":             j.SystemPrompt,
		"近期群聊":            recent,
		"当前消息":            agent.TruncateRunes(j.Content, 3000),
		"当前消息时间":          t.eventAt,
		"当前发言人":           agent.TruncateRunes(speakerDisplayName(t.senderName, t.senderID), 48),
		"当前发言人是人工客服":      t.isStaff,
		"被直接提及":           mentioned,
		"提及了其他成员":         addressee.MentionsOther,
		"含图片附件":           len(t.imageParts) > 0,
		"图片来自同一用户上一条未答的消息": t.priorImage,
	}
	if len(t.segments) > 1 {
		payload["合并分段数"] = len(t.segments)
		if len(t.mergedSegmentTexts) > 0 {
			payload["合并分段消息"] = t.mergedSegmentTexts
		}
	}
	if t.hasPriorPeak {
		if hint := formatPriorEmotionHint(t.priorPeak); hint != "" {
			payload["前序分段已识别情绪"] = hint
		}
	}
	if addressee.MentionsStaff {
		payload["提及了人工客服或群主"] = true
		if len(addressee.MentionedStaff) > 0 {
			payload["被提及的人工客服或群主"] = addressee.MentionedStaff
		}
	}
	if len(addressee.MentionedOthers) > 0 {
		payload["被提及的其他成员"] = addressee.MentionedOthers
	}
	if addressee.LeadingMentionOther {
		payload["句首点名其他成员"] = true
	}
	if addressee.MentionsOtherBot {
		payload["提及了其他机器人"] = true
	}
	if addressee.MentionsAll {
		payload["提及了全体成员"] = true
	}
	if roleLabel := quoteRoleLabel(addressee.QuoteTargetRole); roleLabel != "" {
		payload["引用对象身份"] = roleLabel
		if addressee.QuoteTargetName != "" {
			payload["引用对象昵称"] = addressee.QuoteTargetName
		}
	}
	if weight.Summary != "" {
		payload["回复指向权重提示"] = weight.Summary
	}
	if weight.WeightDelta < 0 {
		payload["回复所需置信度门槛"] = weight.RequiredConfidence
	}
	if strings.TrimSpace(t.summary) != "" {
		payload["更早对话摘要"] = t.summary
	}
	if strings.TrimSpace(t.bundle.GroupVibe) != "" {
		payload["本群氛围"] = t.bundle.GroupVibe
	}
	if t.bundle.Subject.RelationshipStage != "" {
		payload["发言人关系阶段"] = t.bundle.Subject.RelationshipStage
	}
	if t.bundle.Subject.MoodState.CurrentMood != "" {
		payload["发言人近期情绪"] = t.bundle.Subject.MoodState.CurrentMood
	}
	if memBrief := decisionMemorySummary(t.bundle.Memories); len(memBrief) > 0 {
		payload["发言人精简背景"] = memBrief
	}
	return payload
}

// Stage 5: 加载主对话模型、创建 agent_runs 与本轮 turnRuntime。
func (a *App) stageInitAgentRun(ctx context.Context, t *inboxTurn) (context.Context, bool, error) {
	j := t.job
	if t.profileID == "" {
		return ctx, true, a.retryInbox(ctx, j, fmt.Errorf("no chat model configured"))
	}
	if a.isInboxMerged(ctx, j.TaskID) {
		a.saveMergedPerception(ctx, j.MessageID, t.perception)
		return ctx, true, nil
	}
	client, _, err := a.loadModel(ctx, t.profileID)
	if err != nil {
		return ctx, true, a.retryInbox(ctx, j, err)
	}
	t.client = client

	initialPerceptionJSON, _ := json.Marshal(t.perception)
	if err = a.db.QueryRow(ctx, "INSERT INTO agent_runs(message_id,perception) VALUES($1,$2::jsonb) RETURNING id::text", j.MessageID, string(initialPerceptionJSON)).Scan(&t.runID); err != nil {
		return ctx, true, a.retryInbox(ctx, j, err)
	}
	ctx = context.WithValue(ctx, usageScopeKey{}, usageScope{run: t.runID, message: j.MessageID, conversation: j.ConversationID})
	t.rt = &turnRuntime{
		recentStatus: t.recentStatus, chatProfileID: t.profileID, question: t.originalQuestion,
		settings: t.settings, botID: j.BotID, conversationID: j.ConversationID, conversationType: j.ConversationType,
		senderID: t.senderID, senderName: t.senderName, messageID: j.MessageID, runID: t.runID,
		subjectID: t.bundle.SubjectID, isChimeIn: t.perception.IsChimeIn,
	}
	t.rt.knowledgeBases = a.conversationKnowledgeBases(ctx, j.ConversationID)
	if t.settings.KnowledgeBaseIDs != nil {
		t.rt.knowledgeBases = t.settings.KnowledgeBaseIDs
	}
	return ctx, false, nil
}


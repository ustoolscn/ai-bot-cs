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
)

// Stage 6: 私聊/仅@情绪感知、业务模式快照、语义记忆精排与导演指令生成。
func (a *App) stagePrivateEmotionAndMemoryRefine(ctx context.Context, t *inboxTurn) (bool, error) {
	j := t.job
	if !t.ranGroupDecision && t.settings.Companion.Enabled && t.settings.Companion.RealTimeEmotion && (strings.TrimSpace(j.Content) != "" || len(t.imageParts) > 0) {
		finishEmotion := a.startStage(ctx, j.MessageID, "情绪与意图感知")
		rich, ok := a.perceiveTurnEmotion(ctx, t.settings, t.profileID, j.MessageID, j.ConversationType, t.senderID, t.senderName, j.Content, t.turns, t.mergedSegmentTexts, t.imageParts...)
		if len(t.segments) > 1 && len(t.priorPerceptions) == 0 {
			t.priorPerceptions = a.loadMergedPriorPerceptions(ctx, j.MessageID)
		}
		t.perception = mergePriorPerceptions(rich, ok, t.priorPerceptions)
		t.skipKB = t.skipKB || (t.perception.SocialOnly && len(t.imageParts) == 0) || !agent.IsBusinessReplyMode(t.perception.ReplyMode, false)
		finishEmotion(formatEmotionStageDetail(t.perception, t.skipKB), nil)
		if pJSON, e := json.Marshal(t.perception); e == nil {
			_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET perception=$1::jsonb WHERE id=$2", string(pJSON), t.runID)
		}
		if a.isInboxMerged(ctx, j.TaskID) {
			_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET status='skipped',completed_at=now() WHERE id=$1", t.runID)
			return true, nil
		}
	} else if !t.ranGroupDecision && len(t.priorPerceptions) > 0 {
		t.perception = mergePriorPerceptions(t.perception, false, t.priorPerceptions)
		if pJSON, e := json.Marshal(t.perception); e == nil {
			_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET perception=$1::jsonb WHERE id=$2", string(pJSON), t.runID)
		}
	}

	t.businessMode = agent.IsBusinessReplyMode(t.perception.ReplyMode, t.skipKB)
	if !t.businessMode {
		t.rt.knowledgeBases = nil
	} else {
		t.rt.snapshot, t.rt.snapshotStale, t.rt.snapshotOK = a.liveSnapshot(ctx, t.settings)
	}

	if t.settings.MemoryEnabled && t.senderID != "" && t.businessMode && strings.TrimSpace(j.Content) != "" {
		refined := a.loadSubjectContextOpts(ctx, t.settings, j.BotID, j.ConversationID, j.ConversationType, t.senderID, t.senderName, j.Content, t.perception.MemoryFocus, &t.rt.embeddings, true, false)
		if refined.SubjectID != "" {
			t.bundle = refined
			t.rt.subjectID = t.bundle.SubjectID
		}
	}
	t.memories = dedupeMemoriesForPrompt(t.bundle.Memories, t.turns, t.perception.ReplyMode)
	a.recordMemoryRecall(ctx, t.memories)

	allowSemanticSplit := t.businessMode && !t.perception.IsChimeIn && t.settings.Companion.DynamicTypingDelay && t.settings.SplitLongReplies && t.settings.MaxReplyParts >= 2 && len(t.segments) == 1
	t.directorNotes = agent.BuildDirectorInstructions(agent.DirectorInput{
		Settings:         t.settings,
		ConversationType: j.ConversationType,
		Now:              time.Now().In(chinaLocation),
		Subject: agent.SubjectContext{
			DisplayName:       firstNonEmpty(t.bundle.Subject.DisplayName, t.senderName),
			Nicknames:         t.bundle.Subject.Nicknames,
			RelationshipStage: t.bundle.Subject.RelationshipStage,
			Familiarity:       t.bundle.Subject.Familiarity,
			Affinity:          t.bundle.Subject.Affinity,
			Trust:             t.bundle.Subject.Trust,
			InteractionTurns:  t.bundle.Subject.InteractionTurns,
			InteractionDays:   t.bundle.Subject.InteractionDays,
			Persona:           t.bundle.Subject.Persona,
			NegativeStreak:    t.bundle.Subject.MoodState.NegativeStreak,
			LastMood:          t.bundle.Subject.MoodState.CurrentMood,
		},
		BotMood: t.botMood,
		Perception: agent.PerceptionContext{
			ReplyMode:        t.perception.ReplyMode,
			IsChimeIn:        t.perception.IsChimeIn,
			UserMood:         t.perception.UserMood,
			MoodIntensity:    t.perception.MoodIntensity,
			Valence:          t.perception.Valence,
			Sarcasm:          t.perception.Sarcasm,
			NeedEmpathyFirst: t.perception.NeedEmpathyFirst,
			TopicHint:        t.perception.TopicHint,
		},
		AllowSemanticSplit: allowSemanticSplit,
	})
	if j.ConversationType == "private" && t.settings.Companion.TypingIndicator && t.settings.Companion.Enabled {
		go a.sendPrivateTyping(ctx, j.BotID, j.PlatformConversationID, j.PlatformMessageID, 8)
	}
	return false, nil
}

// Stage 7: 问题改写、知识库检索、24h 历史图片装配与 Agent 工具调用循环。
func (a *App) stageRetrieveAndRunAgent(ctx context.Context, t *inboxTurn) (bool, error) {
	j := t.job
	t.query = strings.TrimSpace(j.Content)
	if t.settings.RewriteQuery && len(t.rt.knowledgeBases) > 0 && len(t.turns) > 0 && needsRetrievalContext(t.originalQuestion) {
		finish := a.startStage(ctx, j.MessageID, "问题改写")
		rewritten, step := a.rewriteQuery(ctx, t.settings, t.profileID, t.runID, j.ConversationType, t.senderID, t.senderName, t.turns, t.query)
		if step.moderated != nil {
			finish("", step.moderated)
			return true, a.excludeModeratedMessage(ctx, j, step.moderated)
		}
		var cause error
		if step.Error != "" {
			cause = errors.New(step.Error)
		}
		finish("", cause)
		if rewritten != "" {
			t.query = rewritten
			t.steps = append(t.steps, step)
		} else if step.Error != "" {
			t.steps = append(t.steps, step)
		}
	}

	retrievalStarted := time.Now()
	if t.query != "" && len(t.rt.knowledgeBases) > 0 {
		finish := a.startStage(ctx, j.MessageID, "知识库检索")
		kbContext, hits, err := a.retrieve(ctx, t.rt.knowledgeBases, t.query, &t.rt.embeddings)
		t.kbContext = kbContext
		parentCount := 0
		for _, h := range hits {
			if pc, _ := h["parent_content"].(string); pc != "" {
				parentCount++
			}
		}
		kbDetail := fmt.Sprintf("查询 %d 个知识库，召回 %d 个片段", len(t.rt.knowledgeBases), len(hits))
		if parentCount > 0 {
			kbDetail = fmt.Sprintf("查询 %d 个知识库，召回 %d 个片段（父块回溯 %d）", len(t.rt.knowledgeBases), len(hits), parentCount)
		}
		finish(kbDetail, err)
		if err != nil {
			a.log.Warn("knowledge retrieval failed", "message", j.MessageID, "error", err)
		}
		if len(hits) > 0 {
			checkpoint, _ := json.Marshal(hits)
			if _, err = a.db.Exec(ctx, "UPDATE agent_runs SET retrieved_chunks=$1 WHERE id=$2", checkpoint, t.runID); err != nil {
				return true, a.retryInbox(ctx, j, err)
			}
		}
		t.rt.hits = append(t.rt.hits, hits...)
	}
	if len(t.segments) > 1 && len(t.rt.knowledgeBases) > 0 {
		var prior string
		err := a.db.QueryRow(ctx, `SELECT coalesce(string_agg(content,E'\n'),'') FROM (
		SELECT DISTINCT c.id,left(c.content,2000) content FROM messages anchor
		JOIN messages m ON m.reply_batch=anchor.reply_batch JOIN inbox_tasks t ON t.message_id=m.id AND t.status='merged'
		JOIN agent_runs r ON r.message_id=m.id CROSS JOIN LATERAL jsonb_array_elements(
		CASE WHEN jsonb_typeof(r.retrieved_chunks)='array' THEN r.retrieved_chunks ELSE '[]'::jsonb END) hit
		JOIN knowledge_chunks c ON c.id::text=hit->>'id' LEFT JOIN knowledge_entries e ON e.id=c.entry_id
		WHERE anchor.id=$1 AND `+visibleContextSQL+` AND c.knowledge_base_id::text=ANY($2)
		AND (c.entry_id IS NULL OR e.status='published') LIMIT 5) saved`, j.MessageID, t.rt.knowledgeBases).Scan(&prior)
		if err != nil {
			return true, a.retryInbox(ctx, j, err)
		}
		if prior != "" {
			t.kbContext += "\n前序提问已检索的参考资料：\n" + prior
		}
	}
	t.retrievalLatency = time.Since(retrievalStarted).Milliseconds()

	userContent := strings.TrimSpace(j.Content)
	if len(t.segments) > 1 {
		var draft string
		err := a.db.QueryRow(ctx, `SELECT coalesce(left(string_agg(o.content,E'\n' ORDER BY o.created_at,o.id),2400),'')
		FROM messages anchor JOIN messages m ON m.reply_batch=anchor.reply_batch
		JOIN messages o ON o.conversation_id=m.conversation_id AND o.reply_to_message_id=m.platform_message_id
		WHERE anchor.id=$1 AND o.event_type='AI_RESPONSE' AND o.context_exclusion_reason='reply_merged' AND `+visibleContextSQL, j.MessageID).Scan(&draft)
		if err != nil {
			return true, a.retryInbox(ctx, j, err)
		}
		if draft != "" {
			userContent += "\n（以下是此前未发送的草稿，仅供参考，请结合全部提问重新作答。）\n" + draft
		}
	}
	if t.priorImage {
		userContent += "\n（附图来自这位用户上一条尚未得到答复的消息。）"
	}
	if userContent == "" && len(t.imageParts) > 0 {
		userContent = "请分析用户发送的图片并回答。"
	}
	if a.isInboxMerged(ctx, j.TaskID) {
		_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET status='skipped',completed_at=now() WHERE id=$1", t.runID)
		return true, nil
	}

	imgCtx := a.loadConversationImageContext(ctx, j.ConversationID, j.MessageID, t.eventAt, t.turns, t.imageIDs)
	if imgCtx.HistoryCount > 0 {
		finishHistImg := a.startStage(ctx, j.MessageID, "历史图片读取")
		finishHistImg(fmt.Sprintf("24小时内历史 %d 张，共 %d 张", imgCtx.HistoryCount, imgCtx.TotalCount), nil)
	}
	t.rt.imageCatalog = imgCtx.Catalog
	t.rt.imageOrder = imgCtx.Order

	in := agentInput{
		rt: t.rt, client: t.client, profileID: t.profileID, replyMode: t.perception.ReplyMode,
		isChimeIn: t.perception.IsChimeIn, socialOnly: t.skipKB,
		businessPrompt: strings.TrimSpace(t.instructions + "\n" + j.SystemPrompt),
		directorNotes:  t.directorNotes, senderIsStaff: t.isStaff,
		summary: t.summary, memories: t.memories, groupMemories: t.bundle.GroupMemories,
		groupVibe: t.bundle.GroupVibe, knowledge: t.kbContext, history: t.turns,
		requireWebSearch: t.requireWebSearch, userContent: userContent,
		imageParts: t.imageParts, imageContext: imgCtx, priorImage: t.priorImage, deadline: j.Deadline,
	}
	t.out = a.runAgent(ctx, in)
	t.steps = append(t.steps, t.out.steps...)
	contextJSON, _ := json.Marshal(t.out.messages)
	stepsJSON, _ := json.Marshal(t.steps)
	t.perceptionJSON, _ = json.Marshal(t.perception)
	recalledJSON, _ := json.Marshal(t.memories)
	_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET context_latency_ms=$1,retrieval_latency_ms=$2,context_messages=$3::jsonb,rewritten_query=$4,steps=$5::jsonb,perception=$6::jsonb,recalled_memories=$7::jsonb,director_notes=$8 WHERE id=$9",
		t.contextLatency, t.retrievalLatency, string(contextJSON), rewrittenOrEmpty(t.query, j.Content),
		string(stepsJSON), string(t.perceptionJSON), string(recalledJSON), t.directorNotes, t.runID)
	if t.out.err != nil {
		_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET status='failed',error=$1,completed_at=now() WHERE id=$2", t.out.err.Error(), t.runID)
		if openai.IsHTTPStatus(t.out.err, 403) {
			return true, a.excludeModeratedMessage(ctx, j, t.out.err)
		}
		return true, a.retryInbox(ctx, j, t.out.err)
	}
	return false, nil
}

// Stage 8: 整理演示素材/图片、拆条分段、事务校验锁与发件箱有序投递。
func (a *App) stageShapeAndDispatch(ctx context.Context, t *inboxTurn) error {
	j := t.job
	finishShape := a.startStage(ctx, j.MessageID, "回复整理与分段")
	cleaned, imageID := selectedKnowledgeImage(t.out.content, t.rt.hits)
	caption, attached := extractOutboundImage(cleaned)
	var faqMaterials bool
	if imageID != "" && !t.rt.handoff && t.rt.screenshot == nil && t.rt.statusImage == nil {
		var entry string
		for _, hit := range t.rt.hits {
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
	if !faqMaterials && t.rt.screenshot == nil && t.rt.statusImage == nil && len(attached) > 0 {
		hadAttached := len(attached) > 0
		attached = a.prepareOutboundImages(ctx, attached)
		if hadAttached && len(attached) == 0 && strings.TrimSpace(caption) == "" {
			caption = "图片暂时无法加载，请稍后再试。"
		}
	}
	if len(t.segments) > 1 || !t.businessMode || t.perception.IsChimeIn {
		t.settings.SplitLongReplies = false
	}
	replyParts := a.shapeReply(t.settings, j.ConversationType, caption)
	finishShape(fmt.Sprintf("生成 %d 段回复", len(replyParts)), nil)

	hitsJSON, _ := json.Marshal(t.rt.hits)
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
		if _, err = tx.Exec(ctx, "UPDATE agent_runs SET status='skipped',completed_at=now() WHERE id=$1", t.runID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	var visible, alreadyReplied bool
	if err = tx.QueryRow(ctx, `SELECT `+visibleContextSQL+`, `+alreadyAnsweredSQL+` FROM messages m WHERE m.id=$1`, j.MessageID).Scan(&visible, &alreadyReplied); err != nil {
		return a.retryInbox(ctx, j, err)
	}
	containsStatus := !t.rt.handoff && (t.rt.statusMetricsUsed || (t.rt.statusImage != nil && t.rt.screenshot == nil))
	var duplicateStatus bool
	if containsStatus && j.ConversationType == "group" {
		if err = tx.QueryRow(ctx, recentStatusSQL, j.ConversationID).Scan(&duplicateStatus); err != nil {
			return a.retryInbox(ctx, j, err)
		}
	}
	if !visible || alreadyReplied || duplicateStatus {
		_, err = tx.Exec(ctx, `WITH closed AS (UPDATE agent_runs SET status='skipped',completed_at=now() WHERE id=$2)
            UPDATE inbox_tasks SET status='skipped',updated_at=now() WHERE id=$1`, j.TaskID, t.runID)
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
			_, err = tx.Exec(ctx, "UPDATE agent_runs SET status='completed',completed_at=now() WHERE id=$1", t.runID)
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
	if j.ConversationType == "private" && len(t.segments) > 1 {
		t.rt.quoteTarget = j.MessageID
	}
	var remainingDeadline time.Duration
	if j.Deadline != nil {
		remainingDeadline = time.Until(*j.Deadline)
	}
	replyDelays := agent.ReplyDelays(replyParts, t.settings.Companion.Enabled && t.settings.Companion.DynamicTypingDelay, remainingDeadline)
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
		if i == 0 && t.rt.screenshot != nil {
			mediaParts = []domain.ContentPart{*t.rt.screenshot}
		} else if i == 0 && t.rt.statusImage != nil {
			mediaParts = []domain.ContentPart{*t.rt.statusImage}
		}
		partsJSON, _ := json.Marshal(mediaParts)
		partAt := batchAt.Add(time.Duration(i) * time.Millisecond)
		var outID string
		err = tx.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,event_type,content,parts,reply_to_message_id,status,event_at,created_at,reply_deadline,contains_site_status,handoff_id) VALUES('qq',$1,$2,'outbound','AI_RESPONSE',$3,$4::jsonb,$5,'pending',$6,$6,$7,$9,(SELECT id FROM handoffs WHERE message_id=$8 ORDER BY created_at DESC LIMIT 1)) RETURNING id::text`, j.BotID, j.ConversationID, part, string(partsJSON), j.PlatformMessageID, partAt, j.Deadline, j.MessageID, containsStatus && (t.rt.statusMetricsUsed || i == 0)).Scan(&outID)
		if err == nil && faqMaterials {
			_, err = tx.Exec(ctx, "UPDATE messages SET material_batch=$1,material_index=$2 WHERE id=$3", t.runID, i, outID)
		}
		if err == nil && i == 0 && t.rt.quoteTarget != "" {
			_, err = tx.Exec(ctx, "UPDATE messages SET qq_quote_target=$2 WHERE id=$1", outID, t.rt.quoteTarget)
		}
		if err == nil {
			delay := time.Duration(0)
			if i < len(replyDelays) {
				delay = replyDelays[i]
			}
			_, err = tx.Exec(ctx, "INSERT INTO outbox_tasks(message_id,msg_seq,next_attempt_at,created_at) VALUES($1,$2,$3,$4)", outID, firstSeq+i, batchAt.Add(delay), partAt)
		}
	}
	if err == nil && t.rt.isChimeIn {
		_, err = tx.Exec(ctx, "UPDATE conversations SET last_chime_in_at=now() WHERE id=$1", j.ConversationID)
	}
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE agent_runs SET status='completed',retrieved_chunks=$1::jsonb,completed_at=now() WHERE id=$2", string(hitsJSON), t.runID)
	}
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE inbox_tasks SET status='completed',updated_at=now() WHERE id=$1", j.TaskID)
	}
	if err != nil {
		_ = tx.Rollback(ctx)
		return a.retryInbox(ctx, j, err)
	}
	if t.settings.EvaluationEnabled || t.settings.MemoryEnabled {
		_, err = tx.Exec(ctx, `INSERT INTO agent_jobs(kind,payload,dedupe_key) VALUES('evaluate',jsonb_build_object('runId',$1::text,'messageId',$2::text,'profileId',$3::text,'subjectId',$4::text,'perception',$5::jsonb,'isChimeIn',$6::bool),'evaluate:'||$1::text)`,
			t.runID, j.MessageID, t.profileID, t.rt.subjectID, string(t.perceptionJSON), t.rt.isChimeIn)
		if err != nil {
			_ = tx.Rollback(ctx)
			return a.retryInbox(ctx, j, err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	a.recordEntryHits(ctx, t.rt.hits)
	return nil
}

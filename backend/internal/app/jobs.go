package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
)

func itoa(n int) string { return strconv.Itoa(n) }

// enqueueJob adds a background job; a pending job with the same dedupe key is reused.
func (a *App) enqueueJob(ctx context.Context, kind string, payload map[string]any, dedupe string) {
	b, _ := json.Marshal(payload)
	var key any
	if dedupe != "" {
		key = dedupe
	}
	if _, err := a.db.Exec(ctx, `INSERT INTO agent_jobs(kind,payload,dedupe_key) VALUES($1,$2::jsonb,$3) ON CONFLICT (dedupe_key) WHERE dedupe_key IS NOT NULL AND status IN ('pending','processing') DO UPDATE SET payload=EXCLUDED.payload,updated_at=now()`, kind, string(b), key); err != nil {
		a.log.Warn("enqueue job failed", "kind", kind, "error", err)
	}
}

type agentJob struct {
	ID, Kind string
	Payload  map[string]any
	Attempts int
}

func (a *App) claimAgentJob(ctx context.Context, kinds []string, exclude bool) (agentJob, error) {
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return agentJob{}, err
	}
	defer tx.Rollback(ctx)
	cond := "kind = ANY($1)"
	if exclude {
		cond = "NOT (kind = ANY($1))"
	}
	// A delayed review keeps its place so later inbound messages cannot bypass it.
	if !exclude && len(kinds) == 1 && kinds[0] == "group_review" {
		cond += ` AND NOT EXISTS (SELECT FROM messages m JOIN messages x ON x.conversation_id=m.conversation_id
    JOIN agent_jobs prior ON prior.dedupe_key='review:'||x.id::text
    WHERE m.id::text=agent_jobs.payload->>'messageId' AND
    (prior.status='processing' OR (prior.status='pending' AND (x.created_at,x.id)<(m.created_at,m.id))))`
	}
	var j agentJob
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT id::text,kind,payload,attempts FROM agent_jobs WHERE status='pending' AND next_attempt_at<=now() AND `+cond+` ORDER BY created_at FOR UPDATE SKIP LOCKED LIMIT 1`, kinds).Scan(&j.ID, &j.Kind, &raw, &j.Attempts)
	if err != nil {
		return j, err
	}
	_ = json.Unmarshal(raw, &j.Payload)
	if _, err = tx.Exec(ctx, "UPDATE agent_jobs SET status='processing',attempts=attempts+1,locked_at=now(),updated_at=now() WHERE id=$1", j.ID); err != nil {
		return j, err
	}
	return j, tx.Commit(ctx)
}

func (a *App) processAgentJob(ctx context.Context) error {
	j, err := a.claimAgentJob(ctx, []string{"eval_run", "group_review", "group_join_review"}, true)
	if err != nil {
		return err
	}
	return a.runJob(ctx, j)
}

func (a *App) processEvalJob(ctx context.Context) error {
	j, err := a.claimAgentJob(ctx, []string{"eval_run"}, false)
	if err != nil {
		return err
	}
	return a.runJob(ctx, j)
}

func (a *App) runJob(ctx context.Context, j agentJob) error {
	var err error
	str := func(k string) string { v, _ := j.Payload[k].(string); return v }
	switch j.Kind {
	case "cache_message_images":
		err = a.cacheMessageImages(ctx, str("messageId"))
	case "group_welcome":
		err = a.generateWelcome(ctx, str("conversationId"), str("member"), str("joined"))
	case "qq_group_identity":
		err = a.refreshMissingGroupInfo(ctx, str("conversationId"))
	case "qq_interaction_ack":
		err = a.ackInteraction(ctx, str("bot"), str("interaction"))
	case "group_review":
		err = a.reviewGroupMessage(ctx, str("messageId"))
	case "group_join_review":
		err = a.reviewJoinRequest(ctx, j.Payload)
	case "scheduled_post":
		err = a.generateScheduledPost(ctx, j.ID)
	case "blacklist_kick":
		err = a.jobBlacklistKick(ctx, str("actionId"))
	case "evaluate":
		err = a.jobEvaluate(ctx, j.Payload)
	case "user_reflection":
		err = a.jobReflectUser(ctx, str("subjectId"), str("profileId"))
	case "group_digest":
		err = a.jobGroupDigest(ctx, str("conversationId"))
	case "proactive_send":
		err = a.jobProactiveSend(ctx, str("triggerId"))
	case "summarize":
		err = a.jobSummarize(ctx, str("conversationId"), str("scope"), str("until"), str("profileId"))
	case "staff_history":
		err = a.jobStaffHistory(ctx, str("conversationId"))
	case "staff_history_answer":
		err = a.mineStaffAnswer(ctx, str("messageId"), true)
	case "staff_answer":
		err = a.jobStaffAnswer(ctx, str("messageId"))
	case "index_entry":
		err = a.jobIndexEntry(ctx, str("entryId"))
	case "eval_run":
		err = a.jobEvalRun(ctx, str("runId"))
	default:
		err = fmt.Errorf("unknown job kind %s", j.Kind)
	}
	var wait staffWait
	if errors.As(err, &wait) {
		_, e := a.db.Exec(ctx, "UPDATE agent_jobs SET status='pending',attempts=greatest(attempts-1,0),next_attempt_at=$1 WHERE id=$2", wait.until, j.ID)
		return e
	}
	if openai.IsHTTPStatus(err, 403) && str("messageId") != "" {
		err = a.quarantineBackground(ctx, str("messageId"))
	}
	if err == nil {
		_, e := a.db.Exec(ctx, "UPDATE agent_jobs SET status='completed',last_error=NULL,updated_at=now() WHERE id=$1", j.ID)
		return e
	}
	status := "pending"
	if j.Attempts+1 >= 3 {
		status = "failed"
	}
	a.log.Warn("agent job failed", "kind", j.Kind, "attempt", j.Attempts+1, "error", err)
	_, e := a.db.Exec(ctx, "UPDATE agent_jobs SET status=$1,last_error=$2,next_attempt_at=now()+interval '30 seconds',updated_at=now() WHERE id=$3", status, err.Error(), j.ID)
	return e
}

// auxJSON runs the auxiliary model with a system prompt and decodes JSON output.
func (a *App) auxJSON(ctx context.Context, s agent.Settings, fallbackProfile, runID, messageID, kind, system, user string, out any, images ...domain.ChatContentPart) error {
	return a.auxJSONWithQuestions(ctx, s, fallbackProfile, runID, messageID, kind, system, user, replyQuestions, out, images...)
}

func (a *App) auxJSONWithQuestions(ctx context.Context, s agent.Settings, fallbackProfile, runID, messageID, kind, system, user string, questions map[string]string, out any, images ...domain.ChatContentPart) error {
	cl, pid, err := a.auxJSONModel(ctx, s, fallbackProfile, kind, len(images) > 0)
	if err != nil {
		return fmt.Errorf("辅助模型不可用: %w", err)
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	started := time.Now()
	var res domain.ChatResult
	var typeSafeScores map[string]float64
	if cl.Provider == "typesafe" {
		res, typeSafeScores, err = cl.TypeSafeDecisionScores(cctx, json.RawMessage(user), questions)
	} else {
		res, err = cl.ChatWith(cctx, []domain.ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: user, Parts: images}}, domain.ChatOptions{DisableWebSearch: true})
	}
	a.recordModelCall(ctx, runID, messageID, pid, kind, res, time.Since(started).Milliseconds(), err)
	if err != nil {
		return err
	}
	raw := agent.ExtractJSON(res.Content)
	if raw == "" {
		return fmt.Errorf("辅助模型未返回 JSON")
	}
	if err := json.Unmarshal([]byte(raw), out); err != nil {
		return err
	}
	if p, ok := out.(*TurnPerception); ok && len(typeSafeScores) > 0 {
		if score, exists := typeSafeScores["reply"]; exists {
			s := score
			p.ReplyConfidence = &s
		}
	}
	return nil
}

func (a *App) auxText(ctx context.Context, s agent.Settings, fallbackProfile, kind, system, user string) (string, error) {
	cl, pid, err := a.auxModel(ctx, s, fallbackProfile)
	if err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	started := time.Now()
	res, err := cl.ChatWith(cctx, []domain.ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}}, domain.ChatOptions{DisableWebSearch: true})
	a.recordModelCall(ctx, "", "", pid, kind, res, time.Since(started).Milliseconds(), err)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(res.Content), nil
}

type evaluation struct {
	Persona            map[string]any `json:"persona,omitempty"`
	Profile            *string        `json:"profile"`
	Answered           bool           `json:"answered"`
	KnowledgeGap       string         `json:"knowledge_gap"`
	PreviousFeedback   string         `json:"previous_feedback"`
	TooLong            bool           `json:"too_long"`
	MoodDelta          string         `json:"mood_delta,omitempty"`
	ProactiveCandidate *struct {
		Kind       string  `json:"kind"`
		Topic      string  `json:"topic"`
		DelayHours float64 `json:"delayHours"`
	} `json:"proactive_candidate,omitempty"`
	Memories []struct {
		Action     string  `json:"action"`
		ID         string  `json:"id"`
		EventAt    string  `json:"eventAt"`
		Kind       string  `json:"kind"`
		Content    string  `json:"content"`
		Importance int     `json:"importance"`
		EmotionTag string  `json:"emotionTag"`
		Confidence float64 `json:"confidence"`
	} `json:"memories"`
}

// jobEvaluate analyses a finished turn (fast path): quality, knowledge gaps,
// implicit feedback, atomic memory updates, relationship increments, and triggers
// slow-path user_reflection once accumulated turns reach the threshold.
func (a *App) jobEvaluate(ctx context.Context, payload map[string]any) error {
	str := func(k string) string { v, _ := payload[k].(string); return v }
	runID, messageID, profileID, subjectID := str("runId"), str("messageId"), str("profileId"), str("subjectId")
	if excluded, err := a.messageExcluded(ctx, messageID); err != nil {
		return err
	} else if excluded {
		return nil
	}
	var botID, convID, convType, senderID, senderName, question, platformID string
	var eventAt time.Time
	if err := a.db.QueryRow(ctx, `SELECT m.bot_id::text,m.conversation_id::text,c.type,m.sender_id,m.sender_name,display_mentions(m,m.content),COALESCE(m.platform_message_id,''),m.event_at FROM messages m JOIN conversations c ON c.id=m.conversation_id WHERE m.id=$1`, messageID).
		Scan(&botID, &convID, &convType, &senderID, &senderName, &question, &platformID, &eventAt); err != nil {
		return nil // message deleted
	}
	ctx = context.WithValue(ctx, usageScopeKey{}, usageScope{run: runID, message: messageID, conversation: convID})
	s, _, _, err := a.conversationAgent(ctx, convID, a.agentSettings(ctx))
	if err != nil {
		return err
	}
	segments, err := a.replySegments(ctx, messageID)
	if err != nil {
		return err
	}
	if len(segments) > 1 {
		question = segmentText(segments)
	}
	var answer string
	_ = a.db.QueryRow(ctx, `SELECT COALESCE(string_agg(content, E'\n' ORDER BY event_at),'') FROM messages WHERE conversation_id=$1 AND direction='outbound' AND event_type='AI_RESPONSE' AND NOT context_excluded AND reply_to_message_id=$2`, convID, platformID).Scan(&answer)
	if strings.TrimSpace(answer) == "" {
		return nil
	}
	// Previous bot answer to the same user within 30 minutes.
	var prevAnswerID, prevAnswer, prevQuestion string
	_ = a.db.QueryRow(ctx, `SELECT o.id::text,display_mentions(o,o.content),display_mentions(i,i.content) FROM messages i JOIN messages o ON o.conversation_id=i.conversation_id AND o.reply_to_message_id=i.platform_message_id AND o.direction='outbound' AND o.event_type='AI_RESPONSE'
		WHERE NOT i.context_excluded AND NOT o.context_excluded AND i.event_at>coalesce((SELECT moderation_cutoff FROM conversations WHERE id=$1),'-infinity') AND i.conversation_id=$1 AND i.direction='inbound' AND i.sender_id=$2 AND i.event_at<$3 AND i.event_at>$3-interval '30 minutes' AND i.id<>$4
		ORDER BY i.event_at DESC, o.event_at DESC LIMIT 1`, convID, senderID, eventAt, messageID).Scan(&prevAnswerID, &prevAnswer, &prevQuestion)

	if s.MemoryEnabled && senderID != "" && subjectID == "" {
		subjectID, _ = a.resolveSubject(ctx, botID, convID, convType, senderID, senderName, "")
	}

	var b strings.Builder
	if prevAnswer != "" {
		fmt.Fprintf(&b, "（上一轮）用户：%s\n（上一轮）客服：%s\n\n", agent.TruncateRunes(prevQuestion, 300), agent.TruncateRunes(prevAnswer, 500))
	}
	fmt.Fprintf(&b, "（本轮）用户：%s\n（本轮）回复：%s", agent.TruncateRunes(question, 800), agent.TruncateRunes(answer, 1200))
	var previousProfile, existing string
	if s.MemoryEnabled && senderID != "" && subjectID != "" {
		if err = a.db.QueryRow(ctx, `SELECT coalesce((SELECT profile_content FROM memory_subjects WHERE id=$1),''),coalesce((SELECT jsonb_agg(jsonb_build_object('id',id,'kind',kind,'content',content,'resolved',resolved_at IS NOT NULL,'eventAt',coalesce(event_at,created_at))) FROM (SELECT id,kind,content,resolved_at,event_at,created_at FROM user_memories WHERE subject_id=$1 AND status='active' ORDER BY pinned DESC, updated_at DESC LIMIT 30) sub),'[]')::text`, subjectID).Scan(&previousProfile, &existing); err != nil {
			return err
		}
		fmt.Fprintf(&b, "\n本轮时间：%s\n已有用户记忆：%s", eventAt.Format(time.RFC3339), existing)
	}
	var ev evaluation
	if err := a.auxJSON(ctx, s, profileID, runID, "", "evaluate", agent.EvaluationPrompt, b.String(), &ev); err != nil {
		return err
	}
	evForAudit := ev
	evForAudit.Persona = nil
	evForAudit.Profile = nil
	evForAudit.Memories = nil
	evJSON, _ := json.Marshal(evForAudit)
	_, _ = a.db.Exec(ctx, "UPDATE agent_runs SET evaluation=$1::jsonb WHERE id=$2", string(evJSON), runID)

	var perception TurnPerception
	if rawP, err := json.Marshal(payload["perception"]); err == nil && len(rawP) > 2 {
		_ = json.Unmarshal(rawP, &perception)
	}
	perception.normalize(false)

	if s.MemoryEnabled && senderID != "" {
		if err = a.applyExtractedMemory(ctx, ev, previousProfile, existing, convID, senderID, senderName, botID, messageID, eventAt, s); err != nil {
			return err
		}
		if subjectID != "" {
			a.advanceSubjectRelationship(ctx, subjectID, botID, profileID, eventAt, ev, perception, s)
			a.applyTurnEmotionAndMood(ctx, subjectID, botMoodScope(convID, botID), perception, time.Now())
			if s.Companion.Enabled && s.Companion.ProactiveEnabled && ev.ProactiveCandidate != nil && strings.TrimSpace(ev.ProactiveCandidate.Topic) != "" {
				a.scheduleProactiveCandidate(ctx, subjectID, botID, convID, ev.ProactiveCandidate.Kind, ev.ProactiveCandidate.Topic, ev.ProactiveCandidate.DelayHours)
			}
		}
	}
	if !s.EvaluationEnabled {
		return nil
	}
	if prevAnswerID != "" && (ev.PreviousFeedback == "helpful" || ev.PreviousFeedback == "unhelpful") {
		var exists bool
		_ = a.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM message_feedback WHERE message_id=$1 AND source='user_implicit')", prevAnswerID).Scan(&exists)
		if !exists {
			_, _ = a.db.Exec(ctx, "INSERT INTO message_feedback(message_id,source,rating,comment) VALUES($1,'user_implicit',$2,$3)", prevAnswerID, ev.PreviousFeedback, "根据用户后续发言自动判断")
			a.applyEntryFeedback(ctx, prevAnswerID, ev.PreviousFeedback == "helpful")
		}
	}
	if ev.TooLong {
		_, _ = a.db.Exec(ctx, "INSERT INTO message_feedback(message_id,source,rating,comment) SELECT id,'evaluator','too_long','质检判断回答偏长' FROM messages WHERE conversation_id=$1 AND reply_to_message_id=$2 AND event_type='AI_RESPONSE' ORDER BY event_at LIMIT 1", convID, platformID)
	}
	if gap := strings.TrimSpace(ev.KnowledgeGap); gap != "" && !ev.Answered {
		a.recordGap(ctx, s, gap, messageID)
	}
	return nil
}

// applyEntryFeedback updates helpful/unhelpful counters of FAQ entries used
// to produce the given answer message.
func (a *App) applyEntryFeedback(ctx context.Context, answerMessageID string, helpful bool) {
	col := "unhelpful_count"
	if helpful {
		col = "helpful_count"
	}
	_, _ = a.db.Exec(ctx, `UPDATE knowledge_entries SET `+col+`=`+col+`+1 WHERE id IN (
		SELECT (h->>'entry_id')::uuid FROM messages o
		JOIN messages i ON i.conversation_id=o.conversation_id AND i.platform_message_id=o.reply_to_message_id AND i.direction='inbound'
		JOIN LATERAL (SELECT retrieved_chunks FROM agent_runs WHERE message_id=i.id ORDER BY started_at DESC LIMIT 1) r ON true
		CROSS JOIN LATERAL jsonb_array_elements(r.retrieved_chunks) h
		WHERE o.id=$1 AND COALESCE(h->>'entry_id','')<>'' AND (h->>'score')::float>=0.5)`, answerMessageID)
	if !helpful {
		_, _ = a.db.Exec(ctx, `UPDATE knowledge_entries SET status='review' WHERE status='published' AND source<>'announcement' AND unhelpful_count>=3 AND unhelpful_count > helpful_count*2`)
	}
}

// recordGap clusters an unanswered question into knowledge_gaps.
func (a *App) recordGap(ctx context.Context, s agent.Settings, question, messageID string) {
	question = agent.TruncateRunes(strings.TrimSpace(question), 200)
	cl, pid, ok := a.embeddingModel(ctx, s)
	if ok {
		if v, err := a.embed(ctx, cl, pid, "embedding", []string{question}); err == nil && len(v) == 1 {
			lit := vectorLiteral(v[0])
			var id string
			err := a.db.QueryRow(ctx, `SELECT id::text FROM knowledge_gaps WHERE status IN ('open','candidate') AND embedding IS NOT NULL AND embedding_profile_id=$1 AND knowledge_base_id IS NOT DISTINCT FROM (SELECT knowledge_base_id FROM messages WHERE id=$5) AND vector_dims(embedding)=$4 AND 1-(embedding <=> $2::vector) >= $3 ORDER BY embedding <=> $2::vector LIMIT 1`, pid, lit, s.GapSimilarity, len(v[0]), messageID).Scan(&id)
			if err == nil {
				_, _ = a.db.Exec(ctx, `UPDATE knowledge_gaps SET occurrences=occurrences+1,last_seen_at=now(),sample_message_ids=CASE WHEN jsonb_array_length(sample_message_ids)<10 THEN sample_message_ids || to_jsonb($2::text) ELSE sample_message_ids END WHERE id=$1`, id, messageID)
				return
			}
			_, _ = a.db.Exec(ctx, `INSERT INTO knowledge_gaps(question,embedding,embedding_profile_id,sample_message_ids,knowledge_base_id) VALUES($1,$2::vector,$3,jsonb_build_array($4::text),(SELECT knowledge_base_id FROM messages WHERE id=$4::text::uuid))`, question, lit, pid, messageID)
			return
		}
	}
	tag, _ := a.db.Exec(ctx, `UPDATE knowledge_gaps SET occurrences=occurrences+1,last_seen_at=now() WHERE status IN ('open','candidate') AND question=$1 AND knowledge_base_id IS NOT DISTINCT FROM (SELECT knowledge_base_id FROM messages WHERE id=$2)`, question, messageID)
	if tag.RowsAffected() == 0 {
		_, _ = a.db.Exec(ctx, `INSERT INTO knowledge_gaps(question,sample_message_ids,knowledge_base_id) VALUES($1,jsonb_build_array($2::text),(SELECT knowledge_base_id FROM messages WHERE id=$2::text::uuid))`, question, messageID)
	}
}

// jobSummarize folds thread messages older than `until` into the rolling summary.
func (a *App) jobSummarize(ctx context.Context, conversationID, scope, until, profileID string) error {
	untilAt, err := time.Parse(time.RFC3339Nano, until)
	if err != nil {
		return nil
	}
	s, _, _, err := a.conversationAgent(ctx, conversationID, a.agentSettings(ctx))
	if err != nil {
		return err
	}
	var summary string
	coveredUntil := time.Unix(0, 0).UTC()
	var cutoff time.Time
	var revision int64
	if err = a.db.QueryRow(ctx, `SELECT coalesce(s.summary,''),coalesce(s.covered_until,'epoch'),coalesce(c.moderation_cutoff,'epoch'),c.moderation_revision FROM conversations c LEFT JOIN conversation_summaries s ON s.conversation_id=c.id AND s.scope_key=$2 WHERE c.id=$1`, conversationID, scope).Scan(&summary, &coveredUntil, &cutoff, &revision); err != nil {
		return err
	}
	if cutoff.After(coveredUntil) {
		coveredUntil = cutoff
		summary = ""
	}
	if !untilAt.After(coveredUntil) {
		return nil
	}
	rows, err := a.db.Query(ctx, `SELECT m.id::text,m.direction,m.sender_id,`+memberDisplayNameSQL+`,display_mentions(m,m.content),COALESCE(m.reply_to_message_id,''),COALESCE(m.platform_message_id,''),COALESCE(ref.sender_id,''),`+memberDisplayNameSQLFor("ref", "rcm")+` FROM messages m
		LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id
		LEFT JOIN messages ref ON m.direction='outbound' AND m.reply_to_message_id IS NOT NULL AND ref.channel=m.channel AND ref.bot_id=m.bot_id AND ref.conversation_id=m.conversation_id AND ref.platform_message_id=m.reply_to_message_id AND ref.direction='inbound'
		LEFT JOIN conversation_members rcm ON rcm.conversation_id=ref.conversation_id AND rcm.platform_user_id=ref.sender_id
		WHERE m.conversation_id=$1 AND m.event_at>$2 AND m.event_at<$3 AND m.content<>'' AND m.context_excluded=false ORDER BY m.event_at LIMIT 300`, conversationID, coveredUntil, untilAt)
	if err != nil {
		return err
	}
	var lines []string
	var latest string
	mine := map[string]bool{}
	for rows.Next() {
		var id, dir, sid, name, content, replyTo, pid, refSenderID, refName string
		if rows.Scan(&id, &dir, &sid, &name, &content, &replyTo, &pid, &refSenderID, &refName) != nil {
			continue
		}
		if scope != "" {
			if dir == "inbound" && sid != scope {
				continue
			}
			if dir == "inbound" {
				mine[pid] = true
			}
			if dir == "outbound" && !mine[replyTo] {
				continue
			}
		}
		role := "用户"
		if dir == "outbound" {
			role = "客服"
			if target := speakerDisplayName(refName, refSenderID); target != "" {
				role = "客服(回复 " + target + ")"
			}
		} else if display := speakerDisplayName(name, sid); display != "" {
			role = "用户(" + display + ")"
		}
		latest = id
		lines = append(lines, role+"："+agent.TruncateRunes(content, 300))
	}
	rows.Close()
	out := summary
	if len(lines) > 0 {
		input := "已有摘要：\n" + firstNonEmpty(summary, "（无）") + "\n\n新增对话：\n" + strings.Join(lines, "\n")
		out, err = a.auxText(context.WithValue(ctx, usageScopeKey{}, usageScope{conversation: conversationID}), s, profileID, "summarize", agent.SummaryPrompt, input)
		if openai.IsHTTPStatus(err, 403) {
			return a.quarantineBackground(ctx, latest)
		}
		if err != nil {
			return err
		}
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var fresh bool
	if err = tx.QueryRow(ctx, "SELECT coalesce(moderation_cutoff,'epoch')=$2 AND moderation_revision=$3 FROM conversations WHERE id=$1 FOR UPDATE", conversationID, cutoff, revision).Scan(&fresh); err != nil {
		return err
	}
	if !fresh {
		return nil
	}
	_, err = tx.Exec(ctx, `INSERT INTO conversation_summaries(conversation_id,scope_key,summary,covered_until) VALUES($1,$2,$3,$4) ON CONFLICT(conversation_id,scope_key) DO UPDATE SET summary=EXCLUDED.summary,covered_until=EXCLUDED.covered_until,updated_at=now() WHERE conversation_summaries.covered_until<EXCLUDED.covered_until`, conversationID, scope, agent.TruncateRunes(out, 600), untilAt)
	if err == nil {
		err = tx.Commit(ctx)
	}
	return err
}

type staffMining struct {
	Reusable   bool     `json:"reusable"`
	Question   string   `json:"question"`
	Aliases    []string `json:"aliases"`
	Answer     string   `json:"answer"`
	Confidence float64  `json:"confidence"`
}

// jobStaffAnswer turns an official staff reply into an FAQ candidate.
func (a *App) jobStaffAnswer(ctx context.Context, messageID string) error {
	return a.mineStaffAnswer(ctx, messageID, false)
}

func (a *App) mineStaffAnswer(ctx context.Context, messageID string, forced bool) error {
	if excluded, err := a.messageExcluded(ctx, messageID); err != nil {
		return err
	} else if excluded {
		return nil
	}
	s := a.agentSettings(ctx)

	var convID, source string
	var eventAt time.Time
	if err := a.db.QueryRow(ctx, "SELECT conversation_id::text,event_type,event_at FROM messages WHERE id=$1", messageID).Scan(&convID, &source, &eventAt); err != nil {
		return nil
	}
	s, _, profile, err := a.conversationAgent(ctx, convID, s)
	if err != nil {
		return err
	}
	if !s.StaffMiningEnabled && !forced {
		return nil
	}
	var mined bool
	if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM knowledge_candidates WHERE source='staff' AND evidence @> jsonb_build_array(jsonb_build_object('messageId',$1::text)))`, messageID).Scan(&mined); err != nil {
		return err
	}
	if mined {
		return nil
	}
	if source != "HUMAN_REPLY" {
		var staff bool
		if err := a.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM messages m JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id WHERE m.id=$1 AND cm.is_staff AND NOT m.context_excluded)`, messageID).Scan(&staff); err != nil {
			return err
		}
		if !staff {
			return nil
		}
	}
	turns, err := a.staffTurns(ctx, messageID, convID, source, eventAt)
	if err != nil || len(turns) == 0 {
		return err
	}
	var parts []domain.ContentPart
	var texts []string
	var evidence []map[string]any
	for _, turn := range turns {
		parts = append(parts, turn.parts...)
		if turn.content != "" {
			texts = append(texts, turn.content)
		}
		evidence = append(evidence, map[string]any{"messageId": turn.id, "conversationId": convID, "content": agent.TruncateRunes(turn.content, 500)})
	}
	content := strings.Join(texts, "\n")
	eventAt = turns[0].at
	hasImage := hasContentPart(parts, "image") || hasContentPart(parts, "video")
	if !hasImage && len([]rune(strings.TrimSpace(content))) < 6 {
		return nil
	}
	rows, err := a.db.Query(ctx, `SELECT m.direction,m.sender_id,`+memberDisplayNameSQL+`,display_mentions(m,m.content),m.event_type FROM messages m LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id WHERE m.conversation_id=$1 AND (m.event_at,m.created_at,m.id)<(SELECT event_at,created_at,id FROM messages WHERE id=$3) AND m.event_at>$2::timestamptz-interval '2 hours' AND m.content<>'' AND NOT m.context_excluded ORDER BY m.event_at DESC LIMIT 15`, convID, eventAt, turns[0].id)
	if err != nil {
		return err
	}
	var lines []string
	for rows.Next() {
		var dir, sid, name, text, et string
		if rows.Scan(&dir, &sid, &name, &text, &et) != nil {
			continue
		}
		who := firstNonEmpty(speakerDisplayName(name, sid), "用户")
		if dir == "outbound" {
			who = "机器人"
		}
		lines = append([]string{who + "：" + agent.TruncateRunes(text, 300)}, lines...)
	}
	rows.Close()
	if len(lines) == 0 {
		return nil
	}
	label := "官方客服"
	if source == "HUMAN_REPLY" {
		label = "人工客服（管理后台）"
	}
	input := strings.Join(lines, "\n") + "\n" + label + "：" + agent.TruncateRunes(content, 1000)
	var img replyImage
	var images []domain.ChatContentPart
	if hasImage {
		items, e := a.staffMaterials(ctx, parts)
		if e != nil {
			return e
		}
		img.plan = uploadedPlan(items)
		for _, m := range items {
			if m.Kind == "image" {
				images = append(images, domain.ChatContentPart{Type: "image", ContentType: m.MIME, Detail: "auto", DataURL: "data:" + m.MIME + ";base64," + base64.StdEncoding.EncodeToString(m.Data)})
			} else {
				input += "\n客服附带 MP4 录屏：" + m.Filename
			}
		}
		input += "\n素材按操作步骤排列，请结合上下文判断是否可复用。"

	}
	var res staffMining

	if err := a.auxJSON(ctx, s, profile, "", messageID, "staff_mining", agent.StaffMiningPrompt, input, &res, images...); err != nil {
		return err
	}
	if !res.Reusable || strings.TrimSpace(res.Question) == "" || strings.TrimSpace(res.Answer) == "" {
		return nil
	}
	evidence[0]["context"] = agent.TruncateRunes(strings.Join(lines, "\n"), 1500)
	targetKBID := strings.TrimSpace(s.LearningKnowledgeBaseID)
	if targetKBID == "" {
		if kbs := a.conversationKnowledgeBases(ctx, convID); len(kbs) > 0 {
			targetKBID = kbs[0]
		} else if len(s.KnowledgeBaseIDs) > 0 {
			targetKBID = s.KnowledgeBaseIDs[0]
		}
	}
	reconcile, rerr := a.reconcileKnowledgeEntry(ctx, s, profile, targetKBID, res.Question, res.Aliases, res.Answer, "staff")
	if rerr != nil {
		a.log.Warn("reconcile staff knowledge failed", "message", messageID, "error", rerr)
	}
	if reconcile.Action == "skip" {
		return nil
	}
	if reconcile.Action == "update" {
		res.Question = reconcile.Question
		res.Aliases = reconcile.Aliases
		res.Answer = reconcile.Answer
	}
	candID, fresh, err := a.createStaffCandidate(ctx, messageID, targetKBID, res, evidence, img, reconcile)
	if err != nil {
		return err
	}
	if !fresh {
		return nil
	}
	if reconcile.Action == "update" && targetKBID != "" && reconcile.TargetEntryID != "" {
		overwriteThreshold := min(s.AutoPublishMinConfidence, 0.75)
		if (s.AutoOverwriteKnowledge && res.Confidence >= overwriteThreshold) || (s.AutoPublishStaff && res.Confidence >= s.AutoPublishMinConfidence) {
			note := "自动覆盖更新：" + firstNonEmpty(reconcile.Reason, "官方客服最新回复")
			_, err = a.approveCandidateWithMerge(ctx, candID, targetKBID, res.Question, res.Aliases, res.Answer, "", note, nil, reconcile.TargetEntryID, "update")
			return err
		}
		return nil
	}
	if s.AutoPublishStaff && res.Confidence >= s.AutoPublishMinConfidence && s.LearningKnowledgeBaseID != "" {
		_, err = a.approveCandidate(ctx, candID, s.LearningKnowledgeBaseID, res.Question, res.Aliases, res.Answer, "", "自动发布：官方客服高置信度回答", nil)
	}
	return err
}

// jobIndexEntry (re)builds the vector chunk of an FAQ entry.
func (a *App) jobIndexEntry(ctx context.Context, entryID string) error {
	var kbID, question, answer, status string
	var version int
	var aliasesRaw []byte
	var pid *string
	if err := a.db.QueryRow(ctx, `SELECT e.knowledge_base_id::text,e.question,e.answer,e.aliases,e.status,k.embedding_profile_id::text,e.version FROM knowledge_entries e JOIN knowledge_bases k ON k.id=e.knowledge_base_id WHERE e.id=$1`, entryID).
		Scan(&kbID, &question, &answer, &aliasesRaw, &status, &pid, &version); err != nil {
		return nil
	}
	if status != "published" {
		_, err := a.db.Exec(ctx, "DELETE FROM knowledge_chunks c USING knowledge_entries e WHERE c.entry_id=e.id AND e.id=$1 AND e.version=$2 AND e.status<>'published'", entryID, version)
		return err
	}
	setErr := func(e error) error {
		_, _ = a.db.Exec(ctx, "UPDATE knowledge_entries SET index_status='failed',index_error=$1 WHERE id=$2 AND version=$3", e.Error(), entryID, version)
		return e
	}
	if pid == nil {
		return setErr(fmt.Errorf("知识库未绑定 Embedding 模型"))
	}
	var aliases []string
	_ = json.Unmarshal(aliasesRaw, &aliases)
	text := "问：" + question
	if len(aliases) > 0 {
		text += "（相似问法：" + strings.Join(aliases, "；") + "）"
	}
	text += "\n答：" + answer
	cl, kind, err := a.loadModel(ctx, *pid)
	if err != nil || kind != "embedding" {
		return setErr(fmt.Errorf("Embedding 模型不可用"))
	}
	v, err := a.embed(ctx, cl, *pid, "embedding_index", []string{text})
	if err != nil {
		return setErr(err)
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var current *string
	if err = tx.QueryRow(ctx, "SELECT embedding_profile_id::text FROM knowledge_bases WHERE id=$1 FOR SHARE", kbID).Scan(&current); err != nil {
		return err
	}
	if current == nil || *current != *pid {
		return nil
	}
	var currentVersion int
	if err = tx.QueryRow(ctx, "SELECT version FROM knowledge_entries WHERE id=$1 FOR UPDATE", entryID).Scan(&currentVersion); err != nil {
		return err
	}
	if version != currentVersion {
		return nil
	}
	if _, err = tx.Exec(ctx, "DELETE FROM knowledge_chunks WHERE entry_id=$1", entryID); err == nil {
		_, err = tx.Exec(ctx, "INSERT INTO knowledge_chunks(knowledge_base_id,entry_id,chunk_index,content,embedding,metadata) VALUES($1,$2,0,$3,$4::vector,$5::jsonb)", kbID, entryID, text, vectorLiteral(v[0]), jsonString(map[string]any{"type": "faq"}))
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO knowledge_chunk_images(chunk_id,mime_type,data) SELECT c.id,e.material_meta->0->>'mime',e.material_data[1] FROM knowledge_entries e JOIN knowledge_chunks c ON c.entry_id=e.id WHERE e.id=$1 AND e.material_meta->0->>'kind'='image' AND array_length(e.material_data,1)>=1`, entryID)
	}
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE knowledge_entries SET index_status='ready',index_error='' WHERE id=$1", entryID)
	}
	if err != nil {
		_ = tx.Rollback(ctx)
		return setErr(err)
	}
	return tx.Commit(ctx)
}

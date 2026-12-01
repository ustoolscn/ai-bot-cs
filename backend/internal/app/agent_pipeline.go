package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
)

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
        AND (m.direction='inbound' OR m.status='sent') AND m.event_at<=$3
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

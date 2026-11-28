package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/knowledge"
	"ai-bot/backend/internal/openai"
)

func (a *App) splitTextWithConfig(ctx context.Context, profileID, docName, text string, cfg knowledge.ChunkConfig, runAI bool) ([]knowledge.ChunkPiece, bool, error) {
	cfg = knowledge.NormalizeChunkConfig(cfg)
	if cfg.Mode == knowledge.ChunkModeSemantic && runAI {
		if strings.TrimSpace(profileID) == "" {
			return knowledge.SplitDocument(docName, text, cfg), false, errors.New("未配置 Embedding 模型，无法执行 AI 语义断点切分")
		}
		cl, kind, err := a.loadModel(ctx, profileID)
		if err != nil || kind != "embedding" {
			return knowledge.SplitDocument(docName, text, cfg), false, errors.New("Embedding 模型不可用，无法执行 AI 语义断点切分")
		}
		embedFn := func(embedCtx context.Context, inputs []string) ([][]float32, error) {
			return a.embed(embedCtx, cl, profileID, "embedding_index", inputs)
		}
		pieces, err := knowledge.SplitDocumentSemantic(ctx, docName, text, cfg, embedFn)
		if err != nil {
			return knowledge.SplitDocument(docName, text, cfg), false, err
		}
		return pieces, true, nil
	}
	pieces := knowledge.SplitDocument(docName, text, cfg)
	return pieces, false, nil
}

func (a *App) resolveContextChatModel(ctx context.Context, cfg knowledge.ChunkConfig) (*openai.Client, string, error) {
	if id := strings.TrimSpace(cfg.ContextualProfileID); id != "" {
		cl, kind, err := a.loadModel(ctx, id)
		if err == nil && kind == "chat" {
			return cl, id, nil
		}
	}
	settings := a.agentSettings(ctx)
	cl, pid, err := a.auxModel(ctx, settings, "")
	if err != nil || pid == "" || cl == nil {
		return nil, "", errors.New("未找到可用的 Chat 模型，请在模型设置中配置默认对话模型或指定摘要模型")
	}
	return cl, pid, nil
}

func buildDocOverview(fullText string) string {
	cleaned := strings.TrimSpace(fullText)
	runes := []rune(cleaned)
	if len(runes) <= 3600 {
		return cleaned
	}
	return string(runes[:2400]) + "\n……（中间略）……\n" + string(runes[len(runes)-1000:])
}

type contextTargetItem struct {
	heading string
	text    string
	indices []int
}

// enrichPiecesWithAI 对分块列表批量生成简明上下文背景摘要，并自动注入到切片头部。
func (a *App) enrichPiecesWithAI(ctx context.Context, docName, fullText string, cfg knowledge.ChunkConfig, pieces []knowledge.ChunkPiece, maxCount int) (int, error) {
	if !cfg.ContextualEnrich || len(pieces) == 0 {
		return 0, nil
	}
	cl, pid, err := a.resolveContextChatModel(ctx, cfg)
	if err != nil {
		return 0, err
	}

	var targets []contextTargetItem
	if cfg.Mode == knowledge.ChunkModeParentChild {
		parentMap := make(map[int]int)
		for i, p := range pieces {
			if idx, ok := parentMap[p.ParentIndex]; ok {
				targets[idx].indices = append(targets[idx].indices, i)
				continue
			}
			text := strings.TrimSpace(p.ParentContent)
			if text == "" {
				text = strings.TrimSpace(p.Text)
			}
			if text == "" {
				continue
			}
			parentMap[p.ParentIndex] = len(targets)
			targets = append(targets, contextTargetItem{
				heading: p.Heading,
				text:    text,
				indices: []int{i},
			})
		}
	} else {
		for i, p := range pieces {
			if strings.TrimSpace(p.Text) == "" {
				continue
			}
			targets = append(targets, contextTargetItem{
				heading: p.Heading,
				text:    p.Text,
				indices: []int{i},
			})
		}
	}

	if maxCount > 0 && len(targets) > maxCount {
		targets = targets[:maxCount]
	}
	if len(targets) == 0 {
		return 0, nil
	}

	overview := buildDocOverview(fullText)
	enhanced := 0
	const batchSize = 5
	for start := 0; start < len(targets); start += batchSize {
		end := min(start+batchSize, len(targets))
		summaries, batchErr := a.generateContextBatch(ctx, cl, pid, docName, overview, targets[start:end])
		if batchErr != nil {
			if start == 0 {
				return 0, batchErr
			}
			a.log.Warn("knowledge context enrich batch skipped", "doc", docName, "error", batchErr)
			continue
		}
		for offset, sum := range summaries {
			if strings.TrimSpace(sum) == "" {
				continue
			}
			for _, pieceIdx := range targets[start+offset].indices {
				knowledge.ApplyContextSummary(&pieces[pieceIdx], sum)
				enhanced++
			}
		}
	}
	return enhanced, nil
}

// enrichSectionsWithAI 为多模态文档生成的文本 Section 列表补充 AI 上下文摘要。
func (a *App) enrichSectionsWithAI(ctx context.Context, docName, fullText string, cfg knowledge.ChunkConfig, sections []knowledge.Section) (int, error) {
	if !cfg.ContextualEnrich || len(sections) == 0 {
		return 0, nil
	}
	cl, pid, err := a.resolveContextChatModel(ctx, cfg)
	if err != nil {
		return 0, err
	}
	var targets []contextTargetItem
	for i, s := range sections {
		if strings.TrimSpace(s.Text) == "" {
			continue
		}
		targets = append(targets, contextTargetItem{
			heading: s.Heading,
			text:    s.Text,
			indices: []int{i},
		})
	}
	if len(targets) == 0 {
		return 0, nil
	}
	overview := buildDocOverview(fullText)
	if overview == "" {
		var combined strings.Builder
		for _, t := range targets {
			combined.WriteString(t.text)
			combined.WriteByte('\n')
			if utf8.RuneCountInString(combined.String()) > 3600 {
				break
			}
		}
		overview = buildDocOverview(combined.String())
	}
	enhanced := 0
	const batchSize = 5
	for start := 0; start < len(targets); start += batchSize {
		end := min(start+batchSize, len(targets))
		summaries, batchErr := a.generateContextBatch(ctx, cl, pid, docName, overview, targets[start:end])
		if batchErr != nil {
			if start == 0 {
				return 0, batchErr
			}
			a.log.Warn("knowledge section context enrich skipped", "doc", docName, "error", batchErr)
			continue
		}
		for offset, sum := range summaries {
			sum = strings.Join(strings.Fields(strings.TrimSpace(sum)), " ")
			if sum == "" {
				continue
			}
			for _, idx := range targets[start+offset].indices {
				sections[idx].ContextSummary = sum
				prefix := "【AI 上下文】" + sum + "\n\n"
				if !strings.HasPrefix(sections[idx].Text, "【AI 上下文】") {
					sections[idx].Text = prefix + sections[idx].Text
				}
				if sections[idx].ParentContent != "" && !strings.HasPrefix(sections[idx].ParentContent, "【AI 上下文】") {
					sections[idx].ParentContent = prefix + sections[idx].ParentContent
				}
				enhanced++
			}
		}
	}
	return enhanced, nil
}

func (a *App) generateContextBatch(ctx context.Context, cl *openai.Client, profileID, docName, overview string, batch []contextTargetItem) ([]string, error) {
	var userBuf strings.Builder
	userBuf.WriteString("文档名称：")
	userBuf.WriteString(docName)
	userBuf.WriteString("\n")
	if overview != "" {
		userBuf.WriteString("文档背景摘要参考：\n")
		userBuf.WriteString(overview)
		userBuf.WriteString("\n\n")
	}
	userBuf.WriteString(fmt.Sprintf("请为下面 %d 个待检索片段分别生成 1 句简明上下文定位说明（30~70字）：\n", len(batch)))
	for i, item := range batch {
		text := strings.TrimSpace(item.text)
		runes := []rune(text)
		if len(runes) > 1000 {
			text = string(runes[:1000]) + "…"
		}
		userBuf.WriteString(fmt.Sprintf("\n--- 片段 %d", i+1))
		if item.heading != "" {
			userBuf.WriteString("（所属章节：" + item.heading + "）")
		}
		userBuf.WriteString(" ---\n")
		userBuf.WriteString(text)
		userBuf.WriteString("\n")
	}

	system := `你是企业知识库检索增强专家（Anthropic Contextual Retrieval 规范）。
针对用户提供的文档背景与待检索片段，分别为每个片段写一句简明准确的中文上下文说明（30~70字）：
1. 明确交代该片段属于文档的哪个模块/流程、核心主语（如产品/套餐/接口/用户角色）和解决的核心问题；
2. 消除片段内部代词歧义，只基于给定信息概括，严禁编造数字或未出现事实；
3. 必须严格输出一个 JSON 字符串数组，长度等于片段总数，例如：["说明1","说明2"]，不要输出 Markdown 说明或其他文字。`

	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	started := time.Now()
	res, err := cl.ChatWith(cctx, []domain.ChatMessage{
		{Role: "system", Content: system},
		{Role: "user", Content: userBuf.String()},
	}, domain.ChatOptions{DisableWebSearch: true})
	a.recordModelCall(ctx, "", "", profileID, "knowledge_context", res, time.Since(started).Milliseconds(), err)
	if err != nil {
		return nil, fmt.Errorf("调用上下文增强模型失败: %w", err)
	}
	parsed := parseSummaryArray(res.Content, len(batch))
	if len(parsed) == 0 {
		return nil, errors.New("上下文增强模型未返回有效 JSON 摘要数组")
	}
	return parsed, nil
}

func parseSummaryArray(raw string, expected int) []string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	if start := strings.IndexByte(s, '['); start >= 0 {
		if end := strings.LastIndexByte(s, ']'); end > start {
			s = s[start : end+1]
		}
	}
	var arr []string
	if err := json.Unmarshal([]byte(s), &arr); err == nil && len(arr) > 0 {
		if len(arr) > expected {
			arr = arr[:expected]
		}
		return arr
	}
	return nil
}

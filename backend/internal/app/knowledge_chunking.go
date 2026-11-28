package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"ai-bot/backend/internal/knowledge"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type chunkPreviewItem struct {
	Index          int    `json:"index"`
	Heading        string `json:"heading"`
	Content        string `json:"content"`
	ParentContent  string `json:"parentContent,omitempty"`
	ParentIndex    int    `json:"parentIndex,omitempty"`
	CharCount      int    `json:"charCount"`
	Mode           string `json:"mode"`
	ContextSummary string `json:"contextSummary,omitempty"`
}

func (a *App) updateKBChunkSettings(c *gin.Context) {
	kbID := c.Param("id")
	if uuid.Validate(kbID) != nil {
		fail(c, 400, "invalid_id", "知识库编号无效")
		return
	}
	var in struct {
		ChunkSettings json.RawMessage `json:"chunkSettings"`
		Reindex       bool            `json:"reindex"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, 400, "invalid_request", "请求参数无效")
		return
	}
	cfg := knowledge.ParseChunkConfig(in.ChunkSettings)

	tx, err := a.db.Begin(c)
	if err != nil {
		fail(c, 500, "database_error", "更新切片策略失败")
		return
	}
	defer tx.Rollback(c)

	var exists int
	if err := tx.QueryRow(c, "SELECT 1 FROM knowledge_bases WHERE id=$1 FOR UPDATE", kbID).Scan(&exists); errors.Is(err, pgx.ErrNoRows) {
		fail(c, 404, "not_found", "知识库不存在")
		return
	} else if err != nil {
		fail(c, 500, "database_error", "读取知识库失败")
		return
	}

	if _, err := tx.Exec(c, "UPDATE knowledge_bases SET chunk_settings=$1::jsonb, updated_at=now() WHERE id=$2", jsonString(cfg), kbID); err != nil {
		fail(c, 500, "database_error", "保存切片策略失败")
		return
	}

	var requeued int64
	if in.Reindex {
		tag, err := tx.Exec(c, `
			UPDATE knowledge_documents
			SET status='pending', attempts=0, next_attempt_at=now(), last_error=NULL, dismissed_at=NULL, updated_at=now()
			WHERE knowledge_base_id=$1
		`, kbID)
		if err != nil {
			fail(c, 500, "database_error", "触发文档重建失败")
			return
		}
		requeued = tag.RowsAffected()
	}

	if err := tx.Commit(c); err != nil {
		fail(c, 500, "database_error", "保存切片策略失败")
		return
	}
	ok(c, gin.H{
		"chunkSettings":     cfg,
		"requeuedDocuments": requeued,
	})
}

func (a *App) previewKBChunks(c *gin.Context) {
	kbID := c.Param("id")
	if uuid.Validate(kbID) != nil {
		fail(c, 400, "invalid_id", "知识库编号无效")
		return
	}

	var savedRaw json.RawMessage
	var embProfileID string
	if err := a.db.QueryRow(c, "SELECT chunk_settings, COALESCE(embedding_profile_id::text,'') FROM knowledge_bases WHERE id=$1", kbID).Scan(&savedRaw, &embProfileID); errors.Is(err, pgx.ErrNoRows) {
		fail(c, 404, "not_found", "知识库不存在")
		return
	} else if err != nil {
		fail(c, 500, "database_error", "读取知识库失败")
		return
	}

	cfg := knowledge.ParseChunkConfig(savedRaw)
	var docName, text string
	runAI := false

	contentType := c.GetHeader("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 11<<20)
		if rawCfg := strings.TrimSpace(c.PostForm("chunkSettings")); rawCfg != "" {
			cfg = knowledge.ParseChunkConfig([]byte(rawCfg))
		}
		if v := strings.TrimSpace(c.PostForm("runAI")); v == "true" || v == "1" {
			runAI = true
		}
		file, err := c.FormFile("file")
		if err != nil || file.Size > 10<<20 || !knowledge.Supported(file.Filename) {
			fail(c, 400, "invalid_file", "请选择不超过 10 MiB 的文档文件（支持 TXT/MD/PDF/DOCX）")
			return
		}
		if knowledge.IsImage(file.Filename) {
			fail(c, 400, "invalid_file", "纯图片文件无法做文字试切预览")
			return
		}
		src, err := file.Open()
		if err != nil {
			fail(c, 400, "invalid_file", "读取试切文件失败")
			return
		}
		defer src.Close()
		data, err := io.ReadAll(io.LimitReader(src, (10<<20)+1))
		if err != nil || len(data) > 10<<20 {
			fail(c, 400, "invalid_file", "试切文件过大或读取不完整")
			return
		}
		docName = file.Filename
		text, err = knowledge.Extract(c.Request.Context(), file.Filename, data)
		if err != nil {
			fail(c, 400, "extract_failed", err.Error())
			return
		}
	} else {
		var in struct {
			DocumentID    string          `json:"documentId"`
			SampleText    string          `json:"sampleText"`
			FileName      string          `json:"fileName"`
			ChunkSettings json.RawMessage `json:"chunkSettings"`
			RunAI         bool            `json:"runAI"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, 400, "invalid_request", "试切参数无效")
			return
		}
		runAI = in.RunAI
		if len(strings.TrimSpace(string(in.ChunkSettings))) > 0 {
			cfg = knowledge.ParseChunkConfig(in.ChunkSettings)
		}
		if strings.TrimSpace(in.DocumentID) != "" {
			if uuid.Validate(in.DocumentID) != nil {
				fail(c, 400, "invalid_id", "文档编号无效")
				return
			}
			var storageKey string
			err := a.db.QueryRow(c, "SELECT name, storage_key FROM knowledge_documents WHERE id=$1 AND knowledge_base_id=$2", in.DocumentID, kbID).Scan(&docName, &storageKey)
			if errors.Is(err, pgx.ErrNoRows) {
				fail(c, 404, "not_found", "文档不存在")
				return
			} else if err != nil {
				fail(c, 500, "database_error", "读取文档记录失败")
				return
			}
			if knowledge.IsImage(docName) {
				fail(c, 400, "invalid_file", "图片类型文档不参与文本试切预览")
				return
			}
			data, err := a.files.Read(c.Request.Context(), storageKey)
			if err != nil {
				fail(c, 500, "file_error", "读取原始文档失败："+err.Error())
				return
			}
			text, err = knowledge.Extract(c.Request.Context(), docName, data)
			if err != nil {
				fail(c, 400, "extract_failed", err.Error())
				return
			}
		} else {
			docName = strings.TrimSpace(in.FileName)
			if docName == "" {
				docName = "示例文档.md"
			}
			text = in.SampleText
		}
	}

	if strings.TrimSpace(text) == "" {
		fail(c, 400, "empty_text", "请先选择已有文档、上传文件或输入试切文本")
		return
	}

	pieces, semanticApplied, semErr := a.splitTextWithConfig(c.Request.Context(), embProfileID, docName, text, cfg, runAI)
	if len(pieces) == 0 {
		pieces = knowledge.SplitDocument(docName, text, cfg)
	}
	var notes []string
	if cfg.Mode == knowledge.ChunkModeSemantic {
		if !runAI {
			notes = append(notes, "未启用 AI 实时试切：当前使用结构化切分快速模拟（勾选“实时调用 AI”可预览真实语义断点）")
		} else if semErr != nil {
			notes = append(notes, "语义断点降级为结构切分："+semErr.Error())
		} else if semanticApplied {
			notes = append(notes, "已真实计算 Embedding 句窗余弦距离识别话题断点")
		}
	}

	enhancedCount := 0
	contextualApplied := false
	if cfg.ContextualEnrich {
		if !runAI {
			notes = append(notes, "未勾选实时调用 AI：暂未生成上下文增强摘要")
		} else {
			n, enrichErr := a.enrichPiecesWithAI(c.Request.Context(), docName, text, cfg, pieces, 12)
			if enrichErr != nil {
				notes = append(notes, "AI 上下文摘要已跳过："+enrichErr.Error())
			} else {
				enhancedCount = n
				contextualApplied = n > 0
				notes = append(notes, fmt.Sprintf("已对前 %d 处内容生成 AI 上下文背景摘要", n))
			}
		}
	}

	total := len(pieces)
	parentSeen := map[int]struct{}{}
	sumChars := 0
	minChars := 0
	maxChars := 0
	for i, p := range pieces {
		clen := utf8.RuneCountInString(p.Text)
		sumChars += clen
		if i == 0 || clen < minChars {
			minChars = clen
		}
		if clen > maxChars {
			maxChars = clen
		}
		if p.Mode == knowledge.ChunkModeParentChild {
			parentSeen[p.ParentIndex] = struct{}{}
		}
	}
	avgChars := 0
	if total > 0 {
		avgChars = sumChars / total
	}
	const previewCap = 120
	limit := total
	previewLimited := false
	if limit > previewCap {
		limit = previewCap
		previewLimited = true
	}
	items := make([]chunkPreviewItem, 0, limit)
	for i := 0; i < limit; i++ {
		p := pieces[i]
		items = append(items, chunkPreviewItem{
			Index:          i,
			Heading:        p.Heading,
			Content:        p.Text,
			ParentContent:  p.ParentContent,
			ParentIndex:    p.ParentIndex,
			CharCount:      utf8.RuneCountInString(p.Text),
			Mode:           p.Mode,
			ContextSummary: p.ContextSummary,
		})
	}
	ok(c, gin.H{
		"documentName":   filepath.Base(docName),
		"chunkSettings":  cfg,
		"totalChunks":    total,
		"parentCount":    len(parentSeen),
		"avgChars":       avgChars,
		"minChars":       minChars,
		"maxChars":       maxChars,
		"previewLimited": previewLimited,
		"aiApplied": gin.H{
			"semantic":      semanticApplied,
			"contextual":    contextualApplied,
			"enhancedCount": enhancedCount,
			"note":          strings.Join(notes, "；"),
		},
		"chunks": items,
	})
}

func (a *App) createDocumentChunk(c *gin.Context) {
	kbID := c.Param("id")
	docID := c.Param("documentId")
	if uuid.Validate(kbID) != nil || uuid.Validate(docID) != nil {
		fail(c, 400, "invalid_id", "参数编号无效")
		return
	}
	var in struct {
		Content       string `json:"content"`
		Heading       string `json:"heading"`
		ParentContent string `json:"parentContent"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Content) == "" {
		fail(c, 400, "invalid_request", "切片正文不能为空")
		return
	}
	content := strings.TrimSpace(in.Content)
	heading := strings.TrimSpace(in.Heading)
	parentContent := strings.TrimSpace(in.ParentContent)

	var pid *string
	err := a.db.QueryRow(c, `
		SELECT k.embedding_profile_id::text
		FROM knowledge_documents d
		JOIN knowledge_bases k ON k.id=d.knowledge_base_id
		WHERE d.id=$1 AND d.knowledge_base_id=$2
	`, docID, kbID).Scan(&pid)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(c, 404, "not_found", "文档不存在")
		return
	} else if err != nil || pid == nil {
		fail(c, 400, "model_error", "知识库未配置有效的 Embedding 模型")
		return
	}

	cl, _, err := a.loadModel(c.Request.Context(), *pid)
	if err != nil {
		fail(c, 400, "model_error", "Embedding 模型加载失败："+err.Error())
		return
	}
	vecs, err := a.embed(c.Request.Context(), cl, *pid, "embedding_index", []string{content})
	if err != nil || len(vecs) == 0 || len(vecs[0]) == 0 {
		msg := "生成向量失败"
		if err != nil {
			msg = err.Error()
		}
		fail(c, 502, "model_error", msg)
		return
	}

	tx, err := a.db.Begin(c)
	if err != nil {
		fail(c, 500, "database_error", "新增切片失败")
		return
	}
	defer tx.Rollback(c)

	var nextIdx int
	if err := tx.QueryRow(c, "SELECT COALESCE(MAX(chunk_index), -1) + 1 FROM knowledge_chunks WHERE document_id=$1", docID).Scan(&nextIdx); err != nil {
		fail(c, 500, "database_error", "分配切片序号失败")
		return
	}

	meta := map[string]any{
		"heading":   heading,
		"mode":      "manual",
		"charCount": utf8.RuneCountInString(content),
	}
	if parentContent != "" {
		meta["parentContent"] = parentContent
		meta["parentIndex"] = nextIdx
	}

	var chunkID string
	err = tx.QueryRow(c, `
		INSERT INTO knowledge_chunks(knowledge_base_id, document_id, chunk_index, content, embedding, metadata)
		VALUES($1, $2, $3, $4, $5::vector, $6::jsonb)
		RETURNING id::text
	`, kbID, docID, nextIdx, content, vectorLiteral(vecs[0]), jsonString(meta)).Scan(&chunkID)
	if err != nil {
		fail(c, 500, "database_error", "写入切片失败")
		return
	}
	_, _ = tx.Exec(c, "UPDATE knowledge_documents SET status='ready', last_error=NULL, updated_at=now() WHERE id=$1 AND status='unindexed'", docID)

	if err := tx.Commit(c); err != nil {
		fail(c, 500, "database_error", "保存切片失败")
		return
	}

	created(c, knowledgeDocumentChunk{
		ID:            chunkID,
		ChunkIndex:    nextIdx,
		Content:       content,
		Heading:       heading,
		ParentContent: parentContent,
		ParentIndex:   nextIdx,
		Mode:          "manual",
		CharCount:     utf8.RuneCountInString(content),
	})
}

func (a *App) updateDocumentChunk(c *gin.Context) {
	kbID := c.Param("id")
	docID := c.Param("documentId")
	chunkID := c.Param("chunkId")
	if uuid.Validate(kbID) != nil || uuid.Validate(docID) != nil || uuid.Validate(chunkID) != nil {
		fail(c, 400, "invalid_id", "参数编号无效")
		return
	}
	var in struct {
		Content       string `json:"content"`
		Heading       string `json:"heading"`
		ParentContent string `json:"parentContent"`
	}
	if err := c.ShouldBindJSON(&in); err != nil || strings.TrimSpace(in.Content) == "" {
		fail(c, 400, "invalid_request", "切片正文不能为空")
		return
	}
	content := strings.TrimSpace(in.Content)
	heading := strings.TrimSpace(in.Heading)
	parentContent := strings.TrimSpace(in.ParentContent)

	var pid *string
	var chunkIdx int
	var oldMetaRaw json.RawMessage
	err := a.db.QueryRow(c, `
		SELECT k.embedding_profile_id::text, ch.chunk_index, ch.metadata
		FROM knowledge_chunks ch
		JOIN knowledge_bases k ON k.id=ch.knowledge_base_id
		WHERE ch.id=$1 AND ch.document_id=$2 AND ch.knowledge_base_id=$3
	`, chunkID, docID, kbID).Scan(&pid, &chunkIdx, &oldMetaRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(c, 404, "not_found", "切片不存在")
		return
	} else if err != nil || pid == nil {
		fail(c, 400, "model_error", "无法读取切片或知识库模型配置")
		return
	}

	cl, _, err := a.loadModel(c.Request.Context(), *pid)
	if err != nil {
		fail(c, 400, "model_error", "Embedding 模型加载失败："+err.Error())
		return
	}
	vecs, err := a.embed(c.Request.Context(), cl, *pid, "embedding_index", []string{content})
	if err != nil || len(vecs) == 0 || len(vecs[0]) == 0 {
		msg := "重算切片向量失败"
		if err != nil {
			msg = err.Error()
		}
		fail(c, 502, "model_error", msg)
		return
	}

	meta := map[string]any{}
	_ = json.Unmarshal(oldMetaRaw, &meta)
	meta["heading"] = heading
	meta["charCount"] = utf8.RuneCountInString(content)
	if parentContent != "" {
		meta["parentContent"] = parentContent
	} else {
		delete(meta, "parentContent")
	}

	var hasImage bool
	err = a.db.QueryRow(c, `
		UPDATE knowledge_chunks
		SET content=$1, embedding=$2::vector, metadata=$3::jsonb
		WHERE id=$4 AND document_id=$5 AND knowledge_base_id=$6
		RETURNING EXISTS(SELECT 1 FROM knowledge_chunk_images ci WHERE ci.chunk_id=knowledge_chunks.id)
	`, content, vectorLiteral(vecs[0]), jsonString(meta), chunkID, docID, kbID).Scan(&hasImage)
	if err != nil {
		fail(c, 500, "database_error", "更新切片失败")
		return
	}

	pIdx, _ := strconv.Atoi(jsonNumberString(meta["parentIndex"]))
	mode, _ := meta["mode"].(string)
	item := knowledgeDocumentChunk{
		ID:            chunkID,
		ChunkIndex:    chunkIdx,
		Content:       content,
		HasImage:      hasImage,
		Heading:       heading,
		ParentContent: parentContent,
		ParentIndex:   pIdx,
		Mode:          mode,
		CharCount:     utf8.RuneCountInString(content),
	}
	if hasImage {
		item.ImageUrl = "/api/knowledge-bases/" + kbID + "/chunks/" + chunkID + "/image"
	}
	ok(c, item)
}

func (a *App) deleteDocumentChunk(c *gin.Context) {
	kbID := c.Param("id")
	docID := c.Param("documentId")
	chunkID := c.Param("chunkId")
	if uuid.Validate(kbID) != nil || uuid.Validate(docID) != nil || uuid.Validate(chunkID) != nil {
		fail(c, 400, "invalid_id", "参数编号无效")
		return
	}
	tag, err := a.db.Exec(c, "DELETE FROM knowledge_chunks WHERE id=$1 AND document_id=$2 AND knowledge_base_id=$3", chunkID, docID, kbID)
	if err != nil {
		fail(c, 500, "database_error", "删除切片失败")
		return
	}
	if tag.RowsAffected() == 0 {
		fail(c, 404, "not_found", "切片不存在")
		return
	}
	ok(c, gin.H{"deleted": true})
}

func jsonNumberString(v any) string {
	switch x := v.(type) {
	case float64:
		return strconv.Itoa(int(x))
	case int:
		return strconv.Itoa(x)
	case string:
		return x
	default:
		return "0"
	}
}

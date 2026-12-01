package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"ai-bot/backend/internal/knowledge"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

func (a *App) listKBs(c *gin.Context) {
	queryList(c, a, `SELECT k.id::text,(SELECT count(*) FROM knowledge_gaps g WHERE g.knowledge_base_id=k.id AND g.status='open') AS "openGaps",(SELECT count(*) FROM message_feedback f WHERE f.knowledge_base_id=k.id AND NOT f.is_read AND f.rating IN ('bad','wrong','unhelpful')) AS "unreadNegativeFeedback",k.name,k.description,k.embedding_profile_id::text AS "embeddingProfileId",k.embedding_model AS "embeddingModel",k.chunk_settings AS "chunkSettings",(SELECT count(*) FROM knowledge_entries e WHERE e.knowledge_base_id=k.id AND e.status='published') AS "entryCount",COUNT(DISTINCT d.id) AS "documentCount",COUNT(ch.id) AS "chunkCount",k.created_at AS "createdAt" FROM knowledge_bases k LEFT JOIN knowledge_documents d ON d.knowledge_base_id=k.id LEFT JOIN knowledge_chunks ch ON ch.document_id=d.id GROUP BY k.id ORDER BY k.created_at DESC`)
}

func (a *App) createKB(c *gin.Context) {
	var in struct {
		Name               string          `json:"name"`
		Description        string          `json:"description"`
		EmbeddingProfileID string          `json:"embeddingProfileId"`
		ChunkSettings      json.RawMessage `json:"chunkSettings"`
	}
	if c.ShouldBindJSON(&in) != nil || in.Name == "" || in.EmbeddingProfileID == "" {
		fail(c, 400, "invalid_request", "名称和 Embedding 配置必填")
		return
	}
	var chunkSettingsJSON string
	if len(strings.TrimSpace(string(in.ChunkSettings))) > 0 {
		chunkSettingsJSON = jsonString(knowledge.ParseChunkConfig(in.ChunkSettings))
	} else {
		chunkSettingsJSON = jsonString(knowledge.DefaultChunkConfig())
	}
	var model, id string
	err := a.db.QueryRow(c, "SELECT model FROM model_profiles WHERE id=$1 AND kind='embedding'", in.EmbeddingProfileID).Scan(&model)
	if err == nil {
		err = a.db.QueryRow(c, "INSERT INTO knowledge_bases(name,description,embedding_profile_id,embedding_model,chunk_settings) VALUES($1,$2,$3,$4,$5::jsonb) RETURNING id::text", in.Name, in.Description, in.EmbeddingProfileID, model, chunkSettingsJSON).Scan(&id)
	}
	if err != nil {
		fail(c, 400, "invalid_embedding_profile", "Embedding 配置无效")
		return
	}
	created(c, gin.H{"id": id})
}

func (a *App) getKB(c *gin.Context) {
	rows, err := a.db.Query(c, `SELECT k.id::text,k.name,k.description,k.embedding_profile_id::text AS "embeddingProfileId",k.embedding_model AS "embeddingModel",k.chunk_settings AS "chunkSettings",
		COALESCE((SELECT json_agg(json_build_object('id',s.id,'name',s.name) ORDER BY s.name,s.id)
        FROM bot_services s LEFT JOIN system_settings g ON g.key='agent_settings'
        WHERE COALESCE(s.settings->'knowledgeBaseIds',g.value->'knowledgeBaseIds') ? k.id::text
           OR COALESCE(s.settings->>'learningKnowledgeBaseId',g.value->>'learningKnowledgeBaseId')=k.id::text),'[]') AS "boundAgents",
        COALESCE((SELECT json_agg(json_build_object('id',c.id,'name',COALESCE(NULLIF(c.name,''),c.platform_id)) ORDER BY c.name,c.id)
        FROM conversations c LEFT JOIN bot_services s ON s.id=c.service_id LEFT JOIN system_settings g ON g.key='agent_settings'
        WHERE COALESCE(s.settings->'knowledgeBaseIds',g.value->'knowledgeBaseIds') ? k.id::text
           OR COALESCE(s.settings->>'learningKnowledgeBaseId',g.value->>'learningKnowledgeBaseId')=k.id::text
           OR EXISTS (SELECT FROM conversation_knowledge_bases b WHERE b.conversation_id=c.id AND b.knowledge_base_id=k.id)),'[]') AS "boundConversations",
        count(d.id) AS "documentCount",(SELECT count(*) FROM knowledge_entries e WHERE e.knowledge_base_id=k.id AND e.status='published') AS "entryCount",COALESCE(json_agg(json_build_object('id',d.id::text,'name',d.name,'status',d.status,'sizeBytes',d.size_bytes,'chunkCount',COALESCE(dc.chunk_count,0),'imageCount',dc.image_count,'lastError',d.last_error,'createdAt',d.created_at,'updatedAt',d.updated_at) ORDER BY d.created_at DESC) FILTER(WHERE d.id IS NOT NULL),'[]') AS documents
	FROM knowledge_bases k LEFT JOIN knowledge_documents d ON d.knowledge_base_id=k.id
	LEFT JOIN LATERAL (SELECT count(*) AS chunk_count,count(ci.chunk_id) AS image_count FROM knowledge_chunks c LEFT JOIN knowledge_chunk_images ci ON ci.chunk_id=c.id WHERE c.document_id=d.id) dc ON true
	WHERE k.id=$1 GROUP BY k.id`, c.Param("id"))
	if err != nil {
		fail(c, 500, "database_error", "读取失败")
		return
	}
	d, err := rowsJSON(rows)
	if err != nil {
		fail(c, 500, "database_error", "读取知识库详情失败")
		return
	}
	if len(d) == 0 {
		fail(c, 404, "not_found", "知识库不存在")
		return
	}
	ok(c, d[0])
}

func (a *App) uploadDocument(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 11<<20)
	file, err := c.FormFile("file")
	if err != nil || file.Size > 10<<20 || !knowledge.Supported(file.Filename) {
		fail(c, 400, "invalid_file", "请选择不超过 10 MiB 的文件，支持 "+knowledge.Formats)
		return
	}
	if _, present := c.GetPostForm("description"); present {
		fail(c, 400, "invalid_description", "上传接口不接受图片说明")
		return
	}
	if knowledge.IsImage(file.Filename) {
		var supported bool
		err = a.db.QueryRow(c, `SELECT EXISTS(SELECT FROM model_profiles p WHERE p.id=k.embedding_profile_id AND p.kind='embedding' AND p.provider='google' AND p.model='gemini-embedding-2') FROM knowledge_bases k WHERE k.id=$1`, c.Param("id")).Scan(&supported)
		if errors.Is(err, pgx.ErrNoRows) {
			fail(c, 404, "not_found", "知识库不存在")
			return
		}
		if err != nil {
			fail(c, 500, "database_error", "读取知识库模型配置失败")
			return
		}
		if !supported {
			fail(c, 400, "image_model_required", knowledge.ImageModelRequired)
			return
		}
	}
	src, err := file.Open()
	if err != nil {
		fail(c, 400, "invalid_file", "读取文件失败")
		return
	}
	defer src.Close()
	data, err := io.ReadAll(io.LimitReader(src, (10<<20)+1))
	if err != nil || len(data) > 10<<20 || int64(len(data)) != file.Size {
		fail(c, 400, "invalid_file", "文件读取不完整或超过10MB")
		return
	}
	key, err := a.files.Save(c, file.Filename, data)
	if err != nil {
		fail(c, 400, "invalid_file", err.Error())
		return
	}
	var id string
	err = a.db.QueryRow(c, "INSERT INTO knowledge_documents(knowledge_base_id,name,storage_key,content_type,size_bytes) VALUES($1,$2,$3,$4,$5) RETURNING id::text", c.Param("id"), file.Filename, key, file.Header.Get("Content-Type"), len(data)).Scan(&id)
	if err != nil {
		_ = a.files.Delete(c, key)
		fail(c, 500, "database_error", "保存文档失败")
		return
	}
	created(c, gin.H{"id": id, "status": "pending"})
}

func (a *App) retryDocument(c *gin.Context) {
	_, err := a.db.Exec(c, "UPDATE knowledge_documents SET dismissed_at=NULL,status='pending',attempts=0,next_attempt_at=now(),last_error=NULL,updated_at=now() WHERE id=$1 AND knowledge_base_id=$2", c.Param("documentId"), c.Param("id"))
	if err != nil {
		fail(c, 500, "database_error", "重试失败")
		return
	}
	ok(c, gin.H{"queued": true})
}

func (a *App) deleteDocument(c *gin.Context) {
	var key string
	err := a.db.QueryRow(c, "DELETE FROM knowledge_documents WHERE id=$1 AND knowledge_base_id=$2 RETURNING storage_key", c.Param("documentId"), c.Param("id")).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(c, 404, "not_found", "文档不存在")
		return
	}
	if err != nil {
		fail(c, 500, "database_error", "删除文档失败")
		return
	}
	if err := a.files.Delete(c, key); err != nil {
		a.log.Warn("delete document file", "key", key, "error", err)
	}
	ok(c, gin.H{"deleted": true})
}

func (a *App) deleteDocumentIndex(c *gin.Context) {
	tx, err := a.db.Begin(c)
	if err != nil {
		fail(c, 500, "database_error", "删除索引失败")
		return
	}
	defer tx.Rollback(c)
	var status string
	if err = tx.QueryRow(c, "SELECT status FROM knowledge_documents WHERE id=$1 AND knowledge_base_id=$2 FOR UPDATE", c.Param("documentId"), c.Param("id")).Scan(&status); errors.Is(err, pgx.ErrNoRows) {
		fail(c, 404, "not_found", "文档不存在")
		return
	} else if err != nil {
		fail(c, 500, "database_error", "删除索引失败")
		return
	}
	if status == "processing" {
		fail(c, 409, "document_processing", "文档正在索引，请稍后再删除索引")
		return
	}
	if _, err = tx.Exec(c, "DELETE FROM knowledge_chunks WHERE document_id=$1", c.Param("documentId")); err == nil {
		_, err = tx.Exec(c, "UPDATE knowledge_documents SET status='unindexed',attempts=0,last_error=NULL,updated_at=now() WHERE id=$1", c.Param("documentId"))
	}
	if err != nil || tx.Commit(c) != nil {
		fail(c, 500, "database_error", "删除索引失败")
		return
	}
	ok(c, gin.H{"deleted": true})
}

func vectorLiteral(v []float32) string {
	p := make([]string, len(v))
	for i, x := range v {
		p[i] = strconv.FormatFloat(float64(x), 'g', -1, 32)
	}
	return "[" + strings.Join(p, ",") + "]"
}

func (a *App) searchKB(c *gin.Context) {
	var in struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if c.ShouldBindJSON(&in) != nil || strings.TrimSpace(in.Query) == "" {
		fail(c, 400, "invalid_request", "查询内容必填")
		return
	}
	if in.Limit <= 0 || in.Limit > 20 {
		in.Limit = 8
	}
	var pid string
	if err := a.db.QueryRow(c, "SELECT embedding_profile_id::text FROM knowledge_bases WHERE id=$1", c.Param("id")).Scan(&pid); err != nil {
		fail(c, 404, "not_found", "知识库不存在")
		return
	}
	cl, _, err := a.loadModel(c, pid)
	if err != nil {
		fail(c, 400, "model_error", "Embedding 配置不可用")
		return
	}
	vs, err := a.embed(c, cl, pid, "embedding", []string{in.Query})
	if err != nil {
		fail(c, 502, "model_error", err.Error())
		return
	}
	rows, err := a.db.Query(c, `SELECT id::text,COALESCE(document_id::text,'') AS document_id,COALESCE(document_id::text,'') AS "documentId",COALESCE(entry_id::text,'') AS "entryId",content,COALESCE(metadata->>'heading','') AS heading,COALESCE(metadata->>'parentContent','') AS "parentContent",COALESCE(metadata->>'mode','') AS mode,COALESCE(metadata->>'contextSummary','') AS "contextSummary",EXISTS(SELECT FROM knowledge_chunk_images ci WHERE ci.chunk_id=knowledge_chunks.id) AS "hasImage",1-(embedding <=> $1::vector) AS score FROM knowledge_chunks WHERE knowledge_base_id=$2 AND EXISTS(SELECT FROM knowledge_bases WHERE id=$2 AND embedding_profile_id=$4) ORDER BY embedding <=> $1::vector LIMIT $3`, vectorLiteral(vs[0]), c.Param("id"), in.Limit, pid)
	if err != nil {
		fail(c, 500, "search_error", "检索失败")
		return
	}
	d, _ := rowsJSON(rows)
	ok(c, d)
}

func (a *App) retryFailedTasks(c *gin.Context) {
	tx, err := a.db.Begin(c)
	if err != nil {
		fail(c, 500, "database_error", "重新入队失败")
		return
	}
	defer tx.Rollback(c)
	inbox, err := tx.Exec(c, `UPDATE inbox_tasks t SET status='pending',attempts=0,next_attempt_at=now(),locked_at=NULL,last_error=NULL,updated_at=now()
		FROM messages m WHERE t.message_id=m.id AND t.status='failed' AND t.dismissed_at IS NULL AND m.context_excluded=false`)
	if err != nil {
		fail(c, 500, "database_error", "重新入队失败")
		return
	}
	outbox, err := tx.Exec(c, `UPDATE outbox_tasks t SET status='pending',attempts=0,next_attempt_at=now(),locked_at=NULL,last_error=NULL,updated_at=now()
		FROM messages m WHERE t.message_id=m.id AND t.status='failed' AND t.dismissed_at IS NULL AND (m.event_type<>'HUMAN_REPLY' OR m.handoff_id IS NULL OR EXISTS(SELECT FROM handoffs h WHERE h.id=m.handoff_id AND h.status='processing'))`)
	if err != nil {
		fail(c, 500, "database_error", "重新入队失败")
		return
	}
	documents, err := tx.Exec(c, "UPDATE knowledge_documents SET status='pending',attempts=0,next_attempt_at=now(),last_error=NULL,updated_at=now() WHERE status='failed' AND dismissed_at IS NULL")
	if err == nil && tx.Commit(c) == nil {
		ok(c, gin.H{"queued": inbox.RowsAffected() + outbox.RowsAffected() + documents.RowsAffected()})
		return
	}
	fail(c, 500, "database_error", "重新入队失败")
}

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"ai-bot/backend/internal/config"
	"ai-bot/backend/internal/knowledge"
	"github.com/gin-gonic/gin"
)

func testChunkJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestKnowledgeChunkingAndParentChild(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, dbURL)
	cfg := config.Config{
		DataDir:       t.TempDir(),
		MasterKey:     []byte("0123456789abcdef0123456789abcdef"),
		AdminUsername: "admin",
		AdminPassword: "test-password",
	}
	application, err := New(ctx, cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)

	// 注册一个本地伪造 Embedding 服务器（避免依赖外网）
	embedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		type item struct {
			Embedding []float32 `json:"embedding"`
		}
		data := make([]item, len(body.Input))
		for i, text := range body.Input {
			vec := []float32{1, 0, 0}
			if strings.Contains(text, "退款") {
				vec = []float32{0, 1, 0}
			}
			data[i] = item{Embedding: vec}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(gin.H{"data": data})
	}))
	defer embedSrv.Close()

	var profID, kbID, docID string
	keyEnc, err := application.cipher.Encrypt("sk-test")
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO model_profiles(name, kind, provider, model, base_url, api_key_enc, dimension)
		VALUES('emb-test', 'embedding', 'compatible', 'text-emb', $1, $2, 3)
		RETURNING id::text
	`, embedSrv.URL+"/v1", keyEnc).Scan(&profID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO knowledge_bases(name, description, embedding_profile_id, embedding_model)
		VALUES('智能分段库', '测试', $1, 'text-emb')
		RETURNING id::text
	`, profID).Scan(&kbID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO knowledge_documents(knowledge_base_id, name, storage_key, content_type, size_bytes, status)
		VALUES($1, 'guide.md', 'docs/guide.md', 'text/markdown', 120, 'ready')
		RETURNING id::text
	`, kbID).Scan(&docID); err != nil {
		t.Fatal(err)
	}

	// 1. 测试更新切片策略 + 触发重建
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: kbID}}
	c.Request = httptest.NewRequest("PUT", "/api/knowledge-bases/"+kbID+"/chunk-settings", strings.NewReader(`{
		"chunkSettings":{"mode":"parent_child","parentSize":900,"childSize":180,"childOverlap":20,"prependTitle":true,"cleanWhitespace":true},
		"reindex":true
	}`))
	c.Request.Header.Set("Content-Type", "application/json")
	application.updateKBChunkSettings(c)
	if w.Code != http.StatusOK {
		t.Fatalf("updateKBChunkSettings status=%d body=%s", w.Code, w.Body.String())
	}

	var docStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM knowledge_documents WHERE id=$1", docID).Scan(&docStatus); err != nil || docStatus != "pending" {
		t.Fatalf("expected document status=pending after reindex=true, got %q err=%v", docStatus, err)
	}

	// 2. 测试免费试切预览接口
	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Params = gin.Params{{Key: "id", Value: kbID}}
	sampleBody, _ := json.Marshal(gin.H{
		"fileName": "faq.md",
		"sampleText": "# 退款规则\n" +
			"第一条：如果您误充了会员，请在 24 小时内通过人工台提交工单申请退款。\n" +
			"第二条：退款会在审核通过后的 1 到 3 个工作日原路退回至原支付账户当中，请留意账单通知。\n" +
			"第三条：已经消耗完算力额度的订单暂不支持全额退款，系统会按未消耗比例折算退还余额。",
		"chunkSettings": knowledge.ChunkConfig{
			Mode:            knowledge.ChunkModeParentChild,
			ParentSize:      400,
			ChildSize:       85,
			ChildOverlap:    15,
			PrependTitle:    true,
			CleanWhitespace: true,
		},
	})
	c2.Request = httptest.NewRequest("POST", "/api/knowledge-bases/"+kbID+"/preview-chunks", bytes.NewReader(sampleBody))
	c2.Request.Header.Set("Content-Type", "application/json")
	application.previewKBChunks(c2)
	if w2.Code != http.StatusOK {
		t.Fatalf("previewKBChunks status=%d body=%s", w2.Code, w2.Body.String())
	}
	var prevResp struct {
		Data struct {
			TotalChunks int `json:"totalChunks"`
			ParentCount int `json:"parentCount"`
			Chunks      []struct {
				Content       string `json:"content"`
				ParentContent string `json:"parentContent"`
			} `json:"chunks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &prevResp); err != nil {
		t.Fatal(err)
	}
	if prevResp.Data.TotalChunks < 2 || prevResp.Data.ParentCount < 1 || prevResp.Data.Chunks[0].ParentContent == "" {
		t.Fatalf("unexpected preview output: %+v", prevResp.Data)
	}

	// 3. 测试父子分段检索：命中同一父块下的两个子块时，自动去重并向大模型注入完整父块上下文
	parentFull := "【售后规范】\n完整父块：支持7天无理由退款，且提供专人一对一协助处理。"
	if _, err := pool.Exec(ctx, `
		INSERT INTO knowledge_chunks(knowledge_base_id, document_id, chunk_index, content, embedding, metadata) VALUES
		($1, $2, 0, '子块A：关于退款时间', '[0,1,0]', $3::jsonb),
		($1, $2, 1, '子块B：退款人工协助', '[0,0.95,0.05]', $4::jsonb)
	`, kbID, docID,
		testChunkJSON(map[string]any{"heading": "售后规范", "parentContent": parentFull, "parentIndex": 0, "mode": "parent_child"}),
		testChunkJSON(map[string]any{"heading": "售后规范", "parentContent": parentFull, "parentIndex": 0, "mode": "parent_child"}),
	); err != nil {
		t.Fatal(err)
	}

	promptCtx, hits, err := application.retrieve(context.Background(), []string{kbID}, "我想问退款怎么处理", &queryEmbeddings{})
	if err != nil {
		t.Fatalf("retrieve err: %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("expected parent dedupe to collapse 2 child hits into 1, got %d", len(hits))
	}
	if !strings.Contains(promptCtx, "完整父块：支持7天无理由退款，且提供专人一对一协助处理。") {
		t.Fatalf("expected parentContent injected into LLM prompt context, got: %q", promptCtx)
	}

	// 4. 测试单条切片 CRUD（新增 -> 修改重算向量 -> 删除）
	w3 := httptest.NewRecorder()
	c3, _ := gin.CreateTestContext(w3)
	c3.Params = gin.Params{{Key: "id", Value: kbID}, {Key: "documentId", Value: docID}}
	c3.Request = httptest.NewRequest("POST", "/chunks", strings.NewReader(`{"heading":"手工补充","content":"手工补入的一条退款特例说明。"}`))
	c3.Request.Header.Set("Content-Type", "application/json")
	application.createDocumentChunk(c3)
	if w3.Code != http.StatusCreated {
		t.Fatalf("createDocumentChunk status=%d body=%s", w3.Code, w3.Body.String())
	}
	var createdResp struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w3.Body.Bytes(), &createdResp)
	if createdResp.Data.ID == "" {
		t.Fatalf("missing created chunk id")
	}

	w4 := httptest.NewRecorder()
	c4, _ := gin.CreateTestContext(w4)
	c4.Params = gin.Params{{Key: "id", Value: kbID}, {Key: "documentId", Value: docID}, {Key: "chunkId", Value: createdResp.Data.ID}}
	c4.Request = httptest.NewRequest("PUT", "/chunks/"+createdResp.Data.ID, strings.NewReader(`{"heading":"手工修订","content":"修订后的退款特例说明。"}`))
	c4.Request.Header.Set("Content-Type", "application/json")
	application.updateDocumentChunk(c4)
	if w4.Code != http.StatusOK || !strings.Contains(w4.Body.String(), "修订后的退款特例说明") {
		t.Fatalf("updateDocumentChunk status=%d body=%s", w4.Code, w4.Body.String())
	}

	w5 := httptest.NewRecorder()
	c5, _ := gin.CreateTestContext(w5)
	c5.Params = gin.Params{{Key: "id", Value: kbID}, {Key: "documentId", Value: docID}, {Key: "chunkId", Value: createdResp.Data.ID}}
	c5.Request = httptest.NewRequest("DELETE", "/chunks/"+createdResp.Data.ID, nil)
	application.deleteDocumentChunk(c5)
	if w5.Code != http.StatusOK {
		t.Fatalf("deleteDocumentChunk status=%d body=%s", w5.Code, w5.Body.String())
	}
}

func TestKnowledgeSemanticAndContextualEnrich(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, dbURL)
	cfg := config.Config{
		DataDir:       t.TempDir(),
		MasterKey:     []byte("0123456789abcdef0123456789abcdef"),
		AdminUsername: "admin",
		AdminPassword: "test-password",
	}
	application, err := New(ctx, cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)

	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/embeddings") {
			var body struct {
				Input []string `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			type item struct {
				Index     int       `json:"index"`
				Embedding []float32 `json:"embedding"`
			}
			data := make([]item, len(body.Input))
			for i, text := range body.Input {
				if strings.Contains(text, "接口") || strings.Contains(text, "鉴权") || strings.Contains(text, "密钥") {
					data[i] = item{Index: i, Embedding: []float32{0, 1, 0}}
				} else {
					data[i] = item{Index: i, Embedding: []float32{1, 0, 0}}
				}
			}
			_ = json.NewEncoder(w).Encode(gin.H{"data": data})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/chat/completions") {
			var body struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			prompt := ""
			if len(body.Messages) > 0 {
				prompt = body.Messages[len(body.Messages)-1].Content
			}
			count := strings.Count(prompt, "--- 片段 ")
			if count < 1 {
				count = 1
			}
			sums := make([]string, count)
			for i := 0; i < count; i++ {
				sums[i] = fmt.Sprintf("第%d段描述核心规则与适用背景说明", i+1)
			}
			rawArr, _ := json.Marshal(sums)
			_ = json.NewEncoder(w).Encode(gin.H{
				"choices": []gin.H{{"message": gin.H{"content": string(rawArr)}}},
				"usage":   gin.H{"prompt_tokens": 20, "completion_tokens": 12},
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer aiSrv.Close()

	keyEnc, err := application.cipher.Encrypt("sk-test")
	if err != nil {
		t.Fatal(err)
	}
	var embID, chatID, kbID string
	if err := pool.QueryRow(ctx, `
		INSERT INTO model_profiles(name, kind, provider, model, base_url, api_key_enc, dimension, enabled)
		VALUES('emb-sem', 'embedding', 'compatible', 'text-emb', $1, $2, 3, true)
		RETURNING id::text
	`, aiSrv.URL+"/v1", keyEnc).Scan(&embID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO model_profiles(name, kind, provider, model, base_url, api_key_enc, enabled, is_default)
		VALUES('chat-ctx', 'chat', 'compatible', 'gpt-ctx', $1, $2, true, true)
		RETURNING id::text
	`, aiSrv.URL+"/v1", keyEnc).Scan(&chatID); err != nil {
		t.Fatal(err)
	}

	chunkCfg := knowledge.ChunkConfig{
		Mode:                knowledge.ChunkModeSemantic,
		ChunkSize:           500,
		SemanticThreshold:   75,
		PrependTitle:        false,
		CleanWhitespace:     true,
		ContextualEnrich:    true,
		ContextualProfileID: chatID,
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO knowledge_bases(name, description, embedding_profile_id, embedding_model, chunk_settings)
		VALUES('AI语义库', '测试', $1, 'text-emb', $2::jsonb)
		RETURNING id::text
	`, embID, testChunkJSON(chunkCfg)).Scan(&kbID); err != nil {
		t.Fatal(err)
	}

	sampleDoc := "用户购买基础版算力包后七天内未消耗任何额度可申请全额退款。审核通过后退款会在一至三个工作日原路返回到您的原支付账户。如果支付超过四十八小时仍未收到退款通知，请联系人工客服核对订单号。" +
		"当调用开放接口返回四零一未授权状态码时请检查鉴权请求头配置。您需要确认请求头中是否完整携带了有效的访问令牌密钥并检查过期时间。若刷新密钥后依然接口报错建议重新签发应用凭证再试。"

	// 1. 测试 previewKBChunks 开启 runAI 真实语义断点切分 + AI 上下文增强
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: kbID}}
	c.Request = httptest.NewRequest("POST", "/api/knowledge-bases/"+kbID+"/preview-chunks", strings.NewReader(testChunkJSON(gin.H{
		"fileName":      "mixed.txt",
		"sampleText":    sampleDoc,
		"chunkSettings": chunkCfg,
		"runAI":         true,
	})))
	c.Request.Header.Set("Content-Type", "application/json")
	application.previewKBChunks(c)
	if w.Code != http.StatusOK {
		t.Fatalf("previewKBChunks status=%d body=%s", w.Code, w.Body.String())
	}
	var prev struct {
		Data struct {
			TotalChunks int `json:"totalChunks"`
			AiApplied   struct {
				Semantic   bool `json:"semantic"`
				Contextual bool `json:"contextual"`
			} `json:"aiApplied"`
			Chunks []struct {
				Content        string `json:"content"`
				Mode           string `json:"mode"`
				ContextSummary string `json:"contextSummary"`
			} `json:"chunks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &prev); err != nil {
		t.Fatal(err)
	}
	if prev.Data.TotalChunks < 2 || !prev.Data.AiApplied.Semantic || !prev.Data.AiApplied.Contextual {
		t.Fatalf("expected >=2 semantic+contextual chunks, got %+v raw=%s", prev.Data, w.Body.String())
	}
	if prev.Data.Chunks[0].ContextSummary == "" || !strings.Contains(prev.Data.Chunks[0].Content, "【AI 上下文】") {
		t.Fatalf("expected AI context summary prepended in preview: %+v", prev.Data.Chunks[0])
	}

	// 2. 测试真实文档 worker 入库 + listDocumentChunks 返回 contextSummary
	storageKey, err := application.files.Save(ctx, "mixed.txt", []byte(sampleDoc))
	if err != nil {
		t.Fatal(err)
	}
	var docID string
	if err := pool.QueryRow(ctx, `
		INSERT INTO knowledge_documents(knowledge_base_id, name, storage_key, content_type, size_bytes, status)
		VALUES($1, 'mixed.txt', $2, 'text/plain', $3, 'pending')
		RETURNING id::text
	`, kbID, storageKey, len(sampleDoc)).Scan(&docID); err != nil {
		t.Fatal(err)
	}
	if err := application.processDocument(ctx); err != nil {
		t.Fatalf("processDocument err: %v", err)
	}

	w2 := httptest.NewRecorder()
	c2, _ := gin.CreateTestContext(w2)
	c2.Params = gin.Params{{Key: "id", Value: kbID}, {Key: "documentId", Value: docID}}
	c2.Request = httptest.NewRequest("GET", "/chunks", nil)
	application.listDocumentChunks(c2)
	if w2.Code != http.StatusOK {
		t.Fatalf("listDocumentChunks status=%d body=%s", w2.Code, w2.Body.String())
	}
	var listed struct {
		Data []struct {
			Content        string `json:"content"`
			Mode           string `json:"mode"`
			ContextSummary string `json:"contextSummary"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w2.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Data) < 2 || listed.Data[0].ContextSummary == "" || listed.Data[0].Mode != knowledge.ChunkModeSemantic {
		t.Fatalf("expected stored semantic chunks with contextSummary, got %+v", listed.Data)
	}
}

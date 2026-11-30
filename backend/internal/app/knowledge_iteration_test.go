package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/config"
)

func TestKnowledgeAutoOverwriteAndRevisionHistory(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL not configured")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, databaseURL)

	reconcileAction := "update"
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
				vec := []float32{0.1, 0.9, 0}
				if strings.Contains(text, "claude-4") || strings.Contains(text, "Claude 4") {
					vec = []float32{0.98, 0.14, 0}
				}
				data[i] = item{Index: i, Embedding: vec}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			return
		}

		bodyBytes, _ := io.ReadAll(r.Body)
		bodyStr := string(bodyBytes)
		// 1. Knowledge reconcile call
		if strings.Contains(bodyStr, "知识库迭代与冲突裁决助手") {
			var parsed struct {
				Messages []struct {
					Role, Content string
				} `json:"messages"`
			}
			_ = json.Unmarshal(bodyBytes, &parsed)
			var userContent string
			for _, m := range parsed.Messages {
				if m.Role == "user" {
					userContent = m.Content
				}
			}
			var in struct {
				NewKnowledge struct {
					Question string `json:"question"`
					Answer   string `json:"answer"`
				} `json:"newKnowledge"`
				ExistingEntries []struct {
					ID       string `json:"id"`
					Question string `json:"question"`
				} `json:"existingEntries"`
			}
			_ = json.Unmarshal([]byte(userContent), &in)
			targetID := ""
			if len(in.ExistingEntries) > 0 {
				targetID = in.ExistingEntries[0].ID
			}
			resp := map[string]any{
				"action":        reconcileAction,
				"targetEntryId": targetID,
				"question":      "claude-4 模型现在可以用吗？",
				"aliases":       []string{"Claude 4 能用吗"},
				"answer":        in.NewKnowledge.Answer,
				"reason":        "模型状态从不可用更新为可用，覆盖旧答案",
			}
			if reconcileAction == "skip" {
				resp["reason"] = "已有问答已包含相同最新状态"
			}
			raw, _ := json.Marshal(resp)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": string(raw)}}},
			})
			return
		}

		// 2. Staff mining call
		resp := map[string]any{
			"reusable":   true,
			"question":   "claude-4 模型现在可以用吗？",
			"aliases":    []string{"claude-4 可用性"},
			"answer":     "现在已经恢复正常，可以直接调用 claude-4 了。",
			"confidence": 0.92,
		}
		if strings.Contains(bodyStr, "依然不可用") {
			resp["answer"] = "目前 claude-4 暂不可用。"
		}
		raw, _ := json.Marshal(resp)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": string(raw)}}},
		})
	}))
	defer aiSrv.Close()

	cfg := config.Config{
		DataDir:          t.TempDir(),
		MasterKey:        []byte("0123456789abcdef0123456789abcdef"),
		AdminUsername:    "admin",
		AdminPassword:    "test-password",
		AIRequestTimeout: 10 * time.Second,
	}
	a, err := New(ctx, cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	secret, err := a.cipher.Encrypt("sk-test")
	if err != nil {
		t.Fatal(err)
	}

	var chatPID, embPID, kbID, botID, convID string
	if err := pool.QueryRow(ctx, `INSERT INTO model_profiles(name,provider,kind,base_url,api_key_enc,model,enabled) VALUES('aux','compatible','chat',$1,$2,'gpt-test',true) RETURNING id::text`, aiSrv.URL+"/v1", secret).Scan(&chatPID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO model_profiles(name,provider,kind,base_url,api_key_enc,model,dimension,enabled) VALUES('emb','compatible','embedding',$1,$2,'emb-test',3,true) RETURNING id::text`, aiSrv.URL+"/v1", secret).Scan(&embPID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO knowledge_bases(name,embedding_profile_id,embedding_model) VALUES('FAQ库',$1,'emb-test') RETURNING id::text`, embPID).Scan(&kbID); err != nil {
		t.Fatal(err)
	}

	s := agent.DefaultSettings()
	s.AuxChatProfileID = chatPID
	s.EmbeddingProfileID = embPID
	s.LearningKnowledgeBaseID = kbID
	s.AutoPublishStaff = false // 关闭自动新增，只验证自动覆盖开启时仍可原地覆盖更新
	s.AutoOverwriteKnowledge = true
	sRaw, _ := json.Marshal(s)
	if _, err := pool.Exec(ctx, `INSERT INTO system_settings(key,value) VALUES('agent_settings',$1::jsonb) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(sRaw)); err != nil {
		t.Fatal(err)
	}

	if err := pool.QueryRow(ctx, `INSERT INTO bots(name,app_id,app_secret_enc,enabled) VALUES('bot','app1',$1,true) RETURNING id::text`, secret).Scan(&botID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO conversations(channel,bot_id,type,platform_id,name,enabled) VALUES('qq',$1,'group','g-iter','迭代测试群',true) RETURNING id::text`, botID).Scan(&convID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO conversation_members(conversation_id,platform_user_id,display_name,is_staff) VALUES($1,'staff-1','客服小张',true)`, convID); err != nil {
		t.Fatal(err)
	}

	// Step 1: 昨天客服入库的旧问答（v1：暂不可用）并建立向量索引
	entryID, err := a.createEntry(ctx, kbID, "claude-4 模型可以用吗？", []string{"claude-4 支持吗"}, "昨天暂时还不能用，通道维护中。", "staff", nil, "", replyImage{})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.jobIndexEntry(ctx, entryID); err != nil {
		t.Fatal(err)
	}

	// 制造一条历史消息（用户问 + 今天客服答复可用）
	baseTime := time.Now().Add(-2 * time.Minute)
	if _, err := pool.Exec(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,event_type,platform_message_id,sender_id,sender_name,content,status,event_at,created_at)
		VALUES('qq',$1,$2,'inbound','GROUP_MESSAGE_CREATE','u-q-1','user-1','群友A','claude-4 现在能用了吗？','received',$3,$3)`, botID, convID, baseTime); err != nil {
		t.Fatal(err)
	}
	var staffMsgID string
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,event_type,platform_message_id,sender_id,sender_name,content,status,event_at,created_at)
		VALUES('qq',$1,$2,'inbound','GROUP_MESSAGE_CREATE','s-a-1','staff-1','客服小张','今天已经恢复正常，claude-4 可以直接用了。','received',$3,$3) RETURNING id::text`, botID, convID, baseTime.Add(5*time.Second)).Scan(&staffMsgID); err != nil {
		t.Fatal(err)
	}

	// Step 2: 触发客服回答学习，验证自动覆盖同一条目而非新增第二条
	if err := a.mineStaffAnswer(ctx, staffMsgID, true); err != nil {
		t.Fatal(err)
	}
	var totalEntries int
	var curAns string
	var version int
	var histRaw []byte
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_entries WHERE knowledge_base_id=$1`, kbID).Scan(&totalEntries); err != nil || totalEntries != 1 {
		t.Fatalf("expected 1 entry after overwrite, got %d (err=%v)", totalEntries, err)
	}
	if err := pool.QueryRow(ctx, `SELECT answer,version,revision_history FROM knowledge_entries WHERE id=$1`, entryID).Scan(&curAns, &version, &histRaw); err != nil {
		t.Fatal(err)
	}
	if version != 2 || !strings.Contains(curAns, "恢复正常") {
		t.Fatalf("expected version=2 and updated answer, got version=%d answer=%q", version, curAns)
	}
	var history []entryRevision
	if err := json.Unmarshal(histRaw, &history); err != nil || len(history) != 1 || history[0].Version != 1 || !strings.Contains(history[0].Answer, "还不能用") {
		t.Fatalf("unexpected revision_history: %s (err=%v)", string(histRaw), err)
	}

	// 运行后台 index_entry 任务后，确认检索结果是最新答案且带更新时间标记
	for i := 0; i < 4; i++ {
		_ = a.processAgentJob(ctx)
	}
	promptKB, hits, err := a.retrieve(ctx, []string{kbID}, "claude-4 现在可以用吗", &queryEmbeddings{})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || !strings.Contains(promptKB, "恢复正常") || !strings.Contains(promptKB, "更新于 ") || strings.Contains(promptKB, "还不能用") {
		t.Fatalf("unexpected retrieved context after overwrite: hits=%d ctx=%q", len(hits), promptKB)
	}

	// Step 3: 客服重复回答相同状态且 AI 判 skip 时，不新增重复候选
	reconcileAction = "skip"
	var staffMsgID2 string
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,event_type,platform_message_id,sender_id,sender_name,content,status,event_at,created_at)
		VALUES('qq',$1,$2,'inbound','GROUP_MESSAGE_CREATE','s-a-2','staff-1','客服小张','刚确认过确实已经可以用了。','received',$3,$3) RETURNING id::text`, botID, convID, baseTime.Add(20*time.Second)).Scan(&staffMsgID2); err != nil {
		t.Fatal(err)
	}
	if err := a.mineStaffAnswer(ctx, staffMsgID2, true); err != nil {
		t.Fatal(err)
	}
	var candCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_candidates`).Scan(&candCount); err != nil || candCount != 1 {
		t.Fatalf("expected duplicate skip to leave candidate count at 1, got %d", candCount)
	}

	// Step 4: 审核弹窗选择 mergeAction="create" 时，可强制新建条目而不覆盖
	candID, err := insertCandidateWithMerge(ctx, pool, kbID, "claude-4 限流怎么办", nil, "切换分组即可。", "manual", nil, 0.9, replyImage{}, knowledgeReconcileResult{
		Action:        "update",
		TargetEntryID: entryID,
		Reason:        "测试候选",
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Router())
	defer srv.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	requestJSON(t, client, http.MethodPost, srv.URL+"/api/auth/login", map[string]any{"username": "admin", "password": "test-password"}, http.StatusOK)

	resp := dataMap(t, requestJSON(t, client, http.MethodPost, srv.URL+"/api/knowledge/candidates/"+candID+"/approve", map[string]any{
		"knowledgeBaseId": kbID,
		"question":        "claude-4 限流怎么办",
		"aliases":         []string{},
		"answer":          "请切换到备用分组重试。",
		"mergeAction":     "create",
	}, http.StatusOK))
	if resp["entryId"] == entryID {
		t.Fatalf("expected mergeAction=create to insert a new entry instead of overwriting %s", entryID)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM knowledge_entries WHERE knowledge_base_id=$1`, kbID).Scan(&totalEntries); err != nil || totalEntries != 2 {
		t.Fatalf("expected 2 entries after forced create, got %d", totalEntries)
	}
}

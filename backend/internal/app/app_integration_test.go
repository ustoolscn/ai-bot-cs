package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-bot/backend/internal/config"
	database "ai-bot/backend/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMVPPostgresPgvectorEndToEnd(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := newIntegrationSchema(t, ctx, databaseURL)

	setTestReplyQuietSecond(t, ctx, pool)
	mock := newUpstreamMock(t)
	defer mock.Close()

	cfg := config.Config{
		DataDir:          t.TempDir(),
		MasterKey:        []byte("0123456789abcdef0123456789abcdef"),
		AdminUsername:    "admin",
		AdminPassword:    "integration-password",
		QQAPIBaseURL:     mock.URL,
		QQTokenURL:       mock.URL + "/token",
		CookieSecure:     false,
		WorkerPoll:       10 * time.Millisecond,
		AIRequestTimeout: 10 * time.Second,
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	application, err := New(ctx, cfg, pool, logger)
	if err != nil {
		t.Fatalf("create app: %v", err)
	}
	imageServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	}))
	t.Cleanup(imageServer.Close)
	application.imageHTTP = imageServer.Client()

	workerCtx, stopWorkers := context.WithCancel(context.Background())
	workersDone := make(chan struct{})
	go func() {
		defer close(workersDone)
		application.RunWorkers(workerCtx)
	}()
	t.Cleanup(func() {
		stopWorkers()
		select {
		case <-workersDone:
		case <-time.After(3 * time.Second):
			t.Error("workers did not stop")
		}
	})

	server := httptest.NewServer(application.Router())
	t.Cleanup(server.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}

	login := requestJSON(t, client, http.MethodPost, server.URL+"/api/auth/login", map[string]any{
		"username": "admin", "password": "integration-password",
	}, http.StatusOK)
	if dataMap(t, login)["username"] != "admin" {
		t.Fatalf("unexpected login response: %s", login)
	}
	requestJSON(t, client, http.MethodGet, server.URL+"/api/auth/me", nil, http.StatusOK)

	t.Run("discover draft and saved models", func(t *testing.T) {
		profiles := server.URL + "/api/model-profiles"
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/v1/models" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			}
			if r.Header.Get("Authorization") != "Bearer discovery-key" {
				http.Error(w, r.Header.Get("Authorization"), http.StatusUnauthorized)
				return
			}
			io.WriteString(w, `{"data":[{"id":"new/custom-model"},{"id":"new/custom-model"},{"id":"embedding-v3"}]}`)
		}))
		defer upstream.Close()
		input := map[string]any{"provider": "compatible", "baseUrl": upstream.URL + "/v1/", "apiKey": "discovery-key"}
		checkModels := func(in map[string]any) {
			t.Helper()
			ids := dataSlice(t, requestJSON(t, client, "POST", profiles+"/discover", in, 200))
			if len(ids) != 2 || ids[0] != "new/custom-model" || ids[1] != "embedding-v3" {
				t.Fatal(ids)
			}
		}
		checkModels(input)
		input["kind"], input["name"], input["model"], input["enabled"] = "chat", "Discovery", "manual-id", false
		id := createdID(t, requestJSON(t, client, "POST", profiles, input, 200))
		defer requestJSON(t, client, "DELETE", profiles+"/"+id, nil, 200)
		checkModels(map[string]any{"profileId": id})
		requestJSON(t, client, "POST", profiles+"/discover", map[string]any{"profileId": id, "baseUrl": upstream.URL + "/other"}, 400)
		result := requestJSON(t, client, "POST", profiles+"/discover", map[string]any{"profileId": id, "apiKey": "wrong-secret"}, 502)
		assertSecretNotReturned(t, result, "wrong-secret")
	})

	t.Run("official profile defaults, saved key and search diagnostics", func(t *testing.T) {
		profiles := server.URL + "/api/model-profiles"
		presets := dataSlice(t, requestJSON(t, client, "GET", server.URL+"/api/model-provider-presets", nil, 200))
		if len(presets) < 2 {
			t.Fatalf("missing presets: %v", presets)
		}
		const key = "official-test-key"
		id := createdID(t, requestJSON(t, client, "POST", profiles, map[string]any{"provider": "deepseek", "apiKey": key}, 200))
		defer requestJSON(t, client, "DELETE", profiles+"/"+id, nil, 200)
		raw := requestJSON(t, client, "GET", profiles, nil, 200)
		assertSecretNotReturned(t, raw, key)
		saved := object(t, dataSlice(t, raw)[0])
		if saved["provider"] != "deepseek" || saved["webSearchMode"] != "deepseek" || saved["model"] != "deepseek-flash" || saved["hasApiKey"] != true {
			t.Fatal(saved)
		}
		requestJSON(t, client, "PUT", profiles+"/"+id, map[string]any{"provider": "deepseek", "model": "custom-flash", "enabled": false}, 200)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+key {
				t.Error("saved key missing")
			}
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload["model"] != "custom-flash" {
				t.Errorf("invalid payload: %v %v", payload, err)
			}
			io.WriteString(w, `{"choices":[{"message":{"content":"news","annotations":[{"type":"url_citation","url_citation":{"url":"https://example.com/news","title":"News"}}]}}]}`)
		}))
		defer upstream.Close()
		if _, err := pool.Exec(ctx, "UPDATE model_profiles SET base_url=$1 WHERE id=$2", upstream.URL, id); err != nil {
			t.Fatal(err)
		}
		result := dataMap(t, requestJSON(t, client, "POST", profiles+"/"+id+"/test", map[string]bool{"webSearch": true}, 200))
		if result["searched"] != true || len(result["searchQueries"].([]any)) != 0 || len(result["sources"].([]any)) != 1 {
			t.Fatal(result)
		}
		if _, err := pool.Exec(ctx, "UPDATE model_profiles SET web_search_mode='disabled' WHERE id=$1", id); err != nil {
			t.Fatal(err)
		}
		requestJSON(t, client, "POST", profiles+"/"+id+"/test", map[string]bool{"webSearch": true}, 400)
	})

	const chatAPIKey = "chat-secret-key-that-must-not-leak"
	chatID := createdID(t, requestJSON(t, client, http.MethodPost, server.URL+"/api/model-profiles", map[string]any{
		"name": "集成测试对话模型", "kind": "chat", "baseUrl": mock.URL + "/v1",
		"apiKey": chatAPIKey, "model": "mock-chat", "enabled": true, "isDefault": true, "webSearchMode": "qwen", "reasoningEffort": "medium",
	}, http.StatusOK))

	const embeddingAPIKey = "embedding-secret-key-that-must-not-leak"
	embeddingID := createdID(t, requestJSON(t, client, http.MethodPost, server.URL+"/api/model-profiles", map[string]any{
		"name": "集成测试向量模型", "kind": "embedding", "baseUrl": mock.URL + "/v1",
		"apiKey": embeddingAPIKey, "model": "mock-embedding", "dimension": 3,
		"enabled": true, "isDefault": true,
	}, http.StatusOK))

	const botSecret = "qq-bot-secret-that-must-not-leak"
	botID := createdID(t, requestJSON(t, client, http.MethodPost, server.URL+"/api/bots", map[string]any{
		"name": "集成测试机器人", "appId": "qq-app-id", "appSecret": botSecret,
		"modelProfileId": chatID, "enabled": true,
	}, http.StatusCreated))

	modelsJSON := requestJSON(t, client, http.MethodGet, server.URL+"/api/model-profiles", nil, http.StatusOK)
	assertSecretNotReturned(t, modelsJSON, chatAPIKey, embeddingAPIKey)
	for _, item := range dataSlice(t, modelsJSON) {
		m := object(t, item)
		if _, exists := m["apiKey"]; exists {
			t.Fatalf("model API returned apiKey: %s", modelsJSON)
		}
		if m["hasApiKey"] != true {
			t.Fatalf("model API did not expose the safe hasApiKey flag: %s", modelsJSON)
		}
	}
	botsJSON := requestJSON(t, client, http.MethodGet, server.URL+"/api/bots", nil, http.StatusOK)
	assertSecretNotReturned(t, botsJSON, botSecret)
	for _, item := range dataSlice(t, botsJSON) {
		m := object(t, item)
		if _, exists := m["appSecret"]; exists {
			t.Fatalf("bot API returned appSecret: %s", botsJSON)
		}
		if m["hasSecret"] != true {
			t.Fatalf("bot API did not expose the safe hasSecret flag: %s", botsJSON)
		}
	}

	kbID := createdID(t, requestJSON(t, client, http.MethodPost, server.URL+"/api/knowledge-bases", map[string]any{
		"name": "售后知识库", "description": "集成测试资料", "embeddingProfileId": embeddingID,
	}, http.StatusCreated))
	documentID := uploadDocument(t, client, server.URL+"/api/knowledge-bases/"+kbID+"/documents", "refund.md",
		"# 退款政策\n\n用户付款后七天内可以申请无理由退款。退款申请由售后团队审核。")
	eventually(t, 8*time.Second, "document indexed", func() (bool, error) {
		var status string
		var chunks int
		err := pool.QueryRow(ctx, `SELECT d.status,count(c.id) FROM knowledge_documents d LEFT JOIN knowledge_chunks c ON c.document_id=d.id WHERE d.id=$1 GROUP BY d.id`, documentID).Scan(&status, &chunks)
		return status == "ready" && chunks > 0, err
	})

	if _, err := pool.Exec(ctx, "INSERT INTO conversations(channel,bot_id,platform_id,type,trigger_mode) VALUES('qq',$1,'group-open-id','group','mention_only')", botID); err != nil {
		t.Fatal(err)
	}
	ordinaryBody := qqEventBody(t, "event-ordinary", "GROUP_MESSAGE_CREATE", "message-ordinary", "今天的普通群消息只应作为上下文")
	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, ordinaryBody)

	var conversationID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM conversations WHERE bot_id=$1 AND platform_id='group-open-id'`, botID).Scan(&conversationID); err != nil {
		t.Fatalf("ordinary message did not create conversation: %v", err)
	}
	var ordinaryInbox int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM inbox_tasks t JOIN messages m ON m.id=t.message_id WHERE m.platform_message_id='message-ordinary'`).Scan(&ordinaryInbox); err != nil {
		t.Fatal(err)
	}
	if ordinaryInbox != 0 || mock.ChatCount() != 0 || mock.QQSendCount() != 0 {
		t.Fatalf("ordinary mention-only message triggered a reply: inbox=%d chat=%d sends=%d", ordinaryInbox, mock.ChatCount(), mock.QQSendCount())
	}

	requestJSON(t, client, http.MethodPut, server.URL+"/api/conversations/"+conversationID, map[string]any{
		"name": "测试群", "triggerMode": "mention_only", "systemPrompt": "你是售后助手。",
		"chatProfileId": chatID, "enabled": true, "contextLimit": 20,
		"knowledgeBaseIds": []string{kbID},
	}, http.StatusOK)

	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, qqEventBody(t, "first-question", "GROUP_AT_MESSAGE_CREATE", "first-piece", "我买了一个套餐"))
	var lastEvent map[string]any
	if err := json.Unmarshal(qqEventBody(t, "event-mention", "GROUP_MESSAGE_CREATE", "message-mention", "退款期限是多久？"), &lastEvent); err != nil {
		t.Fatal(err)
	}
	lastEvent["d"].(map[string]any)["message_scene"] = map[string]any{"ext": []string{"msg_idx=ref-final"}}
	mentionBody, _ := json.Marshal(lastEvent)
	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, mentionBody)
	eventually(t, 8*time.Second, "RAG answer delivered to QQ", func() (bool, error) {
		var sent int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox_tasks WHERE status='sent'`).Scan(&sent)
		if err != nil || (sent == 1 && mock.QQSendCount() == 1) {
			return sent == 1 && mock.QQSendCount() == 1, err
		}
		var inboxStatus, outboxStates string
		_ = pool.QueryRow(ctx, `SELECT COALESCE(max(status),'') FROM inbox_tasks`).Scan(&inboxStatus)
		_ = pool.QueryRow(ctx, `SELECT COALESCE(string_agg(m.event_type||':'||t.status||':'||COALESCE(t.last_error,''),',' ORDER BY t.created_at),'') FROM outbox_tasks t JOIN messages m ON m.id=t.message_id`).Scan(&outboxStates)
		return false, fmt.Errorf("sent=%d sends=%d inbox=%s outbox=%s", sent, mock.QQSendCount(), inboxStatus, outboxStates)
	})

	chatRequests := mainChatRequests(mock.ChatRequests())
	if len(chatRequests) != 1 {
		t.Fatalf("expected one chat request, got %d", len(chatRequests))
	}
	chatPayload := string(chatRequests[0])
	for _, expected := range []string{"七天内可以申请无理由退款", "今天的普通群消息只应作为上下文", `我买了一个套餐\n退款期限是多久`, `"enable_search":true`, `"reasoning_effort":"medium"`} {
		if !strings.Contains(chatPayload, expected) {
			t.Fatalf("chat prompt is missing %q: %s", expected, chatPayload)
		}
	}

	sends := mock.QQSends()
	if len(sends) != 1 {
		t.Fatalf("expected final reply only, got %d", len(sends))
	}
	body := sends[0].Body
	md, _ := body["markdown"].(map[string]any)
	_, hasReference := body["message_reference"]
	if hasReference || body["msg_id"] != "message-mention" || body["msg_type"] != float64(2) || !strings.Contains(fmt.Sprint(md["content"]), "根据知识库，退款期限是七天。") || !strings.Contains(fmt.Sprint(md["content"]), "qqbot-at-user") {
		t.Fatalf("unexpected final reply: %#v", body)
	}
	if mock.QQRetractionCount() != 0 {
		t.Fatal("unexpected placeholder retraction")
	}

	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, mentionBody)
	time.Sleep(250 * time.Millisecond)
	if len(mainChatRequests(mock.ChatRequests())) != 1 || mock.QQSendCount() != 1 {
		t.Fatalf("duplicate event was processed again: chats=%d sends=%d", mock.ChatCount(), mock.QQSendCount())
	}
	var webhookEvents, inboundMessages, agentRuns, outboundMessages int
	if err := pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM webhook_events WHERE platform_event_id='event-mention'),
		(SELECT count(*) FROM messages WHERE platform_message_id='message-mention'),
		(SELECT count(*) FROM agent_runs r JOIN messages m ON m.id=r.message_id WHERE m.platform_message_id='message-mention'),
		(SELECT count(*) FROM messages WHERE direction='outbound' AND reply_to_message_id='message-mention')`).Scan(&webhookEvents, &inboundMessages, &agentRuns, &outboundMessages); err != nil {
		t.Fatal(err)
	}
	if webhookEvents != 1 || inboundMessages != 1 || agentRuns != 1 || outboundMessages != 1 {
		t.Fatalf("idempotency counts are wrong: events=%d inbound=%d runs=%d outbound=%d", webhookEvents, inboundMessages, agentRuns, outboundMessages)
	}

	requestJSON(t, client, http.MethodPut, server.URL+"/api/conversations/"+conversationID, map[string]any{
		"name": "测试群", "triggerMode": "always", "systemPrompt": "你是售后助手。",
		"chatProfileId": chatID, "enabled": true, "contextLimit": 20,
		"knowledgeBaseIds": []string{kbID},
	}, http.StatusOK)
	alwaysBody := qqEventBody(t, "event-always", "GROUP_MESSAGE_CREATE", "message-always", "普通消息也需要回复")
	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, alwaysBody)
	eventually(t, 8*time.Second, "always mode ordinary message delivered", func() (bool, error) {
		var sent int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox_tasks WHERE status='sent'`).Scan(&sent)
		return sent == 2 && mock.QQSendCount() == 2 && mock.QQRetractionCount() == 0, err
	})

	mock.SetNextChatContent("这是图片回复。\n![结果](" + imageServer.URL + "/result.png)")
	imageBody := qqImageEventBody(t, "event-image", "message-image", "请识别这张图片", imageServer.URL+"/question.png")
	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, imageBody)
	eventually(t, 8*time.Second, "image answer delivered to QQ", func() (bool, error) {
		var sent int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox_tasks WHERE status='sent'`).Scan(&sent)
		return sent == 3 && len(mainChatRequests(mock.ChatRequests())) == 3 && mock.QQSendCount() == 3 && mock.QQRetractionCount() == 0, err
	})
	var sawImageDecision bool
	for _, r := range mock.ChatRequests() {
		if bytes.Contains(r, []byte("判断这条群消息")) && bytes.Contains(r, []byte("data:image/png;base64,")) {
			sawImageDecision = true
		}
	}
	if !sawImageDecision {
		t.Fatal("smart reply decision did not receive the image")
	}
	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, qqEventBody(t, "event-image-at-copy", "GROUP_AT_MESSAGE_CREATE", "message-image", "请识别这张图片"))
	var retained bool
	if err := pool.QueryRow(ctx, `SELECT parts @> '[{"type":"image"}]'::jsonb FROM messages WHERE platform_message_id='message-image'`).Scan(&retained); err != nil || !retained {
		t.Fatalf("duplicate QQ event removed original image: %v", err)
	}
	imageChatPayload := string(mainChatRequests(mock.ChatRequests())[2])
	if !strings.Contains(imageChatPayload, `"type":"image_url"`) || !strings.Contains(imageChatPayload, `"url":"data:image/png;base64,`) {
		t.Fatalf("image was not sent to the multimodal model: %s", imageChatPayload)
	}
	imageSend := mock.QQSends()[2]
	if imageSend.Body["msg_type"] != float64(7) || imageSend.Body["msg_id"] != "message-image" || imageSend.Body["msg_seq"] != float64(1) {
		t.Fatalf("unexpected QQ image message: %#v", imageSend.Body)
	}
	if strings.Contains(fmt.Sprint(imageSend.Body["content"]), "](") || mock.QQUploadCount() != 1 {
		t.Fatalf("expected native image with plain caption: %#v", imageSend.Body)
	}
	var imageMessageID, imageAnswerID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM messages WHERE platform_message_id='message-image'`).Scan(&imageMessageID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT id::text FROM messages WHERE direction='outbound' AND reply_to_message_id='message-image' ORDER BY created_at DESC LIMIT 1`).Scan(&imageAnswerID); err != nil {
		t.Fatal(err)
	}
	imageDetail := requestJSON(t, client, http.MethodGet, server.URL+"/api/messages/"+imageMessageID, nil, http.StatusOK)
	if !bytes.Contains(imageDetail, []byte(`"previewUrl":"/api/messages/`+imageMessageID+`/attachments/1"`)) || !bytes.Contains(imageDetail, []byte(`"previewUrl":"/api/messages/`+imageAnswerID+`/attachments/0"`)) || bytes.Contains(imageDetail, []byte(`storageKey`)) {
		t.Fatalf("message detail did not expose safe image previews: %s", imageDetail)
	}
	imagePreview := requestBytes(t, client, http.MethodGet, server.URL+"/api/messages/"+imageMessageID+"/attachments/1", http.StatusOK)
	if !bytes.Equal(imagePreview, testPNG) {
		t.Fatalf("unexpected cached image response: %x", imagePreview)
	}

	conversationsJSON := requestJSON(t, client, http.MethodGet, server.URL+"/api/conversations", nil, http.StatusOK)
	if !bytes.Contains(conversationsJSON, []byte(`"name":"测试群"`)) || !bytes.Contains(conversationsJSON, []byte(`"hasFullMessageEvents":true`)) || !bytes.Contains(conversationsJSON, []byte(`"messageCount":`)) || !bytes.Contains(conversationsJSON, []byte(`"memberCount":`)) {
		t.Fatalf("conversation list is missing friendly name or statistics: %s", conversationsJSON)
	}
	overviewJSON := requestJSON(t, client, http.MethodGet, server.URL+"/api/system/overview", nil, http.StatusOK)
	if !bytes.Contains(overviewJSON, []byte(`"pipelines":[{`)) || !bytes.Contains(overviewJSON, []byte(`"contextLabel":"构建"`)) || !bytes.Contains(overviewJSON, []byte(`"totalEvents":`)) || !bytes.Contains(overviewJSON, []byte(`"successful":`)) {
		t.Fatalf("overview is missing operational data: %s", overviewJSON)
	}

	var mentionMessageID string
	if err := pool.QueryRow(ctx, `SELECT id::text FROM messages WHERE platform_message_id='message-mention'`).Scan(&mentionMessageID); err != nil {
		t.Fatal(err)
	}
	messagesJSON := requestJSON(t, client, http.MethodGet, server.URL+"/api/messages", nil, http.StatusOK)
	if bytes.Contains(messagesJSON, []byte("今天的普通群消息只应作为上下文")) || !bytes.Contains(messagesJSON, []byte("退款期限是多久")) || !bytes.Contains(messagesJSON, []byte(`"inputTokens":`)) {
		t.Fatalf("message list should contain only triggered records with real usage: %s", messagesJSON)
	}
	messageDetail := requestJSON(t, client, http.MethodGet, server.URL+"/api/messages/"+mentionMessageID, nil, http.StatusOK)
	if !bytes.Contains(messageDetail, []byte(`"answer":"根据知识库，退款期限是七天。"`)) || bytes.Contains(messageDetail, []byte(`"answer":"👀"`)) || !bytes.Contains(messageDetail, []byte("七天内可以申请无理由退款")) || !bytes.Contains(messageDetail, []byte("今天的普通群消息只应作为上下文")) || !bytes.Contains(messageDetail, []byte(`"contextMessages":`)) || !bytes.Contains(messageDetail, []byte(`"status":"completed"`)) {
		t.Fatalf("message detail does not expose the completed RAG trace: %s", messageDetail)
	}
	assertSecretNotReturned(t, messageDetail, chatAPIKey, embeddingAPIKey, botSecret)
	if _, err := pool.Exec(ctx, `UPDATE agent_runs SET retrieved_chunks='{}'::jsonb WHERE message_id=$1`, mentionMessageID); err != nil {
		t.Fatal(err)
	}
	malformedOverview := requestJSON(t, client, http.MethodGet, server.URL+"/api/system/overview", nil, http.StatusOK)
	if !bytes.Contains(malformedOverview, []byte(`"pipelines":[{`)) {
		t.Fatalf("overview should tolerate legacy non-array retrieval data: %s", malformedOverview)
	}
	requestJSON(t, client, http.MethodGet, server.URL+"/api/messages", nil, http.StatusOK)

	requestJSON(t, client, http.MethodDelete, server.URL+"/api/knowledge-bases/"+kbID+"/documents/"+documentID+"/index", nil, http.StatusOK)
	var indexedStatus string
	var indexedChunks int
	if err := pool.QueryRow(ctx, `SELECT d.status,count(c.id) FROM knowledge_documents d LEFT JOIN knowledge_chunks c ON c.document_id=d.id WHERE d.id=$1 GROUP BY d.id`, documentID).Scan(&indexedStatus, &indexedChunks); err != nil || indexedStatus != "unindexed" || indexedChunks != 0 {
		t.Fatalf("delete index status=%q chunks=%d err=%v", indexedStatus, indexedChunks, err)
	}
	requestJSON(t, client, http.MethodPost, server.URL+"/api/knowledge-bases/"+kbID+"/documents/"+documentID+"/retry", nil, http.StatusOK)
	eventually(t, 8*time.Second, "document reindexed", func() (bool, error) {
		var status string
		var chunks int
		err := pool.QueryRow(ctx, `SELECT d.status,count(c.id) FROM knowledge_documents d LEFT JOIN knowledge_chunks c ON c.document_id=d.id WHERE d.id=$1 GROUP BY d.id`, documentID).Scan(&status, &chunks)
		return status == "ready" && chunks > 0, err
	})
	requestJSON(t, client, http.MethodDelete, server.URL+"/api/knowledge-bases/"+kbID+"/documents/"+documentID, nil, http.StatusOK)
	var remainingDocuments int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM knowledge_documents WHERE id=$1", documentID).Scan(&remainingDocuments); err != nil || remainingDocuments != 0 {
		t.Fatalf("document was not deleted: count=%d err=%v", remainingDocuments, err)
	}
	// The group can receive a picture and a separate text follow-up several minutes later.
	if _, err := pool.Exec(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,platform_message_id,event_type,content,parts,event_at)
 SELECT channel,bot_id,conversation_id,'inbound',sender_id,'unanswered-picture','GROUP_MESSAGE_CREATE','',parts,now()
 FROM messages WHERE id=$1`, imageMessageID); err != nil {
		t.Fatal(err)
	}
	var follow map[string]any
	if err := json.Unmarshal(qqEventBody(t, "event-follow", "GROUP_AT_MESSAGE_CREATE", "message-follow", "在吗"), &follow); err != nil {
		t.Fatal(err)
	}
	follow["d"].(map[string]any)["timestamp"] = time.Now().Add(time.Second).Format(time.RFC3339Nano)
	data, _ := json.Marshal(follow)
	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, data)
	eventually(t, 8*time.Second, "follow-up receives prior picture", func() (bool, error) {
		for _, req := range mainChatRequests(mock.ChatRequests()) {
			if bytes.Contains(req, []byte("上一条尚未得到答复")) && bytes.Contains(req, []byte("data:image/png;base64,")) {
				return true, nil
			}
		}
		return false, nil
	})
}

func TestGroupMentionQueuesWhenFullEventArrivesFirst(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool := newIntegrationSchema(t, ctx, databaseURL)
	application, err := New(ctx, config.Config{
		DataDir: t.TempDir(), MasterKey: []byte("0123456789abcdef0123456789abcdef"),
		AdminUsername: "admin", AdminPassword: "integration-password", WorkerPoll: 10 * time.Millisecond,
	}, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	const botSecret = "duplicate-group-event-secret"
	secretEnc, err := application.cipher.Encrypt(botSecret)
	if err != nil {
		t.Fatal(err)
	}
	var botID string
	if err = pool.QueryRow(ctx, `INSERT INTO bots(name,app_id,app_secret_enc) VALUES('群聊机器人','app-id',$1) RETURNING id::text`, secretEnc).Scan(&botID); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(application.Router())
	defer server.Close()
	client := &http.Client{Timeout: 5 * time.Second}

	if _, err := pool.Exec(ctx, "INSERT INTO conversations(channel,bot_id,platform_id,type,trigger_mode) VALUES('qq',$1,'group-open-id','group','mention_only')", botID); err != nil {
		t.Fatal(err)
	}
	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, qqEventBody(t, "shared-event-id", "GROUP_MESSAGE_CREATE", "same-group-message", "@机器人 请回复"))
	var tasks int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM inbox_tasks`).Scan(&tasks); err != nil || tasks != 0 {
		t.Fatalf("full event should not queue in mention-only mode: tasks=%d err=%v", tasks, err)
	}
	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, qqEventBody(t, "shared-event-id", "GROUP_AT_MESSAGE_CREATE", "same-group-message", "请回复"))
	var messages, events int
	var eventType string
	if err = pool.QueryRow(ctx, `SELECT count(*),max(event_type) FROM messages WHERE platform_message_id='same-group-message'`).Scan(&messages, &eventType); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM webhook_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM inbox_tasks`).Scan(&tasks); err != nil {
		t.Fatal(err)
	}
	var ackTasks, ackSequence int
	if err = pool.QueryRow(ctx, `SELECT count(*),COALESCE(max(t.msg_seq),0) FROM outbox_tasks t JOIN messages m ON m.id=t.message_id WHERE m.event_type='PROCESSING_ACK'`).Scan(&ackTasks, &ackSequence); err != nil {
		t.Fatal(err)
	}
	if messages != 1 || events != 2 || tasks != 1 || eventType != "GROUP_AT_MESSAGE_CREATE" {
		t.Fatalf("duplicate group event reconciliation failed: messages=%d events=%d tasks=%d eventType=%q", messages, events, tasks, eventType)
	}
	if ackTasks != 0 || ackSequence != 0 {
		t.Fatalf("processing ARK must not be queued: tasks=%d seq=%d", ackTasks, ackSequence)
	}
	for _, tc := range []struct {
		name   string
		events []string
	}{
		{"mention-only", []string{"mention"}},
		{"mention-first", []string{"mention", "at", "ordinary"}},
		{"at-first", []string{"at", "mention", "ordinary"}},
		{"ordinary-first", []string{"ordinary", "mention", "at"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			messageID := "message-" + tc.name
			for i, kind := range tc.events {
				eventType := "GROUP_MESSAGE_CREATE"
				if kind == "at" {
					eventType = "GROUP_AT_MESSAGE_CREATE"
				}
				body := qqEventBody(t, fmt.Sprintf("%s-%d", tc.name, i), eventType, messageID, kind)
				if kind == "mention" {
					var event map[string]any
					if err := json.Unmarshal(body, &event); err != nil {
						t.Fatal(err)
					}
					event["d"].(map[string]any)["mentions"] = []any{map[string]any{"is_you": true}}
					body, _ = json.Marshal(event)
				}
				postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, body)
				// A later event must not recreate an already completed task.
				_, err := pool.Exec(ctx, `UPDATE inbox_tasks SET status='completed' WHERE message_id IN (SELECT id FROM messages WHERE platform_message_id=$1)`, messageID)
				if err != nil {
					t.Fatal(err)
				}
			}
			var count, ackCount int
			var content string
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM inbox_tasks t JOIN messages m ON m.id=t.message_id WHERE m.platform_message_id=$1`, messageID).Scan(&count); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM messages WHERE event_type='PROCESSING_ACK' AND reply_to_message_id=$1`, messageID).Scan(&ackCount); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, `SELECT content FROM messages WHERE platform_message_id=$1`, messageID).Scan(&content); err != nil {
				t.Fatal(err)
			}
			wantContent := "at"
			if tc.name == "mention-only" {
				wantContent = "mention"
			}
			if count != 1 || ackCount != 0 || content != wantContent {
				t.Fatalf("tasks=%d acks=%d content=%q", count, ackCount, content)
			}
		})
	}

}

func TestModel403ExcludesMessageFromFutureContext(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool := newIntegrationSchema(t, ctx, databaseURL)

	setTestReplyQuietSecond(t, ctx, pool)
	var mu sync.Mutex
	var chatBodies [][]byte
	var qqSendSequence int
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			chatBodies = append(chatBodies, append([]byte(nil), body...))
			mu.Unlock()
			if bytes.Contains(body, []byte("触发审查的句子")) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"message":"content moderation"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "正常回复"}}}})
		case r.URL.Path == "/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "token"})
		case strings.HasSuffix(r.URL.Path, "/messages"):
			mu.Lock()
			qqSendSequence++
			sentID := fmt.Sprintf("sent-%d", qqSendSequence)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"id": sentID})
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()

	application, err := New(ctx, config.Config{
		DataDir: t.TempDir(), MasterKey: []byte("0123456789abcdef0123456789abcdef"),
		AdminUsername: "admin", AdminPassword: "integration-password", WorkerPoll: 10 * time.Millisecond,
		AIRequestTimeout: 10 * time.Second, QQAPIBaseURL: upstream.URL, QQTokenURL: upstream.URL + "/token",
	}, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	apiKeyEnc, _ := application.cipher.Encrypt("model-key")
	var profileID string
	if err = pool.QueryRow(ctx, `INSERT INTO model_profiles(name,kind,base_url,api_key_enc,model,enabled,is_default) VALUES('审查模型','chat',$1,$2,'mock-chat',true,true) RETURNING id::text`, upstream.URL+"/v1", apiKeyEnc).Scan(&profileID); err != nil {
		t.Fatal(err)
	}
	botSecret := "moderation-bot-secret"
	botSecretEnc, _ := application.cipher.Encrypt(botSecret)
	var botID string
	if err = pool.QueryRow(ctx, `INSERT INTO bots(name,app_id,app_secret_enc,default_chat_profile_id) VALUES('审查测试机器人','app-id',$1,$2) RETURNING id::text`, botSecretEnc, profileID).Scan(&botID); err != nil {
		t.Fatal(err)
	}

	workerCtx, stopWorkers := context.WithCancel(context.Background())
	workersDone := make(chan struct{})
	go func() { defer close(workersDone); application.RunWorkers(workerCtx) }()
	defer func() {
		stopWorkers()
		select {
		case <-workersDone:
		case <-time.After(3 * time.Second):
			t.Error("workers did not stop")
		}
	}()
	server := httptest.NewServer(application.Router())
	defer server.Close()
	client := &http.Client{Timeout: 5 * time.Second}

	if _, err := pool.Exec(ctx, "INSERT INTO conversations(channel,bot_id,platform_id,type,trigger_mode) VALUES('qq',$1,'group-open-id','group','mention_only')", botID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,sender_id,direction,event_at,content)
        SELECT 'qq',bot_id,id,'other-member','inbound',now()-interval '2 minutes','其他群员的历史问题' FROM conversations WHERE bot_id=$1`, botID); err != nil {
		t.Fatal(err)
	}
	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, qqEventBody(t, "moderation-event", "GROUP_AT_MESSAGE_CREATE", "moderation-message", "触发审查的句子"))
	eventually(t, 5*time.Second, "403 message excluded", func() (bool, error) {
		var taskStatus string
		var excluded bool
		err := pool.QueryRow(ctx, `SELECT t.status,m.context_excluded FROM inbox_tasks t JOIN messages m ON m.id=t.message_id WHERE m.platform_message_id='moderation-message'`).Scan(&taskStatus, &excluded)
		return taskStatus == "failed" && excluded, err
	})

	postQQWebhook(t, client, server.URL+"/callbacks/qq/"+botID, botSecret, qqEventBody(t, "normal-event", "GROUP_AT_MESSAGE_CREATE", "normal-message", "这是后续正常问题"))
	eventually(t, 5*time.Second, "normal message delivered after moderation failure", func() (bool, error) {
		var sent int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox_tasks WHERE status='sent'`).Scan(&sent)
		if err != nil || sent == 1 {
			return sent == 1, err
		}
		rows, queryErr := pool.Query(ctx, `SELECT m.event_type,t.msg_seq,t.status,COALESCE(t.last_error,'') FROM outbox_tasks t JOIN messages m ON m.id=t.message_id ORDER BY t.created_at`)
		if queryErr != nil {
			return false, queryErr
		}
		defer rows.Close()
		var states []string
		for rows.Next() {
			var eventType, status, lastError string
			var sequence int
			if scanErr := rows.Scan(&eventType, &sequence, &status, &lastError); scanErr != nil {
				return false, scanErr
			}
			states = append(states, fmt.Sprintf("%s(seq=%d,status=%s,error=%q)", eventType, sequence, status, lastError))
		}
		return false, fmt.Errorf("sent=%d outbox=%s", sent, strings.Join(states, ", "))
	})
	mu.Lock()
	requests := mainChatRequests(append([][]byte(nil), chatBodies...))
	mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("403 request should not retry: requests=%d", len(requests))
	}
	if !bytes.Contains(requests[1], []byte("其他群员的历史问题")) || bytes.Contains(requests[1], []byte("触发审查的句子")) || !bytes.Contains(requests[1], []byte("这是后续正常问题")) {
		t.Fatalf("future context still contains moderated message: %s", requests[1])
	}
	var recovered bool
	if err = pool.QueryRow(ctx, `SELECT moderation_pending_at IS NULL AND moderation_cutoff IS NULL FROM conversations WHERE bot_id=$1`, botID).Scan(&recovered); err != nil || !recovered {
		t.Fatalf("successful turn did not reset the streak: recovered=%v err=%v", recovered, err)
	}
}

func newIntegrationSchema(t *testing.T, ctx context.Context, databaseURL string) *pgxpool.Pool {
	t.Helper()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("open integration database: %v", err)
	}
	if err = admin.Ping(ctx); err != nil {
		admin.Close()
		t.Fatalf("ping integration database: %v", err)
	}
	if _, err = admin.Exec(ctx, `CREATE EXTENSION IF NOT EXISTS vector; CREATE EXTENSION IF NOT EXISTS pgcrypto`); err != nil {
		admin.Close()
		t.Fatalf("enable PostgreSQL extensions: %v", err)
	}

	schema := "app_integration_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err = admin.Exec(ctx, "DROP SCHEMA IF EXISTS "+identifier+" CASCADE; CREATE SCHEMA "+identifier); err != nil {
		admin.Close()
		t.Fatalf("rebuild integration schema: %v", err)
	}

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		admin.Close()
		t.Fatalf("parse TEST_DATABASE_URL: %v", err)
	}
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		admin.Close()
		t.Fatalf("open schema pool: %v", err)
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		admin.Close()
		t.Fatalf("ping schema pool: %v", err)
	}
	if err = database.Migrate(ctx, pool); err != nil {
		pool.Close()
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+identifier+" CASCADE")
		admin.Close()
		t.Fatalf("migrate integration schema: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanupCtx, "DROP SCHEMA IF EXISTS "+identifier+" CASCADE"); err != nil {
			t.Errorf("drop integration schema: %v", err)
		}
		admin.Close()
	})
	return pool
}

type upstreamMock struct {
	*httptest.Server
	t               *testing.T
	mu              sync.Mutex
	chatBodies      [][]byte
	qqSends         []qqSendRequest
	qqUploads       []qqSendRequest
	qqRetractions   []qqSendRequest
	nextChatContent string
}

type qqSendRequest struct {
	Path          string
	Authorization string
	Body          map[string]any
}

func newUpstreamMock(t *testing.T) *upstreamMock {
	t.Helper()
	m := &upstreamMock{t: t}
	m.Server = httptest.NewServer(http.HandlerFunc(m.serveHTTP))
	return m
}

func (m *upstreamMock) serveHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.URL.Path == "/v1/embeddings":
		var request struct {
			Input []string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		data := make([]map[string]any, len(request.Input))
		for i := range request.Input {
			data[i] = map[string]any{"index": i, "embedding": []float32{1, 0, 0}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	case r.URL.Path == "/v1/chat/completions":
		body, _ := io.ReadAll(r.Body)
		m.mu.Lock()
		m.chatBodies = append(m.chatBodies, append([]byte(nil), body...))
		content := ""
		if isMainChatRequest(body) {
			content = m.nextChatContent
			m.nextChatContent = ""
		}
		m.mu.Unlock()
		if bytes.Contains(body, []byte("判断这条群消息")) {
			content = `{"reply":true}`
		}
		if content == "" {
			content = "根据知识库，退款期限是七天。"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}},
			"usage":   map[string]int{"prompt_tokens": 42, "completion_tokens": 9},
		})
	case r.URL.Path == "/token":
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "mock-access-token", "expires_in": 7200})
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v2/groups/") && strings.Contains(r.URL.Path, "/messages/"):
		m.mu.Lock()
		m.qqRetractions = append(m.qqRetractions, qqSendRequest{Path: r.URL.Path, Authorization: r.Header.Get("Authorization")})
		m.mu.Unlock()
		w.WriteHeader(http.StatusOK)
	case (strings.HasPrefix(r.URL.Path, "/v2/groups/") || strings.HasPrefix(r.URL.Path, "/v2/users/")) && strings.HasSuffix(r.URL.Path, "/files"):
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.qqUploads = append(m.qqUploads, qqSendRequest{Path: r.URL.Path, Authorization: r.Header.Get("Authorization"), Body: body})
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"file_info": "mock-file-info"})
	case (strings.HasPrefix(r.URL.Path, "/v2/groups/") || strings.HasPrefix(r.URL.Path, "/v2/users/")) && strings.HasSuffix(r.URL.Path, "/messages"):
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.qqSends = append(m.qqSends, qqSendRequest{Path: r.URL.Path, Authorization: r.Header.Get("Authorization"), Body: body})
		sendID := fmt.Sprintf("qq-outbound-message-%d", len(m.qqSends))
		m.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"id": sendID})
	default:
		http.NotFound(w, r)
	}
}

func (m *upstreamMock) ChatCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.chatBodies)
}

func (m *upstreamMock) ChatRequests() [][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([][]byte, len(m.chatBodies))
	for i := range m.chatBodies {
		out[i] = append([]byte(nil), m.chatBodies[i]...)
	}
	return out
}

func (m *upstreamMock) QQSendCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.qqSends)
}

func (m *upstreamMock) QQSends() []qqSendRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]qqSendRequest, len(m.qqSends))
	copy(out, m.qqSends)
	return out
}

func (m *upstreamMock) QQRetractionCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.qqRetractions)
}

func (m *upstreamMock) QQRetractions() []qqSendRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]qqSendRequest, len(m.qqRetractions))
	copy(out, m.qqRetractions)
	return out
}

func (m *upstreamMock) SetNextChatContent(content string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextChatContent = content
}

func (m *upstreamMock) QQUploadCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.qqUploads)
}

func (m *upstreamMock) QQUploads() []qqSendRequest {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]qqSendRequest, len(m.qqUploads))
	copy(out, m.qqUploads)
	return out
}

func requestJSON(t *testing.T, client *http.Client, method, endpoint string, payload any, status int) []byte {
	t.Helper()
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != status {
		t.Fatalf("%s %s: status=%d want=%d body=%s", method, endpoint, resp.StatusCode, status, data)
	}
	return data
}

func requestBytes(t *testing.T, client *http.Client, method, endpoint string, status int) []byte {
	t.Helper()
	req, err := http.NewRequest(method, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, endpoint, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != status {
		t.Fatalf("%s %s: status=%d want=%d body=%s", method, endpoint, resp.StatusCode, status, data)
	}
	return data
}

func dataMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("decode object response: %v: %s", err, raw)
	}
	return envelope.Data
}

func dataSlice(t *testing.T, raw []byte) []any {
	t.Helper()
	var envelope struct {
		Data []any `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("decode array response: %v: %s", err, raw)
	}
	return envelope.Data
}

func object(t *testing.T, value any) map[string]any {
	t.Helper()
	m, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("value is not an object: %#v", value)
	}
	return m
}

func createdID(t *testing.T, raw []byte) string {
	t.Helper()
	id, _ := dataMap(t, raw)["id"].(string)
	if id == "" {
		t.Fatalf("response does not contain an id: %s", raw)
	}
	return id
}

func uploadDocument(t *testing.T, client *http.Client, endpoint, filename, content string) string {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(part, content); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload document: status=%d body=%s", resp.StatusCode, raw)
	}
	return createdID(t, raw)
}

func qqEventBody(t *testing.T, eventID, eventType, messageID, content string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"id": eventID, "op": 0, "t": eventType,
		"d": map[string]any{
			"id": messageID, "group_openid": "group-open-id", "content": content,
			"timestamp": time.Now().UTC().Format(time.RFC3339),
			"author":    map[string]any{"member_openid": "member-open-id", "username": "群成员"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func qqImageEventBody(t *testing.T, eventID, messageID, content, imageURL string) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"id": eventID, "op": 0, "t": "GROUP_AT_MESSAGE_CREATE",
		"d": map[string]any{
			"id": messageID, "group_openid": "group-open-id", "content": content,
			"timestamp": time.Now().UTC().Format(time.RFC3339),
			"author":    map[string]any{"member_openid": "member-open-id", "username": "群成员"},
			"attachments": []map[string]any{{
				"content_type": "image/png", "filename": "question.png", "size": len(testPNG),
				"width": 16, "height": 16, "url": imageURL,
			}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func postQQWebhook(t *testing.T, client *http.Client, endpoint, secret string, body []byte) {
	t.Helper()
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	seed := make([]byte, ed25519.SeedSize)
	secretBytes := []byte(secret)
	for i := range seed {
		seed[i] = secretBytes[i%len(secretBytes)]
	}
	privateKey := ed25519.NewKeyFromSeed(seed)
	signature := ed25519.Sign(privateKey, append([]byte(timestamp), body...))
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Signature-Timestamp", timestamp)
	req.Header.Set("X-Signature-Ed25519", hex.EncodeToString(signature))
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("QQ webhook: status=%d body=%s", resp.StatusCode, responseBody)
	}
	if !bytes.Contains(responseBody, []byte(`"op":12`)) {
		t.Fatalf("QQ webhook did not acknowledge event: %s", responseBody)
	}
}

func assertSecretNotReturned(t *testing.T, raw []byte, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("secret was returned by API: %s", raw)
		}
	}
}

func eventually(t *testing.T, timeout time.Duration, description string, check func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := check()
		if err == nil && ok {
			return
		}
		lastErr = err
		time.Sleep(20 * time.Millisecond)
	}
	if lastErr != nil {
		t.Fatalf("timed out waiting for %s: %v", description, lastErr)
	}
	t.Fatalf("timed out waiting for %s", description)
}

// mainChatRequests keeps only reply-generation requests, dropping auxiliary
// calls (question rewrite, evaluation, summaries) made by background jobs.
// Reply generation sends separate persona and turn-context system messages.
// Auxiliary calls use a single system message. Keep this independent of wording.
func isMainChatRequest(body []byte) bool {
	var req struct{ Messages []struct{ Role string } }
	if json.Unmarshal(body, &req) != nil {
		return false
	}
	return len(req.Messages) >= 3 && req.Messages[0].Role == "system" && req.Messages[1].Role == "system"
}

func mainChatRequests(all [][]byte) [][]byte {
	var out [][]byte
	for _, r := range all {
		if isMainChatRequest(r) {
			out = append(out, r)
		}
	}
	return out
}

func setTestReplyQuietSecond(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	if _, err := pool.Exec(ctx, `INSERT INTO system_settings(key,value) VALUES('agent_settings','{"replyQuietSeconds":1}') ON CONFLICT(key) DO UPDATE SET value=system_settings.value || excluded.value`); err != nil {
		t.Fatal(err)
	}
}

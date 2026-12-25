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
	"ai-bot/backend/internal/openai"
)

func TestSearchReplyKeepsRequestedLinkWithoutAddingSources(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"output":[
			{"type":"web_search_call","status":"completed","action":{"sources":[{"url":"https://example.org/news"}]}},
			{"type":"message","content":[{"type":"output_text","text":"下载地址 https://example.org/download"}]}
		]}`)
	}))
	defer upstream.Close()
	client := openai.New(upstream.URL, "", "test", 5*time.Second)
	client.UseResponses = true
	settings := agent.DefaultSettings()
	settings.ToolsEnabled = false
	out := (&App{}).runAgent(t.Context(), agentInput{
		rt:               &turnRuntime{conversationType: "private", settings: settings},
		client:           client,
		requireWebSearch: true,
		userContent:      "帮我查一下最新版的下载链接",
	})
	if out.err != nil {
		t.Fatal(out.err)
	}
	if out.content != "下载地址 https://example.org/download" {
		t.Errorf("unexpected search reply: %q", out.content)
	}
	if prompt := out.messages[0].Content; !strings.Contains(prompt, "默认不附来源链接") || strings.Contains(prompt, "再回答并提供来源") {
		t.Error("search prompt must make citations opt-in")
	}
}

func TestStageDetailFormatters(t *testing.T) {
	if got := formatContextStageDetail(6, true); got != "历史 6 条，含会话摘要" {
		t.Fatalf("unexpected context detail: %s", got)
	}
	if got := formatContextStageDetail(3, false); got != "历史 3 条" {
		t.Fatalf("unexpected context detail: %s", got)
	}

	eDetail := formatEmotionStageDetail(TurnPerception{UserMood: "焦虑", ReplyMode: "empathy", TopicHint: "退款进度"}, true)
	if !strings.Contains(eDetail, "焦虑") || !strings.Contains(eDetail, "empathy") || !strings.Contains(eDetail, "纯寒暄跳过检索") || !strings.Contains(eDetail, "退款进度") {
		t.Fatalf("unexpected emotion detail: %s", eDetail)
	}

	mDetail := formatMemoryStageDetail(subjectContextBundle{
		Subject:       subjectRecord{RelationshipStage: "familiar"},
		Memories:      make([]agent.Memory, 3),
		GroupMemories: make([]agent.GroupMemoryItem, 2),
	})
	if mDetail != "人物记忆 3 条，群情景 2 条 · 熟络" {
		t.Fatalf("unexpected memory detail: %s", mDetail)
	}
}

func TestOverviewActiveTaskIncludesTimeline(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, url)
	a, err := New(ctx, config.Config{DataDir: t.TempDir(), MasterKey: []byte("0123456789abcdef0123456789abcdef"), AdminUsername: "admin", AdminPassword: "test-password"}, pool, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.Router())
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	req := func(method, path string, in any, status int) []byte {
		t.Helper()
		return requestJSON(t, client, method, server.URL+"/api/"+path, in, status)
	}
	req("POST", "auth/login", map[string]string{"username": "admin", "password": "test-password"}, http.StatusOK)

	botID := createdID(t, req("POST", "bots", map[string]any{"name": "trace-bot", "appId": "qq-trace", "appSecret": "sec", "enabled": true}, http.StatusCreated))
	var convID, mid string
	if err := pool.QueryRow(ctx, "INSERT INTO conversations(channel,bot_id,platform_id,type,name) VALUES('qq',$1,'g-trace','group','追踪测试群') RETURNING id::text", botID).Scan(&convID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,event_type,content,status) VALUES('qq',$1,$2,'inbound','u-trace','测试小王','GROUP_AT_MESSAGE_CREATE','查询订单状态','received') RETURNING id::text", botID, convID).Scan(&mid); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO inbox_tasks(message_id,status,locked_at) VALUES($1,'processing',now())", mid); err != nil {
		t.Fatal(err)
	}
	f1 := a.startStage(ctx, mid, "接单检查")
	f1("会话可接待", nil)
	_ = a.startStage(ctx, mid, "记忆召回")

	var kbID, chatID string
	if err := pool.QueryRow(ctx, "INSERT INTO knowledge_bases(name) VALUES('核心FAQ库') RETURNING id::text").Scan(&kbID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO conversation_knowledge_bases(conversation_id,knowledge_base_id) VALUES($1,$2::uuid) ON CONFLICT DO NOTHING", convID, kbID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO model_profiles(name,kind,base_url,api_key_enc,model,enabled,is_default) VALUES('主对话模型','chat','https://example.com/v1','enc','qwen-plus',true,true) RETURNING id::text").Scan(&chatID); err != nil {
		t.Fatal(err)
	}
	var docID, chunkID string
	if err := pool.QueryRow(ctx, "INSERT INTO knowledge_documents(knowledge_base_id,name,storage_key,content_type,size_bytes,status) VALUES($1::uuid,'产品手册.md','k','text/markdown',100,'ready') RETURNING id::text", kbID).Scan(&docID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO knowledge_chunks(knowledge_base_id,document_id,chunk_index,content,embedding) VALUES($1::uuid,$2::uuid,0,'退款需 7 天内申请','[0.1,0.2,0.3]') RETURNING id::text", kbID, docID).Scan(&chunkID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO agent_runs(message_id,status,retrieved_chunks) VALUES($1,'running',jsonb_build_array(jsonb_build_object('id',$2::text,'knowledgeBaseId',$3::text,'knowledgeBaseName','核心FAQ库','sourceName','产品手册.md','score',0.91)))", mid, chunkID, kbID); err != nil {
		t.Fatal(err)
	}

	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(req("GET", "system/overview", nil, http.StatusOK), &envelope); err != nil {
		t.Fatal(err)
	}
	overview := envelope.Data
	active, ok := overview["activeTasks"].([]any)
	if !ok || len(active) != 1 {
		t.Fatalf("expected 1 active task, got %v", overview["activeTasks"])
	}
	task := active[0].(map[string]any)
	if task["sender"] != "测试小王" || task["stage"] != "记忆召回" {
		t.Fatalf("unexpected active task metadata: %v", task)
	}
	if task["modelProfileId"] != chatID {
		t.Fatalf("expected modelProfileId=%s, got %v", chatID, task["modelProfileId"])
	}
	if kbIDs, ok := task["knowledgeBaseIds"].([]any); !ok || len(kbIDs) != 1 || kbIDs[0] != kbID {
		t.Fatalf("expected knowledgeBaseIds=[%s], got %v", kbID, task["knowledgeBaseIds"])
	}
	if hits, ok := task["hitKnowledgeBases"].([]any); !ok || len(hits) != 1 {
		t.Fatalf("expected 1 hitKnowledgeBases entry, got %v", task["hitKnowledgeBases"])
	}
	tl, ok := task["timeline"].(map[string]any)
	if !ok {
		t.Fatalf("expected timeline in active task, got %v", task["timeline"])
	}
	stages, ok := tl["stages"].([]any)
	if !ok || len(stages) < 2 {
		t.Fatalf("expected timeline stages in active task, got %v", tl["stages"])
	}
	topo, ok := overview["topology"].(map[string]any)
	if !ok {
		t.Fatalf("expected topology object in overview, got %v", overview["topology"])
	}
	if bots, ok := topo["bots"].([]any); !ok || len(bots) != 1 {
		t.Fatalf("expected 1 bot in topology, got %v", topo["bots"])
	}
	if kbs, ok := topo["knowledgeBases"].([]any); !ok || len(kbs) != 1 {
		t.Fatalf("expected 1 kb in topology, got %v", topo["knowledgeBases"])
	}
	if models, ok := topo["models"].([]any); !ok || len(models) != 1 {
		t.Fatalf("expected 1 model in topology, got %v", topo["models"])
	}
	trend, ok := overview["hourlyTrend"].([]any)
	if !ok || len(trend) != 12 {
		t.Fatalf("expected 12 hourlyTrend buckets, got %v", overview["hourlyTrend"])
	}
}

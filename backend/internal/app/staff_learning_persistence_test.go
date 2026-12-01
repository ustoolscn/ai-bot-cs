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
	"sync/atomic"
	"testing"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/config"
)

func TestStaffLearningSurvivesNonStaffBlockQuarantineAnd403(t *testing.T) {
	databaseURL := os.Getenv("TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("TEST_DATABASE_URL not configured")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, databaseURL)

	var blockTrigger atomic.Value
	blockTrigger.Store("")

	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		bodyBytes, _ := io.ReadAll(r.Body)
		bodyStr := string(bodyBytes)
		trigger, _ := blockTrigger.Load().(string)
		if strings.Contains(bodyStr, "分析客服样本的表达风格") {
			if trigger == "ALL" || (trigger != "" && strings.Contains(bodyStr, trigger)) {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"message":"content blocked"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": "语气平和直接，先给结论再附一步操作指引。"}}},
			})
			return
		}
		if strings.Contains(bodyStr, "AI 客服人格编辑") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": "你是本群在线客服，语气平和直接，先给结论再附一步操作指引。"}}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": "{}"}}},
		})
	}))
	defer aiSrv.Close()

	a, err := New(ctx, config.Config{
		DataDir:          t.TempDir(),
		MasterKey:        []byte("0123456789abcdef0123456789abcdef"),
		AdminUsername:    "admin",
		AdminPassword:    "test-password",
		AIRequestTimeout: 10 * time.Second,
	}, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	secret, err := a.cipher.Encrypt("sk-test")
	if err != nil {
		t.Fatal(err)
	}

	var chatPID, botID, convID string
	if err := pool.QueryRow(ctx, `INSERT INTO model_profiles(name,provider,kind,base_url,api_key_enc,model,enabled) VALUES('aux','compatible','chat',$1,$2,'gpt-test',true) RETURNING id::text`, aiSrv.URL+"/v1", secret).Scan(&chatPID); err != nil {
		t.Fatal(err)
	}
	s := agent.DefaultSettings()
	s.AuxChatProfileID = chatPID
	sRaw, _ := json.Marshal(s)
	if _, err := pool.Exec(ctx, `INSERT INTO system_settings(key,value) VALUES('agent_settings',$1::jsonb) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(sRaw)); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO bots(name,app_id,app_secret_enc,enabled) VALUES('bot','app1',$1,true) RETURNING id::text`, secret).Scan(&botID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO conversations(channel,bot_id,type,platform_id,name,enabled) VALUES('qq',$1,'group','g-staff','客服学习测试群',true) RETURNING id::text`, botID).Scan(&convID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO conversation_members(conversation_id,platform_user_id,display_name,is_staff) VALUES($1,'staff-1','官方客服A',true),($1,'spammer-1','发广告用户',false)`, convID); err != nil {
		t.Fatal(err)
	}

	insertMsg := func(sender, name, content string, offset time.Duration) string {
		t.Helper()
		var id string
		at := time.Now().UTC().Add(offset)
		if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,event_type,sender_id,sender_name,content,event_at,created_at) VALUES('qq',$1,$2,'inbound','GROUP_MESSAGE_CREATE',$3,$4,$5,$6,$6) RETURNING id::text`, botID, convID, sender, name, content, at).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	olderMsgID := insertMsg("staff-1", "官方客服A", "先在后台核对下余额再刷新即可，SENSITIVE_OLD_TOKEN", -4*time.Minute)
	midMsgID := insertMsg("staff-1", "官方客服A", "这边看节点已恢复，您重新发起请求试试。", -3*time.Minute)
	newerMsgID1 := insertMsg("staff-1", "官方客服A", "收到，帮您看下，直接切备用线路就能连上。", -2*time.Minute)
	newerMsgID2 := insertMsg("staff-1", "官方客服A", "好的没问题，有异常随时群里喊一声。", -1*time.Minute)
	_ = insertMsg("spammer-1", "发广告用户", "加我微信号低价代充", -30*time.Second)

	server := httptest.NewServer(a.Router())
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	requestJSON(t, client, http.MethodPost, server.URL+"/api/auth/login", map[string]any{"username": "admin", "password": "test-password"}, http.StatusOK)

	// 1. 正常学习成功
	if err := a.jobStaffHistory(ctx, convID); err != nil {
		t.Fatalf("initial jobStaffHistory failed: %v", err)
	}
	learned := dataMap(t, requestJSON(t, client, http.MethodGet, server.URL+"/api/conversations/"+convID+"/staff-learning", nil, http.StatusOK))
	if !strings.Contains(learned["style"].(string), "语气平和直接") || learned["sampleCount"] != float64(4) {
		t.Fatalf("unexpected initial staff learning: %#v", learned)
	}

	// 2. 重复 PUT 相同的 isStaff=true 不应清空已有风格
	requestJSON(t, client, http.MethodPut, server.URL+"/api/conversations/"+convID+"/members/staff-1", map[string]any{"isStaff": true}, http.StatusOK)
	afterNoopToggle := dataMap(t, requestJSON(t, client, http.MethodGet, server.URL+"/api/conversations/"+convID+"/staff-learning", nil, http.StatusOK))
	if !strings.Contains(afterNoopToggle["style"].(string), "语气平和直接") {
		t.Fatalf("idempotent isStaff update wiped learned style: %#v", afterNoopToggle)
	}

	// 3. 拉黑普通群员（非官方客服）不应误删本群的客服风格学习结果
	requestJSON(t, client, http.MethodPost, server.URL+"/api/blocked-users", map[string]any{
		"botId": botID, "conversationId": convID, "userId": "spammer-1", "reason": "发广告", "autoKick": false,
	}, http.StatusOK)
	afterNormalBlock := dataMap(t, requestJSON(t, client, http.MethodGet, server.URL+"/api/conversations/"+convID+"/staff-learning", nil, http.StatusOK))
	if !strings.Contains(afterNormalBlock["style"].(string), "语气平和直接") {
		t.Fatalf("blocking non-staff member wiped staff learning style: %#v", afterNormalBlock)
	}

	// 4. 事后某条样本被 403 隔离（非黑名单排除）不应使本群学习回退为未学习，且应返回 excludedSampleCount 并允许重新融合
	if err := a.quarantineBackground(ctx, midMsgID); err != nil {
		t.Fatalf("quarantineBackground failed: %v", err)
	}
	afterQuarantine := dataMap(t, requestJSON(t, client, http.MethodGet, server.URL+"/api/conversations/"+convID+"/staff-learning", nil, http.StatusOK))
	if !strings.Contains(afterQuarantine["style"].(string), "语气平和直接") {
		t.Fatalf("non-blacklist message quarantine hid learned style: %#v", afterQuarantine)
	}
	if afterQuarantine["excludedSampleCount"] != float64(1) {
		t.Fatalf("expected excludedSampleCount=1, got %#v", afterQuarantine["excludedSampleCount"])
	}
	requestJSON(t, client, http.MethodPost, server.URL+"/api/conversations/"+convID+"/staff-learning/apply", map[string]any{}, http.StatusOK)

	// 5a. 重新学习时部分历史样本触发 403：应自动通过半段样本绕过成功，且不误隔离无辜最新消息
	blockTrigger.Store("SENSITIVE_OLD_TOKEN")
	if err := a.jobStaffHistory(ctx, convID); err != nil {
		t.Fatalf("expected split fallback to succeed on partial 403, got: %v", err)
	}
	var newestExcluded bool
	if err := pool.QueryRow(ctx, `SELECT context_excluded FROM messages WHERE id=$1`, newerMsgID2).Scan(&newestExcluded); err != nil {
		t.Fatal(err)
	}
	if newestExcluded {
		t.Fatal("newest innocent staff message should not be quarantined on 403 fallback")
	}
	afterSplit := dataMap(t, requestJSON(t, client, http.MethodGet, server.URL+"/api/conversations/"+convID+"/staff-learning", nil, http.StatusOK))
	if !strings.Contains(afterSplit["style"].(string), "语气平和直接") || afterSplit["sampleCount"] == float64(0) {
		t.Fatalf("expected style saved after 403 split fallback, got: %#v", afterSplit)
	}

	// 5b. 全部样本均触发 403 时：必须显式返回错误（而不是静默返回 nil 标为 completed）
	blockTrigger.Store("ALL")
	if err := a.jobStaffHistory(ctx, convID); err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("expected explicit HTTP 403 error when all splits are blocked, got: %v", err)
	}
	_ = olderMsgID
	_ = newerMsgID1

	// 6. 拉黑官方客服本人时，必须清理该群的客服学习风格（守住黑名单隔离底线）
	blockTrigger.Store("")
	requestJSON(t, client, http.MethodPost, server.URL+"/api/blocked-users", map[string]any{
		"botId": botID, "conversationId": convID, "userId": "staff-1", "reason": "离职客服测试", "autoKick": false,
	}, http.StatusOK)
	afterStaffBlock := dataMap(t, requestJSON(t, client, http.MethodGet, server.URL+"/api/conversations/"+convID+"/staff-learning", nil, http.StatusOK))
	if afterStaffBlock["style"].(string) != "" {
		t.Fatalf("blocking actual staff member did not clear staff learning style: %#v", afterStaffBlock)
	}
}

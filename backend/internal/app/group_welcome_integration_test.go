package app

import (
	"context"
	"encoding/json"
	"fmt"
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
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/qq"
)

func TestIntegrationQQGroupWelcomeAndUpdates(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not configured")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, dsn)
	var sent, generated atomic.Int32
	var deny atomic.Bool
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			fmt.Fprint(w, `{"access_token":"token"}`)
		case "/v1/chat/completions":
			generated.Add(1)
			body, _ := io.ReadAll(r.Body)
			for _, phrase := range []string{"小鹿", "说话温柔", "用江南口吻"} {
				if !strings.Contains(string(body), phrase) {
					t.Errorf("missing persona %s", phrase)
				}
			}
			fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"欢迎来玩呀"}}]}`)
		case "/v2/groups/g/messages":
			sent.Add(1)
			var payload map[string]any
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			if payload["msg_id"] != nil || payload["event_id"] != nil || !strings.Contains(fmt.Sprint(payload["markdown"]), `<qqbot-at-user id="alice" /> 欢迎来玩呀`) {
				t.Errorf("wrong active message %v", payload)
			}
			fmt.Fprint(w, `{"id":"receipt"}`)
		case "/v2/groups/g/announces":
			fmt.Fprint(w, `{"announces":[{"type":"instruction","content":"欢迎","publish_time":"2026-12-01T08:00:00Z","publisher_openid":"sensitive","images":["https://gdynamic.qpic.cn/a"]},{"type":"announcement","content":"更新说明","publish_time":"2026-12-02T08:00:00Z","read_count":2}],"next_cursor":"abc"}`)
		case "/v2/groups/g/bot_state":
			if deny.Load() {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"code":11253,"message":"sensitive"}`)
				return
			}
			fmt.Fprint(w, `{"member_openid":"bot","member_role":"admin","allow_proactive_msg":true,"recv_msg_setting":"all","admin_permissions":[{"permission":"remove_member","group_authorized":false}]}`)
		case "/v2/groups/g/info":
			fmt.Fprint(w, `{"group_openid":"g","group_name":"群名","owner_openid":"alice"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer mock.Close()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a, err := New(ctx, config.Config{DataDir: t.TempDir(), MasterKey: []byte("0123456789abcdef0123456789abcdef"), AdminUsername: "admin", AdminPassword: "test-password", QQAPIBaseURL: mock.URL, QQTokenURL: mock.URL + "/token", AIRequestTimeout: 10 * time.Second}, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	check(err)
	secret, err := a.cipher.Encrypt("secret")
	check(err)
	exec := func(q string, args ...any) { t.Helper(); _, err := pool.Exec(ctx, q, args...); check(err) }
	var bot, id string
	exec(`INSERT INTO model_profiles(name,kind,base_url,api_key_enc,model,enabled,is_default) VALUES('chat','chat',$1,$2,'mock',true,true)`, mock.URL+"/v1", secret)
	check(pool.QueryRow(ctx, `INSERT INTO bots(name,app_id,app_secret_enc,enabled) VALUES('qq','app',$1,true) RETURNING id::text`, secret).Scan(&bot))
	exec(`INSERT INTO bot_services(bot_id,name,instructions,settings) VALUES($1,'小鹿','用江南口吻','{"stylePrompt":"说话温柔"}') ON CONFLICT(bot_id) DO UPDATE SET name=excluded.name,instructions=excluded.instructions,settings=excluded.settings`, bot)
	check(pool.QueryRow(ctx, `INSERT INTO conversations(channel,bot_id,platform_id,type,name,enabled) VALUES('qq',$1,'g','group','自定义',true) RETURNING id::text`, bot).Scan(&id))
	server := httptest.NewServer(a.Router())
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	requestJSON(t, client, "POST", server.URL+"/api/auth/login", map[string]string{"username": "admin", "password": "test-password"}, 200)
	base := server.URL + "/api/conversations/" + id + "/qq/"
	now := time.Now().Unix()
	event := func(key, kind, user string, ts int64, extra map[string]any) {
		t.Helper()
		d := map[string]any{"group_openid": "g", "member_openid": user, "timestamp": ts}
		for k, v := range extra {
			d[k] = v
		}
		raw, _ := json.Marshal(map[string]any{"id": key, "op": 0, "t": kind, "d": d})
		env, msg, e := qq.Parse(raw, bot)
		check(e)
		check(a.persistInbound(ctx, bot, env, msg, raw))
	}
	count := func(want int) {
		t.Helper()
		var n int
		check(pool.QueryRow(ctx, "SELECT count(*) FROM agent_jobs WHERE kind='group_welcome'").Scan(&n))
		if n != want {
			t.Fatalf("jobs %d, want %d", n, want)
		}
	}
	event("off", "GROUP_MEMBER_ADD", "bob", now, nil)
	count(0)
	requestJSON(t, client, "POST", base+"welcome", map[string]bool{"enabled": true}, 200)
	requestJSON(t, client, "GET", base+"state", nil, 200)
	exec("INSERT INTO blocked_users(bot_id,conversation_id,platform_user_id,reason,auto_kick) VALUES($1,$2,'blocked','test',false)", bot, id)
	event("block", "GROUP_MEMBER_ADD", "blocked", now, nil)
	event("expired", "GROUP_MEMBER_ADD", "expired", now-360, nil)
	event("bot", "GROUP_MEMBER_ADD", "bot", now, nil)
	event("missing", "GROUP_MEMBER_ADD", "", now, nil)
	count(0)
	event("join", "GROUP_MEMBER_ADD", "alice", now, nil)
	event("join", "GROUP_MEMBER_ADD", "alice", now, nil)
	count(1)
	run := func() {
		t.Helper()
		j, err := a.claimAgentJob(ctx, []string{"group_welcome"}, false)
		check(err)
		check(a.runJob(ctx, j))
		var state, last string
		check(pool.QueryRow(ctx, "SELECT status,coalesce(last_error,'') FROM agent_jobs WHERE id=$1", j.ID).Scan(&state, &last))
		if state != "completed" {
			t.Fatalf("job %s %s", state, last)
		}
	}
	run()
	check(a.processOutbox(ctx))
	event("rejoin", "GROUP_MEMBER_ADD", "alice", now+1, nil)
	count(1)
	event("leave-soon", "GROUP_MEMBER_ADD", "early", now, nil)
	event("left", "GROUP_MEMBER_REMOVE", "early", now+1, nil)
	run()
	event("pending", "GROUP_MEMBER_ADD", "later", now, nil)
	run()
	event("stop", qq.ProactiveChange, "", now+3, map[string]any{"bot_openid": "bot", "allow_proactive_msg": false})
	check(a.processOutbox(ctx))
	event("stale", qq.ProactiveChange, "", now+2, map[string]any{"bot_openid": "bot", "allow_proactive_msg": true})
	event("skip", "GROUP_MEMBER_ADD", "carol", now, nil)
	count(3)
	if sent.Load() != 1 || generated.Load() != 2 {
		t.Fatalf("sent %d generated %d", sent.Load(), generated.Load())
	}
	event("range", qq.ReceiveScopeChange, "", now+4, map[string]any{"bot_openid": "bot", "recv_msg_setting": "only_mention"})
	event("role", qq.MemberRoleChange, "bot", now+5, map[string]any{"member_role": "admin", "admin_permissions": []any{map[string]any{"permission": "remove_member", "group_authorized": false}}})
	event("grant", qq.PermissionChange, "", now+6, map[string]any{"bot_openid": "bot", "changes": []any{map[string]any{"permission": "at_all_members", "enabled": true}}})
	deny.Store(true)
	body := requestJSON(t, client, "GET", base+"state", nil, 403)
	if strings.Contains(string(body), "sensitive") {
		t.Fatal("leaked QQ error")
	}
	requestJSON(t, client, "GET", base+"profile", nil, 200)
	list := string(requestJSON(t, client, "GET", server.URL+"/api/conversations", nil, 200))
	for _, v := range []string{`"allowProactiveMsg":false`, `"recvMsgSetting":"only_mention"`, `"at_all_members":true`, `"remove_member":false`, `"welcomeEnabled":true`, "自定义"} {
		if !strings.Contains(list, v) {
			t.Fatalf("missing %s: %s", v, list)
		}
	}
	members := string(requestJSON(t, client, "GET", server.URL+"/api/conversations/"+id+"/members", nil, 200))
	if !strings.Contains(members, `"role":"owner"`) {
		t.Fatalf("missing owner %s", members)
	}
	requestJSON(t, client, "GET", base+"announcements?limit=51", nil, 400)
	requestJSON(t, client, "GET", base+"announcements", nil, 200)
	rt := &turnRuntime{conversationID: id, conversationType: "group", botID: bot, settings: agent.DefaultSettings()}
	rt.settings.ToolsEnabled = true
	rt.settings.ToolNames = nil
	if _, _, err = a.qqGroupClient(ctx, id, "foreign"); err == nil {
		t.Fatal("foreign service could access group")
	}
	specs, _ := a.availableTools(ctx, rt)
	found := false
	for _, spec := range specs {
		if spec.Name == groupAnnouncementTool {
			found = true
		}
	}
	if !found {
		t.Fatal("QQ tool missing from live tool list")
	}
	result, err := a.executeTool(ctx, rt, domain.ToolCall{Name: groupAnnouncementTool, Arguments: "{}"}, nil)
	check(err)
	if !strings.Contains(result, "更新说明") || strings.Contains(result, "sensitive") || strings.Contains(result, "https:") {
		t.Fatal(result)
	}
	requestJSON(t, client, "POST", base+"welcome", map[string]bool{"enabled": false}, 200)
}

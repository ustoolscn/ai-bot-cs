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
	"testing"

	"ai-bot/backend/internal/config"
	"github.com/gin-gonic/gin"
)

func TestSingleBotServiceRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	(&App{}).supportRoutes(r.Group("/api"))

	routes := make(map[string]bool)
	for _, info := range r.Routes() {
		routes[info.Method+" "+info.Path] = true
	}

	want := []string{
		"GET /api/bots/:id/service",
		"PUT /api/bots/:id/service",
		"GET /api/bots/:id/service/handoff-hours",
		"PUT /api/bots/:id/service/handoff-hours",
		"GET /api/bots/:id/service/live-data",
		"POST /api/bots/:id/service/live-data/refresh",
	}
	for _, key := range want {
		if !routes[key] {
			t.Fatalf("missing expected single-service route: %s", key)
		}
	}

	forbidden := []string{
		"GET /api/bots/:id/services",
		"POST /api/bots/:id/services",
		"PUT /api/bots/:id/services/:item",
		"DELETE /api/bots/:id/services/:item",
	}
	for _, key := range forbidden {
		if routes[key] {
			t.Fatalf("legacy multi-service route should be removed: %s", key)
		}
	}

	// 验证非法机器人 ID 在单数客服路由下返回 404 而非 500。
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/bots/not-a-uuid/service", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("invalid bot id: got %d %s, want 404", w.Code, w.Body.String())
	}
}

func TestSingleBotServiceIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, dsn)
	a, err := New(ctx, config.Config{
		DataDir:       t.TempDir(),
		MasterKey:     []byte("0123456789abcdef0123456789abcdef"),
		AdminUsername: "admin",
		AdminPassword: "test-password",
	}, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.Router())
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	requestJSON(t, client, http.MethodPost, server.URL+"/api/auth/login", map[string]string{
		"username": "admin", "password": "test-password",
	}, http.StatusOK)

	// 1. 新建机器人自动创建唯一对应的 AI 客服
	botID := createdID(t, requestJSON(t, client, http.MethodPost, server.URL+"/api/bots", map[string]any{
		"name": "单客服机器人", "appId": "single-1", "appSecret": "secret", "enabled": true,
	}, http.StatusCreated))

	var svcCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM bot_services WHERE bot_id=$1", botID).Scan(&svcCount); err != nil || svcCount != 1 {
		t.Fatalf("expected 1 auto-created service, got %d (err=%v)", svcCount, err)
	}

	// 2. 数据库物理唯一约束禁止为同一机器人写入第二个客服
	if _, err := pool.Exec(ctx, "INSERT INTO bot_services(bot_id,name) VALUES($1,'第二个客服')", botID); err == nil {
		t.Fatal("expected unique constraint error when inserting second service for the same bot")
	}

	// 3. PUT /bots/:id/service 更新唯一客服后，无需在会话上绑定 service_id 即对全群生效
	requestJSON(t, client, http.MethodPut, server.URL+"/api/bots/"+botID+"/service", map[string]any{
		"name":         "专属小助手",
		"instructions": "专注解答售后问题",
		"settings":     map[string]any{"stylePrompt": "温和简练"},
	}, http.StatusOK)

	var convID string
	if err := pool.QueryRow(ctx, "INSERT INTO conversations(channel,bot_id,platform_id,type) VALUES('qq',$1,'g-single','group') RETURNING id::text", botID).Scan(&convID); err != nil {
		t.Fatal(err)
	}
	settings, role, _, err := a.conversationAgent(ctx, convID, a.agentSettings(ctx))
	if err != nil {
		t.Fatal(err)
	}
	if settings.PersonaName != "专属小助手" || role != "专注解答售后问题" || settings.StylePrompt != "温和简练" {
		t.Fatalf("unexpected conversationAgent: persona=%q role=%q style=%q", settings.PersonaName, role, settings.StylePrompt)
	}

	// 4. GET /bots 返回单个 service 对象，不再返回 services 数组
	botsRaw := requestJSON(t, client, http.MethodGet, server.URL+"/api/bots", nil, http.StatusOK)
	var botsResp struct {
		Data []struct {
			ID      string `json:"id"`
			Service *struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"service"`
		} `json:"data"`
	}
	if err := json.Unmarshal(botsRaw, &botsResp); err != nil || len(botsResp.Data) != 1 || botsResp.Data[0].Service == nil || botsResp.Data[0].Service.Name != "专属小助手" {
		t.Fatalf("unexpected bots response: %s (err=%v)", botsRaw, err)
	}
}

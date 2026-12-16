package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/qq"
)

func TestQQStateIndependentUpdates(t *testing.T) {
	var cache qqBotStateCache
	yes, no := true, false
	apply := func(ts int64, s qq.BotState, snapshot bool) bool {
		s.MemberOpenID = "bot"
		return cache.merge(s, time.Unix(ts, 0), snapshot)
	}
	apply(30, qq.BotState{ReceiveScope: "only_mention"}, false)
	cache.merge(qq.BotState{MemberOpenID: "bot", ReceiveScope: "all"}, time.Unix(30, 300), true)
	apply(32, qq.BotState{Permissions: []qq.BotPermission{{Permission: qq.MentionAll, Authorized: &no}}}, false)
	apply(20, qq.BotState{ReceiveScope: "all", Role: "admin", Proactive: &yes, Permissions: []qq.BotPermission{
		{Permission: qq.MentionAll, Authorized: &yes}, {Permission: qq.RemoveMember, Authorized: &yes},
	}}, true)
	s := cache.State
	if s.ReceiveScope != "only_mention" || s.Proactive == nil || !*s.Proactive || !s.Permissions[qq.RemoveMember] {
		t.Fatal(s)
	}
	if grant, ok := s.Permissions[qq.MentionAll]; !ok || grant {
		t.Fatal(s)
	}
	apply(31, qq.BotState{Role: "member"}, false)
	if len(cache.State.Permissions) != 1 {
		t.Fatal(cache.State)
	}
	apply(33, qq.BotState{Role: "admin"}, false)
	if len(cache.State.Permissions) != 0 {
		t.Fatal("stale grant after re-promotion")
	}
	if cache.merge(qq.BotState{MemberOpenID: "other", Proactive: &no}, time.Unix(40, 0), false) {
		t.Fatal("foreign event")
	}
	if !cache.merge(qq.BotState{MemberOpenID: "new", Role: "member"}, time.Unix(41, 0), true) || cache.State.Proactive != nil || apply(39, qq.BotState{Role: "admin"}, false) {
		t.Fatal("rejoin inherited old state")
	}
}

func TestQQAnnouncementIsolation(t *testing.T) {
	rt := &turnRuntime{conversationID: "room", botID: "bot", conversationType: "group", settings: agent.DefaultSettings()}
	rt.settings.ToolsEnabled = true
	rt.settings.ToolNames = nil
	if !toolSelected(rt, groupAnnouncementTool) {
		t.Fatal("QQ announcements must work without website data")
	}
	for _, alter := range []func(*turnRuntime){
		func(r *turnRuntime) { r.dryRun = true },
		func(r *turnRuntime) { r.conversationType = "private" },
		func(r *turnRuntime) { r.settings.ToolsEnabled = false },
		func(r *turnRuntime) { r.settings.ToolNames = []string{"get_announcements"} },
		func(r *turnRuntime) { r.botID = "" },
	} {
		copy := *rt
		alter(&copy)
		if toolSelected(&copy, groupAnnouncementTool) {
			t.Fatal("tool enabled outside scope")
		}
	}
	for _, args := range []map[string]any{{"group": "other"}, {"limit": 2.5}, {"limit": float64(6)}, {"limit": float64(1), "cursor": "a"}} {
		if _, err := (&App{}).readGroupAnnouncements(context.Background(), rt, args); err == nil {
			t.Fatal(args)
		}
	}
	page := qq.AnnouncementPage{}
	for i := 0; i < 7; i++ {
		kind := "announcement"
		if i == 0 {
			kind = "instruction"
		}
		page.Announces = append(page.Announces, qq.GroupAnnouncement{Type: kind, Content: strings.Repeat("<&群", 900), PublisherOpenID: "private", Images: []string{"https://gdynamic.qpic.cn/a"}})
	}
	result := groupAnnouncementSummary(page, 5)
	var out groupAnnouncementResult
	if json.Unmarshal([]byte(result), &out) != nil || !out.HasMore || len(out.Items) != 6 || !out.Items[0].Truncated || len([]rune(result)) > 5800 || strings.Contains(result, "private") || strings.Contains(result, "https:") {
		t.Fatal("invalid announcement projection")
	}
	imgs := announcementImages([]string{"http://gdynamic.qpic.cn/x", "https://gdynamic.qpic.cn.bad.example/x", "https://x@a.qq.com/x", "https://gdynamic.qpic.cn/a"})
	if len(imgs) != 1 || imgs[0] != "https://gdynamic.qpic.cn/a" {
		t.Fatal(imgs)
	}
}

func TestGroupWelcomeText(t *testing.T) {
	if welcomeText(" 欢迎\n入群！ ") != "欢迎 入群！" {
		t.Fatal("whitespace")
	}
	for _, bad := range []string{"@全体成员", "<qqbot-at-user />", "https://example.com", strings.Repeat("欢", 101)} {
		if welcomeText(bad) != "" {
			t.Fatal(bad)
		}
	}
}

package qq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGroupUpdatesHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			fmt.Fprint(w, `{"access_token":"test"}`)
			return
		}
		if r.Header.Get("Authorization") != "QQBot test" || r.Method != "GET" {
			t.Error("unexpected authorization or method")
		}
		switch r.URL.Path {
		case "/v2/groups/g/announces":
			if r.URL.Query().Get("cursor") != "p+/=" || r.URL.Query().Get("limit") != "5" {
				t.Error("cursor or limit")
			}
			fmt.Fprint(w, `{"announces":[{"type":"announcement","publish_time":"2026-12-03T16:31:08+08:00","content":"hello","pinned":true}],"next_cursor":"new"}`)
		case "/v2/groups/g/bot_state":
			fmt.Fprint(w, `{"member_openid":"bot","member_role":"member","recv_msg_setting":"only_mention","allow_proactive_msg":false}`)
		case "/v2/groups/unknown/bot_state":
			fmt.Fprint(w, `{"member_openid":"bot","member_role":"member","recv_msg_setting":"all"}`)
		case "/v2/groups/g/info":
			fmt.Fprint(w, `{"group_name":" test ","owner_openid":"owner","owner_union_openid":"union"}`)
		case "/v2/groups/stuck/announces":
			fmt.Fprint(w, `{"announces":[],"next_cursor":"same"}`)
		case "/v2/groups/limited/announces":
			w.WriteHeader(429)
		default:
			w.WriteHeader(403)
			fmt.Fprint(w, `{"code":11253,"message":"private-token"}`)
		}
	}))
	defer server.Close()
	c := NewClient("app", "secret", server.URL, server.URL+"/token")
	ctx := context.Background()
	p, err := c.GroupAnnouncements(ctx, "g", "p+/=", 5)
	if err != nil || len(p.Announces) != 1 || !p.Announces[0].Pinned || p.NextCursor != "new" {
		t.Fatal(p, err)
	}
	if _, err = c.GroupAnnouncements(ctx, "stuck", "same", 1); !errors.Is(err, ErrInvalidResponse) {
		t.Fatal(err)
	}
	if _, err = c.GroupAnnouncements(ctx, "limited", "", 2); !errors.Is(err, ErrReadRateLimit) {
		t.Fatal(err)
	}
	if _, err = c.GroupAnnouncements(ctx, "denied", "", 2); !errors.Is(err, ErrReadPermission) || strings.Contains(err.Error(), "private-token") {
		t.Fatal(err)
	}
	if _, err = c.GroupAnnouncements(ctx, "g", "", 51); err == nil {
		t.Fatal("invalid limit")
	}
	s, err := c.GroupBotState(ctx, "g")
	if err != nil || s.Proactive == nil || *s.Proactive {
		t.Fatal(s, err)
	}
	if _, err = c.GroupBotState(ctx, "unknown"); !errors.Is(err, ErrInvalidResponse) {
		t.Fatal(err)
	}
	info, err := c.GroupInfo(ctx, "g")
	if err != nil || info.Name != "test" || info.Owner != "owner" || info.OwnerUnion != "union" {
		t.Fatal(info, err)
	}
}

func TestParseBotStateChange(t *testing.T) {
	for _, tc := range []struct {
		kind, fields string
		valid        bool
	}{
		{ProactiveChange, `"bot_openid":"bot","allow_proactive_msg":false`, true},
		{ReceiveScopeChange, `"bot_openid":"bot","recv_msg_setting":"mention_and_context"`, true},
		{PermissionChange, `"bot_openid":"bot","changes":[{"permission":"remove_member","enabled":false}]`, true},
		{MemberRoleChange, `"member_openid":"bot","member_role":"admin","admin_permissions":[{"permission":"remove_member","group_authorized":false}]`, true},
		{ProactiveChange, `"bot_openid":"bot"`, false},
		{ReceiveScopeChange, `"bot_openid":"bot","recv_msg_setting":"unknown"`, false},
		{PermissionChange, `"bot_openid":"bot","changes":[{"permission":"remove_member"}]`, false},
		{MemberRoleChange, `"member_role":"admin"`, false},
	} {
		v, ok := ParseBotStateChange(Envelope{T: tc.kind, D: json.RawMessage(`{"timestamp":123,"group_openid":"g",` + tc.fields + "}")})
		if ok != tc.valid || (ok && v.MemberOpenID != "bot") {
			t.Fatal(tc, v)
		}
		if ok && (tc.kind == PermissionChange || tc.kind == MemberRoleChange) && (len(v.Permissions) != 1 || v.Permissions[0].Authorized == nil || *v.Permissions[0].Authorized) {
			t.Fatal(v)
		}
	}
}

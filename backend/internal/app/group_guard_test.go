package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ai-bot/backend/internal/openai"
)

func TestJoinReviewHelpers(t *testing.T) {
	if got := normalizeJoinRejectAction(""); got != "ignore" {
		t.Fatalf("empty action = %q, want ignore", got)
	}
	if got := normalizeJoinRejectAction("  decline "); got != "decline" {
		t.Fatalf("trimmed action = %q, want decline", got)
	}

	emptyState := buildJoinReviewState(joinReviewJobPayload{})
	if emptyState["验证消息"] != "（未填写）" {
		t.Fatalf("empty verify message = %#v", emptyState["验证消息"])
	}
	if summary := joinRequestSummary(joinReviewJobPayload{}); summary != "无验证内容" {
		t.Fatalf("empty summary = %q", summary)
	}

	payload := joinReviewJobPayload{
		Username:      "新同学",
		ApplySource:   "群号搜索",
		InvitedBy:     "老群友",
		VerifyMessage: "购买了年度会员，订单号 20261130",
		QAList: []joinQA{
			{Question: "从哪里了解到本群？", Answer: "官网文档"},
			{Question: "你的需求是什么？", Answer: "咨询 API 接入"},
		},
	}
	state := buildJoinReviewState(payload)
	if state["申请人昵称"] != "新同学" || state["申请来源"] != "群号搜索" || state["邀请人"] != "老群友" {
		t.Fatalf("unexpected metadata in state: %#v", state)
	}
	qaList, ok := state["入群问答"].([]map[string]string)
	if !ok || len(qaList) != 2 || qaList[0]["问题"] != "从哪里了解到本群？" || qaList[0]["回答"] != "官网文档" {
		t.Fatalf("unexpected qa list: %#v", state["入群问答"])
	}

	summary := joinRequestSummary(payload)
	for _, want := range []string{"申请人：新同学", "验证消息：购买了年度会员", "官网文档"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("summary %q missing %q", summary, want)
		}
	}
	longSummary := joinRequestSummary(joinReviewJobPayload{VerifyMessage: strings.Repeat("字", 200)})
	if len([]rune(longSummary)) > 121 {
		t.Fatalf("summary not truncated: len=%d", len([]rune(longSummary)))
	}
}

func TestTypeSafeJoinReviewDecision(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			State     map[string]any
			Questions map[string]struct{ Type, Instructions string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Questions) != 1 || body.Questions["approve"].Type != "noul" {
			t.Fatalf("unexpected questions: %+v", body.Questions)
		}
		if body.State["验证消息"] != "订单号 12345" {
			t.Fatalf("unexpected state: %+v", body.State)
		}
		io.WriteString(w, `{"answers":{"approve":{"type":"noul","noul":0.88}},"usage":{"input_tokens":18,"output_tokens":2}}`)
	}))
	defer server.Close()

	cl := openai.New(server.URL+"/v1", "test-key", "jev-latest", time.Second)
	rawState, _ := json.Marshal(buildJoinReviewState(joinReviewJobPayload{VerifyMessage: "订单号 12345"}))
	res, err := cl.TypeSafeDecision(context.Background(), json.RawMessage(rawState), map[string]string{
		"approve": "入群通过规则：提供订单号即可通过。",
	})
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Approve *bool `json:"approve"`
	}
	if err := json.Unmarshal([]byte(res.Content), &out); err != nil || out.Approve == nil || !*out.Approve {
		t.Fatalf("unexpected result: %s, err=%v", res.Content, err)
	}
}

func TestMatchJoinExactAnswer(t *testing.T) {
	policy := guardPolicy{JoinAnswer: "  通关口令  "}
	if !matchJoinExactAnswer(policy, "通关口令", nil) {
		t.Fatal("expected verify message match")
	}
	if !matchJoinExactAnswer(policy, "其他", []joinQA{{Question: "口令", Answer: "通关口令"}}) {
		t.Fatal("expected qa answer match")
	}
	if matchJoinExactAnswer(policy, "错误口令", []joinQA{{Question: "口令", Answer: "不对"}}) {
		t.Fatal("unexpected match for wrong answer")
	}
	if matchJoinExactAnswer(guardPolicy{}, "任意", nil) {
		t.Fatal("empty joinAnswer should never match")
	}
}

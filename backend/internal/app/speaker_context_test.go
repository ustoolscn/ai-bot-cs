package app

import (
	"context"
	"encoding/json"
	"image/color"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
	"ai-bot/backend/internal/storage"
)

func TestGroupImageAttributionSeparatesOtherMemberImageFromCurrentSpeaker(t *testing.T) {
	var capturedReq map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &capturedReq)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"充值可以在后台钱包页操作。"}}],"usage":{"prompt_tokens":100,"completion_tokens":15}}`)
	}))
	defer srv.Close()

	a := &App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cl := openai.New(srv.URL, "k", "gpt-vision", 5*time.Second)
	s := agent.DefaultSettings()
	s.ToolsEnabled = false

	t1 := time.Date(2026, 12, 2, 7, 0, 0, 0, time.UTC) // 15:00 CST
	imgCtx := contextImageBundle{
		HistoryCount: 1,
		CurrentCount: 0,
		TotalCount:   1,
		ByMessage: map[string][]numberedImage{
			"msg-a": {{
				Ref: imageAssetRef{
					ID:        "img_1",
					MessageID: "msg-a",
					SenderID:  "openid-user-a-0000000000000001",
					Sender:    "张三",
					Direction: "inbound",
					EventAt:   t1,
				},
				Part: domain.ChatContentPart{
					Type:    "image",
					URL:     "/api/messages/msg-a/attachments/0",
					DataURL: "data:image/png;base64,aW1hZ2U=",
				},
			}},
		},
	}

	out := a.runAgent(context.Background(), agentInput{
		rt: &turnRuntime{
			settings:         s,
			conversationType: "group",
			senderID:         "openid-user-b-0000000000000002",
			senderName:       "李四",
		},
		client: cl,
		history: []agent.Turn{
			{ID: "msg-a", Role: "user", SenderID: "openid-user-a-0000000000000001", Name: "张三", Content: "[图片]", EventAt: t1},
		},
		userContent:  "请问怎么充值？",
		imageContext: imgCtx,
	})
	if out.err != nil {
		t.Fatalf("runAgent error: %v", out.err)
	}

	msgs, ok := capturedReq["messages"].([]any)
	if !ok || len(msgs) < 4 {
		t.Fatalf("expected system + history + current messages, got %#v", capturedReq["messages"])
	}

	// 1. Dynamic system prompt explicitly states current speaker did NOT send an image.
	sysDyn, _ := msgs[1].(map[string]any)["content"].(string)
	for _, want := range []string{"当前发言人：李四", "本轮未发送新图片", "绝不可把其他群友的历史图片误当成当前发言人发的图"} {
		if !strings.Contains(sysDyn, want) {
			t.Fatalf("system prompt missing %q:\n%s", want, sysDyn)
		}
	}

	// 2. Historical image message explicitly labels img_1 as sent by 张三 (other member, NOT current speaker).
	histBytes, _ := json.Marshal(msgs[2])
	histStr := string(histBytes)
	for _, want := range []string{"[15:00] 张三: [图片 img_1]", "[图片 img_1｜发送者：张三（其他群友历史发送，非当前发言人）｜15:00]", `"image_url"`} {
		if !strings.Contains(histStr, want) {
			t.Fatalf("history message missing %q:\n%s", want, histStr)
		}
	}

	// 3. Current turn message explicitly identifies 李四 with NO image attached.
	currMsg := msgs[len(msgs)-1].(map[string]any)
	currText, isStr := currMsg["content"].(string)
	if !isStr {
		t.Fatalf("expected current turn without image to be plain text, got %#v", currMsg["content"])
	}
	for _, want := range []string{"【当前待回复群消息｜发言人：李四｜本轮未附带图片】", "李四: 请问怎么充值？"} {
		if !strings.Contains(currText, want) {
			t.Fatalf("current message missing %q:\n%s", want, currText)
		}
	}
}

func TestGroupHistorySpeakerDisambiguationAndReplyTarget(t *testing.T) {
	var capturedReq map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &capturedReq)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"好的"}}],"usage":{"prompt_tokens":50,"completion_tokens":5}}`)
	}))
	defer srv.Close()

	a := &App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cl := openai.New(srv.URL, "k", "gpt-4o", 5*time.Second)
	s := agent.DefaultSettings()
	s.ToolsEnabled = false

	idA := "A1B2C3D4E5F60000111122223333AAAA"
	idB := "A1B2C3D4E5F60000111122223333BBBB"
	idC := "99887766554433221100AABBCCDDEEFF"
	t0 := time.Date(2026, 12, 2, 6, 58, 0, 0, time.UTC) // 14:58 CST

	out := a.runAgent(context.Background(), agentInput{
		rt: &turnRuntime{
			settings:         s,
			conversationType: "group",
			senderID:         idB,
			senderName:       "momo",
		},
		client: cl,
		history: []agent.Turn{
			{ID: "m1", Role: "user", SenderID: idA, Name: "momo", Content: "401 报错怎么回事", EventAt: t0},
			{ID: "m2", Role: "user", SenderID: idB, Name: "momo", Content: "Claude 怎么收费", EventAt: t0.Add(time.Minute)},
			{ID: "m3", Role: "assistant", ReplyToSender: idA, ReplyToName: "momo", Content: "401 一般是 Key 失效了。", EventAt: t0.Add(2 * time.Minute)},
			{ID: "m4", Role: "user", SenderID: idC, Name: "", Content: "路过看看", EventAt: t0.Add(3 * time.Minute)},
		},
		userContent: "那我的问题呢？",
	})
	if out.err != nil {
		t.Fatalf("runAgent error: %v", out.err)
	}

	rawWire, _ := json.Marshal(capturedReq["messages"])
	wire := string(rawWire)
	// Same nickname "momo" for two distinct IDs must be disambiguated consistently.
	for _, want := range []string{
		"momo(#AAAA): 401 报错怎么回事",
		"momo(#BBBB)（当前发言人）: Claude 怎么收费",
		"（以下为机器人对 momo(#AAAA) 的历史回复）",
		"成员_DDEEFF: 路过看看",
		"【当前待回复群消息｜发言人：momo(#BBBB)】",
		"momo(#BBBB): 那我的问题呢？",
	} {
		if !strings.Contains(wire, want) {
			t.Fatalf("wire payload missing %q:\n%s", want, wire)
		}
	}
	// Raw 32-char openid must not leak as speaker label.
	if strings.Contains(wire, idC) {
		t.Fatalf("raw 32-char openid leaked into wire messages:\n%s", wire)
	}
	// Assistant turn content itself remains clean prose (no timestamp or prefix pollution).
	msgs := capturedReq["messages"].([]any)
	foundAssistant := false
	for _, raw := range msgs {
		m := raw.(map[string]any)
		if m["role"] == "assistant" {
			foundAssistant = true
			if m["content"] != "401 一般是 Key 失效了。" {
				t.Fatalf("assistant content should stay clean, got %#v", m["content"])
			}
		}
	}
	if !foundAssistant {
		t.Fatalf("expected assistant message on wire")
	}
}

func TestGroupEarlier24hImagesAndCurrentImageLabeling(t *testing.T) {
	tEarly := time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC) // 10:00 CST
	tCurr := time.Date(2026, 12, 2, 7, 5, 0, 0, time.UTC)  // 15:05 CST
	imgPart := domain.ChatContentPart{Type: "image", DataURL: "data:image/png;base64,aW1hZ2U="}
	imgs := contextImageBundle{
		HistoryCount: 2,
		CurrentCount: 1,
		TotalCount:   3,
		Earlier: []numberedImage{
			{
				Ref:  imageAssetRef{ID: "img_1", SenderID: "u-a", Sender: "王五", Direction: "inbound", EventAt: tEarly, Caption: "风景照"},
				Part: imgPart,
			},
			{
				Ref:  imageAssetRef{ID: "img_2", Direction: "outbound", EventAt: tEarly.Add(time.Minute)},
				Part: imgPart,
			},
		},
		Current: []numberedImage{
			{
				Ref:  imageAssetRef{ID: "img_3", SenderID: "u-b", Sender: "李四", Direction: "inbound", EventAt: tCurr},
				Part: imgPart,
			},
		},
	}

	reg := newSpeakerRegistry("group", "u-b", "李四", nil, imgs)
	hist := historyMessagesWithImages(nil, imgs, "group", reg)
	if len(hist) != 1 || hist[0].Name != earlierImagesMessageName {
		t.Fatalf("expected 1 earlier archive message, got %#v", hist)
	}
	if !strings.Contains(hist[0].Content, "王五（其他群友历史发送，非当前发言人）") || !strings.Contains(hist[0].Content, "机器人：[图片 img_2]") {
		t.Fatalf("unexpected earlier summary content:\n%s", hist[0].Content)
	}
	if len(hist[0].Parts) != 4 ||
		!strings.Contains(hist[0].Parts[0].Text, "[图片 img_1｜发送者：王五（其他群友历史发送，非当前发言人）｜10:00]") ||
		!strings.Contains(hist[0].Parts[2].Text, "[图片 img_2｜发送者：机器人｜10:01]") {
		t.Fatalf("unexpected earlier image labels: %#v", hist[0].Parts)
	}

	currParts := buildLabeledImageParts(imgs.Current, reg, true, false)
	if len(currParts) != 2 || !strings.Contains(currParts[0].Text, "[图片 img_3｜发送者：李四（当前发言人本轮发送）｜15:05]") {
		t.Fatalf("unexpected current image labels: %#v", currParts)
	}
}

func TestRewriteAndPerceptionKeepGroupSpeakersDistinct(t *testing.T) {
	turns := []agent.Turn{
		{ID: "1", Role: "user", SenderID: "uA", Name: "张三", Content: "Claude 4.5 报错 429"},
		{ID: "2", Role: "user", SenderID: "uB", Name: "李四", Content: "支持微信充值吗"},
		{ID: "3", Role: "assistant", ReplyToSender: "uA", ReplyToName: "张三", Content: "429 是并发限流"},
	}

	rewrite := formatRewriteTranscript("group", "uB", "李四", turns, "那个怎么弄？")
	for _, want := range []string{
		"张三：Claude 4.5 报错 429",
		"李四（当前发言人）：支持微信充值吗",
		"客服（回复 张三）：429 是并发限流",
		"当前发言人（李四）最新一句：那个怎么弄？",
	} {
		if !strings.Contains(rewrite, want) {
			t.Fatalf("rewrite transcript missing %q:\n%s", want, rewrite)
		}
	}

	recent, speaker := formatPerceptionRecent("group", "uB", "李四", turns)
	if speaker != "李四" {
		t.Fatalf("expected speaker 李四, got %q", speaker)
	}
	joined := strings.Join(recent, "\n")
	for _, want := range []string{
		"张三：Claude 4.5 报错 429",
		"李四（当前发言人）：支持微信充值吗",
		"你（回复 张三）：429 是并发限流",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("perception recent missing %q:\n%s", want, joined)
		}
	}
}

func TestGroupSpeakerResolutionAndReplyTargetIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, dsn)
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &App{db: pool, images: store, log: slog.New(slog.NewTextHandler(io.Discard, nil))}

	var botID, convID string
	if err := pool.QueryRow(ctx, "INSERT INTO bots(name,app_id,app_secret_enc) VALUES('bot','spk-test','enc') RETURNING id::text").Scan(&botID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO conversations(channel,bot_id,type,platform_id) VALUES('qq',$1,'group','g-spk') RETURNING id::text", botID).Scan(&convID); err != nil {
		t.Fatal(err)
	}
	idA := "OPENID00000000000000000000000AAA"
	idB := "OPENID00000000000000000000000BBB"
	if _, err := pool.Exec(ctx, `INSERT INTO conversation_members(conversation_id,platform_user_id,display_name) VALUES($1,$2,'张三'),($1,$3,'李四')`, convID, idA, idB); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	imgBytes := makeSolidPNG(t, 12, 12, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	key, err := store.Save(ctx, "a.png", imgBytes)
	if err != nil {
		t.Fatal(err)
	}
	partsJSON, _ := json.Marshal([]domain.ContentPart{{Type: "image", StorageKey: key, ContentType: "image/png", Filename: "a.png"}})

	// Message from A with empty sender_name on messages row (nickname lives in conversation_members) + image.
	var msgA, msgB string
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,platform_message_id,event_type,content,parts,status,event_at,created_at) VALUES('qq',$1,$2,'inbound',$3,'','plat-a','GROUP_MESSAGE_CREATE','',$4::jsonb,'received',$5,$5) RETURNING id::text`, botID, convID, idA, string(partsJSON), now.Add(-2*time.Minute)).Scan(&msgA); err != nil {
		t.Fatal(err)
	}
	// Bot replies to A.
	if _, err := pool.Exec(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,event_type,content,reply_to_message_id,status,event_at,created_at) VALUES('qq',$1,$2,'outbound','AI_RESPONSE','这个报错是 Key 无效。','plat-a','sent',$3,$3)`, botID, convID, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Current message from B with empty sender_name.
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,platform_message_id,event_type,content,status,event_at,created_at) VALUES('qq',$1,$2,'inbound',$3,'','plat-b','GROUP_MESSAGE_CREATE','请问怎么充值','received',$4,$4) RETURNING id::text`, botID, convID, idB, now).Scan(&msgB); err != nil {
		t.Fatal(err)
	}

	turns, _, _ := a.loadHistory(ctx, convID, msgB, now, "", agent.DefaultSettings(), 10)
	if len(turns) != 2 {
		t.Fatalf("expected 2 history turns, got %d: %#v", len(turns), turns)
	}
	if turns[0].SenderID != idA || turns[0].Name != "张三" {
		t.Fatalf("expected turn[0] resolved from conversation_members as 张三, got %#v", turns[0])
	}
	if turns[1].Role != "assistant" || turns[1].ReplyToSender != idA || turns[1].ReplyToName != "张三" {
		t.Fatalf("expected assistant turn to resolve reply target 张三, got %#v", turns[1])
	}

	imgCtx := a.loadConversationImageContext(ctx, convID, msgB, now, turns, nil)
	attached := imgCtx.ByMessage[msgA]
	if len(attached) != 1 || attached[0].Ref.SenderID != idA || attached[0].Ref.Sender != "张三" {
		t.Fatalf("expected history image attributed to 张三 (%s), got %#v", idA, attached)
	}

	decTurns, err := a.decisionHistory(ctx, inboxJob{ConversationID: convID, MessageID: msgB, ContextLimit: 10}, idB)
	if err != nil {
		t.Fatal(err)
	}
	if len(decTurns) != 2 || decTurns[0].Name != "张三" || decTurns[1].ReplyTo != "张三" {
		t.Fatalf("unexpected decisionHistory attribution: %#v", decTurns)
	}
}

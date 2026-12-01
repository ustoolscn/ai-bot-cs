package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-bot/backend/internal/config"
	"ai-bot/backend/internal/qq"
)

func TestDecisionHistoryVisibilityAndWindow(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	db := newIntegrationSchema(t, ctx, url)
	a := &App{db: db}
	var bot string
	j := inboxJob{ContextLimit: 20}
	if err := db.QueryRow(ctx, `INSERT INTO bots(name,app_id,app_secret_enc) VALUES('bot','app','secret') RETURNING id::text`).Scan(&bot); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO conversations(channel,bot_id,platform_id,type,moderation_cutoff) VALUES('qq',$1,'g','group','2026-01-01') RETURNING id::text`, bot).Scan(&j.ConversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO blocked_users(bot_id,conversation_id,platform_user_id) VALUES($1,NULL,'global'),($1,$2,'local')`, bot, j.ConversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO conversation_members(conversation_id,platform_user_id,is_staff) VALUES($1,'staff',true)`, j.ConversationID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,event_type,status,context_excluded,content,event_at,created_at)
		SELECT 'qq',$1,$2,direction,who,kind,status,hidden,body,'2026-01-01'::date + n * interval '1 second','2026-01-01'::date + seq * interval '1 second'
		FROM (VALUES
		(0,0,'inbound','alice','','received',false,'before cutoff'),
		(1,1,'inbound','alice','','received',false,'业务问题'),
		(2,2,'inbound','bob','','received',false,'群聊'),
		(3,3,'outbound','','AI_RESPONSE','sent',false,repeat('答',400)),
		(4,4,'inbound','staff','','received',false,'人工建议'),
		(5,5,'outbound','','HUMAN_REPLY','sent',false,'请重试'),
		(6,6,'inbound','alice','','received',true,'excluded'),
		(7,7,'outbound','','HUMAN_REPLY','retracted',false,'retracted'),
		(8,8,'inbound','global','','received',false,'global blocked'),
		(9,9,'inbound','local','','received',false,'local blocked'),
		(10,10,'outbound','','PROCESSING_ACK','sent',false,'ack'),
		(11,11,'outbound','','AI_RESPONSE','pending',false,'pending'),
		(12,12,'inbound','alice','','received',false,'还是不行'),
		(12,13,'inbound','alice','','received',false,'later')
		) AS msgs(n,seq,direction,who,kind,status,hidden,body)`, bot, j.ConversationID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT id::text FROM messages WHERE content='还是不行'`).Scan(&j.MessageID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE messages SET platform_message_id='question' WHERE content='业务问题'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE messages SET reply_to_message_id='question' WHERE event_type='AI_RESPONSE' AND status='sent'`); err != nil {
		t.Fatal(err)
	}
	got, err := a.decisionHistory(ctx, j, "alice")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"业务问题", "群聊", strings.Repeat("答", 300) + "…", "人工建议", "请重试"}
	roles := []string{"群成员", "群成员", "机器人", "人工客服", "人工客服"}
	if len(got) != len(want) {
		t.Fatalf("unexpected history: %+v", got)
	}
	for i, turn := range got {
		if turn.Content != want[i] || turn.Role != roles[i] || turn.Answered != (i == 0) || turn.SameSender != (i == 0) {
			t.Fatalf("turn %d: %+v", i, turn)
		}
	}
	for _, limit := range []int{0, 1} {
		j.ContextLimit = limit
		recent, err := a.decisionHistory(ctx, j, "alice")
		if err != nil || len(recent) != len(want) {
			t.Fatalf("routing context at limit %d: %+v, %v", limit, recent, err)
		}
	}
	j.ContextLimit = 2
	got, err = a.decisionHistory(ctx, j, "alice")
	if err != nil || len(got) != 1 || got[0].Content != "请重试" {
		t.Fatalf("limited history: %+v, %v", got, err)
	}
}

func TestSocialOnlyRequiresWholeMessage(t *testing.T) {
	for _, q := range []string{"你好！", "您好", "谢谢你", " Hello! "} {
		if !socialOnly(q) {
			t.Errorf("unnecessary retrieval for %q", q)
		}
	}
	for _, q := range []string{"你好，怎么退款？", "还是不行", "hi, what is the price?", "你好\n用户引用的原文：支付失败"} {
		if socialOnly(q) {
			t.Errorf("business context lost for %q", q)
		}
	}
}

func TestDirectNameCall(t *testing.T) {
	if directNameCall("小花你在吗", []decisionTurn{{Name: "小花", Role: "群成员"}}, "小花") {
		t.Error("ambiguous call to a same-named group member must go to the judge")
	}
	for _, text := range []string{"小花你在吗？", "小花，帮我看下", "小花 你好！", "客服小Q，在不在？"} {
		if !directNameCall(text, nil, "小花", "客服小q") {
			t.Errorf("missed direct call %q", text)
		}
	}
	for _, text := range []string{"你在吗", "小花猫，你在吗", "我问过小花你在吗", "小花今天在线吗", "小花，你在吗是他问的", "“小花，帮我看下”", "谁能转告小花？"} {
		if directNameCall(text, nil, "", "小花") {
			t.Errorf("unexpected forced reply to %q", text)
		}
	}
}

func TestAnalyzeAddresseeAndWeighting(t *testing.T) {
	approx := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

	t.Run("structured leading @other member", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			SelfNames: []string{"小助手", "客服Bot"},
			Segments: []qqTurnContext{{
				RawContent:     "<@userB> 你用的哪个模型？报错怎么解决的？",
				DisplayContent: "@老王 你用的哪个模型？报错怎么解决的？",
				Mentions: []qq.MentionTarget{{
					ID: "userB", AllIDs: []string{"userB"}, Name: "老王", Bot: false, IsYou: false,
				}},
			}},
		})
		if sig.MentionsBot || !sig.MentionsOther || !sig.StructuredOtherMention || !sig.LeadingMentionOther {
			t.Fatalf("unexpected signals: %+v", sig)
		}
		if !slices.Equal(sig.MentionedOthers, []string{"老王"}) {
			t.Fatalf("unexpected mentioned others: %v", sig.MentionedOthers)
		}
		w := evaluateAddresseeWeight(sig)
		if !approx(w.WeightDelta, weightLeadingStructuredOther) || !approx(w.RequiredConfidence, 0.88) || !w.SuppressChimeIn {
			t.Fatalf("unexpected weight: %+v", w)
		}
	})

	t.Run("raw <@openid> tag without mentions array", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			SelfNames: []string{"小助手"},
			Segments: []qqTurnContext{{
				RawContent:     "<@!userB> 帮我看下报价",
				DisplayContent: "@张三 帮我看下报价",
				MentionNames:   map[string]string{"userB": "张三"},
			}},
		})
		if !sig.MentionsOther || !sig.StructuredOtherMention || !sig.LeadingMentionOther || !slices.Equal(sig.MentionedOthers, []string{"张三"}) {
			t.Fatalf("unexpected signals: %+v", sig)
		}
		w := evaluateAddresseeWeight(sig)
		if !approx(w.WeightDelta, weightLeadingStructuredOther) {
			t.Fatalf("unexpected weight: %+v", w)
		}
	})

	t.Run("inline @other while asking bot", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			SelfNames: []string{"小助手"},
			Segments: []qqTurnContext{{
				RawContent:     "小助手帮我看下 <@userB> 刚才发的账号为啥充值失败",
				DisplayContent: "小助手帮我看下 @老王 刚才发的账号为啥充值失败",
				Mentions: []qq.MentionTarget{{
					ID: "userB", AllIDs: []string{"userB"}, Name: "老王",
				}},
			}},
		})
		if !sig.MentionsOther || sig.LeadingMentionOther {
			t.Fatalf("expected inline mention (not leading), got %+v", sig)
		}
		w := evaluateAddresseeWeight(sig)
		if !approx(w.WeightDelta, weightInlineOtherMention) || !approx(w.RequiredConfidence, 0.75) {
			t.Fatalf("unexpected weight: %+v", w)
		}
	})

	t.Run("stripped tag in content with structured mention still counts as leading", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			Segments: []qqTurnContext{{
				RawContent:     "你昨天说的方法发我一下",
				DisplayContent: "你昨天说的方法发我一下",
				Mentions: []qq.MentionTarget{{
					ID: "userB", AllIDs: []string{"userB"}, Name: "老王",
				}},
			}},
		})
		if !sig.MentionsOther || !sig.LeadingMentionOther {
			t.Fatalf("expected leading other mention when tag stripped, got %+v", sig)
		}
	})

	t.Run("plain text @known member with unicode thin space", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType:   "GROUP_MESSAGE_CREATE",
			SenderID:    "userA",
			SelfNames:   []string{"小助手"},
			MemberNames: []string{"老王", "老王同学"},
			Segments: []qqTurnContext{{
				RawContent:     "@老王同学\u2005你那边能连上吗",
				DisplayContent: "@老王同学\u2005你那边能连上吗",
			}},
		})
		if !sig.MentionsOther || !sig.StructuredOtherMention || !sig.LeadingMentionOther || !slices.Equal(sig.MentionedOthers, []string{"老王同学"}) {
			t.Fatalf("unexpected signals: %+v", sig)
		}
	})

	t.Run("plain text leading @unknown Chinese member", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			SelfNames: []string{"小助手"},
			Segments: []qqTurnContext{{
				RawContent:     "@李四 明天一起开会吗",
				DisplayContent: "@李四 明天一起开会吗",
			}},
		})
		if !sig.MentionsOther || sig.StructuredOtherMention || !sig.LeadingMentionOther || !slices.Equal(sig.MentionedOthers, []string{"李四"}) {
			t.Fatalf("unexpected signals: %+v", sig)
		}
		w := evaluateAddresseeWeight(sig)
		if !approx(w.WeightDelta, weightLeadingPlainOther) {
			t.Fatalf("unexpected weight: %+v", w)
		}
	})

	t.Run("mention other bot gets strongest penalty", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			Segments: []qqTurnContext{{
				RawContent:     "<@bot2> 查一下北京天气",
				DisplayContent: "@天气君 查一下北京天气",
				Mentions: []qq.MentionTarget{{
					ID: "bot2", AllIDs: []string{"bot2"}, Name: "天气君", Bot: true, IsYou: false,
				}},
			}},
		})
		if !sig.MentionsOtherBot || sig.MentionsBot {
			t.Fatalf("unexpected signals: %+v", sig)
		}
		w := evaluateAddresseeWeight(sig)
		if !approx(w.WeightDelta, weightMentionsOtherBot) || !approx(w.RequiredConfidence, 0.95) {
			t.Fatalf("unexpected weight: %+v", w)
		}
	})

	t.Run("mention both bot and other does not suppress", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType:   "GROUP_AT_MESSAGE_CREATE",
			MentionsBot: true,
			SenderID:    "userA",
			SelfNames:   []string{"小助手"},
			Segments: []qqTurnContext{{
				RawContent:     "<@bot> <@userB> 你们谁知道价格",
				DisplayContent: "@小助手 @老王 你们谁知道价格",
				Mentions: []qq.MentionTarget{
					{ID: "bot", AllIDs: []string{"bot"}, Name: "小助手", Bot: true, IsYou: true},
					{ID: "userB", AllIDs: []string{"userB"}, Name: "老王", Bot: false, IsYou: false},
				},
			}},
		})
		if !sig.MentionsBot || !sig.MentionsOther {
			t.Fatalf("unexpected signals: %+v", sig)
		}
		w := evaluateAddresseeWeight(sig)
		if w.WeightDelta <= 0 || w.SuppressChimeIn {
			t.Fatalf("bot mention must not be suppressed: %+v", w)
		}
	})

	t.Run("plain @self, emails, and code annotations are not @other", func(t *testing.T) {
		cases := []string{
			"@小助手 在吗",
			"@小助手帮我看下报错",
			"我的邮箱是 test@gmail.com 充不了值",
			"@Transactional\npublic void save() {}",
			"@app.route('/api') 为什么报 500",
			"@import \"tailwindcss\"; 怎么配",
		}
		for _, text := range cases {
			sig := analyzeAddressee(addresseeInput{
				EventType: "GROUP_MESSAGE_CREATE",
				SenderID:  "userA",
				SelfNames: []string{"小助手"},
				Segments:  []qqTurnContext{{RawContent: text, DisplayContent: text}},
			})
			if sig.MentionsOther || sig.MentionsOtherBot {
				t.Errorf("false positive @other for %q: %+v", text, sig)
			}
			w := evaluateAddresseeWeight(sig)
			if w.WeightDelta < 0 {
				t.Errorf("unexpected negative weight for %q: %+v", text, w)
			}
		}
	})

	t.Run("self-mention by sender is ignored", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			Segments: []qqTurnContext{{
				RawContent:     "<@userA> 测试一下",
				DisplayContent: "@A 测试一下",
				Mentions:       []qq.MentionTarget{{ID: "userA", AllIDs: []string{"userA"}, Name: "A"}},
			}},
		})
		if sig.MentionsOther {
			t.Fatalf("sender self-mention should not count as other: %+v", sig)
		}
	})

	t.Run("mention all suppresses chime-in with mild weight", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "admin",
			Segments: []qqTurnContext{{
				RawContent:     "今晚十点系统维护",
				DisplayContent: "今晚十点系统维护",
				Mentions:       []qq.MentionTarget{{Scope: "all"}},
			}},
		})
		if !sig.MentionsAll || sig.MentionsOther {
			t.Fatalf("unexpected signals: %+v", sig)
		}
		w := evaluateAddresseeWeight(sig)
		if !approx(w.WeightDelta, weightMentionsAll) || !w.SuppressChimeIn {
			t.Fatalf("unexpected weight: %+v", w)
		}
	})

	t.Run("multi-segment batch preserves leading @other from first message", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			Segments: []qqTurnContext{
				{
					RawContent:     "<@userB>",
					DisplayContent: "@老王",
					Mentions:       []qq.MentionTarget{{ID: "userB", AllIDs: []string{"userB"}, Name: "老王"}},
				},
				{
					RawContent:     "你昨天那个接口报错解决了吗",
					DisplayContent: "你昨天那个接口报错解决了吗",
				},
			},
		})
		if !sig.MentionsOther || !sig.LeadingMentionOther || !slices.Equal(sig.MentionedOthers, []string{"老王"}) {
			t.Fatalf("multi-segment mention lost: %+v", sig)
		}
	})

	t.Run("quote target roles apply proper weights", func(t *testing.T) {
		memberSig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			Segments:  []qqTurnContext{{RawContent: "你怎么修好的", DisplayContent: "你怎么修好的", HasQuote: true, QuoteTargetRole: "member", QuoteTargetName: "老王"}},
		})
		mw := evaluateAddresseeWeight(memberSig)
		if !approx(mw.WeightDelta, weightQuoteOtherMember) || !mw.SuppressChimeIn {
			t.Fatalf("unexpected member quote weight: %+v", mw)
		}

		botSig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			Segments:  []qqTurnContext{{RawContent: "还是不行", DisplayContent: "还是不行", HasQuote: true, QuoteTargetRole: "bot", QuoteTargetName: "机器人"}},
		})
		bw := evaluateAddresseeWeight(botSig)
		if !approx(bw.WeightDelta, weightQuoteBot) || bw.SuppressChimeIn {
			t.Fatalf("unexpected bot quote weight: %+v", bw)
		}

		selfSig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			Segments:  []qqTurnContext{{RawContent: "有人看下吗", DisplayContent: "有人看下吗", HasQuote: true, QuoteTargetRole: "self", QuoteTargetName: "userA"}},
		})
		sw := evaluateAddresseeWeight(selfSig)
		if !approx(sw.WeightDelta, 0) {
			t.Fatalf("self quote should have neutral weight, got %+v", sw)
		}
	})
}

func TestApplyAddresseeDecisionGate(t *testing.T) {
	boolPtr := func(v bool) *bool { return &v }
	floatPtr := func(v float64) *float64 { return &v }

	leadingOtherSig := addresseeSignals{
		MentionsOther:          true,
		StructuredOtherMention: true,
		LeadingMentionOther:    true,
		MentionedOthers:        []string{"老王"},
	}
	leadingOtherWeight := evaluateAddresseeWeight(leadingOtherSig)

	t.Run("blocks false-positive reply when weighted score below 0.50", func(t *testing.T) {
		p := TurnPerception{
			Reply:           boolPtr(true),
			Addressee:       "unclear",
			ReplyConfidence: floatPtr(0.72),
			ReplyMode:       "help",
			UserMood:        "平静",
		}
		blocked := applyAddresseeDecisionGate(&p, leadingOtherSig, leadingOtherWeight)
		if !blocked || *p.Reply {
			t.Fatalf("expected reply to be blocked, got blocked=%v perception=%+v", blocked, p)
		}
		if p.WeightedScore == nil || math.Abs(*p.WeightedScore-0.34) > 1e-6 {
			t.Fatalf("expected weightedScore=0.34, got %+v", p.WeightedScore)
		}
		detail := formatPerceptionFinish(p, "小助手", 100, 3)
		if !strings.Contains(detail, "无需回复") || !strings.Contains(detail, "@其他成员抑制") {
			t.Fatalf("unexpected finish detail: %s", detail)
		}
	})

	t.Run("hard blocks whenever model says addressee is other", func(t *testing.T) {
		p := TurnPerception{
			Reply:           boolPtr(true),
			Addressee:       "other",
			ReplyConfidence: floatPtr(0.95),
		}
		if !applyAddresseeDecisionGate(&p, leadingOtherSig, leadingOtherWeight) || *p.Reply {
			t.Fatalf("expected addressee=other to be blocked: %+v", p)
		}
	})

	t.Run("allows high-confidence explicit call to bot despite @other", func(t *testing.T) {
		p := TurnPerception{
			Reply:           boolPtr(true),
			Addressee:       "bot",
			ReplyConfidence: floatPtr(0.92),
		}
		if applyAddresseeDecisionGate(&p, leadingOtherSig, leadingOtherWeight) || !*p.Reply {
			t.Fatalf("expected high-confidence bot call to pass: %+v", p)
		}
		if p.WeightedScore == nil || math.Abs(*p.WeightedScore-0.54) > 1e-6 {
			t.Fatalf("expected weightedScore=0.54, got %+v", p.WeightedScore)
		}
	})

	t.Run("fallback blocks @other when model omits replyConfidence without addressee=bot", func(t *testing.T) {
		p := TurnPerception{Reply: boolPtr(true)}
		if !applyAddresseeDecisionGate(&p, leadingOtherSig, leadingOtherWeight) || *p.Reply {
			t.Fatalf("expected missing-confidence @other reply to be blocked: %+v", p)
		}

		pBot := TurnPerception{Reply: boolPtr(true), Addressee: "bot"}
		if applyAddresseeDecisionGate(&pBot, leadingOtherSig, leadingOtherWeight) || !*pBot.Reply {
			t.Fatalf("expected explicit addressee=bot without confidence to pass: %+v", pBot)
		}
	})

	t.Run("blocks unprompted chime-in on @other messages", func(t *testing.T) {
		p := TurnPerception{
			Reply:           boolPtr(true),
			IsChimeIn:       true,
			Addressee:       "everyone",
			ReplyConfidence: floatPtr(0.95),
		}
		if !applyAddresseeDecisionGate(&p, leadingOtherSig, leadingOtherWeight) || *p.Reply {
			t.Fatalf("expected chime-in on @other to be blocked: %+v", p)
		}
	})

	t.Run("direct bot mention is never blocked and rescues borderline false negative", func(t *testing.T) {
		botSig := addresseeSignals{MentionsBot: true, MentionsOther: true, MentionedOthers: []string{"老王"}}
		botWeight := evaluateAddresseeWeight(botSig)
		p := TurnPerception{Reply: boolPtr(true), ReplyConfidence: floatPtr(0.60)}
		if applyAddresseeDecisionGate(&p, botSig, botWeight) || !*p.Reply {
			t.Fatalf("expected direct bot mention to pass: %+v", p)
		}

		// Borderline false negative (0.30 + 0.40 = 0.70 >= 0.50) is rescued by positive bot weight.
		pRescued := TurnPerception{Reply: boolPtr(false), ReplyConfidence: floatPtr(0.30), IsChimeIn: true}
		if applyAddresseeDecisionGate(&pRescued, botSig, botWeight) || !*pRescued.Reply || pRescued.IsChimeIn {
			t.Fatalf("expected direct bot mention to rescue 0.30 false negative: %+v", pRescued)
		}

		// Extremely low confidence (0.05 + 0.40 = 0.45 < 0.50) stays false.
		pLow := TurnPerception{Reply: boolPtr(false), ReplyConfidence: floatPtr(0.05)}
		if applyAddresseeDecisionGate(&pLow, botSig, botWeight) || *pLow.Reply {
			t.Fatalf("expected 0.05 confidence to remain false: %+v", pLow)
		}
	})

	t.Run("@owner or @staff clears negative penalty while still suppressing unprompted chime-in", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType:  "GROUP_MESSAGE_CREATE",
			SenderID:   "userA",
			SelfNames:  []string{"小花"},
			StaffIDs:   []string{"ownerID"},
			StaffNames: []string{"CooperAPI"},
			Segments: []qqTurnContext{
				{
					RawContent:     "生图一次$0.0151？开玩笑吗",
					DisplayContent: "生图一次$0.0151？开玩笑吗",
				},
				{
					RawContent:     "<@ownerID> ",
					DisplayContent: "@CooperAPI",
					Mentions: []qq.MentionTarget{{
						ID: "ownerID", AllIDs: []string{"ownerID"}, Name: "CooperAPI", Role: "owner", Bot: false, IsYou: false,
					}},
				},
				{
					RawContent:     "美元吗",
					DisplayContent: "美元吗",
				},
			},
		})
		if !sig.MentionsStaff || sig.MentionsOther || sig.LeadingMentionOther || !slices.Equal(sig.MentionedStaff, []string{"CooperAPI"}) {
			t.Fatalf("expected @CooperAPI (owner/staff) to be classified as staff, got %+v", sig)
		}
		w := evaluateAddresseeWeight(sig)
		if math.Abs(w.WeightDelta) > 1e-6 || !w.SuppressChimeIn {
			t.Fatalf("expected neutral weight with chime-in suppressed for @staff, got %+v", w)
		}
		pHelp := TurnPerception{Reply: boolPtr(true), ReplyConfidence: floatPtr(0.75), ReplyMode: "help"}
		if applyAddresseeDecisionGate(&pHelp, sig, w) || !*pHelp.Reply {
			t.Fatalf("expected @staff business help to pass gate: %+v", pHelp)
		}
		pChime := TurnPerception{Reply: boolPtr(true), IsChimeIn: true, ReplyConfidence: floatPtr(0.85), ReplyMode: "banter"}
		if !applyAddresseeDecisionGate(&pChime, sig, w) || *pChime.Reply {
			t.Fatalf("expected unprompted chime-in on @staff to be suppressed: %+v", pChime)
		}
	})

	t.Run("multi-segment trailing @ordinary-member is inline rather than leading", func(t *testing.T) {
		sig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			SelfNames: []string{"小花"},
			Segments: []qqTurnContext{
				{
					RawContent:     "生图一次$0.0151？开玩笑吗",
					DisplayContent: "生图一次$0.0151？开玩笑吗",
				},
				{
					RawContent:     "<@userB>",
					DisplayContent: "@老王",
					Mentions:       []qq.MentionTarget{{ID: "userB", AllIDs: []string{"userB"}, Name: "老王", Role: "member"}},
				},
			},
		})
		if !sig.MentionsOther || sig.LeadingMentionOther {
			t.Fatalf("trailing @member after body text must not be marked leading: %+v", sig)
		}
		w := evaluateAddresseeWeight(sig)
		if math.Abs(w.WeightDelta-weightInlineOtherMention) > 1e-6 {
			t.Fatalf("expected inline weight %v, got %+v", weightInlineOtherMention, w)
		}
	})

	t.Run("plain @self or bot mention missing is_you still counts as MentionsBot", func(t *testing.T) {
		plainSig := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			SelfNames: []string{"小花"},
			Segments:  []qqTurnContext{{RawContent: "@小花 在吗", DisplayContent: "@小花 在吗"}},
		})
		if !plainSig.MentionsBot || plainSig.MentionsOther {
			t.Fatalf("plain @self should set MentionsBot: %+v", plainSig)
		}

		missingIsYou := analyzeAddressee(addresseeInput{
			EventType: "GROUP_MESSAGE_CREATE",
			SenderID:  "userA",
			SelfNames: []string{"小花"},
			Segments: []qqTurnContext{{
				RawContent:     "<@botID> 帮我看下",
				DisplayContent: "@小花 帮我看下",
				Mentions:       []qq.MentionTarget{{ID: "botID", AllIDs: []string{"botID"}, Name: "小花", Bot: true, IsYou: false}},
			}},
		})
		if !missingIsYou.MentionsBot || missingIsYou.MentionsOtherBot || missingIsYou.MentionsOther {
			t.Fatalf("self-named bot missing is_you must not be penalized as other bot: %+v", missingIsYou)
		}
	})

	t.Run("dedupeMentionExtra omits already rendered ordinary/staff mentions", func(t *testing.T) {
		mentions := []qq.MentionTarget{{ID: "owner1", Name: "CooperAPI", Role: "owner"}}
		if got := dedupeMentionExtra("@CooperAPI", mentions, "@CooperAPI owner"); got != "" {
			t.Fatalf("expected redundant extra to be omitted, got %q", got)
		}
		if got := dedupeMentionExtra("美元吗", mentions, "@CooperAPI owner"); got != "@CooperAPI owner" {
			t.Fatalf("expected stripped mention extra to be kept, got %q", got)
		}
		allMentions := []qq.MentionTarget{{Scope: "all"}}
		if got := dedupeMentionExtra("系统维护通知", allMentions, "@全体成员"); got != "@全体成员" {
			t.Fatalf("expected @全体成员 to be kept when stripped, got %q", got)
		}
	})
}

func TestInboxAddresseeWeightIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool := newIntegrationSchema(t, ctx, dsn)

	var mu sync.Mutex
	var decisionPayloads []map[string]any
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		reply := func(content string) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": content}}},
				"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
			})
		}
		if bytes.Contains(body, []byte("判断这条群消息")) {
			var req struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.Unmarshal(body, &req)
			var payload map[string]any
			if len(req.Messages) >= 2 {
				_ = json.Unmarshal([]byte(req.Messages[1].Content), &payload)
				mu.Lock()
				decisionPayloads = append(decisionPayloads, payload)
				mu.Unlock()
			}
			msg, _ := payload["当前消息"].(string)
			if strings.Contains(msg, "小助手帮我们看下") {
				reply(`{"reply":true,"addressee":"bot","replyConfidence":0.95,"isChimeIn":false,"replyMode":"help","socialOnly":false,"userMood":"平静"}`)
				return
			}
			if strings.Contains(msg, "生图一次") {
				// Simulate the model getting diluted by the short neutral tail "美元吗" into "平静".
				reply(`{"reply":true,"addressee":"everyone","replyConfidence":0.82,"isChimeIn":false,"replyMode":"help","socialOnly":false,"userMood":"平静","moodIntensity":0.2,"valence":0.0,"topicHint":"确认美元计价"}`)
				return
			}
			// Simulate an over-eager model mistakenly saying reply=true with medium confidence for an @other question.
			reply(`{"reply":true,"addressee":"unclear","replyConfidence":0.72,"isChimeIn":false,"replyMode":"help","socialOnly":false,"userMood":"平静"}`)
			return
		}
		reply("好的，我来看看怎么回事。")
	}))
	defer mock.Close()

	cfg := config.Config{
		DataDir: t.TempDir(), MasterKey: []byte("0123456789abcdef0123456789abcdef"),
		AdminUsername: "admin", AdminPassword: "test-password",
		AIRequestTimeout: 10 * time.Second,
	}
	a, err := New(ctx, cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	secret, err := a.cipher.Encrypt("key")
	if err != nil {
		t.Fatal(err)
	}
	var botID, convID string
	if err := pool.QueryRow(ctx, `INSERT INTO model_profiles(name,kind,base_url,api_key_enc,model,enabled,is_default) VALUES('chat','chat',$1,$2,'mock',true,true) RETURNING id::text`, mock.URL+"/v1", secret).Scan(new(string)); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO bots(name,app_id,app_secret_enc,enabled) VALUES('小助手','app',$1,true) RETURNING id::text`, secret).Scan(&botID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO conversations(channel,bot_id,platform_id,type,trigger_mode,enabled) VALUES('qq',$1,'grp-at','group','smart',true) RETURNING id::text`, botID).Scan(&convID); err != nil {
		t.Fatal(err)
	}

	// Case 1: User A @ User B asking a question -> must be suppressed to skipped despite model's 0.72 reply=true.
	raw1 := `{"id":"e1","t":"GROUP_MESSAGE_CREATE","d":{"id":"pm1","group_openid":"grp-at","content":"<@userB> 你用的哪个模型？报错怎么解决的？","author":{"member_openid":"userA","member_nickname":"小明"},"mentions":[{"member_openid":"userB","member_nickname":"老王","bot":false,"is_you":false}]}}`
	var m1 string
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,platform_message_id,event_type,content,raw_event,event_at,reply_deadline)
		VALUES('qq',$1,$2,'inbound','userA','小明','pm1','GROUP_MESSAGE_CREATE','<@userB> 你用的哪个模型？报错怎么解决的？',$3::jsonb,now(),now()+interval '5 minutes') RETURNING id::text`, botID, convID, raw1).Scan(&m1); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO inbox_tasks(message_id) VALUES($1)`, m1); err != nil {
		t.Fatal(err)
	}
	if err := a.processInbox(ctx); err != nil {
		t.Fatal(err)
	}
	var st1 string
	if err := pool.QueryRow(ctx, `SELECT status FROM inbox_tasks WHERE message_id=$1`, m1).Scan(&st1); err != nil {
		t.Fatal(err)
	}
	if st1 != "skipped" {
		t.Fatalf("expected @other message to be skipped, got %s", st1)
	}

	mu.Lock()
	if len(decisionPayloads) != 1 {
		t.Fatalf("expected 1 decision payload, got %d", len(decisionPayloads))
	}
	p1 := decisionPayloads[0]
	mu.Unlock()
	if p1["提及了其他成员"] != true || p1["句首点名其他成员"] != true || p1["允许主动搭茬"] != false || p1["被直接提及"] != false {
		t.Fatalf("unexpected addressee fields in decision payload: %+v", p1)
	}

	// Case 2: User A @ User B but explicitly calls the bot with high confidence -> allowed to reply.
	raw2 := `{"id":"e2","t":"GROUP_MESSAGE_CREATE","d":{"id":"pm2","group_openid":"grp-at","content":"<@userB> 咱俩都不会，小助手帮我们看下","author":{"member_openid":"userA","member_nickname":"小明"},"mentions":[{"member_openid":"userB","member_nickname":"老王","bot":false,"is_you":false}]}}`
	var m2 string
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,platform_message_id,event_type,content,raw_event,event_at,reply_deadline)
		VALUES('qq',$1,$2,'inbound','userA','小明','pm2','GROUP_MESSAGE_CREATE','<@userB> 咱俩都不会，小助手帮我们看下',$3::jsonb,now()+interval '1 second',now()+interval '5 minutes') RETURNING id::text`, botID, convID, raw2).Scan(&m2); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO inbox_tasks(message_id) VALUES($1)`, m2); err != nil {
		t.Fatal(err)
	}
	if err := a.processInbox(ctx); err != nil {
		t.Fatal(err)
	}
	var st2 string
	if err := pool.QueryRow(ctx, `SELECT status FROM inbox_tasks WHERE message_id=$1`, m2).Scan(&st2); err != nil {
		t.Fatal(err)
	}
	if st2 != "completed" {
		t.Fatalf("expected explicit high-confidence bot call to complete, got %s", st2)
	}

	// Case 3: Multi-segment merge with prior strong frustration + @owner(staff) + short tail "美元吗"
	// must NOT be suppressed as @other, and must preserve prior peak frustration emotion.
	if _, err := pool.Exec(ctx, `INSERT INTO conversation_members(conversation_id,platform_user_id,display_name,is_staff,active) VALUES($1,'ownerID','CooperAPI',true,true)`, convID); err != nil {
		t.Fatal(err)
	}
	var seg1, seg2, seg3 string
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,platform_message_id,event_type,content,raw_event,event_at,reply_deadline)
		VALUES('qq',$1,$2,'inbound','userQ','奇偶','pm3-1','GROUP_MESSAGE_CREATE','生图一次$0.0151？开玩笑吗','{}'::jsonb,now()+interval '2 seconds',now()+interval '5 minutes') RETURNING id::text`, botID, convID).Scan(&seg1); err != nil {
		t.Fatal(err)
	}
	rawOwner := `{"id":"e3-2","t":"GROUP_MESSAGE_CREATE","d":{"id":"pm3-2","group_openid":"grp-at","content":"<@ownerID> ","author":{"member_openid":"userQ","member_nickname":"奇偶"},"mentions":[{"member_openid":"ownerID","member_nickname":"CooperAPI","member_role":"owner","bot":false,"is_you":false}]}}`
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,platform_message_id,event_type,content,raw_event,reply_batch,event_at,reply_deadline)
		VALUES('qq',$1,$2,'inbound','userQ','奇偶','pm3-2','GROUP_MESSAGE_CREATE','<@ownerID>',$3::jsonb,$4::uuid,now()+interval '3 seconds',now()+interval '5 minutes') RETURNING id::text`, botID, convID, rawOwner, seg1).Scan(&seg2); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,platform_message_id,event_type,content,raw_event,reply_batch,event_at,reply_deadline)
		VALUES('qq',$1,$2,'inbound','userQ','奇偶','pm3-3','GROUP_MESSAGE_CREATE','美元吗','{}'::jsonb,$3::uuid,now()+interval '4 seconds',now()+interval '5 minutes') RETURNING id::text`, botID, convID, seg1).Scan(&seg3); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE messages SET reply_batch=$1::uuid, reply_due_at=now()-interval '1 second' WHERE id IN ($1::uuid,$2::uuid,$3::uuid)`, seg1, seg2, seg3); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO inbox_tasks(message_id,status) VALUES($1,'merged'),($2,'merged'),($3,'pending')`, seg1, seg2, seg3); err != nil {
		t.Fatal(err)
	}
	// Seed prior perception from seg1 before it was merged.
	if _, err := pool.Exec(ctx, `INSERT INTO agent_runs(message_id,status,perception,completed_at) VALUES($1,'skipped','{"reply":true,"userMood":"不满","moodIntensity":0.6,"valence":-0.4,"needEmpathyFirst":true,"topicHint":"质疑生图单价"}'::jsonb,now())`, seg1); err != nil {
		t.Fatal(err)
	}
	if err := a.processInbox(ctx); err != nil {
		t.Fatal(err)
	}
	var st3 string
	if err := pool.QueryRow(ctx, `SELECT status FROM inbox_tasks WHERE message_id=$1`, seg3).Scan(&st3); err != nil {
		t.Fatal(err)
	}
	if st3 != "completed" {
		t.Fatalf("expected merged @owner/staff inquiry to complete, got %s", st3)
	}
	mu.Lock()
	if len(decisionPayloads) != 3 {
		mu.Unlock()
		t.Fatalf("expected 3 decision payloads, got %d", len(decisionPayloads))
	}
	p3 := decisionPayloads[2]
	mu.Unlock()
	if p3["提及了其他成员"] != false || p3["提及了人工客服或群主"] != true {
		t.Fatalf("expected @owner classified as staff not other: %+v", p3)
	}
	if segCount, _ := p3["合并分段数"].(float64); segCount != 3 {
		t.Fatalf("expected 合并分段数=3, got %+v", p3["合并分段数"])
	}
	if priorHint, _ := p3["前序分段已识别情绪"].(string); !strings.Contains(priorHint, "不满") {
		t.Fatalf("expected prior frustration passed to decision payload, got %q", priorHint)
	}
	var savedPerceptionRaw []byte
	if err := pool.QueryRow(ctx, `SELECT perception FROM agent_runs WHERE message_id=$1 ORDER BY started_at DESC LIMIT 1`, seg3).Scan(&savedPerceptionRaw); err != nil {
		t.Fatal(err)
	}
	var savedP TurnPerception
	if err := json.Unmarshal(savedPerceptionRaw, &savedP); err != nil {
		t.Fatal(err)
	}
	if savedP.UserMood != "不满" || savedP.MoodIntensity < 0.6 || savedP.Valence > -0.4 || !savedP.NeedEmpathyFirst {
		t.Fatalf("expected peak frustration preserved on merged anchor run, got %+v", savedP)
	}
}

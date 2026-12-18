package app

import (
	"context"
	"os"
	"testing"

	"ai-bot/backend/internal/qq"
)

func TestMissingMentionText(t *testing.T) {
	bot := qq.MentionTarget{Name: "小花", Bot: true, IsYou: true, Role: "admin"}
	owner := qq.MentionTarget{Name: "CooperAPI", Role: "owner"}
	member := qq.MentionTarget{Name: "小李", Role: "member"}
	all := qq.MentionTarget{Scope: "all"}
	for _, tc := range []struct {
		display  string
		mentions []qq.MentionTarget
		want     string
	}{
		{"@小花", []qq.MentionTarget{bot}, ""},
		{"@小花 admin 是什么意思？", []qq.MentionTarget{bot}, ""},
		{"帮我查一下", []qq.MentionTarget{bot}, "@小花"},
		{"@CooperAPI", []qq.MentionTarget{owner}, ""},
		{"美元吗", []qq.MentionTarget{owner}, "@CooperAPI"},
		{"@小花 你好", []qq.MentionTarget{bot, member}, "@小李"},
		{"系统维护通知", []qq.MentionTarget{all}, "@全体成员"},
		{"@所有人 系统维护通知", []qq.MentionTarget{all}, ""},
	} {
		c := qqTurnContext{DisplayContent: tc.display, Mentions: tc.mentions}
		if got := c.missingMentionText(); got != tc.want {
			t.Errorf("display %q: extra = %q, want %q", tc.display, got, tc.want)
		}
	}
}

func TestMentionRenderedFromRoster(t *testing.T) {
	c := qqTurnContext{
		RawContent:     "<@!alias>",
		DisplayContent: "@小花",
		Mentions:       []qq.MentionTarget{{ID: "bot", AllIDs: []string{"bot", "alias"}, Bot: true, Role: "admin"}},
	}
	if got := c.missingMentionText(); got != "" {
		t.Fatalf("unexpected extra for an already rendered tag: %q", got)
	}
}

func TestMergedBotMentionContextIntegration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, dsn)
	a := App{db: pool}
	// A question followed by a separate @bot event, with the bot's group role in mentions only.
	_, err := pool.Exec(ctx, `WITH bot AS (
		INSERT INTO bots(name,app_id,app_secret_enc) VALUES('小花','test','x') RETURNING id
	), conv AS (
		INSERT INTO conversations(channel,bot_id,type,platform_id,trigger_mode)
		SELECT 'qq',id,'group','group1','mention_only' FROM bot RETURNING id,bot_id
	), batch AS (
		SELECT *,gen_random_uuid() AS batch_id FROM conv
	), incoming AS (
		INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,event_type,platform_message_id,content,raw_event,reply_batch,event_at)
		SELECT 'qq',bot_id,id,'inbound','sender','GROUP_MESSAGE_CREATE',msg,body,raw::jsonb,batch_id,ts
		FROM batch CROSS JOIN (VALUES
			('q','算力消耗太快怎么办？','{}',now()-interval '7 seconds'),
			('at','<@bot>','{"d":{"content":"<@bot>","mentions":[{"member_openid":"bot","member_nickname":"小花","bot":true,"is_you":true,"member_role":"admin"}]}}',now())
		) v(msg,body,raw,ts) RETURNING id
	) INSERT INTO inbox_tasks(message_id) SELECT id FROM incoming`)
	if err != nil {
		t.Fatal(err)
	}
	job, err := a.claimInbox(ctx)
	if err != nil {
		t.Fatal(err)
	}
	turn := &inboxTurn{job: job}
	if stop, err := a.stagePrecheckAndSegments(ctx, turn); err != nil || stop {
		t.Fatalf("expected the bot mention to trigger a reply, stop=%v err=%v", stop, err)
	}
	if got := turn.job.Content; got != "算力消耗太快怎么办？\n@小花" {
		t.Fatalf("unexpected merged text: %q", got)
	}
	if !turn.job.MentionsBot || len(turn.segContexts) != 2 || len(turn.segContexts[1].Mentions) != 1 || turn.segContexts[1].Mentions[0].Role != "admin" {
		t.Fatal("structured bot mention and role must remain available for addressee checks")
	}
}

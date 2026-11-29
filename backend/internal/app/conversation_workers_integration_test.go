package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestConversationWorkerIsolation(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	for _, queue := range []string{"inbox", "outbox", "review"} {
		t.Run(queue, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			pool := newIntegrationSchema(t, ctx, dsn)
			a := App{db: pool, log: slog.Default()}
			a.cfg.WorkerPoll = time.Millisecond * 10
			id := func(query string, args ...any) string {
				t.Helper()
				var v string
				if err := pool.QueryRow(ctx, query, args...).Scan(&v); err != nil {
					t.Fatal(err)
				}
				return v
			}
			bot := id("INSERT INTO bots(name,app_id,app_secret_enc) VALUES('worker','worker','x') RETURNING id")
			group := func(name string) string {
				return id("INSERT INTO conversations(channel,bot_id,type,platform_id) VALUES('qq',$1,'group',$2) RETURNING id", bot, name)
			}
			g1, g2 := group("A"), group("B")
			table := queue + "_tasks"
			if queue == "review" {
				table = "agent_jobs"
			}
			enqueue := func(cid string) string {
				t.Helper()
				mid := id("INSERT INTO messages(channel,bot_id,conversation_id,direction) VALUES('qq',$1,$2,'inbound') RETURNING id", bot, cid)
				if queue == "review" {
					return id("INSERT INTO agent_jobs(kind,payload,dedupe_key) VALUES('group_review',jsonb_build_object('messageId',$1::text),'review:'||$1) RETURNING id", mid)
				}
				return id("INSERT INTO "+table+"(message_id) VALUES($1) RETURNING id", mid)
			}
			first, second, other := enqueue(g1), enqueue(g1), enqueue(g2)
			claim := func(ctx context.Context) (string, error) {
				switch queue {
				case "inbox":
					j, e := a.claimInbox(ctx)
					return j.TaskID, e
				case "outbox":
					j, e := a.claimOutbox(ctx)
					return j.TaskID, e
				default:
					j, e := a.claimGuardReview(ctx)
					return j.ID, e
				}
			}
			started := make(chan string, 3)
			release := make(chan struct{})
			done := make(chan struct{})
			go func() {
				defer close(done)
				dispatchJobs(ctx, &a, queue, claim, func(ctx context.Context, task string) error {
					started <- task
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-release:
					}
					_, err := pool.Exec(ctx, "UPDATE "+table+" SET status='completed' WHERE id=$1", task)
					return err
				})
			}()
			defer func() { cancel(); <-done }()
			next := func() string {
				t.Helper()
				select {
				case v := <-started:
					return v
				case <-ctx.Done():
					t.Fatal("timed out waiting for job")
					return ""
				}
			}
			seen := map[string]bool{next(): true, next(): true}
			if !seen[first] || !seen[other] {
				t.Fatalf("first jobs = %v, expected both group heads", seen)
			}
			if _, err := claim(ctx); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("claimed with both heads blocked: %v", err)
			}
			close(release)
			if got := next(); got != second {
				t.Fatalf("next = %s, want %s", got, second)
			}
		})
	}
}

func TestClaimOutboxRespectsPartOrderWhenCreatedAtTies(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	for _, tc := range []struct {
		name      string
		part2Step string
	}{
		{name: "equal_created_at_ordered_by_event_at", part2Step: "1 millisecond"},
		{name: "equal_timestamps_ordered_by_msg_seq", part2Step: "0 millisecond"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			pool := newIntegrationSchema(t, ctx, dsn)
			a := App{db: pool, log: slog.Default()}

			var botID, convID string
			if err := pool.QueryRow(ctx, "INSERT INTO bots(name,app_id,app_secret_enc) VALUES('order-bot','order-app','enc') RETURNING id::text").Scan(&botID); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(ctx, "INSERT INTO conversations(channel,bot_id,type,platform_id) VALUES('qq',$1,'private','user-order') RETURNING id::text", botID).Scan(&convID); err != nil {
				t.Fatal(err)
			}

			// Deliberately give part 2 a smaller UUID than part 1 so UUID tie-breaking would invert order.
			const part1ID = "ffffffff-ffff-ffff-ffff-ffffffffffff"
			const part2ID = "00000000-0000-0000-0000-000000000001"
			baseAt := time.Now().UTC().Add(-2 * time.Second)
			if _, err := pool.Exec(ctx, `INSERT INTO messages(id,channel,bot_id,conversation_id,direction,event_type,content,reply_to_message_id,status,event_at,created_at)
				VALUES($1,'qq',$2,$3,'outbound','AI_RESPONSE','第一段','inbound-1','pending',$4,$4),
				      ($5,'qq',$2,$3,'outbound','AI_RESPONSE','第二段','inbound-1','pending',$4 + ($6::interval),$4)`,
				part1ID, botID, convID, baseAt, part2ID, tc.part2Step); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, `INSERT INTO outbox_tasks(message_id,msg_seq,next_attempt_at,created_at)
				VALUES($1,1,now()-interval '1 second',$2),
				      ($3,2,now()+interval '1500 milliseconds',$2)`,
				part1ID, baseAt, part2ID); err != nil {
				t.Fatal(err)
			}

			firstJob, err := a.claimOutbox(ctx)
			if err != nil {
				t.Fatalf("claim part 1: %v", err)
			}
			if firstJob.MessageID != part1ID || firstJob.Sequence != 1 {
				t.Fatalf("claimed %s (seq=%d) first, want %s (seq=1)", firstJob.MessageID, firstJob.Sequence, part1ID)
			}

			// While part 1 is still processing, part 2 must not be claimable even when due.
			if _, err := pool.Exec(ctx, "UPDATE outbox_tasks SET next_attempt_at=now()-interval '1 millisecond' WHERE id=$1", firstJob.TaskID); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(ctx, "UPDATE outbox_tasks SET next_attempt_at=now()-interval '1 millisecond' WHERE message_id=$1", part2ID); err != nil {
				t.Fatal(err)
			}
			if _, err := a.claimOutbox(ctx); !errors.Is(err, pgx.ErrNoRows) {
				t.Fatalf("expected part 2 blocked while part 1 is processing, got err=%v", err)
			}

			if _, err := pool.Exec(ctx, "UPDATE outbox_tasks SET status='sent' WHERE id=$1", firstJob.TaskID); err != nil {
				t.Fatal(err)
			}
			secondJob, err := a.claimOutbox(ctx)
			if err != nil {
				t.Fatalf("claim part 2: %v", err)
			}
			if secondJob.MessageID != part2ID || secondJob.Sequence != 2 {
				t.Fatalf("claimed %s (seq=%d) second, want %s (seq=2)", secondJob.MessageID, secondJob.Sequence, part2ID)
			}
		})
	}
}

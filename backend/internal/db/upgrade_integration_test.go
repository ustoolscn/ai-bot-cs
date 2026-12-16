package db

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Exercise the two historical backfills before 054 retires service_id.
// Removing old version rows from an already-upgraded schema cannot reproduce
// the tables that existed when the corresponding migration was first applied.
func TestScheduleAndAttributionUpgrade(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	schema := "upgrade_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	run("CREATE SCHEMA " + schema)
	run("SET LOCAL search_path TO " + schema + ",public")
	names, err := migrationNames()
	if err != nil {
		t.Fatal(err)
	}
	job := uuid.NewString()
	for _, name := range names {
		switch name {
		case "019_global_schedules.sql":
			run(`WITH b AS (INSERT INTO bots(name,app_id,app_secret_enc) VALUES('test','app','fixture') RETURNING id),
       c AS (INSERT INTO conversations(channel,bot_id,platform_id,type) SELECT 'qq',id,'room','group' FROM b RETURNING id)
       INSERT INTO scheduled_posts(conversation_id,send_time,instruction,source,last_run_date,last_job_id)
       SELECT id,'08:00','旧任务','group',current_date,$1 FROM c`, job)
		case "038_message_attribution.sql":
			run(`WITH kb AS (INSERT INTO knowledge_bases(name) VALUES('A') RETURNING id)
       INSERT INTO conversation_knowledge_bases SELECT c.id,kb.id FROM conversations c,kb`)
			run(`WITH m AS (INSERT INTO messages(channel,bot_id,conversation_id,direction,platform_message_id)
       SELECT 'qq',bot_id,id,'inbound','original' FROM conversations RETURNING id)
       INSERT INTO message_feedback(message_id,rating) SELECT id,'bad' FROM m`)
		}
		sql, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var scheduled, attributed int
	err = tx.QueryRow(ctx, `SELECT count(*) FROM scheduled_posts p
    JOIN schedule_targets t ON t.schedule_id=p.id
    JOIN schedule_runs r ON r.schedule_id=p.id
    JOIN schedule_deliveries d ON d.run_id=r.id AND d.conversation_id=t.conversation_id
    JOIN conversations c ON c.id=t.conversation_id
    WHERE c.platform_id='room' AND p.conversation_id IS NULL AND p.last_run_date=current_date AND d.job_id=$1`, job).Scan(&scheduled)
	if err != nil || scheduled != 1 {
		t.Fatalf("legacy schedule deliveries=%d err=%v", scheduled, err)
	}
	err = tx.QueryRow(ctx, `SELECT count(*) FROM message_feedback f JOIN messages m ON m.id=f.message_id
    JOIN knowledge_bases k ON k.id=m.knowledge_base_id AND k.id=f.knowledge_base_id
    WHERE k.name='A' AND m.platform_message_id='original'`).Scan(&attributed)
	if err != nil || attributed != 1 {
		t.Fatalf("attributed feedback=%d err=%v", attributed, err)
	}
}

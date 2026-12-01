package db

import (
	"regexp"
	"strings"
	"testing"
)

func TestMigrationsOrderingAndTransactionSafety(t *testing.T) {
	names, err := migrationNames()
	if err != nil {
		t.Fatalf("migrationNames failed: %v", err)
	}
	if len(names) < 53 {
		t.Fatalf("expected at least 53 migrations, got %d", len(names))
	}
	if names[len(names)-1] != "053_cleanup_legacy_schema.sql" {
		t.Fatalf("unexpected latest migration: %s", names[len(names)-1])
	}

	prefixRe := regexp.MustCompile(`^\d{3}_[a-z0-9_]+\.sql$`)
	txStmtRe := regexp.MustCompile(`(?im)^\s*(BEGIN|COMMIT)\s*;`)
	for i, name := range names {
		if !prefixRe.MatchString(name) {
			t.Fatalf("invalid migration filename %q", name)
		}
		if i > 0 && names[i-1] >= name {
			t.Fatalf("migrations not strictly ordered: %s >= %s", names[i-1], name)
		}
		raw, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		sql := string(raw)
		if strings.Contains(strings.ToUpper(sql), "CONCURRENTLY") {
			t.Fatalf("migration %s uses CONCURRENTLY which cannot run inside transaction", name)
		}
		if txStmtRe.MatchString(sql) {
			t.Fatalf("migration %s contains explicit BEGIN;/COMMIT; incompatible with per-migration tx", name)
		}
	}
}

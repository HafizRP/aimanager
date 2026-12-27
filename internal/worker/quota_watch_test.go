package worker

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"9router-gateway/internal/repository"

	_ "modernc.org/sqlite"
)

func setupQuotaWatchTestDB(t *testing.T) (repository.Repository, *sql.DB) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test_quotawatch.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("failed to open test sqlite: %v", err)
	}
	schema := `
	CREATE TABLE users (
		id TEXT PRIMARY KEY,
		username TEXT,
		name TEXT,
		role TEXT,
		password_hash TEXT,
		token_quota INTEGER DEFAULT 0,
		tokens_used INTEGER DEFAULT 0,
		daily_token_quota INTEGER DEFAULT 0,
		allowed_models TEXT DEFAULT '',
		rate_limit_rpm INTEGER DEFAULT 0,
		rate_limit_tpm INTEGER DEFAULT 0,
		is_active INTEGER DEFAULT 1,
		created_at TEXT,
		updated_at TEXT,
		last_login_at TEXT
	);

	CREATE TABLE api_keys (
		id TEXT PRIMARY KEY,
		user_id TEXT,
		name TEXT,
		key TEXT,
		allowed_models TEXT,
		allowed_ips TEXT,
		rate_limit_rpm INTEGER DEFAULT 0,
		max_tokens_limit INTEGER DEFAULT 0,
		daily_token_quota INTEGER DEFAULT 0,
		is_active INTEGER DEFAULT 1,
		created_at TEXT,
		updated_at TEXT
	);

	CREATE TABLE security_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		kind TEXT,
		user_id TEXT,
		api_key_id TEXT,
		detail TEXT,
		action TEXT,
		created_at TEXT
	);
	`
	if _, err := db.Exec(schema); err != nil {
		t.Fatalf("failed to create tables: %v", err)
	}
	return repository.NewSQLiteRepo(db), db
}

func seedQuotaUser(t *testing.T, db *sql.DB, id, username, role string, quota, used int64, active int) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO users (id, username, name, role, password_hash, token_quota, tokens_used, is_active, created_at, updated_at)
		VALUES (?, ?, ?, ?, '', ?, ?, ?, datetime('now'), datetime('now'))`, id, username, username, role, quota, used, active)
	if err != nil {
		t.Fatalf("seed user %s failed: %v", id, err)
	}
}

func countQuotaEvents(t *testing.T, db *sql.DB, kind, userID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM security_events WHERE kind = ? AND user_id = ?`, kind, userID).Scan(&n); err != nil {
		t.Fatalf("count events failed: %v", err)
	}
	return n
}

func TestQuotaWatcher_Thresholds(t *testing.T) {
	repo, db := setupQuotaWatchTestDB(t)
	defer db.Close()

	seedQuotaUser(t, db, "u-warn", "warn", "user", 1000, 850, 1)      // 85% → threshold
	seedQuotaUser(t, db, "u-out", "exhausted", "user", 1000, 1000, 1) // 100% → exhausted
	seedQuotaUser(t, db, "u-ok", "okuser", "user", 1000, 300, 1)      // 30% → nothing
	seedQuotaUser(t, db, "u-unlim", "unlim", "user", 0, 5000000, 1)   // unlimited → nothing
	seedQuotaUser(t, db, "u-admin", "boss", "admin", 1000, 5000, 1)   // admin exempt
	seedQuotaUser(t, db, "u-off", "disabled", "user", 1000, 1000, 0)  // inactive → nothing

	qw := NewQuotaWatcher(repo, nil)
	qw.ScanOnce(context.Background())

	if n := countQuotaEvents(t, db, QuotaWarnKind, "u-warn"); n != 1 {
		t.Fatalf("expected 1 quota_threshold event for u-warn, got %d", n)
	}
	if n := countQuotaEvents(t, db, QuotaExhaustedKind, "u-out"); n != 1 {
		t.Fatalf("expected 1 quota_exhausted event for u-out, got %d", n)
	}
	if n := countQuotaEvents(t, db, QuotaWarnKind, "u-out"); n != 0 {
		t.Fatalf("exhausted user must not also emit threshold, got %d", n)
	}
	for _, id := range []string{"u-ok", "u-unlim", "u-admin", "u-off"} {
		if n := countQuotaEvents(t, db, QuotaWarnKind, id) + countQuotaEvents(t, db, QuotaExhaustedKind, id); n != 0 {
			t.Fatalf("expected no events for %s, got %d", id, n)
		}
	}

	// Second scan inside the cooldown window must not duplicate events.
	qw.ScanOnce(context.Background())
	if n := countQuotaEvents(t, db, QuotaWarnKind, "u-warn"); n != 1 {
		t.Fatalf("cooldown violated: expected 1 threshold event after rescan, got %d", n)
	}
	if n := countQuotaEvents(t, db, QuotaExhaustedKind, "u-out"); n != 1 {
		t.Fatalf("cooldown violated: expected 1 exhausted event after rescan, got %d", n)
	}
}

func TestQuotaWatcher_EscalatesAfterWarning(t *testing.T) {
	repo, db := setupQuotaWatchTestDB(t)
	defer db.Close()

	seedQuotaUser(t, db, "u-1", "alice", "user", 1000, 850, 1)
	qw := NewQuotaWatcher(repo, nil)
	qw.ScanOnce(context.Background())
	if n := countQuotaEvents(t, db, QuotaWarnKind, "u-1"); n != 1 {
		t.Fatalf("expected warning event, got %d", n)
	}

	// User burns the rest of the quota → escalation to exhausted must fire
	// even though the warning is still inside the cooldown window.
	if _, err := db.Exec(`UPDATE users SET tokens_used = 1200 WHERE id = 'u-1'`); err != nil {
		t.Fatalf("update usage failed: %v", err)
	}
	qw.ScanOnce(context.Background())
	if n := countQuotaEvents(t, db, QuotaExhaustedKind, "u-1"); n != 1 {
		t.Fatalf("expected 1 exhausted event after escalation, got %d", n)
	}
}

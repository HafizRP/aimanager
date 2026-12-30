// Package database initialises and migrates the SQLite database used by the gateway.
package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// InitDB opens (or creates) the SQLite database at dbPath and runs schema migrations.
func InitDB(dbPath string) (*sql.DB, error) {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create db directory: %w", err)
	}

	// auto_vacuum=INCREMENTAL lets SQLite return pages freed by DELETE back to
	// the filesystem. Without it (mode "none"), purged rows leave their pages
	// stranded on the freelist and the database file only ever grows.
	// The pragma is a no-op on databases created before this setting; those need
	// a one-time `PRAGMA auto_vacuum=INCREMENTAL; VACUUM;` to convert.
	dsn := fmt.Sprintf("%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=auto_vacuum(2)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database: %w", err)
	}

	// Optimize connection pool for SQLite
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)

	if err := migrate(db); err != nil {
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	// Enforce owner-only file permissions (0600) on database and journal files
	_ = os.Chmod(dbPath, 0600)
	_ = os.Chmod(dbPath+"-wal", 0600)
	_ = os.Chmod(dbPath+"-shm", 0600)

	return db, nil
}

func migrate(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS users (
		id TEXT PRIMARY KEY,
		username TEXT UNIQUE,
		name TEXT NOT NULL,
		password_hash TEXT,
		role TEXT NOT NULL DEFAULT 'user',
		token_quota INTEGER NOT NULL DEFAULT 0,
		tokens_used INTEGER NOT NULL DEFAULT 0,
		allowed_models TEXT NOT NULL DEFAULT '["*"]',
		is_active INTEGER NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_login_at DATETIME
	);

	CREATE TABLE IF NOT EXISTS api_keys (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		key TEXT UNIQUE NOT NULL,
		name TEXT NOT NULL,
		allowed_ips TEXT,
		is_active INTEGER NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		last_used_at DATETIME,
		last_used_ip TEXT,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_api_keys_key ON api_keys(key);
	CREATE INDEX IF NOT EXISTS idx_api_keys_user_id ON api_keys(user_id);

	CREATE TABLE IF NOT EXISTS request_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id TEXT NOT NULL,
		api_key_id TEXT NOT NULL,
		path TEXT NOT NULL,
		method TEXT NOT NULL,
		model TEXT NOT NULL,
		is_stream INTEGER NOT NULL DEFAULT 0,
		prompt_tokens INTEGER NOT NULL DEFAULT 0,
		completion_tokens INTEGER NOT NULL DEFAULT 0,
		total_tokens INTEGER NOT NULL DEFAULT 0,
		status_code INTEGER NOT NULL,
		duration_ms INTEGER NOT NULL,
		client_ip TEXT,
		user_agent TEXT DEFAULT '',
		error_message TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_request_logs_created_at ON request_logs(created_at);
	CREATE INDEX IF NOT EXISTS idx_request_logs_user_id ON request_logs(user_id);
	CREATE INDEX IF NOT EXISTS idx_request_logs_api_key_id ON request_logs(api_key_id);
	CREATE INDEX IF NOT EXISTS idx_request_logs_model ON request_logs(model);

	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS token_packages (
		id TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		tokens INTEGER NOT NULL,
		price_idr INTEGER NOT NULL,
		description TEXT,
		is_popular INTEGER NOT NULL DEFAULT 0,
		is_active INTEGER NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS transactions (
		id TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		package_id TEXT,
		tokens INTEGER NOT NULL,
		amount_idr INTEGER NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		payment_type TEXT,
		snap_token TEXT,
		snap_url TEXT,
		midtrans_tx_id TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		paid_at DATETIME,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_tx_user_id ON transactions(user_id);
	CREATE INDEX IF NOT EXISTS idx_tx_status ON transactions(status);
	CREATE INDEX IF NOT EXISTS idx_tx_created_at ON transactions(created_at);

	CREATE TABLE IF NOT EXISTS sessions (
		token TEXT PRIMARY KEY,
		user_id TEXT NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		expires_at DATETIME NOT NULL,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);
	CREATE INDEX IF NOT EXISTS idx_sessions_expires_at ON sessions(expires_at);

	CREATE TABLE IF NOT EXISTS login_attempts (
		ip TEXT NOT NULL,
		attempt_time DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	CREATE INDEX IF NOT EXISTS idx_login_attempts_ip_time ON login_attempts(ip, attempt_time);
	`

	if _, err := db.Exec(schema); err != nil {
		return err
	}

	// Idempotent column additions for existing tables
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN username TEXT;`)
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN password_hash TEXT;`)
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN last_login_at DATETIME;`)
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN rate_limit_rpm INTEGER DEFAULT 0;`)
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN rate_limit_tpm INTEGER DEFAULT 0;`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN allowed_models TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN allowed_endpoints TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN allowed_ips TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN rate_limit_rpm INTEGER DEFAULT 0;`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN expires_at DATETIME;`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN last_used_ip TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN last_used_country TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN last_used_city TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN last_used_region TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN max_tokens_limit INTEGER DEFAULT 0;`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN tokens_used INTEGER DEFAULT 0;`)
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN daily_token_quota INTEGER DEFAULT 0;`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN daily_token_quota INTEGER DEFAULT 0;`)
	_, _ = db.Exec(`ALTER TABLE api_keys ADD COLUMN max_concurrent_requests INTEGER DEFAULT 0;`)
	_, _ = db.Exec(`ALTER TABLE sessions ADD COLUMN ip TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE sessions ADD COLUMN user_agent TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE sessions ADD COLUMN last_seen_at DATETIME;`)
	_, _ = db.Exec(`ALTER TABLE request_logs ADD COLUMN request_body TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE request_logs ADD COLUMN response_text TEXT DEFAULT '';`)
	_, _ = db.Exec(`ALTER TABLE request_logs ADD COLUMN request_id TEXT DEFAULT '';`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_request_logs_request_id ON request_logs(request_id);`)
	_, _ = db.Exec(`ALTER TABLE request_logs ADD COLUMN user_agent TEXT DEFAULT '';`)
	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS security_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		kind TEXT NOT NULL,
		user_id TEXT NOT NULL DEFAULT '',
		api_key_id TEXT NOT NULL DEFAULT '',
		detail TEXT NOT NULL DEFAULT '',
		action TEXT NOT NULL DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_security_events_created_at ON security_events(created_at);`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_security_events_kind ON security_events(kind);`)
	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS login_audits (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id TEXT,
		username TEXT NOT NULL,
		ip TEXT NOT NULL,
		user_agent TEXT DEFAULT '',
		status TEXT NOT NULL,
		reason TEXT DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_login_audits_user_id ON login_audits(user_id);`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_login_audits_created_at ON login_audits(created_at);`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_login_audits_ip ON login_audits(ip);`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_api_keys_expires_at ON api_keys(expires_at);`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_request_logs_api_key_id ON request_logs(api_key_id);`)
	_, _ = db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_users_username ON users(username);`)

	// Skills registry
	_, _ = db.Exec(`CREATE TABLE IF NOT EXISTS skills (
		id TEXT PRIMARY KEY,
		name TEXT UNIQUE NOT NULL,
		description TEXT NOT NULL DEFAULT '',
		tags TEXT NOT NULL DEFAULT '',
		content TEXT NOT NULL DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);`)
	_, _ = db.Exec(`CREATE INDEX IF NOT EXISTS idx_skills_name ON skills(name);`)

	// Seed default packages if none exist
	var count int
	_ = db.QueryRow("SELECT COUNT(*) FROM token_packages").Scan(&count)
	if count == 0 {
		seedPackages := `
		INSERT INTO token_packages (id, name, tokens, price_idr, description, is_popular, is_active) VALUES
		('pkg-starter', 'Starter Pack', 500000, 25000, 'Ideal for testing Cursor & Cline with high-speed models', 0, 1),
		('pkg-pro', 'Pro Developer', 2000000, 80000, 'Best value for active developers & daily coding workflows', 1, 1),
		('pkg-power', 'Power Builder', 10000000, 350000, 'Heavy coding, multi-agent runs, & long contexts', 0, 1),
		('pkg-enterprise', 'Enterprise Tier', 50000000, 1500000, 'Large project migrations, teams & production workloads', 0, 1);
		`
		_, _ = db.Exec(seedPackages)
	}

	return nil
}

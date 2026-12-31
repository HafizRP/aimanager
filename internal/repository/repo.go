// Package repository provides the persistence layer backed by SQLite.
package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/rs/zerolog/log"

	"9router-gateway/internal/entity"
	"9router-gateway/internal/usecase"
)

// UserRepository handles user entity persistence.
type UserRepository interface {
	GetUserByID(ctx context.Context, id string) (*entity.User, error)
	GetUserByUsername(ctx context.Context, username string) (*entity.User, error)
	GetAllUsers(ctx context.Context) ([]entity.User, error)
	CreateUser(ctx context.Context, u *entity.User) error
	UpdateUser(ctx context.Context, u *entity.User) error
	UpdateUserPassword(ctx context.Context, id, passwordHash string) error
	ResetUserUsage(ctx context.Context, id string) error
	UpdateUserLastLogin(ctx context.Context, id string) error
	ToggleUserStatus(ctx context.Context, id string, isActive bool) error
	DeleteUser(ctx context.Context, id string) error
	DeductTokens(ctx context.Context, userID string, tokens int) error
	GetTodayTokenUsageByUser(ctx context.Context, userID string) (int64, error)
}

// KeyRepository handles API key entity persistence.
type KeyRepository interface {
	GetAPIKeyByID(ctx context.Context, id string) (*entity.APIKey, error)
	GetAPIKeyByKey(ctx context.Context, key string) (*entity.APIKey, error)
	GetAPIKeysByUserID(ctx context.Context, userID string) ([]entity.APIKey, error)
	GetAllAPIKeys(ctx context.Context) ([]entity.APIKey, error)
	CreateAPIKey(ctx context.Context, k *entity.APIKey) error
	UpdateAPIKey(ctx context.Context, k *entity.APIKey) error
	ToggleAPIKeyStatus(ctx context.Context, id string, isActive bool) error
	DeleteAPIKey(ctx context.Context, id string) error
	UpdateKeyLastUsed(ctx context.Context, id string, ip string) error
	UpdateKeyRecordGeo(ctx context.Context, id string, geo entity.APIKeyRecordGeo) error
	UpdateKeyTokenUsage(ctx context.Context, id string, tokens int) error
	GetAPIKeyTokenUsage(ctx context.Context, id string) (int64, error)
	UpdateKeyBudgets(ctx context.Context, id string, maxTokensLimit, dailyQuota, maxConcurrent int) error
	UpdateKeyRestrictions(ctx context.Context, id string, maxTokensLimit, dailyQuota, maxConcurrent int, allowedIPs string) error
	ResetKeyUsage(ctx context.Context, id string) error
	RotateAPIKey(ctx context.Context, id, newKey string) error
	GetTodayTokenUsageByKey(ctx context.Context, keyID string) (int64, error)
	GetKeyWindowStats(ctx context.Context, since time.Time) ([]KeyWindowStats, error)
	GetKeyBaselineTokens(ctx context.Context, days int) (map[string]float64, error)
	GetKeyStats(ctx context.Context, keyID string) (*entity.KeyStatsSummary, []entity.HourlyUsagePoint, []entity.KeyModelUsage, []entity.KeyRecentRequest, error)
}

// AuditLogRepository handles request logs and security event audit trails.
type AuditLogRepository interface {
	CreateRequestLog(ctx context.Context, log *entity.RequestLog) error
	CreateSecurityEvent(ctx context.Context, ev *entity.SecurityEvent) error
	ListSecurityEvents(ctx context.Context, limit int) ([]entity.SecurityEvent, error)
	ListFilteredSecurityEvents(ctx context.Context, kind string, limit int) ([]entity.SecurityEvent, error)
	GetRequestLogs(ctx context.Context, limit, offset int, userID, modelFilter string, statusFilter int) ([]entity.RequestLog, int, error)
	GetRequestLogsCursor(ctx context.Context, limit int, cursor, direction, userID, modelFilter string, statusFilter int, startDate, endDate *time.Time, requestID string) ([]entity.RequestLog, *entity.CursorPageInfo, error)
	GetRequestLogByID(ctx context.Context, id int64) (*entity.RequestLog, error)
	CountRequestLogs(ctx context.Context) (int64, error)
	PurgeRequestLogsBefore(ctx context.Context, before time.Time) (int64, error)
	PurgeSecurityEventsBefore(ctx context.Context, before time.Time) (int64, error)
	PurgeLoginAuditsBefore(ctx context.Context, before time.Time) (int64, error)
}

// StatsRepository handles dashboard analytics calculations.
type StatsRepository interface {
	GetDashboardStats(ctx context.Context, timeframe string) (*entity.DashboardStats, error)
	GetUserDashboardStats(ctx context.Context, userID string, timeframe string) (*entity.DashboardStats, error)
}

// TransactionRepository handles token packages and Midtrans transactions.
type TransactionRepository interface {
	GetActivePackages(ctx context.Context) ([]entity.TokenPackage, error)
	GetPackageByID(ctx context.Context, id string) (*entity.TokenPackage, error)
	CreateTransaction(ctx context.Context, tx *entity.Transaction) error
	GetTransactionByID(ctx context.Context, id string) (*entity.Transaction, error)
	UpdateTransactionStatus(ctx context.Context, id, status, paymentType, midtransTxID string) error
	GetTransactionsByUserID(ctx context.Context, userID string, limit, offset int) ([]entity.Transaction, int, error)
	GetAllTransactions(ctx context.Context, limit, offset int) ([]entity.Transaction, int, error)
	CreditUserTokens(ctx context.Context, userID string, tokens int64) error
}

// SettingsRepository handles key-value system settings.
type SettingsRepository interface {
	SaveSetting(ctx context.Context, key, value string) error
	GetSetting(ctx context.Context, key string) (string, error)
	GetSettingDefault(ctx context.Context, key, fallback string) string
}

// SessionRepository handles web UI user sessions.
type SessionRepository interface {
	CreateSession(ctx context.Context, token, userID string, expiresAt time.Time, meta ...string) error
	GetSessionUser(ctx context.Context, token string) (*entity.User, error)
	DeleteSession(ctx context.Context, token string) error
	DeleteUserSessions(ctx context.Context, userID string) error
	CleanExpiredSessions(ctx context.Context) error
	TouchSession(ctx context.Context, token string) error
	ListUserSessions(ctx context.Context, userID, currentToken string) ([]entity.Session, error)
	DeleteUserSession(ctx context.Context, userID, sessionID string) (bool, error)
	DeleteOtherUserSessions(ctx context.Context, userID, currentToken string) (int, error)
}

// LoginAttemptRepository handles IP brute force protection records.
type LoginAttemptRepository interface {
	RecordLoginAttempt(ctx context.Context, ip string) error
	GetRecentLoginAttempts(ctx context.Context, ip string, windowMinutes int) (int, error)
	ClearLoginAttempts(ctx context.Context, ip string) error
	CleanOldLoginAttempts(ctx context.Context) error
}

// SkillRepository handles CRUD for agent skill registry entries.
type SkillRepository interface {
	ListSkills(ctx context.Context, search string) ([]entity.Skill, error)
	GetSkillByID(ctx context.Context, id string) (*entity.Skill, error)
	GetSkillByName(ctx context.Context, name string) (*entity.Skill, error)
	CreateSkill(ctx context.Context, s *entity.Skill) error
	UpdateSkill(ctx context.Context, s *entity.Skill) error
	DeleteSkill(ctx context.Context, id string) error
}

// LoginAuditRepository manages user login audit records.
type LoginAuditRepository interface {
	RecordLoginAudit(ctx context.Context, audit *entity.LoginAudit) error
	GetLoginAudits(ctx context.Context, limit, offset int) ([]entity.LoginAudit, int, error)
	GetFilteredLoginAudits(ctx context.Context, q usecase.LoginAuditQuery) ([]entity.LoginAudit, int, error)
	GetUserLoginAudits(ctx context.Context, userID string, limit int) ([]entity.LoginAudit, error)
}

// UnitOfWork defines atomic transaction execution.
type UnitOfWork interface {
	Do(ctx context.Context, fn func(r Repository) error) error
	ExecuteTx(ctx context.Context, fn func(txStore usecase.Store) error) error
}

// Repository defines the composite data-access contract for all gateway entities.
type Repository interface {
	UserRepository
	KeyRepository
	AuditLogRepository
	StatsRepository
	TransactionRepository
	SettingsRepository
	SessionRepository
	LoginAttemptRepository
	LoginAuditRepository
	SkillRepository
	UnitOfWork
	Ping(ctx context.Context) error
}

type sqlExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	PrepareContext(ctx context.Context, query string) (*sql.Stmt, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// SQLiteRepo implements Repository using a sqlExecutor and optional *sql.DB for transactions.
type SQLiteRepo struct {
	db    sqlExecutor
	rawDB *sql.DB
}

// NewSQLiteRepo wraps an open database connection into an SQLiteRepo.
func NewSQLiteRepo(db *sql.DB) *SQLiteRepo {
	return &SQLiteRepo{db: db, rawDB: db}
}

// Ping checks database connectivity.
func (r *SQLiteRepo) Ping(ctx context.Context) error {
	if r.rawDB != nil {
		return r.rawDB.PingContext(ctx)
	}
	return nil
}

// Do executes operations in a single database transaction.
func (r *SQLiteRepo) Do(ctx context.Context, fn func(repo Repository) error) error {
	if r.rawDB == nil {
		return fn(r)
	}
	tx, err := r.rawDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()
	txRepo := &SQLiteRepo{db: tx, rawDB: r.rawDB}
	if err := fn(txRepo); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ExecuteTx satisfies usecase.UnitOfWork for domain services.
func (r *SQLiteRepo) ExecuteTx(ctx context.Context, fn func(txStore usecase.Store) error) error {
	if r.rawDB == nil {
		return fn(r)
	}
	tx, err := r.rawDB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
	}()
	txRepo := &SQLiteRepo{db: tx, rawDB: r.rawDB}
	if err := fn(txRepo); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

func parseTimeFlexible(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	layouts := []string{
		"2006-01-02 15:04:05",
		time.RFC3339,
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// User methods

// GetUserByID returns a user by its unique ID.
func (r *SQLiteRepo) GetUserByID(ctx context.Context, id string) (*entity.User, error) {
	query := `SELECT id, COALESCE(username, ''), name, COALESCE(password_hash, ''), role, token_quota, tokens_used, COALESCE(daily_token_quota, 0), allowed_models, 
	                 COALESCE(rate_limit_rpm, 0), COALESCE(rate_limit_tpm, 0), is_active, created_at, updated_at, last_login_at 
	          FROM users WHERE id = ?`
	var u entity.User
	var createdAt, updatedAt string
	var lastLogin sql.NullString
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&u.ID, &u.Username, &u.Name, &u.PasswordHash, &u.Role, &u.TokenQuota, &u.TokensUsed, &u.DailyTokenQuota, &u.AllowedModels,
		&u.RateLimitRPM, &u.RateLimitTPM, &u.IsActive, &createdAt, &updatedAt, &lastLogin,
	)
	if err != nil {
		return nil, err
	}
	u.CreatedAt = parseTimeFlexible(createdAt)
	u.UpdatedAt = parseTimeFlexible(updatedAt)
	if lastLogin.Valid {
		t := parseTimeFlexible(lastLogin.String)
		if !t.IsZero() {
			u.LastLoginAt = &t
		}
	}
	return &u, nil
}

// GetUserByUsername returns a user matched by username or name (case-insensitive).
func (r *SQLiteRepo) GetUserByUsername(ctx context.Context, username string) (*entity.User, error) {
	query := `SELECT id, COALESCE(username, ''), name, COALESCE(password_hash, ''), role, token_quota, tokens_used, COALESCE(daily_token_quota, 0), allowed_models, 
	                 COALESCE(rate_limit_rpm, 0), COALESCE(rate_limit_tpm, 0), is_active, created_at, updated_at, last_login_at 
	          FROM users WHERE LOWER(username) = LOWER(?) OR LOWER(name) = LOWER(?) LIMIT 1`
	var u entity.User
	var createdAt, updatedAt string
	var lastLogin sql.NullString
	err := r.db.QueryRowContext(ctx, query, username, username).Scan(
		&u.ID, &u.Username, &u.Name, &u.PasswordHash, &u.Role, &u.TokenQuota, &u.TokensUsed, &u.DailyTokenQuota, &u.AllowedModels,
		&u.RateLimitRPM, &u.RateLimitTPM, &u.IsActive, &createdAt, &updatedAt, &lastLogin,
	)
	if err != nil {
		return nil, err
	}
	u.CreatedAt = parseTimeFlexible(createdAt)
	u.UpdatedAt = parseTimeFlexible(updatedAt)
	if lastLogin.Valid {
		t := parseTimeFlexible(lastLogin.String)
		if !t.IsZero() {
			u.LastLoginAt = &t
		}
	}
	return &u, nil
}

// GetAllUsers returns every user ordered by creation time descending.
func (r *SQLiteRepo) GetAllUsers(ctx context.Context) ([]entity.User, error) {
	query := `
		SELECT u.id, COALESCE(u.username, ''), u.name, COALESCE(u.password_hash, ''), u.role, u.token_quota, u.tokens_used, COALESCE(u.daily_token_quota, 0), u.allowed_models,
		       COALESCE(u.rate_limit_rpm, 0), COALESCE(u.rate_limit_tpm, 0), u.is_active, u.created_at, u.updated_at, u.last_login_at,
		       (SELECT COUNT(*) FROM api_keys WHERE user_id = u.id) as key_count
		FROM users u
		ORDER BY u.created_at DESC`

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []entity.User
	for rows.Next() {
		var u entity.User
		var createdAt, updatedAt string
		var lastLogin sql.NullString
		if err := rows.Scan(&u.ID, &u.Username, &u.Name, &u.PasswordHash, &u.Role, &u.TokenQuota, &u.TokensUsed, &u.DailyTokenQuota, &u.AllowedModels,
			&u.RateLimitRPM, &u.RateLimitTPM, &u.IsActive, &createdAt, &updatedAt, &lastLogin, &u.KeyCount); err != nil {
			return nil, err
		}
		u.CreatedAt = parseTimeFlexible(createdAt)
		u.UpdatedAt = parseTimeFlexible(updatedAt)
		if lastLogin.Valid {
			t := parseTimeFlexible(lastLogin.String)
			if !t.IsZero() {
				u.LastLoginAt = &t
			}
		}
		users = append(users, u)
	}
	return users, nil
}

// CreateUser inserts a new user record.
func (r *SQLiteRepo) CreateUser(ctx context.Context, u *entity.User) error {
	query := `INSERT INTO users (id, username, name, password_hash, role, token_quota, tokens_used, allowed_models, is_active, created_at, updated_at) 
	          VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'), datetime('now'))`
	_, err := r.db.ExecContext(ctx, query, u.ID, u.Username, u.Name, u.PasswordHash, u.Role, u.TokenQuota, u.TokensUsed, u.AllowedModels, u.IsActive)
	return err
}

// UpdateUser overwrites mutable fields of an existing user.
func (r *SQLiteRepo) UpdateUser(ctx context.Context, u *entity.User) error {
	query := `UPDATE users 
	          SET username = ?, name = ?, role = ?, token_quota = ?, daily_token_quota = ?, allowed_models = ?, is_active = ?, updated_at = datetime('now')
	          WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, u.Username, u.Name, u.Role, u.TokenQuota, u.DailyTokenQuota, u.AllowedModels, u.IsActive, u.ID)
	return err
}

// UpdateUserPassword replaces the password hash for the specified user.
func (r *SQLiteRepo) UpdateUserPassword(ctx context.Context, id, passwordHash string) error {
	query := `UPDATE users SET password_hash = ?, updated_at = datetime('now') WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, passwordHash, id)
	return err
}

// ResetUserUsage zeroes the user's token usage counter and all associated API keys.
func (r *SQLiteRepo) ResetUserUsage(ctx context.Context, id string) error {
	query := `UPDATE users SET tokens_used = 0, updated_at = datetime('now') WHERE id = ?`
	if _, err := r.db.ExecContext(ctx, query, id); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `UPDATE api_keys SET tokens_used = 0 WHERE user_id = ?`, id)
	return err
}

// UpdateUserLastLogin sets the last-login timestamp to now.
func (r *SQLiteRepo) UpdateUserLastLogin(ctx context.Context, id string) error {
	query := `UPDATE users SET last_login_at = datetime('now') WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, id)
	return err
}

// ToggleUserStatus enables or disables a user account.
func (r *SQLiteRepo) ToggleUserStatus(ctx context.Context, id string, isActive bool) error {
	query := `UPDATE users SET is_active = ?, updated_at = datetime('now') WHERE id = ?`
	val := 0
	if isActive {
		val = 1
	}
	_, err := r.db.ExecContext(ctx, query, val, id)
	return err
}

// DeleteUser removes a user and cascades to their API keys.
func (r *SQLiteRepo) DeleteUser(ctx context.Context, id string) error {
	if r.rawDB == nil {
		if _, err := r.db.ExecContext(ctx, `DELETE FROM api_keys WHERE user_id = ?`, id); err != nil {
			return err
		}
		_, err := r.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
		return err
	}
	tx, err := r.rawDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `DELETE FROM api_keys WHERE user_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id); err != nil {
		return err
	}

	return tx.Commit()
}

// DeductTokens increments the user's token usage counter.
func (r *SQLiteRepo) DeductTokens(ctx context.Context, userID string, tokens int) error {
	if tokens <= 0 {
		return nil
	}
	query := `UPDATE users SET tokens_used = tokens_used + ?, updated_at = datetime('now') WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, tokens, userID)
	return err
}

// API Key methods

// GetAPIKeyByID looks up an API key by its unique ID.
func (r *SQLiteRepo) GetAPIKeyByID(ctx context.Context, id string) (*entity.APIKey, error) {
	query := `SELECT k.id, k.user_id, k.key, k.name, COALESCE(k.allowed_models, ''), COALESCE(k.allowed_endpoints, ''), COALESCE(k.allowed_ips, ''), COALESCE(k.rate_limit_rpm, 0), COALESCE(k.max_tokens_limit, 0), COALESCE(k.daily_token_quota, 0), COALESCE(k.max_concurrent_requests, 0), k.is_active, k.created_at, k.last_used_at, k.expires_at, COALESCE(k.tokens_used, 0), COALESCE(k.last_used_ip, ''), COALESCE(k.last_used_country, ''), COALESCE(k.last_used_city, ''), COALESCE(k.last_used_region, ''), u.name 
	          FROM api_keys k 
	          JOIN users u ON k.user_id = u.id 
	          WHERE k.id = ?`
	row := r.db.QueryRowContext(ctx, query, id)
	var k entity.APIKey
	var createdAt string
	var lastUsed sql.NullString
	var expiresAt sql.NullString
	if err := row.Scan(&k.ID, &k.UserID, &k.Key, &k.Name, &k.AllowedModels, &k.AllowedEndpoints, &k.AllowedIPs, &k.RateLimitRPM, &k.MaxTokensLimit, &k.DailyTokenQuota, &k.MaxConcurrent, &k.IsActive, &createdAt, &lastUsed, &expiresAt, &k.TokenUsage, &k.LastUsedIP, &k.LastUsedCountry, &k.LastUsedCity, &k.LastUsedRegion, &k.UserName); err != nil {
		return nil, err
	}
	k.CreatedAt = parseTimeFlexible(createdAt)
	if lastUsed.Valid {
		t := parseTimeFlexible(lastUsed.String)
		if !t.IsZero() {
			k.LastUsedAt = &t
		}
	}
	if expiresAt.Valid {
		t := parseTimeFlexible(expiresAt.String)
		if !t.IsZero() {
			k.ExpiresAt = &t
		}
	}
	return &k, nil
}

// GetAPIKeyByKey looks up an API key by its raw key string.
func (r *SQLiteRepo) GetAPIKeyByKey(ctx context.Context, key string) (*entity.APIKey, error) {
	query := `SELECT k.id, k.user_id, k.key, k.name, COALESCE(k.allowed_models, ''), COALESCE(k.allowed_endpoints, ''), COALESCE(k.allowed_ips, ''), COALESCE(k.rate_limit_rpm, 0), COALESCE(k.max_tokens_limit, 0), COALESCE(k.daily_token_quota, 0), COALESCE(k.max_concurrent_requests, 0), k.is_active, k.created_at, k.last_used_at, k.expires_at, COALESCE(k.tokens_used, 0), COALESCE(k.last_used_ip, ''), COALESCE(k.last_used_country, ''), COALESCE(k.last_used_city, ''), COALESCE(k.last_used_region, ''), u.name 
	          FROM api_keys k 
	          JOIN users u ON k.user_id = u.id 
	          WHERE k.key = ?`
	var k entity.APIKey
	var createdAt string
	var lastUsed sql.NullString
	var expiresAt sql.NullString
	err := r.db.QueryRowContext(ctx, query, key).Scan(
		&k.ID, &k.UserID, &k.Key, &k.Name, &k.AllowedModels, &k.AllowedEndpoints, &k.AllowedIPs, &k.RateLimitRPM, &k.MaxTokensLimit, &k.DailyTokenQuota, &k.MaxConcurrent, &k.IsActive, &createdAt, &lastUsed, &expiresAt, &k.TokenUsage, &k.LastUsedIP, &k.LastUsedCountry, &k.LastUsedCity, &k.LastUsedRegion, &k.UserName,
	)
	if err != nil {
		return nil, err
	}
	k.CreatedAt = parseTimeFlexible(createdAt)
	if lastUsed.Valid {
		t := parseTimeFlexible(lastUsed.String)
		if !t.IsZero() {
			k.LastUsedAt = &t
		}
	}
	if expiresAt.Valid {
		t := parseTimeFlexible(expiresAt.String)
		if !t.IsZero() {
			k.ExpiresAt = &t
		}
	}
	return &k, nil
}

// GetAPIKeysByUserID returns all API keys belonging to a user.
func (r *SQLiteRepo) GetAPIKeysByUserID(ctx context.Context, userID string) ([]entity.APIKey, error) {
	query := `SELECT id, user_id, key, name, COALESCE(allowed_models, ''), COALESCE(allowed_endpoints, ''), COALESCE(allowed_ips, ''), COALESCE(rate_limit_rpm, 0), COALESCE(max_tokens_limit, 0), COALESCE(daily_token_quota, 0), COALESCE(max_concurrent_requests, 0), is_active, created_at, last_used_at, expires_at, COALESCE(tokens_used, 0), COALESCE(last_used_ip, ''), COALESCE(last_used_country, ''), COALESCE(last_used_city, ''), COALESCE(last_used_region, '') 
	          FROM api_keys WHERE user_id = ? ORDER BY created_at DESC`
	rows, err := r.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []entity.APIKey
	for rows.Next() {
		var k entity.APIKey
		var createdAt string
		var lastUsed sql.NullString
		var expiresAt sql.NullString
		if err := rows.Scan(&k.ID, &k.UserID, &k.Key, &k.Name, &k.AllowedModels, &k.AllowedEndpoints, &k.AllowedIPs, &k.RateLimitRPM, &k.MaxTokensLimit, &k.DailyTokenQuota, &k.MaxConcurrent, &k.IsActive, &createdAt, &lastUsed, &expiresAt, &k.TokenUsage, &k.LastUsedIP, &k.LastUsedCountry, &k.LastUsedCity, &k.LastUsedRegion); err != nil {
			return nil, err
		}
		k.CreatedAt = parseTimeFlexible(createdAt)
		if lastUsed.Valid {
			t := parseTimeFlexible(lastUsed.String)
			if !t.IsZero() {
				k.LastUsedAt = &t
			}
		}
		if expiresAt.Valid {
			t := parseTimeFlexible(expiresAt.String)
			if !t.IsZero() {
				k.ExpiresAt = &t
			}
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// GetAllAPIKeys returns every API key across all users.
func (r *SQLiteRepo) GetAllAPIKeys(ctx context.Context) ([]entity.APIKey, error) {
	query := `SELECT k.id, k.user_id, k.key, k.name, COALESCE(k.allowed_models, ''), COALESCE(k.allowed_endpoints, ''), COALESCE(k.allowed_ips, ''), COALESCE(k.rate_limit_rpm, 0), COALESCE(k.max_tokens_limit, 0), COALESCE(k.daily_token_quota, 0), COALESCE(k.max_concurrent_requests, 0), k.is_active, k.created_at, k.last_used_at, k.expires_at, COALESCE(k.tokens_used, 0), COALESCE(k.last_used_ip, ''), COALESCE(k.last_used_country, ''), COALESCE(k.last_used_city, ''), COALESCE(k.last_used_region, ''), u.name 
	          FROM api_keys k 
	          JOIN users u ON k.user_id = u.id 
	          ORDER BY k.created_at DESC`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []entity.APIKey
	for rows.Next() {
		var k entity.APIKey
		var createdAt string
		var lastUsed sql.NullString
		var expiresAt sql.NullString
		if err := rows.Scan(&k.ID, &k.UserID, &k.Key, &k.Name, &k.AllowedModels, &k.AllowedEndpoints, &k.AllowedIPs, &k.RateLimitRPM, &k.MaxTokensLimit, &k.DailyTokenQuota, &k.MaxConcurrent, &k.IsActive, &createdAt, &lastUsed, &expiresAt, &k.TokenUsage, &k.LastUsedIP, &k.LastUsedCountry, &k.LastUsedCity, &k.LastUsedRegion, &k.UserName); err != nil {
			return nil, err
		}
		k.CreatedAt = parseTimeFlexible(createdAt)
		if lastUsed.Valid {
			t := parseTimeFlexible(lastUsed.String)
			if !t.IsZero() {
				k.LastUsedAt = &t
			}
		}
		if expiresAt.Valid {
			t := parseTimeFlexible(expiresAt.String)
			if !t.IsZero() {
				k.ExpiresAt = &t
			}
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// UpdateAPIKey updates an existing API key's configurable fields.
func (r *SQLiteRepo) UpdateAPIKey(ctx context.Context, k *entity.APIKey) error {
	query := `UPDATE api_keys 
	          SET name = ?, allowed_models = ?, allowed_endpoints = ?, allowed_ips = ?, rate_limit_rpm = ?, max_tokens_limit = ?, daily_token_quota = ?, max_concurrent_requests = ?, expires_at = ?
	          WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, k.Name, k.AllowedModels, k.AllowedEndpoints, k.AllowedIPs, k.RateLimitRPM, k.MaxTokensLimit, k.DailyTokenQuota, k.MaxConcurrent, formatNullableTime(k.ExpiresAt), k.ID)
	return err
}

// CreateAPIKey inserts a new API key record.
func (r *SQLiteRepo) CreateAPIKey(ctx context.Context, k *entity.APIKey) error {
	query := `INSERT INTO api_keys (id, user_id, key, name, allowed_models, allowed_endpoints, allowed_ips, rate_limit_rpm, max_tokens_limit, daily_token_quota, max_concurrent_requests, is_active, expires_at, created_at) 
	          VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'))`
	_, err := r.db.ExecContext(ctx, query, k.ID, k.UserID, k.Key, k.Name, k.AllowedModels, k.AllowedEndpoints, k.AllowedIPs, k.RateLimitRPM, k.MaxTokensLimit, k.DailyTokenQuota, k.MaxConcurrent, k.IsActive, formatNullableTime(k.ExpiresAt))
	return err
}

func formatNullableTime(t *time.Time) interface{} {
	if t == nil || t.IsZero() {
		return nil
	}
	return t.UTC().Format("2006-01-02 15:04:05")
}

// ToggleAPIKeyStatus enables or disables an API key.
func (r *SQLiteRepo) ToggleAPIKeyStatus(ctx context.Context, id string, isActive bool) error {
	val := 0
	if isActive {
		val = 1
	}
	query := `UPDATE api_keys SET is_active = ? WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, val, id)
	return err
}

// DeleteAPIKey removes an API key by its ID.
func (r *SQLiteRepo) DeleteAPIKey(ctx context.Context, id string) error {
	query := `DELETE FROM api_keys WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, id)
	return err
}

// UpdateKeyLastUsed sets the last-used timestamp and client IP of an API key.
func (r *SQLiteRepo) UpdateKeyLastUsed(ctx context.Context, id string, ip string) error {
	query := `UPDATE api_keys SET last_used_at = datetime('now'), last_used_ip = ? WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, ip, id)
	return err
}

// UpdateKeyRecordGeo persists Cloudflare geo headers for an API key's last use.
func (r *SQLiteRepo) UpdateKeyRecordGeo(ctx context.Context, id string, geo entity.APIKeyRecordGeo) error {
	query := `UPDATE api_keys SET last_used_country = ?, last_used_city = ?, last_used_region = ? WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, geo.Country, geo.City, geo.Region, id)
	return err
}

// UpdateKeyTokenUsage adds tokens to a key's lifetime spent counter.
func (r *SQLiteRepo) UpdateKeyTokenUsage(ctx context.Context, id string, tokens int) error {
	if tokens <= 0 {
		return nil
	}
	query := `UPDATE api_keys SET tokens_used = COALESCE(tokens_used, 0) + ? WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, tokens, id)
	return err
}

// GetAPIKeyTokenUsage returns the lifetime tokens spent on a key.
func (r *SQLiteRepo) GetAPIKeyTokenUsage(ctx context.Context, id string) (int64, error) {
	var used int64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(tokens_used, 0) FROM api_keys WHERE id = ?`, id).Scan(&used)
	return used, err
}

// UpdateKeyBudgets sets a key's lifetime and daily token budgets.
func (r *SQLiteRepo) UpdateKeyBudgets(ctx context.Context, id string, maxTokensLimit, dailyQuota, maxConcurrent int) error {
	_, err := r.db.ExecContext(ctx, `UPDATE api_keys SET max_tokens_limit = ?, daily_token_quota = ?, max_concurrent_requests = ? WHERE id = ?`, maxTokensLimit, dailyQuota, maxConcurrent, id)
	return err
}

// UpdateKeyRestrictions sets a key's lifetime and daily token budgets, and allowed IP/CIDR whitelist.
func (r *SQLiteRepo) UpdateKeyRestrictions(ctx context.Context, id string, maxTokensLimit, dailyQuota, maxConcurrent int, allowedIPs string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE api_keys SET max_tokens_limit = ?, daily_token_quota = ?, max_concurrent_requests = ?, allowed_ips = ? WHERE id = ?`, maxTokensLimit, dailyQuota, maxConcurrent, allowedIPs, id)
	return err
}

// ResetKeyUsage zeroes an API key's token usage counter.
func (r *SQLiteRepo) ResetKeyUsage(ctx context.Context, id string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE api_keys SET tokens_used = 0 WHERE id = ?`, id)
	return err
}

// RotateAPIKey replaces an API key's secret token string.
func (r *SQLiteRepo) RotateAPIKey(ctx context.Context, id, newKey string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE api_keys SET key = ? WHERE id = ?`, newKey, id)
	return err
}

// wibDayExpr matches request_logs rows created during the current WIB day.
const wibDayExpr = `date(created_at, '+7 hours') = date('now', '+7 hours')`

// GetTodayTokenUsageByUser sums tokens spent by a user during the current WIB day.
func (r *SQLiteRepo) GetTodayTokenUsageByUser(ctx context.Context, userID string) (int64, error) {
	var total int64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(total_tokens), 0) FROM request_logs WHERE user_id = ? AND `+wibDayExpr, userID).Scan(&total)
	return total, err
}

// GetTodayTokenUsageByKey sums tokens spent on a key during the current WIB day.
func (r *SQLiteRepo) GetTodayTokenUsageByKey(ctx context.Context, keyID string) (int64, error) {
	var total int64
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(total_tokens), 0) FROM request_logs WHERE api_key_id = ? AND `+wibDayExpr, keyID).Scan(&total)
	return total, err
}

// CreateSecurityEvent records an anomaly/self-heal/budget finding.
func (r *SQLiteRepo) CreateSecurityEvent(ctx context.Context, ev *entity.SecurityEvent) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO security_events (kind, user_id, api_key_id, detail, action, created_at) VALUES (?, ?, ?, ?, ?, datetime('now'))`,
		ev.Kind, ev.UserID, ev.APIKeyID, ev.Detail, ev.Action)
	return err
}

// ListSecurityEvents returns recent findings, newest first.
func (r *SQLiteRepo) ListSecurityEvents(ctx context.Context, limit int) ([]entity.SecurityEvent, error) {
	return r.ListFilteredSecurityEvents(ctx, "", limit)
}

// ListFilteredSecurityEvents returns recent findings, optionally filtered by kind, newest first.
func (r *SQLiteRepo) ListFilteredSecurityEvents(ctx context.Context, kind string, limit int) ([]entity.SecurityEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var query string
	var args []interface{}
	if kind != "" {
		query = `SELECT id, kind, user_id, api_key_id, detail, action, created_at FROM security_events WHERE kind = ? ORDER BY id DESC LIMIT ?`
		args = []interface{}{kind, limit}
	} else {
		query = `SELECT id, kind, user_id, api_key_id, detail, action, created_at FROM security_events ORDER BY id DESC LIMIT ?`
		args = []interface{}{limit}
	}
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []entity.SecurityEvent
	for rows.Next() {
		var ev entity.SecurityEvent
		var createdAt string
		if err := rows.Scan(&ev.ID, &ev.Kind, &ev.UserID, &ev.APIKeyID, &ev.Detail, &ev.Action, &createdAt); err != nil {
			return nil, err
		}
		ev.CreatedAt = parseTimeFlexible(createdAt)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// KeyWindowStats aggregates per-key request/error counts over a time window.
type KeyWindowStats struct {
	KeyID    string
	UserID   string
	UserName string
	KeyName  string
	Requests int64
	Errors   int64
	Tokens   int64
	IPCount  int64
}

// GetKeyWindowStats aggregates per-key traffic since the given UTC time.
func (r *SQLiteRepo) GetKeyWindowStats(ctx context.Context, since time.Time) ([]KeyWindowStats, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT l.api_key_id, l.user_id, COALESCE(u.name, ''), COALESCE(k.name, ''),
		COUNT(*), SUM(CASE WHEN l.status_code >= 400 THEN 1 ELSE 0 END), COALESCE(SUM(l.total_tokens), 0), COUNT(DISTINCT l.client_ip)
		FROM request_logs l LEFT JOIN users u ON l.user_id = u.id LEFT JOIN api_keys k ON l.api_key_id = k.id
		WHERE l.created_at >= ? GROUP BY l.api_key_id`, since.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []KeyWindowStats
	for rows.Next() {
		var s KeyWindowStats
		if err := rows.Scan(&s.KeyID, &s.UserID, &s.UserName, &s.KeyName, &s.Requests, &s.Errors, &s.Tokens, &s.IPCount); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// GetKeyBaselineTokens returns avg daily tokens per key over the past N days (excl. today).
func (r *SQLiteRepo) GetKeyBaselineTokens(ctx context.Context, days int) (map[string]float64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT api_key_id, COALESCE(SUM(total_tokens), 0) * 1.0 / ? FROM request_logs
		WHERE date(created_at, '+7 hours') < date('now', '+7 hours')
		AND date(created_at, '+7 hours') >= date('now', '+7 hours', ?)
		GROUP BY api_key_id`, days, fmt.Sprintf("-%d days", days))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]float64)
	for rows.Next() {
		var id string
		var avg float64
		if err := rows.Scan(&id, &avg); err != nil {
			return nil, err
		}
		out[id] = avg
	}
	return out, rows.Err()
}

// GetKeyStats computes comprehensive usage summary, 24h hourly activity, top models, and recent requests for an API key.
func (r *SQLiteRepo) GetKeyStats(ctx context.Context, keyID string) (*entity.KeyStatsSummary, []entity.HourlyUsagePoint, []entity.KeyModelUsage, []entity.KeyRecentRequest, error) {
	summary := &entity.KeyStatsSummary{}

	// 1. Overall Summary
	summaryQuery := `
		SELECT 
			COUNT(*),
			COALESCE(SUM(CASE WHEN status_code < 400 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status_code >= 400 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(prompt_tokens), 0),
			COALESCE(SUM(completion_tokens), 0),
			COALESCE(SUM(total_tokens), 0),
			COALESCE(AVG(duration_ms), 0)
		FROM request_logs
		WHERE api_key_id = ?`

	var avgDuration float64
	err := r.db.QueryRowContext(ctx, summaryQuery, keyID).Scan(
		&summary.TotalRequests,
		&summary.SuccessRequests,
		&summary.FailedRequests,
		&summary.TotalPromptTokens,
		&summary.TotalCompletionTokens,
		&summary.TotalTokens,
		&avgDuration,
	)
	if err != nil && err != sql.ErrNoRows {
		return nil, nil, nil, nil, fmt.Errorf("failed to fetch key summary: %w", err)
	}
	summary.AvgLatencyMs = avgDuration
	if summary.TotalRequests > 0 {
		summary.SuccessRate = float64(summary.SuccessRequests) / float64(summary.TotalRequests) * 100.0
	} else {
		summary.SuccessRate = 100.0
	}
	// Retail FinOps benchmark estimate: $5 / 1M tokens ($0.000005 per token)
	summary.EstimatedCostUSD = float64(summary.TotalTokens) * 0.000005

	// 2. 24-Hour Hourly Breakdown in WIB (+7 hours)
	hourlyQuery := `
		SELECT 
			strftime('%H:00', datetime(created_at, '+7 hours')) as hr,
			COALESCE(SUM(total_tokens), 0),
			COUNT(*),
			COALESCE(SUM(CASE WHEN status_code >= 400 THEN 1 ELSE 0 END), 0)
		FROM request_logs
		WHERE api_key_id = ? AND created_at >= datetime('now', '-24 hours')
		GROUP BY hr
		ORDER BY datetime(created_at, '+7 hours') ASC`

	hourlyRows, err := r.db.QueryContext(ctx, hourlyQuery, keyID)
	var hourly []entity.HourlyUsagePoint
	if err == nil {
		defer hourlyRows.Close()
		for hourlyRows.Next() {
			var pt entity.HourlyUsagePoint
			if err := hourlyRows.Scan(&pt.HourLabel, &pt.Tokens, &pt.Requests, &pt.Errors); err == nil {
				hourly = append(hourly, pt)
			}
		}
	}
	if hourly == nil {
		hourly = []entity.HourlyUsagePoint{}
	}

	// 3. Top Models for this key
	modelsQuery := `
		SELECT 
			model,
			COUNT(*),
			COALESCE(SUM(total_tokens), 0)
		FROM request_logs
		WHERE api_key_id = ?
		GROUP BY model
		ORDER BY SUM(total_tokens) DESC, COUNT(*) DESC
		LIMIT 8`

	modelRows, err := r.db.QueryContext(ctx, modelsQuery, keyID)
	var topModels []entity.KeyModelUsage
	if err == nil {
		defer modelRows.Close()
		for modelRows.Next() {
			var km entity.KeyModelUsage
			if err := modelRows.Scan(&km.Model, &km.Requests, &km.Tokens); err == nil {
				if summary.TotalTokens > 0 {
					km.Percentage = float64(km.Tokens) / float64(summary.TotalTokens) * 100.0
				}
				topModels = append(topModels, km)
			}
		}
	}
	if topModels == nil {
		topModels = []entity.KeyModelUsage{}
	}

	// 4. Recent 10 requests for this key
	recentQuery := `
		SELECT 
			id, path, method, model, is_stream, total_tokens, status_code, duration_ms, 
			COALESCE(client_ip, ''), COALESCE(error_message, ''),
			strftime('%Y-%m-%d %H:%M:%S', datetime(created_at, '+7 hours'))
		FROM request_logs
		WHERE api_key_id = ?
		ORDER BY id DESC
		LIMIT 10`

	recentRows, err := r.db.QueryContext(ctx, recentQuery, keyID)
	var recent []entity.KeyRecentRequest
	if err == nil {
		defer recentRows.Close()
		for recentRows.Next() {
			var req entity.KeyRecentRequest
			var isStreamInt int
			if err := recentRows.Scan(
				&req.ID, &req.Path, &req.Method, &req.Model, &isStreamInt,
				&req.TotalTokens, &req.StatusCode, &req.DurationMs,
				&req.ClientIP, &req.ErrorMessage, &req.CreatedAt,
			); err == nil {
				req.IsStream = isStreamInt == 1
				recent = append(recent, req)
			}
		}
	}
	if recent == nil {
		recent = []entity.KeyRecentRequest{}
	}

	return summary, hourly, topModels, recent, nil
}

// Request logs

// CreateRequestLog inserts a new request log entry.
// When log.CreatedAt is zero, the DB default (datetime('now')) is used.
func (r *SQLiteRepo) CreateRequestLog(ctx context.Context, log *entity.RequestLog) error {
	query := `INSERT INTO request_logs
	          (user_id, api_key_id, path, method, model, is_stream, prompt_tokens, completion_tokens, total_tokens, status_code, duration_ms, client_ip, error_message, request_id, request_body, response_text, user_agent, created_at)
	          VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, COALESCE(?, datetime('now')))`
	isStream := 0
	if log.IsStream {
		isStream = 1
	}
	var createdAt interface{}
	if !log.CreatedAt.IsZero() {
		createdAt = log.CreatedAt.UTC().Format("2006-01-02 15:04:05")
	}
	_, err := r.db.ExecContext(ctx, query,
		log.UserID, log.APIKeyID, log.Path, log.Method, log.Model, isStream,
		log.PromptTokens, log.CompletionTokens, log.TotalTokens, log.StatusCode,
		log.DurationMs, log.ClientIP, log.ErrorMessage, log.RequestID, truncateLogText(log.RequestBody, entity.MaxStoredRequestBody), truncateLogText(log.ResponseText, 4096), truncateLogText(log.UserAgent, 512), createdAt,
	)
	return err
}

// truncateLogText caps stored log payloads to keep the DB lean.
func truncateLogText(s string, max int) string {
	if len(s) > max {
		return s[:max]
	}
	return s
}

// GetRequestLogByID returns a single request log including stored payloads.
func (r *SQLiteRepo) GetRequestLogByID(ctx context.Context, id int64) (*entity.RequestLog, error) {
	var l entity.RequestLog
	var createdAt string
	var isStream int
	var reqBody, respText sql.NullString
	err := r.db.QueryRowContext(ctx, `SELECT l.id, l.user_id, l.api_key_id, l.path, l.method, l.model, l.is_stream,
	       l.prompt_tokens, l.completion_tokens, l.total_tokens, l.status_code,
	       l.duration_ms, l.client_ip, COALESCE(l.error_message, ''), COALESCE(l.request_id, ''), COALESCE(l.user_agent, ''), COALESCE(l.request_body, ''), COALESCE(l.response_text, ''), l.created_at,
	       COALESCE(u.name, 'Unknown') as user_name,
	       COALESCE(k.name, 'Deleted Key') as key_name
		FROM request_logs l
		LEFT JOIN users u ON l.user_id = u.id
		LEFT JOIN api_keys k ON l.api_key_id = k.id
		WHERE l.id = ?`, id).Scan(
		&l.ID, &l.UserID, &l.APIKeyID, &l.Path, &l.Method, &l.Model, &isStream,
		&l.PromptTokens, &l.CompletionTokens, &l.TotalTokens, &l.StatusCode,
		&l.DurationMs, &l.ClientIP, &l.ErrorMessage, &l.RequestID, &l.UserAgent, &reqBody, &respText, &createdAt,
		&l.UserName, &l.KeyName,
	)
	if err != nil {
		return nil, err
	}
	l.IsStream = (isStream == 1)
	l.CreatedAt = parseTimeFlexible(createdAt)
	l.RequestBody = reqBody.String
	l.ResponseText = respText.String
	return &l, nil
}

// CountRequestLogs returns the total number of stored request logs.
func (r *SQLiteRepo) CountRequestLogs(ctx context.Context) (int64, error) {
	var count int64
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM request_logs`).Scan(&count)
	return count, err
}

// PurgeRequestLogsBefore deletes request logs created before the given cutoff and returns rows removed.
func (r *SQLiteRepo) PurgeRequestLogsBefore(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM request_logs WHERE created_at < ?`, before.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PurgeSecurityEventsBefore deletes security events created before the given cutoff.
func (r *SQLiteRepo) PurgeSecurityEventsBefore(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM security_events WHERE created_at < ?`, before.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PurgeLoginAuditsBefore deletes login audit records created before the given cutoff.
func (r *SQLiteRepo) PurgeLoginAuditsBefore(ctx context.Context, before time.Time) (int64, error) {
	res, err := r.db.ExecContext(ctx, `DELETE FROM login_audits WHERE created_at < ?`, before.UTC().Format("2006-01-02 15:04:05"))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// reclaimBatchPages is how many `PRAGMA incremental_vacuum` statements are sent
// per Exec call. The SQLite driver steps that pragma one page per statement,
// so a page budget has to be expressed as a statement count.
const reclaimBatchPages = 512

// ReclaimFreePages returns pages freed by DELETE back to the filesystem so the
// database file shrinks instead of only ever growing.
//
// It is a no-op on databases that are not in auto_vacuum=INCREMENTAL mode:
// without incremental auto-vacuum SQLite keeps no page map to reclaim from and
// the freed pages stay stranded in the file. Databases created before the
// pragma was enabled need a one-time `PRAGMA auto_vacuum=INCREMENTAL; VACUUM;`.
func (r *SQLiteRepo) ReclaimFreePages(ctx context.Context) error {
	var mode int
	if err := r.db.QueryRowContext(ctx, `PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		return fmt.Errorf("failed to read auto_vacuum mode: %w", err)
	}
	if mode != 2 {
		return nil
	}

	var freelist int
	if err := r.db.QueryRowContext(ctx, `PRAGMA freelist_count`).Scan(&freelist); err != nil {
		return fmt.Errorf("failed to read freelist_count: %w", err)
	}
	if freelist <= 0 {
		return nil
	}

	remaining := freelist
	for remaining > 0 {
		batch := reclaimBatchPages
		if remaining < batch {
			batch = remaining
		}
		var sb strings.Builder
		sb.Grow(batch * len("PRAGMA incremental_vacuum;"))
		for i := 0; i < batch; i++ {
			sb.WriteString("PRAGMA incremental_vacuum;")
		}
		if _, err := r.db.ExecContext(ctx, sb.String()); err != nil {
			return fmt.Errorf("failed to run incremental_vacuum: %w", err)
		}
		remaining -= batch
	}

	// Truncate the WAL so the reclaimed pages actually leave the main database
	// file. Best effort: a busy checkpoint simply means the file shrinks on a
	// later sweep instead.
	if _, err := r.db.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		log.Warn().Err(err).Msg("Failed to truncate WAL after reclaiming free pages")
	}
	return nil
}

// GetRequestLogs returns paginated request logs with optional filters.
func (r *SQLiteRepo) GetRequestLogs(ctx context.Context, limit, offset int, userID, modelFilter string, statusFilter int) ([]entity.RequestLog, int, error) {
	whereClauses := []string{"1=1"}
	args := []interface{}{}

	if userID != "" {
		whereClauses = append(whereClauses, "l.user_id = ?")
		args = append(args, userID)
	}
	if modelFilter != "" {
		whereClauses = append(whereClauses, "l.model LIKE ?")
		args = append(args, "%"+modelFilter+"%")
	}
	if statusFilter > 0 {
		whereClauses = append(whereClauses, "l.status_code = ?")
		args = append(args, statusFilter)
	}

	whereSQL := strings.Join(whereClauses, " AND ")

	// Count total
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM request_logs l WHERE %s", whereSQL)
	var total int
	err := r.db.QueryRowContext(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	// Select rows
	dataQuery := fmt.Sprintf(`
		SELECT l.id, l.user_id, l.api_key_id, l.path, l.method, l.model, l.is_stream, 
		       l.prompt_tokens, l.completion_tokens, l.total_tokens, l.status_code, 
		       l.duration_ms, l.client_ip, COALESCE(l.error_message, ''), COALESCE(l.request_id, ''), COALESCE(l.user_agent, ''), l.created_at,
		       COALESCE(u.name, 'Unknown') as user_name,
		       COALESCE(k.name, 'Deleted Key') as key_name
		FROM request_logs l
		LEFT JOIN users u ON l.user_id = u.id
		LEFT JOIN api_keys k ON l.api_key_id = k.id
		WHERE %s
		ORDER BY l.created_at DESC
		LIMIT ? OFFSET ?`, whereSQL)

	queryArgs := append(args, limit, offset)
	rows, err := r.db.QueryContext(ctx, dataQuery, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var logs []entity.RequestLog
	for rows.Next() {
		var l entity.RequestLog
		var createdAt string
		var isStream int
		if err := rows.Scan(
			&l.ID, &l.UserID, &l.APIKeyID, &l.Path, &l.Method, &l.Model, &isStream,
			&l.PromptTokens, &l.CompletionTokens, &l.TotalTokens, &l.StatusCode,
			&l.DurationMs, &l.ClientIP, &l.ErrorMessage, &l.RequestID, &l.UserAgent, &createdAt,
			&l.UserName, &l.KeyName,
		); err != nil {
			return nil, 0, err
		}
		l.IsStream = (isStream == 1)
		l.CreatedAt = parseTimeFlexible(createdAt)
		logs = append(logs, l)
	}
	return logs, total, nil
}

// GetRequestLogsCursor returns a cursor-paginated page of request logs.
func (r *SQLiteRepo) GetRequestLogsCursor(ctx context.Context, limit int, cursor, direction, userID, modelFilter string, statusFilter int, startDate, endDate *time.Time, requestID string) ([]entity.RequestLog, *entity.CursorPageInfo, error) {
	if limit <= 0 {
		limit = 25
	}
	if limit > 100 {
		limit = 100
	}

	whereClauses := []string{"1=1"}
	args := []interface{}{}

	if userID != "" {
		whereClauses = append(whereClauses, "l.user_id = ?")
		args = append(args, userID)
	}
	if modelFilter != "" {
		whereClauses = append(whereClauses, "l.model LIKE ?")
		args = append(args, "%"+modelFilter+"%")
	}
	if statusFilter > 0 {
		whereClauses = append(whereClauses, "l.status_code = ?")
		args = append(args, statusFilter)
	}
	if startDate != nil {
		whereClauses = append(whereClauses, "l.created_at >= ?")
		args = append(args, startDate.UTC().Format("2006-01-02 15:04:05"))
	}
	if endDate != nil {
		whereClauses = append(whereClauses, "l.created_at <= ?")
		args = append(args, endDate.UTC().Format("2006-01-02 15:04:05"))
	}
	if requestID != "" {
		whereClauses = append(whereClauses, "COALESCE(l.request_id, '') = ?")
		args = append(args, requestID)
	}

	whereSQL := strings.Join(whereClauses, " AND ")
	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM request_logs l WHERE %s", whereSQL)
	var total int
	_ = r.db.QueryRowContext(ctx, countQuery, args...).Scan(&total)

	cursorTime, cursorID, hasCursor := DecodeCursor(cursor)
	isPrev := (direction == "prev" && hasCursor)

	cursorWhere := ""
	cursorArgs := []interface{}{}
	orderDir := "DESC"

	if hasCursor {
		if isPrev {
			cursorWhere = " AND (l.created_at > ? OR (l.created_at = ? AND l.id > ?))"
			cursorArgs = append(cursorArgs, cursorTime, cursorTime, cursorID)
			orderDir = "ASC"
		} else {
			cursorWhere = " AND (l.created_at < ? OR (l.created_at = ? AND l.id < ?))"
			cursorArgs = append(cursorArgs, cursorTime, cursorTime, cursorID)
			orderDir = "DESC"
		}
	}

	dataQuery := fmt.Sprintf(`
		SELECT l.id, l.user_id, l.api_key_id, l.path, l.method, l.model, l.is_stream, 
		       l.prompt_tokens, l.completion_tokens, l.total_tokens, l.status_code, 
		       l.duration_ms, l.client_ip, COALESCE(l.error_message, ''), COALESCE(l.request_id, ''), COALESCE(l.user_agent, ''), l.created_at,
		       COALESCE(u.name, 'Unknown') as user_name,
		       COALESCE(k.name, 'Deleted Key') as key_name
		FROM request_logs l
		LEFT JOIN users u ON l.user_id = u.id
		LEFT JOIN api_keys k ON l.api_key_id = k.id
		WHERE %s%s
		ORDER BY l.created_at %s, l.id %s
		LIMIT ?`, whereSQL, cursorWhere, orderDir, orderDir)

	allArgs := append(args, cursorArgs...)
	allArgs = append(allArgs, limit+1)

	rows, err := r.db.QueryContext(ctx, dataQuery, allArgs...)
	if err != nil {
		return nil, &entity.CursorPageInfo{Limit: limit, TotalCount: total}, err
	}
	defer rows.Close()

	var logs []entity.RequestLog
	for rows.Next() {
		var l entity.RequestLog
		var createdAt string
		var isStream int
		if err := rows.Scan(
			&l.ID, &l.UserID, &l.APIKeyID, &l.Path, &l.Method, &l.Model, &isStream,
			&l.PromptTokens, &l.CompletionTokens, &l.TotalTokens, &l.StatusCode,
			&l.DurationMs, &l.ClientIP, &l.ErrorMessage, &l.RequestID, &l.UserAgent, &createdAt,
			&l.UserName, &l.KeyName,
		); err != nil {
			return nil, &entity.CursorPageInfo{Limit: limit, TotalCount: total}, err
		}
		l.IsStream = (isStream == 1)
		l.CreatedAt = parseTimeFlexible(createdAt)
		logs = append(logs, l)
	}

	pageInfo := &entity.CursorPageInfo{
		Limit:      limit,
		TotalCount: total,
	}

	if isPrev {
		if len(logs) > limit {
			pageInfo.HasPrev = true
			logs = logs[:limit]
		}
		pageInfo.HasNext = true

		// Reverse logs to restore DESC order
		for i, j := 0, len(logs)-1; i < j; i, j = i+1, j-1 {
			logs[i], logs[j] = logs[j], logs[i]
		}
	} else {
		if hasCursor {
			pageInfo.HasPrev = true
		}
		if len(logs) > limit {
			pageInfo.HasNext = true
			logs = logs[:limit]
		}
	}

	if len(logs) > 0 {
		first := logs[0]
		last := logs[len(logs)-1]
		pageInfo.PrevCursor = EncodeCursor(first.CreatedAt, first.ID)
		pageInfo.NextCursor = EncodeCursor(last.CreatedAt, last.ID)
	}

	return logs, pageInfo, nil
}

func getTimeframeConfig(tf string) (bucketExpr, whereClause, candleSize, normTf string) {
	normTf = strings.ToLower(strings.TrimSpace(tf))
	switch normTf {
	case "1h":
		// Last 1 hour, 5-minute candles in WIB (+7h)
		bucket := "strftime('%H:', datetime(created_at, '+7 hours')) || printf('%02d', (CAST(strftime('%M', datetime(created_at, '+7 hours')) AS INTEGER) / 5) * 5)"
		return bucket, "created_at >= datetime('now', '-1 hour')", "5m", "1H"
	case "4h":
		// Last 4 hours, 15-minute candles in WIB (+7h)
		bucket := "strftime('%H:', datetime(created_at, '+7 hours')) || printf('%02d', (CAST(strftime('%M', datetime(created_at, '+7 hours')) AS INTEGER) / 15) * 15)"
		return bucket, "created_at >= datetime('now', '-4 hours')", "15m", "4H"
	case "1d", "24h":
		// Last 24 hours, 1-hour candles in WIB (+7h)
		bucket := "strftime('%H:00', datetime(created_at, '+7 hours'))"
		return bucket, "created_at >= datetime('now', '-24 hours')", "1h", "1D"
	case "1w", "7d":
		// Last 7 days, daily candles in WIB (+7h)
		bucket := "strftime('%Y-%m-%d', datetime(created_at, '+7 hours'))"
		return bucket, "created_at >= datetime('now', '-7 days')", "1d", "1W"
	case "1m", "30d":
		// Last 30 days, daily candles in WIB (+7h)
		bucket := "strftime('%Y-%m-%d', datetime(created_at, '+7 hours'))"
		return bucket, "created_at >= datetime('now', '-30 days')", "1d", "1M"
	case "all":
		// All time, daily candles
		bucket := "strftime('%Y-%m-%d', datetime(created_at, '+7 hours'))"
		return bucket, "1=1", "1d", "ALL"
	default:
		// Default to 1D (24h) for trading feel
		bucket := "strftime('%H:00', datetime(created_at, '+7 hours'))"
		return bucket, "created_at >= datetime('now', '-24 hours')", "1h", "1D"
	}
}

// Dashboard statistics

// GetDashboardStats aggregates global dashboard metrics for the given timeframe.
func (r *SQLiteRepo) GetDashboardStats(ctx context.Context, timeframe string) (*entity.DashboardStats, error) {
	stats := &entity.DashboardStats{}

	// Totals
	_ = r.db.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE(SUM(total_tokens), 0) FROM request_logs").Scan(&stats.TotalRequests, &stats.TotalTokens)
	_ = r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&stats.TotalUsers)
	_ = r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM users WHERE is_active = 1").Scan(&stats.ActiveUsers)
	_ = r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM api_keys WHERE is_active = 1").Scan(&stats.ActiveKeys)

	// FinOps: Estimated Cost Saved ($5.00 / 1M tokens equivalent, Rp 80.000 / 1M tokens, 40% RTK savings)
	stats.CostSavedUSD = float64(stats.TotalTokens) * 0.000005
	stats.CostSavedIDR = int64(float64(stats.TotalTokens) * 0.08)
	stats.RTKTokensSaved = int64(float64(stats.TotalTokens) * 0.40)

	// Trading Timeframe Granular Aggregation
	bucketExpr, whereClause, candleSize, normTf := getTimeframeConfig(timeframe)
	stats.Timeframe = normTf
	stats.CandleSize = candleSize

	dailyQuery := fmt.Sprintf(`
		SELECT %s as log_date, 
		       COALESCE(SUM(total_tokens), 0) as tokens, 
		       COUNT(*) as reqs
		FROM request_logs
		WHERE %s
		GROUP BY log_date
		ORDER BY log_date ASC`, bucketExpr, whereClause)
	dailyRows, err := r.db.QueryContext(ctx, dailyQuery)
	if err == nil {
		defer dailyRows.Close()
		for dailyRows.Next() {
			var du entity.DailyUsage
			if err := dailyRows.Scan(&du.Date, &du.TotalTokens, &du.Requests); err == nil {
				stats.DailyUsage = append(stats.DailyUsage, du)
				stats.TimeframeVol += du.TotalTokens
				stats.TimeframeReqs += du.Requests
				if du.TotalTokens > stats.PeakTokens {
					stats.PeakTokens = du.TotalTokens
				}
			}
		}
	}

	// Top Users ordered by tokens_used DESC (per user request)
	topUsersQuery := `
		SELECT u.id, u.name, COALESCE(u.tokens_used, 0) as total_tok, COUNT(l.id) as req_count
		FROM users u
		LEFT JOIN request_logs l ON u.id = l.user_id
		GROUP BY u.id, u.name, u.tokens_used
		ORDER BY total_tok DESC
		LIMIT 10`
	tuRows, err := r.db.QueryContext(ctx, topUsersQuery)
	if err == nil {
		defer tuRows.Close()
		for tuRows.Next() {
			var tu entity.TopUserStat
			if err := tuRows.Scan(&tu.UserID, &tu.UserName, &tu.TokensUsed, &tu.Requests); err == nil {
				stats.TopUsers = append(stats.TopUsers, tu)
			}
		}
	}

	// Top Models (timeframe-aware with all-time fallback)
	topModelsQuery := fmt.Sprintf(`
		SELECT model, COUNT(*) as req_count, COALESCE(SUM(total_tokens), 0) as total_tok
		FROM request_logs
		WHERE model != '' AND %s
		GROUP BY model
		ORDER BY total_tok DESC, req_count DESC
		LIMIT 6`, whereClause)
	tmRows, err := r.db.QueryContext(ctx, topModelsQuery)
	if err == nil {
		defer tmRows.Close()
		for tmRows.Next() {
			var tm entity.TopModelStat
			if err := tmRows.Scan(&tm.Model, &tm.Requests, &tm.TotalTokens); err == nil {
				stats.TopModels = append(stats.TopModels, tm)
			}
		}
	}
	if len(stats.TopModels) == 0 {
		fallbackQuery := `
			SELECT model, COUNT(*) as req_count, COALESCE(SUM(total_tokens), 0) as total_tok
			FROM request_logs
			WHERE model != ''
			GROUP BY model
			ORDER BY total_tok DESC, req_count DESC
			LIMIT 6`
		if fbRows, err := r.db.QueryContext(ctx, fallbackQuery); err == nil {
			defer fbRows.Close()
			for fbRows.Next() {
				var tm entity.TopModelStat
				if err := fbRows.Scan(&tm.Model, &tm.Requests, &tm.TotalTokens); err == nil {
					stats.TopModels = append(stats.TopModels, tm)
				}
			}
		}
	}

	// Recent 10 logs
	recentLogs, _, _ := r.GetRequestLogs(ctx, 10, 0, "", "", 0)
	stats.RecentLogs = recentLogs

	// Latency SLO percentiles (nearest-rank, successful requests only)
	r.attachLatencySLO(ctx, stats, whereClause, "")

	return stats, nil
}

// GetUserDashboardStats aggregates per-user dashboard metrics for the given timeframe.
func (r *SQLiteRepo) GetUserDashboardStats(ctx context.Context, userID string, timeframe string) (*entity.DashboardStats, error) {
	stats := &entity.DashboardStats{}

	// User-specific Totals
	_ = r.db.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE(SUM(total_tokens), 0) FROM request_logs WHERE user_id = ?", userID).Scan(&stats.TotalRequests, &stats.TotalTokens)
	_ = r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM api_keys WHERE user_id = ? AND is_active = 1", userID).Scan(&stats.ActiveKeys)

	// FinOps: User Cost Saved
	stats.CostSavedUSD = float64(stats.TotalTokens) * 0.000005
	stats.CostSavedIDR = int64(float64(stats.TotalTokens) * 0.08)
	stats.RTKTokensSaved = int64(float64(stats.TotalTokens) * 0.40)

	// Trading Timeframe Granular Aggregation
	bucketExpr, whereClause, candleSize, normTf := getTimeframeConfig(timeframe)
	stats.Timeframe = normTf
	stats.CandleSize = candleSize

	userWhere := whereClause + " AND user_id = ?"
	if whereClause == "1=1" {
		userWhere = "user_id = ?"
	}

	dailyQuery := fmt.Sprintf(`
		SELECT %s as log_date, 
		       COALESCE(SUM(total_tokens), 0) as tokens, 
		       COUNT(*) as reqs
		FROM request_logs
		WHERE %s
		GROUP BY log_date
		ORDER BY log_date ASC`, bucketExpr, userWhere)
	dailyRows, err := r.db.QueryContext(ctx, dailyQuery, userID)
	if err == nil {
		defer dailyRows.Close()
		for dailyRows.Next() {
			var du entity.DailyUsage
			if err := dailyRows.Scan(&du.Date, &du.TotalTokens, &du.Requests); err == nil {
				stats.DailyUsage = append(stats.DailyUsage, du)
				stats.TimeframeVol += du.TotalTokens
				stats.TimeframeReqs += du.Requests
				if du.TotalTokens > stats.PeakTokens {
					stats.PeakTokens = du.TotalTokens
				}
			}
		}
	}

	// User Top Models (timeframe-aware with all-time fallback)
	topModelsQuery := fmt.Sprintf(`
		SELECT model, COUNT(*) as req_count, COALESCE(SUM(total_tokens), 0) as total_tok
		FROM request_logs
		WHERE user_id = ? AND model != '' AND %s
		GROUP BY model
		ORDER BY total_tok DESC, req_count DESC
		LIMIT 6`, whereClause)
	tmRows, err := r.db.QueryContext(ctx, topModelsQuery, userID)
	if err == nil {
		defer tmRows.Close()
		for tmRows.Next() {
			var tm entity.TopModelStat
			if err := tmRows.Scan(&tm.Model, &tm.Requests, &tm.TotalTokens); err == nil {
				stats.TopModels = append(stats.TopModels, tm)
			}
		}
	}
	if len(stats.TopModels) == 0 {
		fallbackQuery := `
			SELECT model, COUNT(*) as req_count, COALESCE(SUM(total_tokens), 0) as total_tok
			FROM request_logs
			WHERE user_id = ? AND model != ''
			GROUP BY model
			ORDER BY total_tok DESC, req_count DESC
			LIMIT 6`
		if fbRows, err := r.db.QueryContext(ctx, fallbackQuery, userID); err == nil {
			defer fbRows.Close()
			for fbRows.Next() {
				var tm entity.TopModelStat
				if err := fbRows.Scan(&tm.Model, &tm.Requests, &tm.TotalTokens); err == nil {
					stats.TopModels = append(stats.TopModels, tm)
				}
			}
		}
	}

	// User Recent 10 logs
	recentLogs, _, _ := r.GetRequestLogs(ctx, 10, 0, userID, "", 0)
	stats.RecentLogs = recentLogs

	// Latency SLO percentiles scoped to this user
	r.attachLatencySLO(ctx, stats, whereClause, userID)

	return stats, nil
}

// attachLatencySLO computes nearest-rank latency percentiles (p50/p95/p99) for the
// dashboard window and attaches both an overall figure and a per-model breakdown.
//
// The percentile index is ceil(p * n / 100) in 1-based sorted order, expressed in SQL
// as (p*n + 99)/100 so integer division rounds up instead of truncating. Only successful
// (status < 400) requests with a recorded duration count, so slow upstream failures do
// not inflate the latency SLO. Failures are ignored (percentiles stay zero) rather than
// failing the whole dashboard render.
func (r *SQLiteRepo) attachLatencySLO(ctx context.Context, stats *entity.DashboardStats, whereClause, userID string) {
	scope := whereClause
	var scopeArgs []any
	if userID != "" {
		if scope == "" {
			scope = "1=1"
		}
		scope += " AND user_id = ?"
		scopeArgs = append(scopeArgs, userID)
	} else if scope == "" {
		scope = "1=1"
	}

	// Overall nearest-rank percentiles across the window.
	overallQuery := fmt.Sprintf(`
		WITH ranked AS (
			SELECT duration_ms,
			       ROW_NUMBER() OVER (ORDER BY duration_ms) AS rn,
			       COUNT(*) OVER () AS cnt
			FROM request_logs
			WHERE %s AND status_code < 400 AND duration_ms > 0
		)
		SELECT
			COALESCE(MAX(cnt), 0),
			COALESCE(MAX(CASE WHEN rn = (50 * cnt + 99) / 100 THEN duration_ms END), 0),
			COALESCE(MAX(CASE WHEN rn = (95 * cnt + 99) / 100 THEN duration_ms END), 0),
			COALESCE(MAX(CASE WHEN rn = (99 * cnt + 99) / 100 THEN duration_ms END), 0)
		FROM ranked`, scope)

	if err := r.db.QueryRowContext(ctx, overallQuery, scopeArgs...).Scan(
		&stats.LatencySample,
		&stats.LatencyP50Ms,
		&stats.LatencyP95Ms,
		&stats.LatencyP99Ms,
	); err != nil {
		return
	}

	// Per-model breakdown, worst p95 first, capped for a readable table.
	modelQuery := fmt.Sprintf(`
		WITH filtered AS (
			SELECT model, duration_ms
			FROM request_logs
			WHERE %s AND model != '' AND status_code < 400 AND duration_ms > 0
		), ranked AS (
			SELECT model, duration_ms,
			       ROW_NUMBER() OVER (PARTITION BY model ORDER BY duration_ms) AS rn,
			       COUNT(*) OVER (PARTITION BY model) AS cnt
			FROM filtered
		)
		SELECT model,
		       MAX(cnt) AS requests,
		       COALESCE(MAX(CASE WHEN rn = (50 * cnt + 99) / 100 THEN duration_ms END), 0) AS p50,
		       COALESCE(MAX(CASE WHEN rn = (95 * cnt + 99) / 100 THEN duration_ms END), 0) AS p95,
		       COALESCE(MAX(CASE WHEN rn = (99 * cnt + 99) / 100 THEN duration_ms END), 0) AS p99,
		       MAX(duration_ms) AS max_ms
		FROM ranked
		GROUP BY model
		ORDER BY p95 DESC, requests DESC
		LIMIT 12`, scope)

	rows, err := r.db.QueryContext(ctx, modelQuery, scopeArgs...)
	if err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var m entity.ModelLatencyStat
		if err := rows.Scan(&m.Model, &m.Requests, &m.P50Ms, &m.P95Ms, &m.P99Ms, &m.MaxMs); err == nil {
			stats.LatencyByModel = append(stats.LatencyByModel, m)
		}
	}
}

// Billing & Midtrans Transactions

// GetActivePackages returns all active token packages ordered by price.
func (r *SQLiteRepo) GetActivePackages(ctx context.Context) ([]entity.TokenPackage, error) {
	query := `SELECT id, name, tokens, price_idr, description, is_popular, is_active, created_at 
	          FROM token_packages WHERE is_active = 1 ORDER BY price_idr ASC`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var pkgs []entity.TokenPackage
	for rows.Next() {
		var p entity.TokenPackage
		var isPop, isActive int
		var createdAt string
		if err := rows.Scan(&p.ID, &p.Name, &p.Tokens, &p.PriceIDR, &p.Description, &isPop, &isActive, &createdAt); err != nil {
			return nil, err
		}
		p.IsPopular = (isPop == 1)
		p.IsActive = (isActive == 1)
		p.CreatedAt = parseTimeFlexible(createdAt)
		pkgs = append(pkgs, p)
	}
	return pkgs, nil
}

// GetPackageByID returns a single token package by its ID.
func (r *SQLiteRepo) GetPackageByID(ctx context.Context, id string) (*entity.TokenPackage, error) {
	query := `SELECT id, name, tokens, price_idr, description, is_popular, is_active, created_at 
	          FROM token_packages WHERE id = ?`
	var p entity.TokenPackage
	var isPop, isActive int
	var createdAt string
	err := r.db.QueryRowContext(ctx, query, id).Scan(&p.ID, &p.Name, &p.Tokens, &p.PriceIDR, &p.Description, &isPop, &isActive, &createdAt)
	if err != nil {
		return nil, err
	}
	p.IsPopular = (isPop == 1)
	p.IsActive = (isActive == 1)
	p.CreatedAt = parseTimeFlexible(createdAt)
	return &p, nil
}

// CreateTransaction inserts a new billing transaction.
func (r *SQLiteRepo) CreateTransaction(ctx context.Context, tx *entity.Transaction) error {
	query := `INSERT INTO transactions (id, user_id, package_id, tokens, amount_idr, status, payment_type, snap_token, snap_url, midtrans_tx_id, created_at)
	          VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'))`
	_, err := r.db.ExecContext(ctx, query, tx.ID, tx.UserID, tx.PackageID, tx.Tokens, tx.AmountIDR, tx.Status, tx.PaymentType, tx.SnapToken, tx.SnapURL, tx.MidtransTxID)
	return err
}

// GetTransactionByID returns a transaction by its ID.
func (r *SQLiteRepo) GetTransactionByID(ctx context.Context, id string) (*entity.Transaction, error) {
	query := `SELECT t.id, t.user_id, t.package_id, t.tokens, t.amount_idr, t.status, 
	                 COALESCE(t.payment_type, ''), COALESCE(t.snap_token, ''), COALESCE(t.snap_url, ''), 
	                 COALESCE(t.midtrans_tx_id, ''), t.created_at, t.paid_at,
	                 COALESCE(u.name, 'Unknown')
	          FROM transactions t
	          LEFT JOIN users u ON t.user_id = u.id
	          WHERE t.id = ?`
	var t entity.Transaction
	var createdAt string
	var paidAt sql.NullString
	err := r.db.QueryRowContext(ctx, query, id).Scan(
		&t.ID, &t.UserID, &t.PackageID, &t.Tokens, &t.AmountIDR, &t.Status,
		&t.PaymentType, &t.SnapToken, &t.SnapURL, &t.MidtransTxID,
		&createdAt, &paidAt, &t.UserName,
	)
	if err != nil {
		return nil, err
	}
	t.CreatedAt = parseTimeFlexible(createdAt)
	if paidAt.Valid {
		pt := parseTimeFlexible(paidAt.String)
		if !pt.IsZero() {
			t.PaidAt = &pt
		}
	}
	return &t, nil
}

// UpdateTransactionStatus updates the status and payment metadata of a transaction.
func (r *SQLiteRepo) UpdateTransactionStatus(ctx context.Context, id, status, paymentType, midtransTxID string) error {
	if status == "settlement" || status == "capture" || status == "paid" {
		query := `UPDATE transactions 
		          SET status = ?, payment_type = ?, midtrans_tx_id = ?, paid_at = datetime('now')
		          WHERE id = ?`
		_, err := r.db.ExecContext(ctx, query, status, paymentType, midtransTxID, id)
		return err
	}
	query := `UPDATE transactions 
	          SET status = ?, payment_type = ?, midtrans_tx_id = ?
	          WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, status, paymentType, midtransTxID, id)
	return err
}

// GetTransactionsByUserID returns paginated transactions for a specific user.
func (r *SQLiteRepo) GetTransactionsByUserID(ctx context.Context, userID string, limit, offset int) ([]entity.Transaction, int, error) {
	var total int
	_ = r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM transactions WHERE user_id = ?", userID).Scan(&total)

	query := `SELECT t.id, t.user_id, t.package_id, t.tokens, t.amount_idr, t.status, 
	                 COALESCE(t.payment_type, ''), COALESCE(t.snap_token, ''), COALESCE(t.snap_url, ''), 
	                 COALESCE(t.midtrans_tx_id, ''), t.created_at, t.paid_at,
	                 COALESCE(u.name, 'Unknown')
	          FROM transactions t
	          LEFT JOIN users u ON t.user_id = u.id
	          WHERE t.user_id = ?
	          ORDER BY t.created_at DESC
	          LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, query, userID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var txs []entity.Transaction
	for rows.Next() {
		var t entity.Transaction
		var createdAt string
		var paidAt sql.NullString
		if err := rows.Scan(
			&t.ID, &t.UserID, &t.PackageID, &t.Tokens, &t.AmountIDR, &t.Status,
			&t.PaymentType, &t.SnapToken, &t.SnapURL, &t.MidtransTxID,
			&createdAt, &paidAt, &t.UserName,
		); err != nil {
			return nil, 0, err
		}
		t.CreatedAt = parseTimeFlexible(createdAt)
		if paidAt.Valid {
			pt := parseTimeFlexible(paidAt.String)
			if !pt.IsZero() {
				t.PaidAt = &pt
			}
		}
		txs = append(txs, t)
	}
	return txs, total, nil
}

// GetAllTransactions returns paginated transactions across all users.
func (r *SQLiteRepo) GetAllTransactions(ctx context.Context, limit, offset int) ([]entity.Transaction, int, error) {
	var total int
	_ = r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM transactions").Scan(&total)

	query := `SELECT t.id, t.user_id, t.package_id, t.tokens, t.amount_idr, t.status, 
	                 COALESCE(t.payment_type, ''), COALESCE(t.snap_token, ''), COALESCE(t.snap_url, ''), 
	                 COALESCE(t.midtrans_tx_id, ''), t.created_at, t.paid_at,
	                 COALESCE(u.name, 'Unknown')
	          FROM transactions t
	          LEFT JOIN users u ON t.user_id = u.id
	          ORDER BY t.created_at DESC
	          LIMIT ? OFFSET ?`
	rows, err := r.db.QueryContext(ctx, query, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var txs []entity.Transaction
	for rows.Next() {
		var t entity.Transaction
		var createdAt string
		var paidAt sql.NullString
		if err := rows.Scan(
			&t.ID, &t.UserID, &t.PackageID, &t.Tokens, &t.AmountIDR, &t.Status,
			&t.PaymentType, &t.SnapToken, &t.SnapURL, &t.MidtransTxID,
			&createdAt, &paidAt, &t.UserName,
		); err != nil {
			return nil, 0, err
		}
		t.CreatedAt = parseTimeFlexible(createdAt)
		if paidAt.Valid {
			pt := parseTimeFlexible(paidAt.String)
			if !pt.IsZero() {
				t.PaidAt = &pt
			}
		}
		txs = append(txs, t)
	}
	return txs, total, nil
}

// CreditUserTokens increases a user's token quota balance.
func (r *SQLiteRepo) CreditUserTokens(ctx context.Context, userID string, tokens int64) error {
	if tokens <= 0 {
		return nil
	}
	// Increase token_quota by tokens
	query := `UPDATE users SET token_quota = token_quota + ?, updated_at = datetime('now') WHERE id = ?`
	_, err := r.db.ExecContext(ctx, query, tokens, userID)
	return err
}

// SaveSetting upserts a key-value setting.
func (r *SQLiteRepo) SaveSetting(ctx context.Context, key, value string) error {
	query := `INSERT INTO settings (key, value, updated_at) VALUES (?, ?, datetime('now'))
	          ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = datetime('now')`
	_, err := r.db.ExecContext(ctx, query, key, value)
	return err
}

// GetSetting retrieves a setting value by key.
func (r *SQLiteRepo) GetSetting(ctx context.Context, key string) (string, error) {
	var val string
	err := r.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = ?", key).Scan(&val)
	return val, err
}

// GetSettingDefault retrieves a setting value, returning fallback when the key is missing.
func (r *SQLiteRepo) GetSettingDefault(ctx context.Context, key, fallback string) string {
	val, err := r.GetSetting(ctx, key)
	if err != nil || strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

// Server-Side Sessions Implementation

// CreateSession stores a new server-side session token. Optional meta is
// (ip, userAgent) recorded for the Active Sessions view.
func (r *SQLiteRepo) CreateSession(ctx context.Context, token, userID string, expiresAt time.Time, meta ...string) error {
	ip, ua := "", ""
	if len(meta) > 0 {
		ip = meta[0]
	}
	if len(meta) > 1 {
		ua = meta[1]
		if len(ua) > 255 {
			ua = ua[:255]
		}
	}
	query := `INSERT INTO sessions (token, user_id, created_at, expires_at, ip, user_agent, last_seen_at) VALUES (?, ?, datetime('now'), ?, ?, ?, datetime('now'))`
	_, err := r.db.ExecContext(ctx, query, token, userID, expiresAt.UTC().Format("2006-01-02 15:04:05"), ip, ua)
	return err
}

// TouchSession bumps last_seen_at, rate-limited to one write per 60 seconds.
func (r *SQLiteRepo) TouchSession(ctx context.Context, token string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = datetime('now') WHERE token = ? AND (last_seen_at IS NULL OR last_seen_at < datetime('now', '-60 seconds'))`, token)
	return err
}

// ListUserSessions returns active (non-expired) sessions for a user with their
// tokens replaced by opaque IDs. IsCurrent is set for the matching current token.
func (r *SQLiteRepo) ListUserSessions(ctx context.Context, userID, currentToken string) ([]entity.Session, error) {
	query := `SELECT token, ip, user_agent, created_at, last_seen_at, expires_at FROM sessions WHERE user_id = ? AND expires_at > datetime('now') ORDER BY COALESCE(last_seen_at, created_at) DESC`
	rows, err := r.db.QueryContext(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	currentID := ""
	if currentToken != "" {
		currentID = usecase.SessionTokenID(currentToken)
	}
	sessions := []entity.Session{}
	for rows.Next() {
		var token, ip, ua, createdAt, expiresAt string
		var lastSeen sql.NullString
		if err := rows.Scan(&token, &ip, &ua, &createdAt, &lastSeen, &expiresAt); err != nil {
			return nil, err
		}
		id := usecase.SessionTokenID(token)
		s := entity.Session{
			ID:        id,
			UserID:    userID,
			IP:        ip,
			UserAgent: ua,
			CreatedAt: parseTimeFlexible(createdAt),
			ExpiresAt: parseTimeFlexible(expiresAt),
			IsCurrent: id == currentID,
		}
		if lastSeen.Valid && lastSeen.String != "" {
			t := parseTimeFlexible(lastSeen.String)
			s.LastSeenAt = &t
		}
		sessions = append(sessions, s)
	}
	return sessions, rows.Err()
}

// DeleteUserSession revokes one of a user's sessions identified by its opaque
// session ID (hash of the token). Never touches the caller's own token — the
// handler refuses current-session revokes before calling this.
func (r *SQLiteRepo) DeleteUserSession(ctx context.Context, userID, sessionID string) (bool, error) {
	if sessionID == "" {
		return false, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT token FROM sessions WHERE user_id = ?`, userID)
	if err != nil {
		return false, err
	}
	var token string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return false, err
		}
		if usecase.SessionTokenID(t) == sessionID {
			token = t
			break
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	if token == "" {
		return false, nil
	}
	if _, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE token = ? AND user_id = ?", token, userID); err != nil {
		return false, err
	}
	return true, nil
}

// DeleteOtherUserSessions revokes every session for a user except currentToken.
func (r *SQLiteRepo) DeleteOtherUserSessions(ctx context.Context, userID, currentToken string) (int, error) {
	res, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ? AND token != ?", userID, currentToken)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// GetSessionUser returns the active user associated with a session token.
func (r *SQLiteRepo) GetSessionUser(ctx context.Context, token string) (*entity.User, error) {
	query := `
		SELECT u.id, u.name, COALESCE(u.username, ''), COALESCE(u.password_hash, ''), 
		       u.role, u.token_quota, u.tokens_used, u.allowed_models, u.is_active, 
		       u.created_at, u.updated_at
		FROM sessions s
		JOIN users u ON s.user_id = u.id
		WHERE s.token = ? AND s.expires_at > datetime('now') AND u.is_active = 1`

	var u entity.User
	var createdAt, updatedAt string
	var isActive int
	err := r.db.QueryRowContext(ctx, query, token).Scan(
		&u.ID, &u.Name, &u.Username, &u.PasswordHash,
		&u.Role, &u.TokenQuota, &u.TokensUsed, &u.AllowedModels, &isActive,
		&createdAt, &updatedAt,
	)
	if err != nil {
		return nil, err
	}
	u.IsActive = (isActive == 1)
	u.CreatedAt = parseTimeFlexible(createdAt)
	u.UpdatedAt = parseTimeFlexible(updatedAt)
	return &u, nil
}

// DeleteSession removes a session by its token.
func (r *SQLiteRepo) DeleteSession(ctx context.Context, token string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE token = ?", token)
	return err
}

// DeleteUserSessions removes every session belonging to a user (force logout).
func (r *SQLiteRepo) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = ?", userID)
	return err
}

// CleanExpiredSessions deletes all sessions whose expiry time has passed.
func (r *SQLiteRepo) CleanExpiredSessions(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires_at <= datetime('now')")
	return err
}

// Login Rate Limiting Implementation

// RecordLoginAttempt records a login attempt from the given IP.
func (r *SQLiteRepo) RecordLoginAttempt(ctx context.Context, ip string) error {
	query := `INSERT INTO login_attempts (ip, attempt_time) VALUES (?, datetime('now'))`
	_, err := r.db.ExecContext(ctx, query, ip)
	return err
}

// GetRecentLoginAttempts counts login attempts from the given IP within the time window.
func (r *SQLiteRepo) GetRecentLoginAttempts(ctx context.Context, ip string, windowMinutes int) (int, error) {
	modifier := fmt.Sprintf("-%d minutes", windowMinutes)
	query := `SELECT COUNT(*) FROM login_attempts WHERE ip = ? AND attempt_time >= datetime('now', ?)`
	var count int
	err := r.db.QueryRowContext(ctx, query, ip, modifier).Scan(&count)
	return count, err
}

// ClearLoginAttempts removes all recorded login attempts for an IP.
func (r *SQLiteRepo) ClearLoginAttempts(ctx context.Context, ip string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM login_attempts WHERE ip = ?", ip)
	return err
}

// CleanOldLoginAttempts removes login attempts older than 24 hours.
func (r *SQLiteRepo) CleanOldLoginAttempts(ctx context.Context) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM login_attempts WHERE attempt_time < datetime('now', '-24 hours')")
	return err
}

// RecordLoginAudit stores a login attempt record in login_audits.
func (r *SQLiteRepo) RecordLoginAudit(ctx context.Context, audit *entity.LoginAudit) error {
	query := `INSERT INTO login_audits (user_id, username, ip, user_agent, status, reason, created_at) VALUES (?, ?, ?, ?, ?, ?, datetime('now'))`
	var userIDVal interface{}
	if audit.UserID != nil && *audit.UserID != "" {
		userIDVal = *audit.UserID
	}
	res, err := r.db.ExecContext(ctx, query, userIDVal, audit.Username, audit.IP, audit.UserAgent, audit.Status, audit.Reason)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err == nil {
		audit.ID = id
	}
	return nil
}

// GetLoginAudits retrieves paginated login audit records.
func (r *SQLiteRepo) GetLoginAudits(ctx context.Context, limit, offset int) ([]entity.LoginAudit, int, error) {
	return r.GetFilteredLoginAudits(ctx, usecase.LoginAuditQuery{Limit: limit, Offset: offset})
}

// GetFilteredLoginAudits retrieves paginated login audit records with optional
// user, status, and date-range filters (dates are inclusive, UTC).
func (r *SQLiteRepo) GetFilteredLoginAudits(ctx context.Context, q usecase.LoginAuditQuery) ([]entity.LoginAudit, int, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}

	whereClauses := []string{"1=1"}
	var args []any

	if strings.TrimSpace(q.UserID) != "" {
		whereClauses = append(whereClauses, "la.user_id = ?")
		args = append(args, strings.TrimSpace(q.UserID))
	}
	if strings.TrimSpace(q.Status) != "" {
		whereClauses = append(whereClauses, "la.status = ?")
		args = append(args, strings.TrimSpace(q.Status))
	}
	if q.StartDate != nil {
		whereClauses = append(whereClauses, "la.created_at >= ?")
		args = append(args, q.StartDate.UTC().Format("2006-01-02 15:04:05"))
	}
	if q.EndDate != nil {
		whereClauses = append(whereClauses, "la.created_at <= ?")
		args = append(args, q.EndDate.UTC().Format("2006-01-02 15:04:05"))
	}

	whereSQL := strings.Join(whereClauses, " AND ")

	countQuery := fmt.Sprintf("SELECT COUNT(*) FROM login_audits la WHERE %s", whereSQL)
	var total int
	if err := r.db.QueryRowContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	query := fmt.Sprintf(`
		SELECT la.id, la.user_id, la.username, la.ip, COALESCE(la.user_agent, ''), la.status, COALESCE(la.reason, ''), la.created_at, COALESCE(u.name, '')
		FROM login_audits la
		LEFT JOIN users u ON la.user_id = u.id
		WHERE %s
		ORDER BY la.id DESC
		LIMIT ? OFFSET ?
	`, whereSQL)

	queryArgs := append(args, limit, offset)
	rows, err := r.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var audits []entity.LoginAudit
	for rows.Next() {
		var a entity.LoginAudit
		var uid sql.NullString
		var createdAtStr string
		if err := rows.Scan(&a.ID, &uid, &a.Username, &a.IP, &a.UserAgent, &a.Status, &a.Reason, &createdAtStr, &a.UserName); err != nil {
			return nil, 0, err
		}
		if uid.Valid {
			uVal := uid.String
			a.UserID = &uVal
		}
		a.CreatedAt = parseTimeFlexible(createdAtStr)
		audits = append(audits, a)
	}
	return audits, total, rows.Err()
}

// GetUserLoginAudits retrieves recent login audits for a specific user ID.
func (r *SQLiteRepo) GetUserLoginAudits(ctx context.Context, userID string, limit int) ([]entity.LoginAudit, error) {
	if limit <= 0 {
		limit = 15
	}
	query := `
		SELECT la.id, la.user_id, la.username, la.ip, COALESCE(la.user_agent, ''), la.status, COALESCE(la.reason, ''), la.created_at, COALESCE(u.name, '')
		FROM login_audits la
		LEFT JOIN users u ON la.user_id = u.id
		WHERE la.user_id = ?
		ORDER BY la.id DESC
		LIMIT ?
	`
	rows, err := r.db.QueryContext(ctx, query, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var audits []entity.LoginAudit
	for rows.Next() {
		var a entity.LoginAudit
		var uidVal sql.NullString
		var createdAtStr string
		if err := rows.Scan(&a.ID, &uidVal, &a.Username, &a.IP, &a.UserAgent, &a.Status, &a.Reason, &createdAtStr, &a.UserName); err != nil {
			return nil, err
		}
		if uidVal.Valid {
			uid := uidVal.String
			a.UserID = &uid
		}
		a.CreatedAt = parseTimeFlexible(createdAtStr)
		audits = append(audits, a)
	}
	return audits, rows.Err()
}

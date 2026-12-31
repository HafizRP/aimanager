package usecase

import (
	"context"
	"time"

	"9router-gateway/internal/entity"
)

// ---- Core gateway data source (users, keys, logs, sessions) ----
type (
	// LoginAuditQuery filters login audit records. A zero-value range (nil
	// dates) matches every record; dates are inclusive bounds in UTC.
	LoginAuditQuery struct {
		UserID    string
		Status    string
		StartDate *time.Time
		EndDate   *time.Time
		Limit     int
		Offset    int
	}

	UserStore interface {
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
	}

	APIKeyStore interface {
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
		UpdateKeyBudgets(ctx context.Context, id string, maxTokensLimit, dailyQuota, maxConcurrent int) error
		UpdateKeyRestrictions(ctx context.Context, id string, maxTokensLimit, dailyQuota, maxConcurrent int, allowedIPs string) error
		ResetKeyUsage(ctx context.Context, id string) error
		RotateAPIKey(ctx context.Context, id, newKey string) error
		GetKeyStats(ctx context.Context, keyID string) (*entity.KeyStatsSummary, []entity.HourlyUsagePoint, []entity.KeyModelUsage, []entity.KeyRecentRequest, error)
	}

	RequestLogStore interface {
		CreateRequestLog(ctx context.Context, log *entity.RequestLog) error
		GetRequestLogs(ctx context.Context, limit, offset int, userID, modelFilter string, statusFilter int) ([]entity.RequestLog, int, error)
		GetRequestLogsCursor(ctx context.Context, limit int, cursor, direction, userID, modelFilter string, statusFilter int, startDate, endDate *time.Time, requestID string) ([]entity.RequestLog, *entity.CursorPageInfo, error)
		GetRequestLogByID(ctx context.Context, id int64) (*entity.RequestLog, error)
		CountRequestLogs(ctx context.Context) (int64, error)
		PurgeRequestLogsBefore(ctx context.Context, before time.Time) (int64, error)
		PurgeSecurityEventsBefore(ctx context.Context, before time.Time) (int64, error)
		PurgeLoginAuditsBefore(ctx context.Context, before time.Time) (int64, error)
		CreateSecurityEvent(ctx context.Context, ev *entity.SecurityEvent) error
		ListSecurityEvents(ctx context.Context, limit int) ([]entity.SecurityEvent, error)
		ListFilteredSecurityEvents(ctx context.Context, kind string, limit int) ([]entity.SecurityEvent, error)
	}

	StatsStore interface {
		GetDashboardStats(ctx context.Context, timeframe string) (*entity.DashboardStats, error)
		GetUserDashboardStats(ctx context.Context, userID string, timeframe string) (*entity.DashboardStats, error)
	}

	TransactionStore interface {
		GetActivePackages(ctx context.Context) ([]entity.TokenPackage, error)
		GetPackageByID(ctx context.Context, id string) (*entity.TokenPackage, error)
		CreateTransaction(ctx context.Context, tx *entity.Transaction) error
		GetTransactionByID(ctx context.Context, id string) (*entity.Transaction, error)
		UpdateTransactionStatus(ctx context.Context, id, status, paymentType, midtransTxID string) error
		GetTransactionsByUserID(ctx context.Context, userID string, limit, offset int) ([]entity.Transaction, int, error)
		GetAllTransactions(ctx context.Context, limit, offset int) ([]entity.Transaction, int, error)
		CreditUserTokens(ctx context.Context, userID string, tokens int64) error
	}

	SettingsStore interface {
		SaveSetting(ctx context.Context, key, value string) error
		GetSetting(ctx context.Context, key string) (string, error)
		GetSettingDefault(ctx context.Context, key, fallback string) string
	}

	SessionStore interface {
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

	LoginAttemptStore interface {
		RecordLoginAttempt(ctx context.Context, ip string) error
		GetRecentLoginAttempts(ctx context.Context, ip string, windowMinutes int) (int, error)
		ClearLoginAttempts(ctx context.Context, ip string) error
		CleanOldLoginAttempts(ctx context.Context) error
	}

	LoginAuditStore interface {
		RecordLoginAudit(ctx context.Context, audit *entity.LoginAudit) error
		GetLoginAudits(ctx context.Context, limit, offset int) ([]entity.LoginAudit, int, error)
		GetFilteredLoginAudits(ctx context.Context, q LoginAuditQuery) ([]entity.LoginAudit, int, error)
		GetUserLoginAudits(ctx context.Context, userID string, limit int) ([]entity.LoginAudit, error)
	}

	// UnitOfWork runs multiple repository operations within a single atomic transaction.
	UnitOfWork interface {
		ExecuteTx(ctx context.Context, fn func(txStore Store) error) error
	}

	// Store is the composition of every persistence capability used by use cases.
	Store interface {
		UserStore
		APIKeyStore
		RequestLogStore
		StatsStore
		TransactionStore
		SettingsStore
		SessionStore
		LoginAttemptStore
		LoginAuditStore
		UnitOfWork
	}
)

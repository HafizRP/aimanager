package usecase

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"9router-gateway/internal/entity"
)

// ---- Fake store implementation ----

type fakeStore struct {
	users        map[string]*entity.User
	keys         map[string]*entity.APIKey
	packages     map[string]*entity.TokenPackage
	transactions map[string]*entity.Transaction
	settings     map[string]string
	sessions     map[string]string // token -> userID
	loginFails   map[string]int
	loginAudits  []entity.LoginAudit
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		users:        map[string]*entity.User{},
		keys:         map[string]*entity.APIKey{},
		packages:     map[string]*entity.TokenPackage{},
		transactions: map[string]*entity.Transaction{},
		settings:     map[string]string{},
		sessions:     map[string]string{},
		loginFails:   map[string]int{},
		loginAudits:  nil,
	}
}

// UserStore
func (f *fakeStore) GetUserByID(ctx context.Context, id string) (*entity.User, error) {
	u, ok := f.users[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return u, nil
}
func (f *fakeStore) GetUserByUsername(ctx context.Context, username string) (*entity.User, error) {
	for _, u := range f.users {
		if strings.EqualFold(u.Username, username) || strings.EqualFold(u.Name, username) {
			return u, nil
		}
	}
	return nil, errors.New("not found")
}
func (f *fakeStore) GetAllUsers(ctx context.Context) ([]entity.User, error) {
	out := []entity.User{}
	for _, u := range f.users {
		out = append(out, *u)
	}
	return out, nil
}
func (f *fakeStore) CreateUser(ctx context.Context, u *entity.User) error {
	f.users[u.ID] = u
	return nil
}
func (f *fakeStore) UpdateUser(ctx context.Context, u *entity.User) error {
	f.users[u.ID] = u
	return nil
}
func (f *fakeStore) UpdateUserPassword(ctx context.Context, id, hash string) error {
	if u, ok := f.users[id]; ok {
		u.PasswordHash = hash
	}
	return nil
}
func (f *fakeStore) ResetUserUsage(ctx context.Context, id string) error {
	if u, ok := f.users[id]; ok {
		u.TokensUsed = 0
	}
	return nil
}
func (f *fakeStore) UpdateUserLastLogin(ctx context.Context, id string) error { return nil }
func (f *fakeStore) ToggleUserStatus(ctx context.Context, id string, active bool) error {
	if u, ok := f.users[id]; ok {
		u.IsActive = active
	}
	return nil
}
func (f *fakeStore) DeleteUser(ctx context.Context, id string) error {
	delete(f.users, id)
	return nil
}
func (f *fakeStore) DeductTokens(ctx context.Context, id string, tokens int) error {
	if u, ok := f.users[id]; ok {
		u.TokensUsed += int64(tokens)
	}
	return nil
}

// APIKeyStore
func (f *fakeStore) GetAPIKeyByID(ctx context.Context, id string) (*entity.APIKey, error) {
	for _, k := range f.keys {
		if k.ID == id {
			return k, nil
		}
	}
	return nil, errors.New("not found")
}
func (f *fakeStore) GetAPIKeyByKey(ctx context.Context, key string) (*entity.APIKey, error) {
	for _, k := range f.keys {
		if k.Key == key {
			return k, nil
		}
	}
	return nil, nil
}
func (f *fakeStore) GetAPIKeysByUserID(ctx context.Context, userID string) ([]entity.APIKey, error) {
	out := []entity.APIKey{}
	for _, k := range f.keys {
		if k.UserID == userID {
			out = append(out, *k)
		}
	}
	return out, nil
}
func (f *fakeStore) GetAllAPIKeys(ctx context.Context) ([]entity.APIKey, error) {
	out := []entity.APIKey{}
	for _, k := range f.keys {
		out = append(out, *k)
	}
	return out, nil
}
func (f *fakeStore) CreateAPIKey(ctx context.Context, k *entity.APIKey) error {
	f.keys[k.ID] = k
	return nil
}
func (f *fakeStore) UpdateAPIKey(ctx context.Context, k *entity.APIKey) error {
	if existing, ok := f.keys[k.ID]; ok {
		existing.Name = k.Name
		existing.AllowedModels = k.AllowedModels
		existing.AllowedIPs = k.AllowedIPs
		existing.RateLimitRPM = k.RateLimitRPM
		existing.MaxTokensLimit = k.MaxTokensLimit
		existing.DailyTokenQuota = k.DailyTokenQuota
		existing.ExpiresAt = k.ExpiresAt
		return nil
	}
	return ErrNotFound
}
func (f *fakeStore) ToggleAPIKeyStatus(ctx context.Context, id string, active bool) error {
	if k, ok := f.keys[id]; ok {
		k.IsActive = active
	}
	return nil
}
func (f *fakeStore) DeleteAPIKey(ctx context.Context, id string) error {
	delete(f.keys, id)
	return nil
}
func (f *fakeStore) UpdateKeyLastUsed(ctx context.Context, id string, ip string) error { return nil }
func (f *fakeStore) UpdateKeyRecordGeo(ctx context.Context, id string, geo entity.APIKeyRecordGeo) error {
	return nil
}
func (f *fakeStore) UpdateKeyTokenUsage(ctx context.Context, id string, tokens int) error { return nil }
func (f *fakeStore) GetAPIKeyTokenUsage(ctx context.Context, id string) (int64, error)    { return 0, nil }
func (f *fakeStore) UpdateKeyBudgets(ctx context.Context, id string, maxTokensLimit, dailyQuota, maxConcurrent int) error {
	if k, ok := f.keys[id]; ok {
		k.MaxTokensLimit = maxTokensLimit
		k.DailyTokenQuota = dailyQuota
		k.MaxConcurrent = maxConcurrent
	}
	return nil
}
func (f *fakeStore) UpdateKeyRestrictions(ctx context.Context, id string, maxTokensLimit, dailyQuota, maxConcurrent int, allowedIPs string) error {
	if k, ok := f.keys[id]; ok {
		k.MaxTokensLimit = maxTokensLimit
		k.DailyTokenQuota = dailyQuota
		k.MaxConcurrent = maxConcurrent
		k.AllowedIPs = allowedIPs
	}
	return nil
}
func (f *fakeStore) ResetKeyUsage(ctx context.Context, id string) error {
	if k, ok := f.keys[id]; ok {
		k.TokenUsage = 0
	}
	return nil
}
func (f *fakeStore) RotateAPIKey(ctx context.Context, id, newKey string) error {
	if k, ok := f.keys[id]; ok {
		k.Key = newKey
		return nil
	}
	return ErrNotFound
}
func (f *fakeStore) GetKeyStats(ctx context.Context, keyID string) (*entity.KeyStatsSummary, []entity.HourlyUsagePoint, []entity.KeyModelUsage, []entity.KeyRecentRequest, error) {
	return &entity.KeyStatsSummary{
			TotalRequests:   10,
			SuccessRequests: 9,
			FailedRequests:  1,
			SuccessRate:     90.0,
			TotalTokens:     5000,
			AvgLatencyMs:    150.0,
		}, []entity.HourlyUsagePoint{
			{HourLabel: "14:00", Tokens: 2500, Requests: 5, Errors: 0},
			{HourLabel: "15:00", Tokens: 2500, Requests: 5, Errors: 1},
		}, []entity.KeyModelUsage{
			{Model: "ag/gemini-3.7-flash-high", Requests: 8, Tokens: 4000, Percentage: 80.0},
			{Model: "kr/glm-5", Requests: 2, Tokens: 1000, Percentage: 20.0},
		}, []entity.KeyRecentRequest{
			{ID: 1, Path: "/v1/chat/completions", Method: "POST", Model: "ag/gemini-3.7-flash-high", StatusCode: 200, TotalTokens: 500, DurationMs: 120, CreatedAt: "2026-09-28 15:30:00"},
		}, nil
}

// RequestLogStore
func (f *fakeStore) CreateRequestLog(ctx context.Context, l *entity.RequestLog) error { return nil }
func (f *fakeStore) GetRequestLogs(ctx context.Context, limit, offset int, userID, model string, status int) ([]entity.RequestLog, int, error) {
	return []entity.RequestLog{}, 0, nil
}
func (f *fakeStore) GetRequestLogsCursor(ctx context.Context, limit int, cursor, dir, userID, model string, status int, startDate, endDate *time.Time, requestID string) ([]entity.RequestLog, *entity.CursorPageInfo, error) {
	return []entity.RequestLog{}, &entity.CursorPageInfo{Limit: limit}, nil
}
func (f *fakeStore) GetRequestLogByID(ctx context.Context, id int64) (*entity.RequestLog, error) {
	return nil, nil
}
func (f *fakeStore) CountRequestLogs(ctx context.Context) (int64, error) { return 0, nil }
func (f *fakeStore) PurgeRequestLogsBefore(ctx context.Context, before time.Time) (int64, error) {
	return 0, nil
}
func (f *fakeStore) PurgeSecurityEventsBefore(ctx context.Context, before time.Time) (int64, error) {
	return 0, nil
}
func (f *fakeStore) PurgeLoginAuditsBefore(ctx context.Context, before time.Time) (int64, error) {
	return 0, nil
}

// StatsStore
func (f *fakeStore) GetDashboardStats(ctx context.Context, tf string) (*entity.DashboardStats, error) {
	return &entity.DashboardStats{TotalUsers: int64(len(f.users))}, nil
}
func (f *fakeStore) GetUserDashboardStats(ctx context.Context, userID, tf string) (*entity.DashboardStats, error) {
	return &entity.DashboardStats{}, nil
}

// TransactionStore
func (f *fakeStore) GetActivePackages(ctx context.Context) ([]entity.TokenPackage, error) {
	out := []entity.TokenPackage{}
	for _, p := range f.packages {
		out = append(out, *p)
	}
	return out, nil
}
func (f *fakeStore) GetPackageByID(ctx context.Context, id string) (*entity.TokenPackage, error) {
	p, ok := f.packages[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return p, nil
}
func (f *fakeStore) CreateTransaction(ctx context.Context, tx *entity.Transaction) error {
	f.transactions[tx.ID] = tx
	return nil
}
func (f *fakeStore) GetTransactionByID(ctx context.Context, id string) (*entity.Transaction, error) {
	tx, ok := f.transactions[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return tx, nil
}
func (f *fakeStore) UpdateTransactionStatus(ctx context.Context, id, status, payType, mtTx string) error {
	if tx, ok := f.transactions[id]; ok {
		tx.Status = status
		tx.PaymentType = payType
		tx.MidtransTxID = mtTx
	}
	return nil
}
func (f *fakeStore) GetTransactionsByUserID(ctx context.Context, userID string, limit, offset int) ([]entity.Transaction, int, error) {
	return []entity.Transaction{}, 0, nil
}
func (f *fakeStore) GetAllTransactions(ctx context.Context, limit, offset int) ([]entity.Transaction, int, error) {
	return []entity.Transaction{}, 0, nil
}
func (f *fakeStore) CreditUserTokens(ctx context.Context, userID string, tokens int64) error {
	if u, ok := f.users[userID]; ok {
		u.TokenQuota += tokens
	}
	return nil
}

// SettingsStore
func (f *fakeStore) SaveSetting(ctx context.Context, k, v string) error {
	f.settings[k] = v
	return nil
}
func (f *fakeStore) GetSetting(ctx context.Context, k string) (string, error) {
	v, ok := f.settings[k]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}
func (f *fakeStore) GetSettingDefault(ctx context.Context, k, fallback string) string {
	if v, ok := f.settings[k]; ok {
		return v
	}
	return fallback
}

// SessionStore
func (f *fakeStore) CreateSession(ctx context.Context, token, userID string, exp time.Time, meta ...string) error {
	f.sessions[token] = userID
	return nil
}
func (f *fakeStore) TouchSession(ctx context.Context, token string) error { return nil }
func (f *fakeStore) ListUserSessions(ctx context.Context, userID, currentToken string) ([]entity.Session, error) {
	var out []entity.Session
	curID := ""
	if currentToken != "" {
		curID = SessionTokenID(currentToken)
	}
	for t, uid := range f.sessions {
		if uid != userID {
			continue
		}
		id := SessionTokenID(t)
		out = append(out, entity.Session{ID: id, UserID: uid, IsCurrent: id == curID})
	}
	return out, nil
}
func (f *fakeStore) DeleteUserSession(ctx context.Context, userID, sessionID string) (bool, error) {
	for t, uid := range f.sessions {
		if uid == userID && SessionTokenID(t) == sessionID {
			delete(f.sessions, t)
			return true, nil
		}
	}
	return false, nil
}
func (f *fakeStore) DeleteOtherUserSessions(ctx context.Context, userID, currentToken string) (int, error) {
	n := 0
	for t, uid := range f.sessions {
		if uid == userID && t != currentToken {
			delete(f.sessions, t)
			n++
		}
	}
	return n, nil
}
func (f *fakeStore) GetSessionUser(ctx context.Context, token string) (*entity.User, error) {
	userID, ok := f.sessions[token]
	if !ok {
		return nil, errors.New("not found")
	}
	return f.users[userID], nil
}
func (f *fakeStore) DeleteSession(ctx context.Context, token string) error {
	delete(f.sessions, token)
	return nil
}
func (f *fakeStore) CleanExpiredSessions(ctx context.Context) error { return nil }
func (f *fakeStore) DeleteUserSessions(ctx context.Context, userID string) error {
	for t, uid := range f.sessions {
		if uid == userID {
			delete(f.sessions, t)
		}
	}
	return nil
}

// LoginAttemptStore
func (f *fakeStore) RecordLoginAttempt(ctx context.Context, ip string) error {
	f.loginFails[ip]++
	return nil
}
func (f *fakeStore) GetRecentLoginAttempts(ctx context.Context, ip string, window int) (int, error) {
	return f.loginFails[ip], nil
}
func (f *fakeStore) ClearLoginAttempts(ctx context.Context, ip string) error {
	f.loginFails[ip] = 0
	return nil
}
func (f *fakeStore) CleanOldLoginAttempts(ctx context.Context) error { return nil }

func (f *fakeStore) RecordLoginAudit(ctx context.Context, audit *entity.LoginAudit) error {
	audit.ID = int64(len(f.loginAudits) + 1)
	f.loginAudits = append(f.loginAudits, *audit)
	return nil
}

func (f *fakeStore) GetLoginAudits(ctx context.Context, limit, offset int) ([]entity.LoginAudit, int, error) {
	return f.GetFilteredLoginAudits(ctx, LoginAuditQuery{Limit: limit, Offset: offset})
}

func (f *fakeStore) GetFilteredLoginAudits(ctx context.Context, q LoginAuditQuery) ([]entity.LoginAudit, int, error) {
	limit, offset := q.Limit, q.Offset
	if limit <= 0 {
		limit = 50
	}
	var filtered []entity.LoginAudit
	for i := len(f.loginAudits) - 1; i >= 0; i-- {
		a := f.loginAudits[i]
		if q.UserID != "" && (a.UserID == nil || *a.UserID != q.UserID) {
			continue
		}
		if q.Status != "" && a.Status != q.Status {
			continue
		}
		if q.StartDate != nil && a.CreatedAt.Before(*q.StartDate) {
			continue
		}
		if q.EndDate != nil && a.CreatedAt.After(*q.EndDate) {
			continue
		}
		filtered = append(filtered, a)
	}
	total := len(filtered)
	if offset >= total {
		return []entity.LoginAudit{}, total, nil
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return filtered[offset:end], total, nil
}

func (f *fakeStore) GetUserLoginAudits(ctx context.Context, userID string, limit int) ([]entity.LoginAudit, error) {
	var res []entity.LoginAudit
	for i := len(f.loginAudits) - 1; i >= 0; i-- {
		a := f.loginAudits[i]
		if a.UserID != nil && *a.UserID == userID {
			res = append(res, a)
			if len(res) >= limit {
				break
			}
		}
	}
	return res, nil
}

func (f *fakeStore) CreateSecurityEvent(ctx context.Context, ev *entity.SecurityEvent) error {
	return nil
}

func (f *fakeStore) ListSecurityEvents(ctx context.Context, limit int) ([]entity.SecurityEvent, error) {
	return nil, nil
}

func (f *fakeStore) ListFilteredSecurityEvents(ctx context.Context, kind string, limit int) ([]entity.SecurityEvent, error) {
	return nil, nil
}

func (f *fakeStore) ExecuteTx(ctx context.Context, fn func(txStore Store) error) error {
	return fn(f)
}

// Ensure fakeStore satisfies Store
var _ Store = (*fakeStore)(nil)

// ---- Tests ----

func TestAuthService_Authenticate(t *testing.T) {
	store := newFakeStore()
	hash, _ := HashPassword("secret123")
	store.users["u1"] = &entity.User{
		ID: "u1", Username: "hafiz", Name: "Hafiz",
		PasswordHash: hash, Role: "user", IsActive: true,
	}

	svc := NewAuthService(store, "test-secret", "admin", "admin")
	ctx := context.Background()

	u, err := svc.Authenticate(ctx, AuthInput{Username: "hafiz", Password: "secret123"}, "10.0.0.1", "Mozilla/5.0")
	if err != nil {
		t.Fatalf("expected successful login, got %v", err)
	}
	if u.Username != "hafiz" {
		t.Errorf("expected user hafiz, got %s", u.Username)
	}

	// Wrong password
	if _, err := svc.Authenticate(ctx, AuthInput{Username: "hafiz", Password: "wrong"}, "10.0.0.1", "curl/7.88.1"); err == nil {
		t.Fatal("expected error for wrong password")
	}
	// Attempt counter incremented
	if store.loginFails["10.0.0.1"] == 0 {
		t.Error("expected failed attempt recorded")
	}

	// Verify login audit trail
	audits, total, err := svc.GetLoginAudits(ctx, 10, 0)
	if err != nil || total != 2 {
		t.Fatalf("expected 2 login audits, got total=%d err=%v", total, err)
	}
	if len(audits) != 2 {
		t.Fatalf("expected 2 audit records, got %d", len(audits))
	}
	userAudits, err := svc.GetUserLoginAudits(ctx, "u1", 10)
	if err != nil || len(userAudits) != 2 {
		t.Fatalf("expected 2 user login audits, got %d err=%v", len(userAudits), err)
	}
	filteredSuccess, sTotal, err := svc.GetFilteredLoginAudits(ctx, LoginAuditQuery{UserID: "u1", Status: "success", Limit: 10})
	if err != nil || sTotal != 1 || len(filteredSuccess) != 1 {
		t.Fatalf("expected 1 success audit, got total=%d err=%v", sTotal, err)
	}
	filteredFailed, fTotal, err := svc.GetFilteredLoginAudits(ctx, LoginAuditQuery{Status: "failed", Limit: 10})
	if err != nil || fTotal != 1 || len(filteredFailed) != 1 {
		t.Fatalf("expected 1 failed audit, got total=%d err=%v", fTotal, err)
	}
}

func TestAuthService_SessionLifecycle(t *testing.T) {
	store := newFakeStore()
	store.users["u1"] = &entity.User{ID: "u1", Username: "hafiz", IsActive: true}
	svc := NewAuthService(store, "test-secret", "admin", "admin")
	ctx := context.Background()

	token, exp, err := svc.StartSession(ctx, "u1")
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	if token == "" || exp.IsZero() {
		t.Error("expected non-empty token and expiry")
	}

	u, err := svc.GetSessionUser(ctx, token)
	if err != nil || u == nil {
		t.Fatalf("expected session user, got %v", err)
	}
	if u.ID != "u1" {
		t.Errorf("expected u1, got %s", u.ID)
	}

	if err := svc.DeleteSession(ctx, token); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	if _, err := svc.GetSessionUser(ctx, token); err == nil {
		t.Fatal("expected session gone after delete")
	}
}

func TestAuthService_ActiveSessions(t *testing.T) {
	store := newFakeStore()
	store.users["u1"] = &entity.User{ID: "u1", Username: "hafiz", IsActive: true}
	svc := NewAuthService(store, "test-secret", "admin", "admin")
	ctx := context.Background()

	curToken, _, err := svc.StartSession(ctx, "u1", "10.0.0.1", "Browser/1")
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	otherToken, _, err := svc.StartSession(ctx, "u1", "10.0.0.2", "Browser/2")
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}

	if err := svc.TouchSession(ctx, curToken); err != nil {
		t.Fatalf("TouchSession failed: %v", err)
	}

	sessions, err := svc.ListSessions(ctx, "u1", curToken)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d err=%v", len(sessions), err)
	}
	curCount := 0
	for _, s := range sessions {
		if s.IsCurrent {
			curCount++
		}
		if s.ID == curToken || s.ID == otherToken {
			t.Errorf("raw token leaked in session ID: %s", s.ID)
		}
	}
	if curCount != 1 {
		t.Errorf("expected exactly 1 current session, got %d", curCount)
	}

	removed, err := svc.RevokeSession(ctx, "u1", SessionTokenID(otherToken))
	if err != nil || !removed {
		t.Fatalf("RevokeSession expected removed, got %v %v", removed, err)
	}
	if _, err := svc.GetSessionUser(ctx, otherToken); err == nil {
		t.Error("expected revoked session gone")
	}
	if _, err := svc.GetSessionUser(ctx, curToken); err != nil {
		t.Errorf("current session must survive, got %v", err)
	}

	thirdToken, _, _ := svc.StartSession(ctx, "u1")
	n, err := svc.RevokeOtherSessions(ctx, "u1", curToken)
	if err != nil || n != 1 {
		t.Fatalf("expected 1 other session revoked, got %d err=%v", n, err)
	}
	if _, err := svc.GetSessionUser(ctx, thirdToken); err == nil {
		t.Error("expected third session revoked")
	}
}

func TestSignSession(t *testing.T) {
	a := SignSession("secret", "csrf:abc")
	b := SignSession("secret", "csrf:abc")
	if a != b {
		t.Fatal("deterministic HMAC expected")
	}
	c := SignSession("other", "csrf:abc")
	if a == c {
		t.Fatal("different secret should produce different signature")
	}
}

func TestUserService_CreateUser(t *testing.T) {
	store := newFakeStore()
	svc := NewUserService(store, nil)

	u, pass, key, err := svc.CreateUser(context.Background(), CreateUserInput{
		Name: "Budi", Username: "budi", Password: "pass123",
		Role: "user", TokenQuota: 1000, CreateKey: true,
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	if u.Username != "budi" || u.TokenQuota != 1000 {
		t.Errorf("unexpected user: %+v", u)
	}
	if pass != "pass123" {
		t.Errorf("expected pass123, got %s", pass)
	}
	if key == "" {
		t.Error("expected generated API key")
	}
	if !CheckPasswordHash("pass123", u.PasswordHash) {
		t.Error("password hash mismatch")
	}
}

func TestUserService_UpdateProfile(t *testing.T) {
	store := newFakeStore()
	store.users["u1"] = &entity.User{ID: "u1", Username: "hafiz", Name: "Hafiz"}
	svc := NewUserService(store, nil)

	// Successful update
	updated, err := svc.UpdateProfile(context.Background(), "u1", "Hafiz New")
	if err != nil {
		t.Fatalf("UpdateProfile failed: %v", err)
	}
	if updated.Name != "Hafiz New" {
		t.Errorf("expected updated name 'Hafiz New', got '%s'", updated.Name)
	}

	// Empty name rejected
	if _, err := svc.UpdateProfile(context.Background(), "u1", "   "); err == nil {
		t.Error("expected error for empty name, got nil")
	}

	// Non-existent user
	if _, err := svc.UpdateProfile(context.Background(), "u999", "Ghost"); err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

// ResetPassword must invalidate existing sessions so a stolen cookie dies with the old password.
func TestUserService_ResetPasswordRevokesSessions(t *testing.T) {
	store := newFakeStore()
	svc := NewUserService(store, nil)

	u, _, _, err := svc.CreateUser(context.Background(), CreateUserInput{
		Name: "Sari", Username: "sari", Password: "oldpass1", Role: "user", TokenQuota: 1000,
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	store.sessions["tok-1"] = u.ID
	store.sessions["tok-2"] = u.ID
	store.sessions["other"] = "someone-else"

	if _, err := svc.ResetPassword(context.Background(), u.ID, "newpass1"); err != nil {
		t.Fatalf("ResetPassword failed: %v", err)
	}
	if _, ok := store.sessions["tok-1"]; ok {
		t.Error("expected session tok-1 to be revoked after password reset")
	}
	if _, ok := store.sessions["other"]; !ok {
		t.Error("expected unrelated session to survive")
	}
}

func TestKeyService_CreateKey(t *testing.T) {
	store := newFakeStore()
	store.users["u1"] = &entity.User{ID: "u1", Username: "hafiz", Name: "Hafiz"}
	svc := NewKeyService(store, nil)

	exp := time.Now().Add(24 * time.Hour)
	k, err := svc.CreateKey(context.Background(), CreateKeyInput{
		UserID: "u1", Name: "Test Key", RateLimitRPM: 10, AllowedIPs: "192.168.1.100, 10.0.0.0/8", ExpiresAt: &exp,
	})
	if err != nil {
		t.Fatalf("CreateKey failed: %v", err)
	}
	if !strings.HasPrefix(k.Key, "sk-gw-") {
		t.Errorf("expected sk-gw- prefix, got %s", k.Key)
	}
	if k.RateLimitRPM != 10 || k.ExpiresAt == nil || k.AllowedIPs != "192.168.1.100, 10.0.0.0/8" {
		t.Errorf("unexpected key: %+v", k)
	}

	// Duplicate custom key rejected
	_, err = svc.CreateKey(context.Background(), CreateKeyInput{UserID: "u1", CustomKey: k.Key})
	if err == nil {
		t.Fatal("expected duplicate key error")
	}
}

func TestKeyService_UpdateKey(t *testing.T) {
	store := newFakeStore()
	store.users["u1"] = &entity.User{ID: "u1", Username: "hafiz", Name: "Hafiz"}
	svc := NewKeyService(store, nil)

	created, err := svc.CreateKey(context.Background(), CreateKeyInput{
		UserID: "u1",
		Name:   "Initial Key",
	})
	if err != nil {
		t.Fatalf("CreateKey failed: %v", err)
	}

	newExpiry := time.Now().Add(48 * time.Hour)
	updated, err := svc.UpdateKey(context.Background(), UpdateKeyInput{
		ID:              created.ID,
		Name:            "Updated Key Label",
		AllowedModels:   "main, ag/gemini-3.8-flash-high",
		AllowedIPs:      "192.168.1.50, 10.0.0.0/24",
		RateLimitRPM:    120,
		MaxTokensLimit:  1000000,
		DailyTokenQuota: 50000,
		ExpiresAt:       &newExpiry,
	})
	if err != nil {
		t.Fatalf("UpdateKey failed: %v", err)
	}

	if updated.Name != "Updated Key Label" {
		t.Errorf("expected updated name, got %s", updated.Name)
	}
	if updated.RateLimitRPM != 120 {
		t.Errorf("expected updated RPM 120, got %d", updated.RateLimitRPM)
	}
	if updated.MaxTokensLimit != 1000000 {
		t.Errorf("expected updated MaxTokensLimit 1000000, got %d", updated.MaxTokensLimit)
	}
	if updated.DailyTokenQuota != 50000 {
		t.Errorf("expected updated DailyTokenQuota 50000, got %d", updated.DailyTokenQuota)
	}
	if updated.AllowedIPs != "192.168.1.50, 10.0.0.0/24" {
		t.Errorf("expected updated AllowedIPs, got %s", updated.AllowedIPs)
	}
	if updated.ExpiresAt == nil {
		t.Errorf("expected updated ExpiresAt to be set")
	}

	// Update with non-existent key returns error
	_, err = svc.UpdateKey(context.Background(), UpdateKeyInput{ID: "non-existent"})
	if err == nil {
		t.Fatal("expected error for non-existent key")
	}
}

func TestKeyService_EndpointScopeValidation(t *testing.T) {
	store := newFakeStore()
	store.users["u1"] = &entity.User{ID: "u1", Username: "hafiz", Name: "Hafiz"}
	svc := NewKeyService(store, nil)

	// CSV input canonicalizes to JSON array, tokens lowercased + deduped.
	k, err := svc.CreateKey(context.Background(), CreateKeyInput{
		UserID: "u1", Name: "Scoped", AllowedEndpoints: "Chat, models, CHAT",
	})
	if err != nil {
		t.Fatalf("CreateKey scoped failed: %v", err)
	}
	if k.AllowedEndpoints != `["chat","models"]` {
		t.Errorf("expected canonical endpoint scope, got %s", k.AllowedEndpoints)
	}

	// Full path token also accepted.
	k2, err := svc.CreateKey(context.Background(), CreateKeyInput{
		UserID: "u1", Name: "PathScoped", AllowedEndpoints: "/v1/embeddings",
	})
	if err != nil {
		t.Fatalf("CreateKey path-scope failed: %v", err)
	}
	if k2.AllowedEndpoints != `["embeddings"]` {
		t.Errorf("expected embeddings scope, got %s", k2.AllowedEndpoints)
	}

	// Invalid token rejected on create and update.
	if _, err := svc.CreateKey(context.Background(), CreateKeyInput{UserID: "u1", AllowedEndpoints: "bogus"}); err == nil {
		t.Fatal("expected create with invalid endpoint token to fail")
	}
	if _, err := svc.UpdateKey(context.Background(), UpdateKeyInput{ID: createdID(t, svc, store), AllowedEndpoints: "chat,bogus"}); err == nil {
		t.Fatal("expected update with invalid endpoint token to fail")
	}

	// Empty scope = unrestricted.
	k3, err := svc.CreateKey(context.Background(), CreateKeyInput{UserID: "u1", Name: "All"})
	if err != nil {
		t.Fatalf("CreateKey unrestricted failed: %v", err)
	}
	if k3.AllowedEndpoints != "" {
		t.Errorf("expected empty (unrestricted) scope, got %s", k3.AllowedEndpoints)
	}

	// Update can clear scope.
	updated, err := svc.UpdateKey(context.Background(), UpdateKeyInput{ID: k.ID, Name: "Scoped", AllowedEndpoints: ""})
	if err != nil {
		t.Fatalf("UpdateKey clear scope failed: %v", err)
	}
	if updated.AllowedEndpoints != "" {
		t.Errorf("expected cleared scope, got %s", updated.AllowedEndpoints)
	}
}

func createdID(t *testing.T, svc *KeyService, store *fakeStore) string {
	t.Helper()
	keys, err := store.GetAllAPIKeys(context.Background())
	if err != nil || len(keys) == 0 {
		t.Fatalf("no keys in store: %v", err)
	}
	return keys[0].ID
}

func TestKeyService_ResetKeyUsage(t *testing.T) {
	store := newFakeStore()
	store.keys["k1"] = &entity.APIKey{
		ID:         "k1",
		UserID:     "u1",
		Key:        "sk-gw-testkey1",
		Name:       "Test Key",
		TokenUsage: 250000,
	}
	svc := NewKeyService(store, nil)

	if err := svc.ResetKeyUsage(context.Background(), "k1"); err != nil {
		t.Fatalf("ResetKeyUsage failed: %v", err)
	}
	if store.keys["k1"].TokenUsage != 0 {
		t.Errorf("expected TokenUsage 0, got %d", store.keys["k1"].TokenUsage)
	}

	// Non-existent key returns error
	if err := svc.ResetKeyUsage(context.Background(), "non-existent"); err == nil {
		t.Fatal("expected error for non-existent key")
	}
}

func TestKeyService_RotateKey(t *testing.T) {
	store := newFakeStore()
	store.keys["k1"] = &entity.APIKey{
		ID:     "k1",
		UserID: "u1",
		Key:    "sk-gw-old-token-secret-12345678",
		Name:   "Production Service Key",
	}
	svc := NewKeyService(store, nil)

	rotated, err := svc.RotateKey(context.Background(), "k1")
	if err != nil {
		t.Fatalf("RotateKey failed: %v", err)
	}
	if rotated == nil {
		t.Fatal("expected rotated key not nil")
	}
	if rotated.Key == "sk-gw-old-token-secret-12345678" {
		t.Errorf("expected new key token, got unchanged old key %s", rotated.Key)
	}
	if !strings.HasPrefix(rotated.Key, "sk-gw-") {
		t.Errorf("expected key to have sk-gw- prefix, got %s", rotated.Key)
	}
	if store.keys["k1"].Key != rotated.Key {
		t.Errorf("expected store to reflect rotated key %s, got %s", rotated.Key, store.keys["k1"].Key)
	}

	// Non-existent key returns error
	if _, err := svc.RotateKey(context.Background(), "non-existent"); err == nil {
		t.Fatal("expected error rotating non-existent key")
	}
}

func TestBillingService_ManualCredit(t *testing.T) {
	store := newFakeStore()
	store.users["u1"] = &entity.User{ID: "u1", Username: "hafiz", TokenQuota: 100}
	svc := NewBillingService(store)

	if err := svc.ManualCredit(context.Background(), "u1", 500); err != nil {
		t.Fatalf("ManualCredit failed: %v", err)
	}
	if store.users["u1"].TokenQuota != 600 {
		t.Errorf("expected quota 600, got %d", store.users["u1"].TokenQuota)
	}
	if len(store.transactions) != 1 {
		t.Errorf("expected 1 transaction, got %d", len(store.transactions))
	}

	// Invalid amount
	if err := svc.ManualCredit(context.Background(), "u1", 0); err == nil {
		t.Fatal("expected error for zero amount")
	}
}

func TestBillingService_MarkPaid_NoDoubleCredit(t *testing.T) {
	store := newFakeStore()
	store.users["u1"] = &entity.User{ID: "u1", Username: "hafiz", TokenQuota: 100}
	svc := NewBillingService(store)

	tx := &entity.Transaction{ID: "tx1", UserID: "u1", PackageID: "p1", Tokens: 1000, Status: "pending"}
	store.transactions["tx1"] = tx

	if err := svc.MarkPaid(context.Background(), tx, "bank_transfer", "mt1"); err != nil {
		t.Fatalf("MarkPaid failed: %v", err)
	}
	if store.users["u1"].TokenQuota != 1100 {
		t.Errorf("expected quota 1100, got %d", store.users["u1"].TokenQuota)
	}

	// Second call (duplicate webhook) must not double-credit
	if err := svc.MarkPaid(context.Background(), tx, "bank_transfer", "mt1"); err != nil {
		t.Fatalf("MarkPaid second call failed: %v", err)
	}
	if store.users["u1"].TokenQuota != 1100 {
		t.Errorf("expected still 1100 (no double credit), got %d", store.users["u1"].TokenQuota)
	}
}

type failingTxStore struct {
	*fakeStore
}

func (f *failingTxStore) ExecuteTx(ctx context.Context, fn func(txStore Store) error) error {
	// Simulate a failure in the transaction
	return errors.New("simulated transaction failure")
}

func TestBillingService_AtomicTransactionRollback(t *testing.T) {
	baseStore := newFakeStore()
	baseStore.users["u1"] = &entity.User{ID: "u1", TokenQuota: 1000}
	tx := &entity.Transaction{
		ID:     "tx-1",
		UserID: "u1",
		Tokens: 500,
		Status: "pending",
	}
	baseStore.transactions["tx-1"] = tx

	failStore := &failingTxStore{fakeStore: baseStore}
	svc := NewBillingService(failStore)

	err := svc.MarkPaid(context.Background(), tx, "qris", "midtrans-123")
	if err == nil {
		t.Fatal("expected transaction error, got nil")
	}
	// Verify user tokens remain unchanged
	if baseStore.users["u1"].TokenQuota != 1000 {
		t.Errorf("expected token quota unchanged at 1000, got %d", baseStore.users["u1"].TokenQuota)
	}
}

func TestSettingsService_UpdateUpstream(t *testing.T) {
	store := newFakeStore()
	cfg := &fakeConfig{}
	svc := NewSettingsService(store, cfg, nil)

	err := svc.UpdateUpstream(context.Background(), "http://10.0.0.88:20128/", "", "key123")
	if err != nil {
		t.Fatalf("UpdateUpstream failed: %v", err)
	}
	if cfg.upstreamURL != "http://10.0.0.88:20128" {
		t.Errorf("expected trimmed URL, got %q", cfg.upstreamURL)
	}
	if v, _ := store.GetSetting(context.Background(), "upstream_api_key"); v != "key123" {
		t.Errorf("expected key123 saved, got %q", v)
	}

	if err := svc.UpdateUpstream(context.Background(), "", "", ""); err == nil {
		t.Fatal("expected error for empty URL")
	}
}

type fakeConfig struct {
	upstreamURL string
}

func (f *fakeConfig) SetUpstreamURL(u string)         { f.upstreamURL = u }
func (f *fakeConfig) GetUpstreamURL() string          { return f.upstreamURL }
func (f *fakeConfig) SetUpstreamAPIKey(k string)      {}
func (f *fakeConfig) SetNineRouterDBPath(p string)    {}
func (f *fakeConfig) GetNineRouterDBPath() string     { return "" }
func (f *fakeConfig) GetUpstreamAPIKey() string       { return "" }
func (f *fakeConfig) MidtransServerKey() string       { return "" }
func (f *fakeConfig) SetMidtransServerKey(k string)   {}
func (f *fakeConfig) MidtransClientKey() string       { return "" }
func (f *fakeConfig) SetMidtransClientKey(k string)   {}
func (f *fakeConfig) MidtransMerchantID() string      { return "" }
func (f *fakeConfig) SetMidtransMerchantID(id string) {}
func (f *fakeConfig) MidtransIsProduction() bool      { return false }
func (f *fakeConfig) SetMidtransIsProduction(v bool)  {}

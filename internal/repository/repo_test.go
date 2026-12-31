package repository

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"9router-gateway/internal/database"
	"9router-gateway/internal/entity"
	"9router-gateway/internal/usecase"
)

func setupTestRepo(t *testing.T) (*SQLiteRepo, func()) {
	t.Helper()
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "repo_test.db")

	db, err := database.InitDB(dbPath)
	if err != nil {
		t.Fatalf("failed to init db for repo test: %v", err)
	}

	repo := NewSQLiteRepo(db)
	cleanup := func() {
		_ = db.Close()
	}
	return repo, cleanup
}

func TestActiveSessionsManagement(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	u := &entity.User{ID: "u-sess", Username: "sessuser", Name: "Session User", Role: "user", AllowedModels: `["*"]`, IsActive: true}
	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	otherUser := &entity.User{ID: "u-other", Username: "otheruser", Name: "Other", Role: "user", AllowedModels: `["*"]`, IsActive: true}
	if err := repo.CreateUser(ctx, otherUser); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	exp := time.Now().Add(24 * time.Hour)
	curTok := "sess-current-000000000000000001"
	otherTok := "sess-other-00000000000000000002"
	if err := repo.CreateSession(ctx, curTok, "u-sess", exp, "10.0.0.1", "Mozilla/5.0 TestDevice"); err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if err := repo.CreateSession(ctx, otherTok, "u-sess", exp, "10.0.0.2", "curl/8.0"); err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if err := repo.CreateSession(ctx, "sess-foreign-000000000000000003", "u-other", exp, "10.0.0.3", "Elsewhere"); err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	// List sessions: metadata present, token hashed into ID, current flagged.
	sessions, err := repo.ListUserSessions(ctx, "u-sess", curTok)
	if err != nil {
		t.Fatalf("ListUserSessions failed: %v", err)
	}
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(sessions))
	}
	var cur, other entity.Session
	for _, s := range sessions {
		if s.IsCurrent {
			cur = s
		} else {
			other = s
		}
	}
	if cur.IP != "10.0.0.1" || cur.UserAgent != "Mozilla/5.0 TestDevice" {
		t.Errorf("expected metadata on current session, got ip=%q ua=%q", cur.IP, cur.UserAgent)
	}
	if other.IP != "10.0.0.2" || other.IsCurrent {
		t.Errorf("expected non-current session metadata, got %+v", other)
	}
	if cur.ID == curTok || len(cur.ID) != 16 {
		t.Errorf("expected opaque 16-char session ID, got %q", cur.ID)
	}

	// TouchSession updates last_seen_at.
	if err := repo.TouchSession(ctx, otherTok); err != nil {
		t.Fatalf("TouchSession failed: %v", err)
	}
	sessions, _ = repo.ListUserSessions(ctx, "u-sess", curTok)
	for _, s := range sessions {
		if s.ID == other.ID && s.LastSeenAt == nil {
			t.Errorf("expected last_seen_at set after TouchSession")
		}
	}

	// Revoking by session ID removes only the matching session.
	removed, err := repo.DeleteUserSession(ctx, "u-sess", other.ID)
	if err != nil || !removed {
		t.Fatalf("DeleteUserSession expected removed=true err=nil, got %v %v", removed, err)
	}
	if _, err := repo.GetSessionUser(ctx, otherTok); err == nil {
		t.Errorf("expected revoked session to be gone")
	}
	if _, err := repo.GetSessionUser(ctx, curTok); err != nil {
		t.Errorf("current session must survive revoke, got: %v", err)
	}

	// Cross-user revoke must fail (session ID belongs to another user).
	foreign, _ := repo.ListUserSessions(ctx, "u-other", "")
	if len(foreign) != 1 {
		t.Fatalf("expected 1 foreign session, got %d", len(foreign))
	}
	removed, err = repo.DeleteUserSession(ctx, "u-sess", foreign[0].ID)
	if err != nil || removed {
		t.Errorf("expected cross-user revoke to be a no-op, got %v %v", removed, err)
	}
	if _, err := repo.GetSessionUser(ctx, "sess-foreign-000000000000000003"); err != nil {
		t.Errorf("foreign session must survive, got: %v", err)
	}

	// DeleteOtherUserSessions leaves only the current token.
	if err := repo.CreateSession(ctx, "sess-third-0000000000000000003", "u-sess", exp, "10.0.0.4", "Third"); err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	n, err := repo.DeleteOtherUserSessions(ctx, "u-sess", curTok)
	if err != nil {
		t.Fatalf("DeleteOtherUserSessions failed: %v", err)
	}
	if n != 1 {
		t.Errorf("expected 1 other session revoked, got %d", n)
	}
	remaining, _ := repo.ListUserSessions(ctx, "u-sess", curTok)
	if len(remaining) != 1 || !remaining[0].IsCurrent {
		t.Errorf("expected only the current session to remain, got %+v", remaining)
	}
	if _, err := repo.GetSessionUser(ctx, "sess-foreign-000000000000000003"); err != nil {
		t.Errorf("other user's session must survive DeleteOtherUserSessions, got: %v", err)
	}
}

func TestUserOperations(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// 1. Create User
	u := &entity.User{
		ID:            "user-1",
		Username:      "alice",
		Name:          "Alice Wonderland",
		PasswordHash:  "hashed_pw_123",
		Role:          "user",
		TokenQuota:    50000,
		TokensUsed:    0,
		AllowedModels: `["*"]`,
		IsActive:      true,
	}

	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// 2. Get by ID
	fetched, err := repo.GetUserByID(ctx, "user-1")
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	if fetched.Username != "alice" || fetched.Name != "Alice Wonderland" {
		t.Errorf("unexpected user data: %+v", fetched)
	}

	// 3. Get by Username
	byUsername, err := repo.GetUserByUsername(ctx, "alice")
	if err != nil {
		t.Fatalf("GetUserByUsername failed: %v", err)
	}
	if byUsername.ID != "user-1" {
		t.Errorf("expected user ID 'user-1', got '%s'", byUsername.ID)
	}

	// 4. Update Password
	newHash := "new_hashed_password"
	if err := repo.UpdateUserPassword(ctx, "user-1", newHash); err != nil {
		t.Fatalf("UpdateUserPassword failed: %v", err)
	}
	updatedUser, _ := repo.GetUserByID(ctx, "user-1")
	if updatedUser.PasswordHash != newHash {
		t.Errorf("expected updated password hash '%s', got '%s'", newHash, updatedUser.PasswordHash)
	}

	// 5. Deduct & Credit Tokens
	if err := repo.DeductTokens(ctx, "user-1", 1500); err != nil {
		t.Fatalf("DeductTokens failed: %v", err)
	}
	afterDeduct, _ := repo.GetUserByID(ctx, "user-1")
	if afterDeduct.TokensUsed != 1500 {
		t.Errorf("expected 1500 tokens used, got %d", afterDeduct.TokensUsed)
	}

	if err := repo.CreditUserTokens(ctx, "user-1", 10000); err != nil {
		t.Fatalf("CreditUserTokens failed: %v", err)
	}
	afterCredit, _ := repo.GetUserByID(ctx, "user-1")
	if afterCredit.TokenQuota != 60000 {
		t.Errorf("expected token quota 60000, got %d", afterCredit.TokenQuota)
	}

	// 6. Reset Usage
	if err := repo.ResetUserUsage(ctx, "user-1"); err != nil {
		t.Fatalf("ResetUserUsage failed: %v", err)
	}
	afterReset, _ := repo.GetUserByID(ctx, "user-1")
	if afterReset.TokensUsed != 0 {
		t.Errorf("expected 0 tokens used after reset, got %d", afterReset.TokensUsed)
	}

	// 7. Toggle User Status
	if err := repo.ToggleUserStatus(ctx, "user-1", false); err != nil {
		t.Fatalf("ToggleUserStatus failed: %v", err)
	}
	deactivated, _ := repo.GetUserByID(ctx, "user-1")
	if deactivated.IsActive {
		t.Errorf("expected user to be inactive")
	}

	// 8. Delete User
	if err := repo.DeleteUser(ctx, "user-1"); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}
	_, err = repo.GetUserByID(ctx, "user-1")
	if err == nil {
		t.Errorf("expected error getting deleted user, got nil")
	}
}

func TestAPIKeyOperations(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// Setup user first
	u := &entity.User{
		ID:            "user-keys",
		Username:      "bob",
		Name:          "Bob",
		Role:          "user",
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// 1. Create Key
	key := &entity.APIKey{
		ID:            "key-1",
		UserID:        "user-keys",
		Key:           "sk-gw-test-key-12345",
		Name:          "Primary Test Key",
		AllowedModels: `["ag/gemini-3.8-flash"]`,
		RateLimitRPM:  60,
		IsActive:      true,
	}
	if err := repo.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("CreateAPIKey failed: %v", err)
	}

	// 2. Get Key
	fetchedKey, err := repo.GetAPIKeyByKey(ctx, "sk-gw-test-key-12345")
	if err != nil {
		t.Fatalf("GetAPIKeyByKey failed: %v", err)
	}
	if fetchedKey.Name != "Primary Test Key" || fetchedKey.RateLimitRPM != 60 {
		t.Errorf("unexpected key data: %+v", fetchedKey)
	}

	// 3. Get Keys By User
	userKeys, err := repo.GetAPIKeysByUserID(ctx, "user-keys")
	if err != nil {
		t.Fatalf("GetAPIKeysByUserID failed: %v", err)
	}
	if len(userKeys) != 1 {
		t.Fatalf("expected 1 key, got %d", len(userKeys))
	}

	// 4. Update Last Used
	if err := repo.UpdateKeyLastUsed(ctx, "key-1", "192.168.1.50"); err != nil {
		t.Fatalf("UpdateKeyLastUsed failed: %v", err)
	}
	keyWithIP, err := repo.GetAPIKeyByKey(ctx, key.Key)
	if err != nil {
		t.Fatalf("GetAPIKeyByKey failed: %v", err)
	}
	if keyWithIP.LastUsedIP != "192.168.1.50" {
		t.Errorf("expected LastUsedIP 192.168.1.50, got %s", keyWithIP.LastUsedIP)
	}
	if err := repo.UpdateKeyRecordGeo(ctx, "key-1", entity.APIKeyRecordGeo{Country: "ID", City: "Jakarta", Region: "JK"}); err != nil {
		t.Fatalf("UpdateKeyRecordGeo failed: %v", err)
	}
	keyGeo, err := repo.GetAPIKeyByKey(ctx, key.Key)
	if err != nil {
		t.Fatalf("GetAPIKeyByKey after geo failed: %v", err)
	}
	if keyGeo.LastUsedCountry != "ID" || keyGeo.LastUsedCity != "Jakarta" || keyGeo.LastUsedRegion != "JK" {
		t.Errorf("expected geo ID/Jakarta/JK, got %+v", keyGeo)
	}

	// 5. Toggle Status
	if err := repo.ToggleAPIKeyStatus(ctx, "key-1", false); err != nil {
		t.Fatalf("ToggleAPIKeyStatus failed: %v", err)
	}
	toggledKey, errTog := repo.GetAPIKeyByKey(ctx, "sk-gw-test-key-12345")
	if errTog != nil {
		t.Fatalf("GetAPIKeyByKey after toggle failed: %v", errTog)
	}
	if toggledKey.IsActive {
		t.Errorf("expected key to be inactive")
	}

	// 5b. Token budget accumulation
	if err := repo.UpdateKeyTokenUsage(ctx, "key-1", 250); err != nil {
		t.Fatalf("UpdateKeyTokenUsage failed: %v", err)
	}
	if err := repo.UpdateKeyTokenUsage(ctx, "key-1", 750); err != nil {
		t.Fatalf("UpdateKeyTokenUsage failed: %v", err)
	}
	used, err := repo.GetAPIKeyTokenUsage(ctx, "key-1")
	if err != nil {
		t.Fatalf("GetAPIKeyTokenUsage failed: %v", err)
	}
	if used != 1000 {
		t.Errorf("expected token usage 1000, got %d", used)
	}
	// Budget check inside the loaded key
	loaded, err := repo.GetAPIKeyByKey(ctx, key.Key)
	if err != nil {
		t.Fatalf("GetAPIKeyByKey failed: %v", err)
	}
	if loaded.TokenUsage != 1000 {
		t.Errorf("expected loaded TokenUsage 1000, got %d", loaded.TokenUsage)
	}

	// 5c. Reset Key Token Usage
	if err := repo.ResetKeyUsage(ctx, "key-1"); err != nil {
		t.Fatalf("ResetKeyUsage failed: %v", err)
	}
	resetLoaded, err := repo.GetAPIKeyByKey(ctx, key.Key)
	if err != nil {
		t.Fatalf("GetAPIKeyByKey after reset failed: %v", err)
	}
	if resetLoaded.TokenUsage != 0 {
		t.Errorf("expected reset TokenUsage 0, got %d", resetLoaded.TokenUsage)
	}

	// 5d. GetAPIKeyByID and UpdateAPIKey
	byID, err := repo.GetAPIKeyByID(ctx, "key-1")
	if err != nil {
		t.Fatalf("GetAPIKeyByID failed: %v", err)
	}
	if byID == nil || byID.ID != "key-1" {
		t.Fatalf("expected key-1 by ID, got %+v", byID)
	}

	byID.Name = "Renamed Key"
	byID.AllowedModels = `["main"]`
	byID.AllowedIPs = "10.0.0.1"
	byID.RateLimitRPM = 120
	byID.MaxTokensLimit = 2000000
	byID.DailyTokenQuota = 100000
	newExp := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	byID.ExpiresAt = &newExp

	if err := repo.UpdateAPIKey(ctx, byID); err != nil {
		t.Fatalf("UpdateAPIKey failed: %v", err)
	}

	updatedByID, err := repo.GetAPIKeyByID(ctx, "key-1")
	if err != nil {
		t.Fatalf("GetAPIKeyByID after update failed: %v", err)
	}
	if updatedByID.Name != "Renamed Key" || updatedByID.RateLimitRPM != 120 || updatedByID.MaxTokensLimit != 2000000 || updatedByID.AllowedIPs != "10.0.0.1" {
		t.Errorf("unexpected updated key data: %+v", updatedByID)
	}

	// 5e. Rotate API Key Secret
	rotatedSecret := "sk-gw-rotated-secret-99998888"
	if err := repo.RotateAPIKey(ctx, "key-1", rotatedSecret); err != nil {
		t.Fatalf("RotateAPIKey failed: %v", err)
	}
	keyAfterRotate, err := repo.GetAPIKeyByID(ctx, "key-1")
	if err != nil {
		t.Fatalf("GetAPIKeyByID after rotate failed: %v", err)
	}
	if keyAfterRotate.Key != rotatedSecret {
		t.Errorf("expected rotated secret %s, got %s", rotatedSecret, keyAfterRotate.Key)
	}

	// 6. Delete Key
	if err := repo.DeleteAPIKey(ctx, "key-1"); err != nil {
		t.Fatalf("DeleteAPIKey failed: %v", err)
	}
	_, err = repo.GetAPIKeyByKey(ctx, "sk-gw-test-key-12345")
	if err == nil {
		t.Errorf("expected error getting deleted key, got nil")
	}
}

func TestSessionAndSettings(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// Create user
	u := &entity.User{
		ID:            "user-session",
		Username:      "charlie",
		Name:          "Charlie",
		Role:          "admin",
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	_ = repo.CreateUser(ctx, u)

	// 1. Session creation & retrieval
	sessionToken := "sess-abcdef1234567890abcdef1234567890"
	expires := time.Now().Add(24 * time.Hour)
	if err := repo.CreateSession(ctx, sessionToken, "user-session", expires); err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	sessionUser, err := repo.GetSessionUser(ctx, sessionToken)
	if err != nil {
		t.Fatalf("GetSessionUser failed: %v", err)
	}
	if sessionUser.ID != "user-session" {
		t.Errorf("expected user ID 'user-session', got '%s'", sessionUser.ID)
	}

	// Delete session
	if err := repo.DeleteSession(ctx, sessionToken); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	_, err = repo.GetSessionUser(ctx, sessionToken)
	if err == nil {
		t.Errorf("expected error getting deleted session, got nil")
	}

	// 1b. DeleteUserSessions force-logs-out every token owned by one user
	other := &entity.User{
		ID:            "user-session-2",
		Username:      "delta",
		Name:          "Delta",
		Role:          "user",
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	_ = repo.CreateUser(ctx, other)
	exp2 := time.Now().Add(24 * time.Hour)
	for _, tok := range []string{"sess-a-0000000000000000000000000001", "sess-b-0000000000000000000000000002"} {
		if err := repo.CreateSession(ctx, tok, "user-session", exp2); err != nil {
			t.Fatalf("CreateSession failed: %v", err)
		}
	}
	if err := repo.CreateSession(ctx, "sess-other-000000000000000000000001", "user-session-2", exp2); err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if err := repo.DeleteUserSessions(ctx, "user-session"); err != nil {
		t.Fatalf("DeleteUserSessions failed: %v", err)
	}
	for _, tok := range []string{"sess-a-0000000000000000000000000001", "sess-b-0000000000000000000000000002"} {
		if _, err := repo.GetSessionUser(ctx, tok); err == nil {
			t.Errorf("expected session %s to be revoked", tok)
		}
	}
	if _, err := repo.GetSessionUser(ctx, "sess-other-000000000000000000000001"); err != nil {
		t.Errorf("unrelated user's session must survive, got: %v", err)
	}

	// 2. Settings Save & Get
	if err := repo.SaveSetting(ctx, "test_setting", "setting_value_123"); err != nil {
		t.Fatalf("SaveSetting failed: %v", err)
	}
	val, err := repo.GetSetting(ctx, "test_setting")
	if err != nil {
		t.Fatalf("GetSetting failed: %v", err)
	}
	if val != "setting_value_123" {
		t.Errorf("expected 'setting_value_123', got '%s'", val)
	}
}

func TestRequestLogs(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// Log entry
	logEntry := &entity.RequestLog{
		UserID:           "user-logs",
		APIKeyID:         "key-logs",
		Path:             "/v1/chat/completions",
		Method:           "POST",
		Model:            "ag/gemini-3.8-flash",
		IsStream:         true,
		PromptTokens:     10,
		CompletionTokens: 25,
		TotalTokens:      35,
		StatusCode:       200,
		DurationMs:       150,
		ClientIP:         "127.0.0.1",
		UserAgent:        "curl/8.0",
	}

	if err := repo.CreateRequestLog(ctx, logEntry); err != nil {
		t.Fatalf("CreateRequestLog failed: %v", err)
	}

	logs, total, err := repo.GetRequestLogs(ctx, 10, 0, "", "", 0)
	if err != nil {
		t.Fatalf("GetRequestLogs failed: %v", err)
	}
	if total < 1 || len(logs) < 1 {
		t.Fatalf("expected at least 1 log, got total=%d, len=%d", total, len(logs))
	}
	if logs[0].Model != "ag/gemini-3.8-flash" {
		t.Errorf("expected model 'ag/gemini-3.8-flash', got '%s'", logs[0].Model)
	}
	if logs[0].UserAgent != "curl/8.0" {
		t.Errorf("expected UserAgent 'curl/8.0', got '%s'", logs[0].UserAgent)
	}
	byID, err := repo.GetRequestLogByID(ctx, logs[0].ID)
	if err != nil {
		t.Fatalf("GetRequestLogByID failed: %v", err)
	}
	if byID.UserAgent != "curl/8.0" {
		t.Errorf("expected UserAgent 'curl/8.0' via GetRequestLogByID, got '%s'", byID.UserAgent)
	}
}

func TestRequestLogPayloadRoundtrip(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	longBody := `{"model":"m","messages":[{"role":"user","content":"` + strings.Repeat("x", entity.MaxStoredRequestBody+1000) + `"}]}`
	longResp := strings.Repeat("y", 5000)
	logEntry := &entity.RequestLog{
		UserID:       "user-replay",
		APIKeyID:     "key-replay",
		Path:         "/v1/chat/completions",
		Method:       "POST",
		Model:        "ag/gemini-3.8-flash",
		StatusCode:   200,
		ClientIP:     "127.0.0.1",
		RequestBody:  longBody,
		ResponseText: longResp,
	}

	if err := repo.CreateRequestLog(ctx, logEntry); err != nil {
		t.Fatalf("CreateRequestLog failed: %v", err)
	}

	logs, total, err := repo.GetRequestLogs(ctx, 10, 0, "", "", 0)
	if err != nil || total < 1 {
		t.Fatalf("GetRequestLogs failed: %v total=%d", err, total)
	}

	got, err := repo.GetRequestLogByID(ctx, logs[0].ID)
	if err != nil {
		t.Fatalf("GetRequestLogByID failed: %v", err)
	}
	if len(got.RequestBody) != entity.MaxStoredRequestBody {
		t.Errorf("expected request_body capped at MaxStoredRequestBody, got %d", len(got.RequestBody))
	}
	if len(got.ResponseText) != 4096 {
		t.Errorf("expected response_text capped at 4096, got %d", len(got.ResponseText))
	}
	if !strings.HasPrefix(longBody, got.RequestBody[:100]) {
		t.Errorf("request_body prefix mismatch")
	}

	if _, err := repo.GetRequestLogByID(ctx, 999999999); err == nil {
		t.Errorf("expected error for missing log id")
	}
}

func TestRequestLogRequestIDPersistedAndFiltered(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	logs := []*entity.RequestLog{
		{UserID: "user-rid", APIKeyID: "key-rid", Path: "/v1/chat/completions", Method: "POST", Model: "ag/gemini-3.8-flash", StatusCode: 200, RequestID: "req-aaa111"},
		{UserID: "user-rid", APIKeyID: "key-rid", Path: "/v1/chat/completions", Method: "POST", Model: "ag/gemini-3.8-flash", StatusCode: 502, RequestID: "req-bbb222"},
	}
	for _, l := range logs {
		if err := repo.CreateRequestLog(ctx, l); err != nil {
			t.Fatalf("CreateRequestLog failed: %v", err)
		}
	}

	// Filter by exact request_id returns only the matching row.
	found, _, err := repo.GetRequestLogsCursor(ctx, 100, "", "next", "", "", 0, nil, nil, "req-bbb222")
	if err != nil {
		t.Fatalf("GetRequestLogsCursor(request_id) failed: %v", err)
	}
	if len(found) != 1 || found[0].RequestID != "req-bbb222" {
		t.Fatalf("expected exactly the req-bbb222 log, got %+v", found)
	}

	// Full row (payload query) carries the request_id too.
	row, err := repo.GetRequestLogByID(ctx, found[0].ID)
	if err != nil {
		t.Fatalf("GetRequestLogByID failed: %v", err)
	}
	if row.RequestID != "req-bbb222" {
		t.Errorf("expected RequestID req-bbb222, got %q", row.RequestID)
	}

	// Empty filter returns both.
	all, _, err := repo.GetRequestLogsCursor(ctx, 100, "", "next", "", "", 0, nil, nil, "")
	if err != nil {
		t.Fatalf("GetRequestLogsCursor(no filter) failed: %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("expected 2 logs without request_id filter, got %d", len(all))
	}
}

func TestRequestLogsDateRangeFilter(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// Three logs with distinct WIB-day creation times (stored as UTC).
	newLog := func(dayOffset int) *entity.RequestLog {
		return &entity.RequestLog{
			UserID:      "user-dates",
			APIKeyID:    "key-dates",
			Path:        "/v1/chat/completions",
			Method:      "POST",
			Model:       "ag/gemini-3.8-flash",
			TotalTokens: 10,
			StatusCode:  200,
			ClientIP:    "127.0.0.1",
			CreatedAt:   time.Now().UTC().Add(time.Duration(dayOffset) * 24 * time.Hour),
		}
	}
	for i := 0; i < 3; i++ {
		if err := repo.CreateRequestLog(ctx, newLog(i)); err != nil {
			t.Fatalf("CreateRequestLog failed: %v", err)
		}
	}

	// Filter to only the middle day (WIB start-of-day bounds).
	loc, _ := time.LoadLocation("Asia/Jakarta")
	nowWIB := time.Now().In(loc)
	start := time.Date(nowWIB.Year(), nowWIB.Month(), nowWIB.Day(), 0, 0, 0, 0, loc)
	end := start.Add(24*time.Hour - time.Second)

	logs, _, err := repo.GetRequestLogsCursor(ctx, 100, "", "next", "", "", 0, &start, &end, "")
	if err != nil {
		t.Fatalf("GetRequestLogsCursor failed: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("expected exactly 1 log in the middle WIB day, got %d", len(logs))
	}

	// No bounds returns all rows.
	logsAll, _, err := repo.GetRequestLogsCursor(ctx, 100, "", "next", "", "", 0, nil, nil, "")
	if err != nil {
		t.Fatalf("GetRequestLogsCursor (no bounds) failed: %v", err)
	}
	if len(logsAll) != 3 {
		t.Fatalf("expected 3 logs without bounds, got %d", len(logsAll))
	}
}

func TestCleanExpiredSessionsAndLoginAttempts(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// 1. Session cleanup
	u := &entity.User{
		ID:            "user-clean",
		Username:      "dan",
		Name:          "Dan",
		Role:          "user",
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	_ = repo.CreateUser(ctx, u)

	expiredToken := "sess-expired-12345"
	_ = repo.CreateSession(ctx, expiredToken, "user-clean", time.Now().Add(-2*time.Hour))

	if err := repo.CleanExpiredSessions(ctx); err != nil {
		t.Fatalf("CleanExpiredSessions failed: %v", err)
	}
	if _, err := repo.GetSessionUser(ctx, expiredToken); err == nil {
		t.Errorf("expected expired session to be deleted")
	}

	// 2. Login attempts
	testIP := "198.51.100.42"
	_ = repo.RecordLoginAttempt(ctx, testIP)
	count, err := repo.GetRecentLoginAttempts(ctx, testIP, 15)
	if err != nil || count != 1 {
		t.Fatalf("expected 1 login attempt, got %d (err: %v)", count, err)
	}

	if err := repo.ClearLoginAttempts(ctx, testIP); err != nil {
		t.Fatalf("ClearLoginAttempts failed: %v", err)
	}
	countAfter, _ := repo.GetRecentLoginAttempts(ctx, testIP, 15)
	if countAfter != 0 {
		t.Errorf("expected 0 login attempts after clear, got %d", countAfter)
	}

	if err := repo.CleanOldLoginAttempts(ctx); err != nil {
		t.Fatalf("CleanOldLoginAttempts failed: %v", err)
	}
}

func TestSQLiteRepo_UnitOfWork(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// Seed a user
	u := &entity.User{
		ID:         "uow-user-1",
		Username:   "uowuser",
		Name:       "UoW User",
		TokenQuota: 1000,
		IsActive:   true,
	}
	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// 1. Successful transaction: Credit tokens and update transaction
	tx := &entity.Transaction{
		ID:        "uow-tx-1",
		UserID:    "uow-user-1",
		PackageID: "pkg-1",
		Tokens:    500,
		AmountIDR: 50000,
		Status:    "pending",
	}
	if err := repo.CreateTransaction(ctx, tx); err != nil {
		t.Fatalf("CreateTransaction failed: %v", err)
	}

	err := repo.Do(ctx, func(txRepo Repository) error {
		if err := txRepo.CreditUserTokens(ctx, "uow-user-1", 500); err != nil {
			return err
		}
		return txRepo.UpdateTransactionStatus(ctx, "uow-tx-1", "settlement", "qris", "midtrans-uow-1")
	})
	if err != nil {
		t.Fatalf("Do commit failed: %v", err)
	}

	// Verify committed state
	uAfter, _ := repo.GetUserByID(ctx, "uow-user-1")
	if uAfter.TokenQuota != 1500 {
		t.Errorf("expected 1500 tokens after commit, got %d", uAfter.TokenQuota)
	}
	txAfter, _ := repo.GetTransactionByID(ctx, "uow-tx-1")
	if txAfter.Status != "settlement" {
		t.Errorf("expected settlement status, got %s", txAfter.Status)
	}

	// 2. Failing transaction: Rollback must revert all changes within the tx
	errRollback := repo.Do(ctx, func(txRepo Repository) error {
		if err := txRepo.CreditUserTokens(ctx, "uow-user-1", 10000); err != nil {
			return err
		}
		// Return error to trigger rollback
		return fmt.Errorf("intentional failure to trigger rollback")
	})
	if errRollback == nil {
		t.Fatal("expected error from rolling back transaction, got nil")
	}

	// Verify rollback state (token quota must remain 1500)
	uAfterRollback, _ := repo.GetUserByID(ctx, "uow-user-1")
	if uAfterRollback.TokenQuota != 1500 {
		t.Errorf("expected token quota to remain 1500 after rollback, got %d", uAfterRollback.TokenQuota)
	}
}

func TestGetDashboardStatsTopModels(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// Insert dummy user
	u := &entity.User{
		ID:            "user-stat-1",
		Username:      "bob",
		Name:          "Bob",
		PasswordHash:  "hash",
		Role:          "user",
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Insert logs for different models
	models := []struct {
		model  string
		tokens int64
		count  int
	}{
		{"ag/gemini-3.8-flash-high", 50000, 5},
		{"ag/claude-sonnet-4-6", 30000, 3},
		{"kr/glm-5", 10000, 1},
	}

	for _, m := range models {
		for i := 0; i < m.count; i++ {
			log := &entity.RequestLog{
				UserID:           "user-stat-1",
				APIKeyID:         "key-1",
				Model:            m.model,
				Method:           "POST",
				Path:             "/v1/chat/completions",
				StatusCode:       200,
				PromptTokens:     int(m.tokens / int64(m.count) / 2),
				CompletionTokens: int(m.tokens / int64(m.count) / 2),
				TotalTokens:      int(m.tokens / int64(m.count)),
				DurationMs:       150,
			}
			if err := repo.CreateRequestLog(ctx, log); err != nil {
				t.Fatalf("CreateRequestLog failed: %v", err)
			}
		}
	}

	// Global Dashboard Stats
	stats, err := repo.GetDashboardStats(ctx, "1d")
	if err != nil {
		t.Fatalf("GetDashboardStats failed: %v", err)
	}

	if len(stats.TopModels) != 3 {
		t.Fatalf("expected 3 top models, got %d", len(stats.TopModels))
	}
	if stats.TopModels[0].Model != "ag/gemini-3.8-flash-high" {
		t.Errorf("expected ag/gemini-3.8-flash-high first, got %s", stats.TopModels[0].Model)
	}
	if stats.TopModels[0].Requests != 5 {
		t.Errorf("expected 5 requests for top model, got %d", stats.TopModels[0].Requests)
	}

	// User Dashboard Stats
	userStats, err := repo.GetUserDashboardStats(ctx, "user-stat-1", "1d")
	if err != nil {
		t.Fatalf("GetUserDashboardStats failed: %v", err)
	}
	if len(userStats.TopModels) != 3 {
		t.Fatalf("expected 3 top models for user, got %d", len(userStats.TopModels))
	}
}

// TestDashboardLatencyPercentiles verifies nearest-rank p50/p95/p99 math, that
// failed requests are excluded from the SLO sample, and that the per-model
// breakdown and user scoping behave.
func TestDashboardLatencyPercentiles(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()
	ctx := context.Background()

	for _, id := range []string{"lat-user", "lat-other"} {
		if err := repo.CreateUser(ctx, &entity.User{
			ID: id, Username: id, Name: id, PasswordHash: "h",
			Role: "user", AllowedModels: `["*"]`, IsActive: true,
		}); err != nil {
			t.Fatalf("CreateUser %s failed: %v", id, err)
		}
	}

	// 10 successful requests, durations 100..1000ms (input already sorted).
	// Nearest-rank on n=10: p50 -> rank 5 -> 500, p95 -> rank 10 -> 1000, p99 -> rank 10 -> 1000.
	for i := 1; i <= 10; i++ {
		if err := repo.CreateRequestLog(ctx, &entity.RequestLog{
			UserID: "lat-user", APIKeyID: "key-lat", Model: "ag/fast-model",
			Method: "POST", Path: "/v1/chat/completions", StatusCode: 200,
			TotalTokens: 100, DurationMs: int64(i * 100),
		}); err != nil {
			t.Fatalf("CreateRequestLog (success %d) failed: %v", i, err)
		}
	}

	// Failures with huge durations must NOT inflate the percentiles.
	for i := 0; i < 3; i++ {
		if err := repo.CreateRequestLog(ctx, &entity.RequestLog{
			UserID: "lat-user", APIKeyID: "key-lat", Model: "ag/fast-model",
			Method: "POST", Path: "/v1/chat/completions", StatusCode: 500,
			TotalTokens: 0, DurationMs: 900000,
		}); err != nil {
			t.Fatalf("CreateRequestLog (failure %d) failed: %v", i, err)
		}
	}

	// A different user's fast traffic must not leak into the scoped view.
	if err := repo.CreateRequestLog(ctx, &entity.RequestLog{
		UserID: "lat-other", APIKeyID: "key-other", Model: "ag/fast-model",
		Method: "POST", Path: "/v1/chat/completions", StatusCode: 200,
		TotalTokens: 1, DurationMs: 1,
	}); err != nil {
		t.Fatalf("CreateRequestLog (other user) failed: %v", err)
	}

	// A model with only one sample: every percentile collapses to that value.
	if err := repo.CreateRequestLog(ctx, &entity.RequestLog{
		UserID: "lat-user", APIKeyID: "key-lat", Model: "ag/single-model",
		Method: "POST", Path: "/v1/chat/completions", StatusCode: 200,
		TotalTokens: 10, DurationMs: 7200,
	}); err != nil {
		t.Fatalf("CreateRequestLog (single model) failed: %v", err)
	}

	global, err := repo.GetDashboardStats(ctx, "all")
	if err != nil {
		t.Fatalf("GetDashboardStats failed: %v", err)
	}
	if global.LatencySample != 12 {
		t.Errorf("expected latency sample 12 (10+1+1, failures excluded), got %d", global.LatencySample)
	}
	if global.LatencyP50Ms != 500 {
		t.Errorf("expected global p50 500ms, got %d", global.LatencyP50Ms)
	}
	if global.LatencyP95Ms != 7200 {
		t.Errorf("expected global p95 7200ms (rank 12 of 12), got %d", global.LatencyP95Ms)
	}
	if global.LatencyP99Ms != 7200 {
		t.Errorf("expected global p99 7200ms, got %d", global.LatencyP99Ms)
	}

	// Per-model rows: ag/fast-model has 11 clean samples across users
	// (1, 100, 200, ..., 1000). p50 rank = (50*11+99)/100 = 6 -> 500ms.
	var fast *entity.ModelLatencyStat
	for i := range global.LatencyByModel {
		if global.LatencyByModel[i].Model == "ag/fast-model" {
			fast = &global.LatencyByModel[i]
		}
	}
	if fast == nil {
		t.Fatalf("expected ag/fast-model in latency breakdown, got %+v", global.LatencyByModel)
	}
	if fast.Requests != 11 {
		t.Errorf("expected 11 fast-model samples, got %d", fast.Requests)
	}
	if fast.P50Ms != 500 {
		t.Errorf("expected fast-model p50 500ms, got %d", fast.P50Ms)
	}
	if fast.MaxMs != 1000 {
		t.Errorf("expected fast-model max 1000ms (failures excluded), got %d", fast.MaxMs)
	}
	if fast.SLOGrade() != "fast" {
		t.Errorf("expected SLO grade 'fast' for p95 1000ms, got %q", fast.SLOGrade())
	}

	// User-scoped view sees only their own rows.
	scoped, err := repo.GetUserDashboardStats(ctx, "lat-user", "all")
	if err != nil {
		t.Fatalf("GetUserDashboardStats failed: %v", err)
	}
	if scoped.LatencySample != 11 {
		t.Errorf("expected scoped sample 11 (10 fast + 1 single), got %d", scoped.LatencySample)
	}
	if len(scoped.LatencyByModel) != 2 {
		t.Errorf("expected 2 models in scoped breakdown, got %d", len(scoped.LatencyByModel))
	}

	other, err := repo.GetUserDashboardStats(ctx, "lat-other", "all")
	if err != nil {
		t.Fatalf("GetUserDashboardStats (other) failed: %v", err)
	}
	if other.LatencySample != 1 {
		t.Errorf("expected other user sample 1, got %d", other.LatencySample)
	}
	if other.LatencyP50Ms != 1 || other.LatencyP95Ms != 1 || other.LatencyP99Ms != 1 {
		t.Errorf("expected all other-user percentiles 1ms, got p50=%d p95=%d p99=%d",
			other.LatencyP50Ms, other.LatencyP95Ms, other.LatencyP99Ms)
	}
}

// TestModelLatencySLOGrade pins the grade banding boundaries.
func TestModelLatencySLOGrade(t *testing.T) {
	cases := []struct {
		p95  int64
		want string
	}{
		{0, "unknown"},
		{4999, "fast"},
		{5000, "ok"},
		{14999, "ok"},
		{15000, "slow"},
		{29999, "slow"},
		{30000, "bad"},
	}
	for _, c := range cases {
		if got := (entity.ModelLatencyStat{P95Ms: c.p95}).SLOGrade(); got != c.want {
			t.Errorf("SLOGrade(p95=%d) = %q, want %q", c.p95, got, c.want)
		}
	}
}

func TestSQLiteRepo_LoginAudit(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// Seed user
	u := &entity.User{
		ID:       "audit-user-1",
		Username: "audituser",
		Name:     "Audit User",
		IsActive: true,
	}
	if err := repo.CreateUser(ctx, u); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	uid := "audit-user-1"
	audit1 := &entity.LoginAudit{
		UserID:    &uid,
		Username:  "audituser",
		IP:        "192.168.1.50",
		UserAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64)",
		Status:    "success",
		Reason:    "authentication successful",
	}
	if err := repo.RecordLoginAudit(ctx, audit1); err != nil {
		t.Fatalf("RecordLoginAudit 1 failed: %v", err)
	}
	if audit1.ID == 0 {
		t.Errorf("expected audit ID to be populated")
	}

	audit2 := &entity.LoginAudit{
		Username:  "unknown_user",
		IP:        "192.168.1.99",
		UserAgent: "curl/7.88.1",
		Status:    "failed",
		Reason:    "user not found",
	}
	if err := repo.RecordLoginAudit(ctx, audit2); err != nil {
		t.Fatalf("RecordLoginAudit 2 failed: %v", err)
	}

	// Fetch all audits
	audits, total, err := repo.GetLoginAudits(ctx, 10, 0)
	if err != nil {
		t.Fatalf("GetLoginAudits failed: %v", err)
	}
	if total != 2 || len(audits) != 2 {
		t.Fatalf("expected 2 audits (total=%d, len=%d)", total, len(audits))
	}

	// Fetch user-specific audits
	userAudits, err := repo.GetUserLoginAudits(ctx, "audit-user-1", 10)
	if err != nil {
		t.Fatalf("GetUserLoginAudits failed: %v", err)
	}
	if len(userAudits) != 1 {
		t.Fatalf("expected 1 audit for user, got %d", len(userAudits))
	}
	if userAudits[0].Username != "audituser" || userAudits[0].Status != "success" {
		t.Errorf("unexpected audit fields: %+v", userAudits[0])
	}

	// Fetch filtered audits
	filteredStatus, fTotal, err := repo.GetFilteredLoginAudits(ctx, usecase.LoginAuditQuery{Status: "failed", Limit: 10})
	if err != nil {
		t.Fatalf("GetFilteredLoginAudits failed: %v", err)
	}
	if fTotal != 1 || len(filteredStatus) != 1 || filteredStatus[0].Status != "failed" {
		t.Errorf("unexpected filteredStatus result: total=%d, len=%d", fTotal, len(filteredStatus))
	}

	filteredUser, uTotal, err := repo.GetFilteredLoginAudits(ctx, usecase.LoginAuditQuery{UserID: "audit-user-1", Status: "success", Limit: 10})
	if err != nil {
		t.Fatalf("GetFilteredLoginAudits for user failed: %v", err)
	}
	if uTotal != 1 || len(filteredUser) != 1 || filteredUser[0].Username != "audituser" {
		t.Errorf("unexpected filteredUser result: total=%d, len=%d", uTotal, len(filteredUser))
	}

	// Date-range filter: a window covering everything, then a window with nothing.
	now := time.Now().UTC()
	past := now.Add(-24 * time.Hour)
	future := now.Add(24 * time.Hour)
	inRange, rTotal, err := repo.GetFilteredLoginAudits(ctx, usecase.LoginAuditQuery{StartDate: &past, EndDate: &future, Limit: 10})
	if err != nil {
		t.Fatalf("GetFilteredLoginAudits with range failed: %v", err)
	}
	if rTotal != 2 || len(inRange) != 2 {
		t.Errorf("expected 2 audits in range, got total=%d len=%d", rTotal, len(inRange))
	}
	empty, eTotal, err := repo.GetFilteredLoginAudits(ctx, usecase.LoginAuditQuery{StartDate: &future, Limit: 10})
	if err != nil {
		t.Fatalf("GetFilteredLoginAudits empty range failed: %v", err)
	}
	if eTotal != 0 || len(empty) != 0 {
		t.Errorf("expected 0 audits after future start, got total=%d len=%d", eTotal, len(empty))
	}
}

func TestGetKeyStats(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// Setup user and API key
	user := &entity.User{
		ID:            "u-stat-1",
		Username:      "statuser",
		Name:          "Stat User",
		PasswordHash:  "hash123",
		Role:          "user",
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	key := &entity.APIKey{
		ID:              "key-stat-1",
		UserID:          user.ID,
		Key:             "«redacted:sk-…»",
		Name:            "Analytics Test Key",
		RateLimitRPM:    60,
		MaxTokensLimit:  100000,
		DailyTokenQuota: 10000,
		IsActive:        true,
	}
	if err := repo.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("CreateAPIKey failed: %v", err)
	}

	// Insert test request logs
	log1 := &entity.RequestLog{
		UserID:           user.ID,
		APIKeyID:         key.ID,
		Path:             "/v1/chat/completions",
		Method:           "POST",
		Model:            "ag/gemini-3.7-flash-high",
		IsStream:         true,
		PromptTokens:     100,
		CompletionTokens: 400,
		TotalTokens:      500,
		StatusCode:       200,
		DurationMs:       150,
		ClientIP:         "192.168.1.20",
	}
	log2 := &entity.RequestLog{
		UserID:           user.ID,
		APIKeyID:         key.ID,
		Path:             "/v1/chat/completions",
		Method:           "POST",
		Model:            "ag/gemini-3.7-flash-high",
		IsStream:         false,
		PromptTokens:     200,
		CompletionTokens: 800,
		TotalTokens:      1000,
		StatusCode:       200,
		DurationMs:       250,
		ClientIP:         "192.168.1.20",
	}
	log3 := &entity.RequestLog{
		UserID:           user.ID,
		APIKeyID:         key.ID,
		Path:             "/v1/chat/completions",
		Method:           "POST",
		Model:            "kr/glm-5",
		IsStream:         false,
		PromptTokens:     50,
		CompletionTokens: 0,
		TotalTokens:      50,
		StatusCode:       500,
		DurationMs:       400,
		ClientIP:         "192.168.1.25",
		ErrorMessage:     "upstream failure",
	}

	if err := repo.CreateRequestLog(ctx, log1); err != nil {
		t.Fatalf("CreateRequestLog 1 failed: %v", err)
	}
	if err := repo.CreateRequestLog(ctx, log2); err != nil {
		t.Fatalf("CreateRequestLog 2 failed: %v", err)
	}
	if err := repo.CreateRequestLog(ctx, log3); err != nil {
		t.Fatalf("CreateRequestLog 3 failed: %v", err)
	}

	summary, hourly, topModels, recent, err := repo.GetKeyStats(ctx, key.ID)
	if err != nil {
		t.Fatalf("GetKeyStats failed: %v", err)
	}

	// Verify Summary
	if summary.TotalRequests != 3 {
		t.Errorf("expected 3 total requests, got %d", summary.TotalRequests)
	}
	if summary.SuccessRequests != 2 {
		t.Errorf("expected 2 success requests, got %d", summary.SuccessRequests)
	}
	if summary.FailedRequests != 1 {
		t.Errorf("expected 1 failed request, got %d", summary.FailedRequests)
	}
	if summary.TotalTokens != 1550 {
		t.Errorf("expected 1550 total tokens, got %d", summary.TotalTokens)
	}
	if summary.TotalPromptTokens != 350 {
		t.Errorf("expected 350 prompt tokens, got %d", summary.TotalPromptTokens)
	}
	if summary.TotalCompletionTokens != 1200 {
		t.Errorf("expected 1200 completion tokens, got %d", summary.TotalCompletionTokens)
	}
	expectedRate := (2.0 / 3.0) * 100.0
	if summary.SuccessRate < expectedRate-0.1 || summary.SuccessRate > expectedRate+0.1 {
		t.Errorf("expected ~66.67%% success rate, got %f", summary.SuccessRate)
	}

	// Verify Top Models
	if len(topModels) != 2 {
		t.Fatalf("expected 2 top models, got %d", len(topModels))
	}
	if topModels[0].Model != "ag/gemini-3.7-flash-high" || topModels[0].Tokens != 1500 || topModels[0].Requests != 2 {
		t.Errorf("unexpected top model 0: %+v", topModels[0])
	}
	if topModels[1].Model != "kr/glm-5" || topModels[1].Tokens != 50 || topModels[1].Requests != 1 {
		t.Errorf("unexpected top model 1: %+v", topModels[1])
	}

	// Verify Recent Requests
	if len(recent) != 3 {
		t.Fatalf("expected 3 recent requests, got %d", len(recent))
	}
	if recent[0].StatusCode != 500 || recent[0].ErrorMessage != "upstream failure" {
		t.Errorf("unexpected recent[0]: %+v", recent[0])
	}

	// Verify Hourly Breakdown
	if len(hourly) == 0 {
		t.Errorf("expected hourly data points, got 0")
	}
}

func TestListFilteredSecurityEvents(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()
	ctx := context.Background()

	ev1 := &entity.SecurityEvent{
		Kind:     "error_spike",
		UserID:   "u1",
		APIKeyID: "k1",
		Detail:   "many errors",
		Action:   "disabled",
	}
	ev2 := &entity.SecurityEvent{
		Kind:     "budget_cutoff",
		UserID:   "u2",
		APIKeyID: "k2",
		Detail:   "budget reached",
		Action:   "blocked",
	}
	ev3 := &entity.SecurityEvent{
		Kind:     "error_spike",
		UserID:   "u1",
		APIKeyID: "k1",
		Detail:   "spike 2",
		Action:   "alerted",
	}

	if err := repo.CreateSecurityEvent(ctx, ev1); err != nil {
		t.Fatalf("failed to create ev1: %v", err)
	}
	if err := repo.CreateSecurityEvent(ctx, ev2); err != nil {
		t.Fatalf("failed to create ev2: %v", err)
	}
	if err := repo.CreateSecurityEvent(ctx, ev3); err != nil {
		t.Fatalf("failed to create ev3: %v", err)
	}

	all, err := repo.ListFilteredSecurityEvents(ctx, "", 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(all) != 3 {
		t.Errorf("expected 3 events, got %d", len(all))
	}

	errorSpikes, err := repo.ListFilteredSecurityEvents(ctx, "error_spike", 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(errorSpikes) != 2 {
		t.Errorf("expected 2 error_spike events, got %d", len(errorSpikes))
	}

	budgets, err := repo.ListFilteredSecurityEvents(ctx, "budget_cutoff", 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(budgets) != 1 {
		t.Errorf("expected 1 budget_cutoff event, got %d", len(budgets))
	}
}

func TestReclaimFreePagesShrinksDatabase(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// The test database is created through database.InitDB, which enables
	// auto_vacuum=INCREMENTAL. Verify that assumption holds, because reclaim is
	// a no-op in the default "none" mode.
	var mode int
	if err := repo.rawDB.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		t.Fatalf("failed to read auto_vacuum: %v", err)
	}
	if mode != 2 {
		t.Fatalf("expected auto_vacuum=2 (incremental), got %d", mode)
	}

	// Grow the database with enough rows to span many pages.
	for i := 0; i < 3000; i++ {
		l := &entity.RequestLog{
			UserID:       "u-1",
			Path:         "/v1/chat/completions",
			Method:       "POST",
			Model:        "free-only",
			StatusCode:   200,
			TotalTokens:  10,
			RequestBody:  strings.Repeat("x", 200),
			ResponseText: strings.Repeat("y", 200),
			CreatedAt:    time.Now().UTC(),
		}
		if err := repo.CreateRequestLog(ctx, l); err != nil {
			t.Fatalf("CreateRequestLog failed: %v", err)
		}
	}

	var pagesBefore int
	if err := repo.rawDB.QueryRow(`PRAGMA page_count`).Scan(&pagesBefore); err != nil {
		t.Fatalf("failed to read page_count: %v", err)
	}
	if pagesBefore < 100 {
		t.Fatalf("expected the database to grow, page_count=%d", pagesBefore)
	}

	// Purge everything older than the cutoff, then reclaim the freed pages.
	cutoff := time.Now().UTC().Add(time.Hour)
	removed, err := repo.PurgeRequestLogsBefore(ctx, cutoff)
	if err != nil {
		t.Fatalf("PurgeRequestLogsBefore failed: %v", err)
	}
	if removed == 0 {
		t.Fatal("expected rows to be purged")
	}

	if err := repo.ReclaimFreePages(ctx); err != nil {
		t.Fatalf("ReclaimFreePages failed: %v", err)
	}

	var pagesAfter, freelist int
	if err := repo.rawDB.QueryRow(`PRAGMA page_count`).Scan(&pagesAfter); err != nil {
		t.Fatalf("failed to read page_count: %v", err)
	}
	if err := repo.rawDB.QueryRow(`PRAGMA freelist_count`).Scan(&freelist); err != nil {
		t.Fatalf("failed to read freelist_count: %v", err)
	}

	if pagesAfter >= pagesBefore {
		t.Errorf("expected the database to shrink after reclaim: before=%d after=%d", pagesBefore, pagesAfter)
	}
	if freelist != 0 {
		t.Errorf("expected freelist to be drained, got %d", freelist)
	}
}

func TestReclaimFreePagesIsNoOpWithoutIncrementalAutoVacuum(t *testing.T) {
	repo, cleanup := setupTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	// Force the database back to auto_vacuum=none to simulate a database
	// created before the pragma was enabled.
	if _, err := repo.rawDB.Exec(`PRAGMA auto_vacuum=NONE`); err != nil {
		t.Fatalf("failed to set auto_vacuum: %v", err)
	}
	if _, err := repo.rawDB.Exec(`VACUUM`); err != nil {
		t.Fatalf("failed to vacuum: %v", err)
	}
	var mode int
	if err := repo.rawDB.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode); err != nil {
		t.Fatalf("failed to read auto_vacuum: %v", err)
	}
	if mode != 0 {
		t.Fatalf("expected auto_vacuum=0 (none), got %d", mode)
	}

	// Reclaim must succeed without error and must not reclaim anything.
	if err := repo.ReclaimFreePages(ctx); err != nil {
		t.Fatalf("ReclaimFreePages should be a no-op, got error: %v", err)
	}
}

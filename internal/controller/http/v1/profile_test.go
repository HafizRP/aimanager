package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"9router-gateway/internal/config"
	"9router-gateway/internal/database"
	"9router-gateway/internal/entity"
	"9router-gateway/internal/repository"
	"9router-gateway/internal/usecase"
)

func TestProfile_UpdateProfilePost(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	repo := repository.NewSQLiteRepo(db)
	cfg := &config.Config{SessionSecret: "test-secret-32-chars-long-123456"}
	h, err := NewHandler(cfg, repo, nil, nil)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}

	ctx := context.Background()
	user := &entity.User{
		ID:            "u-prof-1",
		Username:      "proftest",
		Name:          "Old Name",
		PasswordHash:  "hash",
		Role:          "user",
		TokenQuota:    1000,
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// 1. Unauthenticated request redirects to /login
	req := httptest.NewRequest(http.MethodPost, "/profile", strings.NewReader("name=New+Name"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.UpdateProfilePost(rr, req)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/login" {
		t.Errorf("expected 303 to /login, got code=%d location=%s", rr.Code, rr.Header().Get("Location"))
	}

	// 2. Empty name fails validation with error message
	authCtx := context.WithValue(ctx, userContextKey, user)
	req = httptest.NewRequest(http.MethodPost, "/profile", strings.NewReader("name=+")).WithContext(authCtx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr = httptest.NewRecorder()
	h.UpdateProfilePost(rr, req)
	if rr.Code != http.StatusSeeOther || !strings.Contains(rr.Header().Get("Location"), "error=") {
		t.Errorf("expected redirect with error for empty name, got %d %s", rr.Code, rr.Header().Get("Location"))
	}

	// 3. Successful update
	req = httptest.NewRequest(http.MethodPost, "/profile", strings.NewReader("name=Hafiz+Updated")).WithContext(authCtx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr = httptest.NewRecorder()
	h.UpdateProfilePost(rr, req)
	if rr.Code != http.StatusSeeOther || !strings.Contains(rr.Header().Get("Location"), "msg=Profile+updated+successfully") {
		t.Errorf("expected 303 to /profile with success msg, got %d %s", rr.Code, rr.Header().Get("Location"))
	}

	updated, err := repo.GetUserByID(ctx, user.ID)
	if err != nil || updated.Name != "Hafiz Updated" {
		t.Errorf("expected updated name in db, got err=%v name=%q", err, updated.Name)
	}
}

func TestProfile_APIUpdateProfile(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	repo := repository.NewSQLiteRepo(db)
	cfg := &config.Config{SessionSecret: "test-secret-32-chars-long-123456"}
	h, err := NewHandler(cfg, repo, nil, nil)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}

	ctx := context.Background()
	user := &entity.User{
		ID:            "u-prof-2",
		Username:      "apiuser",
		Name:          "Initial Name",
		PasswordHash:  "hash",
		Role:          "user",
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// 1. JSON Update Success
	authCtx := context.WithValue(ctx, userContextKey, user)
	body := bytes.NewBufferString(`{"name": "API Changed Name"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/profile", body).WithContext(authCtx)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	h.APIUpdateProfile(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", rr.Code, rr.Body.String())
	}

	var res map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &res); err != nil || res["success"] != true {
		t.Fatalf("invalid API response: %v", res)
	}
}

func TestProfile_ExportOwnLoginAudits(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	repo := repository.NewSQLiteRepo(db)
	cfg := &config.Config{SessionSecret: "test-secret-32-chars-long-123456"}
	h, err := NewHandler(cfg, repo, nil, nil)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}

	ctx := context.Background()
	user := &entity.User{
		ID:            "u-prof-audit",
		Username:      "audittest",
		Name:          "Audit Tester",
		PasswordHash:  "hash",
		Role:          "user",
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	_ = repo.RecordLoginAudit(ctx, &entity.LoginAudit{
		UserID:    &user.ID,
		Username:  user.Username,
		Status:    "success",
		IP:        "192.168.1.100",
		UserAgent: "Mozilla/5.0 Test",
	})

	authCtx := context.WithValue(ctx, userContextKey, user)

	// CSV Export
	reqCSV := httptest.NewRequest(http.MethodGet, "/api/profile/login-audits/export?format=csv", nil).WithContext(authCtx)
	rrCSV := httptest.NewRecorder()
	h.ExportOwnLoginAudits(rrCSV, reqCSV)
	if rrCSV.Code != http.StatusOK {
		t.Fatalf("expected 200 for CSV, got %d", rrCSV.Code)
	}
	if !strings.Contains(rrCSV.Body.String(), "Timestamp_WIB") || !strings.Contains(rrCSV.Body.String(), "192.168.1.100") {
		t.Errorf("CSV output missing audit details: %s", rrCSV.Body.String())
	}

	// JSON Export
	reqJSON := httptest.NewRequest(http.MethodGet, "/api/profile/login-audits/export?format=json", nil).WithContext(authCtx)
	rrJSON := httptest.NewRecorder()
	h.ExportOwnLoginAudits(rrJSON, reqJSON)
	if rrJSON.Code != http.StatusOK {
		t.Fatalf("expected 200 for JSON, got %d", rrJSON.Code)
	}
	if !strings.Contains(rrJSON.Body.String(), "192.168.1.100") {
		t.Errorf("JSON output missing audit details: %s", rrJSON.Body.String())
	}
}

func TestProfile_UpdatePasswordWithRedirect(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	repo := repository.NewSQLiteRepo(db)
	cfg := &config.Config{SessionSecret: "test-secret-32-chars-long-123456"}
	h, err := NewHandler(cfg, repo, nil, nil)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}

	ctx := context.Background()
	hash, _ := usecase.HashPassword("oldpassword123")
	user := &entity.User{
		ID:            "u-prof-pass",
		Username:      "passtest",
		Name:          "Password Tester",
		PasswordHash:  hash,
		Role:          "user",
		AllowedModels: `["*"]`,
		IsActive:      true,
	}
	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	authCtx := context.WithValue(ctx, userContextKey, user)

	// Update password with redirect=/profile
	form := url.Values{}
	form.Set("redirect", "/profile")
	form.Set("current_password", "oldpassword123")
	form.Set("new_password", "newpassword123")

	req := httptest.NewRequest(http.MethodPost, "/settings/password", strings.NewReader(form.Encode())).WithContext(authCtx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.UpdatePasswordPost(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("expected 303, got %d", rr.Code)
	}
	loc := rr.Header().Get("Location")
	if !strings.HasPrefix(loc, "/profile?msg=") {
		t.Errorf("expected redirect to /profile?msg=..., got %s", loc)
	}
}

func TestProfile_ActiveSessions(t *testing.T) {
	tempDir := t.TempDir()
	db, err := database.InitDB(filepath.Join(tempDir, "test.db"))
	if err != nil {
		t.Fatalf("failed to init db: %v", err)
	}
	defer db.Close()

	repo := repository.NewSQLiteRepo(db)
	cfg := &config.Config{SessionSecret: "test-secret-32-chars-long-123456"}
	h, err := NewHandler(cfg, repo, nil, nil)
	if err != nil {
		t.Fatalf("NewHandler failed: %v", err)
	}

	ctx := context.Background()
	user := &entity.User{
		ID: "u-sess-1", Username: "sessprof", Name: "Session Prof",
		PasswordHash: "hash", Role: "user", TokenQuota: 1000,
		AllowedModels: `["*"]`, IsActive: true,
	}
	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	curTok, _, err := h.auth.StartSession(ctx, user.ID, "10.0.0.9", "CurrentBrowser/1.0")
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	otherTok, _, err := h.auth.StartSession(ctx, user.ID, "10.0.0.7", "OtherBrowser/2.0")
	if err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}

	authCtx := context.WithValue(ctx, userContextKey, user)

	// Profile page lists sessions but never leaks raw tokens.
	req := httptest.NewRequest(http.MethodGet, "/profile", nil).WithContext(authCtx)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: curTok})
	rr := httptest.NewRecorder()
	h.ProfilePage(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 from ProfilePage, got %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"Active Sessions", "This device", "10.0.0.9", "10.0.0.7", "CurrentBrowser/1.0", "OtherBrowser/2.0"} {
		if !strings.Contains(body, want) {
			t.Errorf("expected profile page to contain %q", want)
		}
	}
	if strings.Contains(body, curTok) || strings.Contains(body, otherTok) {
		t.Error("profile page leaked a raw session token")
	}

	// Revoking the current session is refused.
	form := url.Values{"session_id": {usecase.SessionTokenID(curTok)}}
	req = httptest.NewRequest(http.MethodPost, "/profile/sessions/revoke", strings.NewReader(form.Encode())).WithContext(authCtx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: curTok})
	rr = httptest.NewRecorder()
	h.RevokeProfileSession(rr, req)
	if !strings.Contains(rr.Header().Get("Location"), "error=") {
		t.Errorf("expected error redirect for current-session revoke, got %s", rr.Header().Get("Location"))
	}
	if _, err := repo.GetSessionUser(ctx, curTok); err != nil {
		t.Errorf("current session must remain valid, got %v", err)
	}

	// Revoking another session succeeds.
	form = url.Values{"session_id": {usecase.SessionTokenID(otherTok)}}
	req = httptest.NewRequest(http.MethodPost, "/profile/sessions/revoke", strings.NewReader(form.Encode())).WithContext(authCtx)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: curTok})
	rr = httptest.NewRecorder()
	h.RevokeProfileSession(rr, req)
	if !strings.Contains(rr.Header().Get("Location"), "msg=") {
		t.Errorf("expected success redirect, got %s", rr.Header().Get("Location"))
	}
	if _, err := repo.GetSessionUser(ctx, otherTok); err == nil {
		t.Error("expected other session to be revoked")
	}

	// Revoke-others leaves only the current session.
	if _, _, err := h.auth.StartSession(ctx, user.ID); err != nil {
		t.Fatalf("StartSession failed: %v", err)
	}
	req = httptest.NewRequest(http.MethodPost, "/profile/sessions/revoke-others", nil).WithContext(authCtx)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: curTok})
	rr = httptest.NewRecorder()
	h.RevokeOtherProfileSessions(rr, req)
	if !strings.Contains(rr.Header().Get("Location"), "msg=") {
		t.Errorf("expected success redirect, got %s", rr.Header().Get("Location"))
	}
	sessions, err := repo.ListUserSessions(ctx, user.ID, curTok)
	if err != nil || len(sessions) != 1 || !sessions[0].IsCurrent {
		t.Errorf("expected only current session to remain, got %+v err=%v", sessions, err)
	}
}

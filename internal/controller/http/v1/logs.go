package v1

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"9router-gateway/internal/entity"
	"9router-gateway/internal/usecase"
)

// LogsPage renders the request logs page.
func (h *Handler) LogsPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currentUser := GetUserFromContext(ctx)

	filterUser := r.URL.Query().Get("user_id")
	if currentUser != nil && !currentUser.IsAdmin() {
		filterUser = currentUser.ID
	}

	filterModel := r.URL.Query().Get("model")
	statusStr := r.URL.Query().Get("status")
	filterStatus, _ := strconv.Atoi(statusStr)
	startDate := parseDateParam(r.URL.Query().Get("start_date"), false)
	endDate := parseDateParam(r.URL.Query().Get("end_date"), true)
	filterRequestID := strings.TrimSpace(r.URL.Query().Get("request_id"))

	logs, pageInfo, err := h.logs.List(ctx, usecase.LogQuery{
		Limit:        25,
		Cursor:       r.URL.Query().Get("cursor"),
		Direction:    r.URL.Query().Get("dir"),
		UserID:       filterUser,
		ModelFilter:  filterModel,
		StatusFilter: filterStatus,
		RequestID:    filterRequestID,
		StartDate:    startDate,
		EndDate:      endDate,
	})
	if err != nil {
		logs = nil
		pageInfo = &entity.CursorPageInfo{Limit: 25}
	}

	var users []entity.User
	if currentUser != nil && currentUser.IsAdmin() {
		users, _ = h.repo.GetAllUsers(ctx)
	}

	var loginAudits []entity.LoginAudit
	var totalLoginAudits int
	if currentUser != nil {
		loginUser := ""
		if !currentUser.IsAdmin() {
			loginUser = currentUser.ID
		}
		loginAudits, totalLoginAudits, _ = h.repo.GetFilteredLoginAudits(ctx, usecase.LoginAuditQuery{UserID: loginUser, Limit: 25})
	}

	h.render(w, r, "logs.html", "base.html", map[string]interface{}{
		"ActivePage":       "logs",
		"Logs":             logs,
		"Users":            users,
		"FilterUser":       filterUser,
		"FilterModel":      filterModel,
		"FilterStatus":     filterStatus,
		"FilterStart":      r.URL.Query().Get("start_date"),
		"FilterEnd":        r.URL.Query().Get("end_date"),
		"FilterRequestID":  filterRequestID,
		"PageInfo":         pageInfo,
		"LoginAudits":      loginAudits,
		"TotalLoginAudits": totalLoginAudits,
		"IsAdmin":          currentUser != nil && currentUser.IsAdmin(),
	})
}

// APILogs returns the latest logs as JSON for AJAX polling
func (h *Handler) APILogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currentUser := GetUserFromContext(ctx)

	filterUser := r.URL.Query().Get("user_id")
	if currentUser != nil && !currentUser.IsAdmin() {
		filterUser = currentUser.ID
	}

	filterModel := r.URL.Query().Get("model")
	statusStr := r.URL.Query().Get("status")
	filterStatus, _ := strconv.Atoi(statusStr)
	startDate := parseDateParam(r.URL.Query().Get("start_date"), false)
	endDate := parseDateParam(r.URL.Query().Get("end_date"), true)
	filterRequestID := strings.TrimSpace(r.URL.Query().Get("request_id"))

	logs, pageInfo, err := h.logs.List(ctx, usecase.LogQuery{
		Limit:        25,
		Cursor:       r.URL.Query().Get("cursor"),
		Direction:    r.URL.Query().Get("dir"),
		UserID:       filterUser,
		ModelFilter:  filterModel,
		StatusFilter: filterStatus,
		RequestID:    filterRequestID,
		StartDate:    startDate,
		EndDate:      endDate,
	})
	if err != nil {
		logs = nil
		pageInfo = &entity.CursorPageInfo{Limit: 25}
	}

	type logRow struct {
		ID               int64  `json:"id"`
		UserName         string `json:"user_name"`
		KeyName          string `json:"key_name"`
		Model            string `json:"model"`
		Method           string `json:"method"`
		Path             string `json:"path"`
		IsStream         bool   `json:"is_stream"`
		PromptTokens     int    `json:"prompt_tokens"`
		CompletionTokens int    `json:"completion_tokens"`
		TotalTokens      int    `json:"total_tokens"`
		StatusCode       int    `json:"status_code"`
		DurationMs       int64  `json:"duration_ms"`
		ClientIP         string `json:"client_ip"`
		UserAgent        string `json:"user_agent"`
		ErrorMessage     string `json:"error_message"`
		RequestID        string `json:"request_id"`
		CreatedAt        string `json:"created_at"`
	}

	rows := make([]logRow, 0, len(logs))
	for _, l := range logs {
		rows = append(rows, logRow{
			ID:               l.ID,
			UserName:         l.UserName,
			KeyName:          l.KeyName,
			Model:            l.Model,
			Method:           l.Method,
			Path:             l.Path,
			IsStream:         l.IsStream,
			PromptTokens:     l.PromptTokens,
			CompletionTokens: l.CompletionTokens,
			TotalTokens:      l.TotalTokens,
			StatusCode:       l.StatusCode,
			DurationMs:       l.DurationMs,
			ClientIP:         l.ClientIP,
			UserAgent:        l.UserAgent,
			ErrorMessage:     l.ErrorMessage,
			RequestID:        l.RequestID,
			CreatedAt:        l.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"logs":      rows,
		"page_info": pageInfo,
	})
}

// ExportLogs streams request logs as CSV or JSON file
func (h *Handler) ExportLogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currentUser := GetUserFromContext(ctx)

	filterUser := r.URL.Query().Get("user_id")
	if currentUser != nil && !currentUser.IsAdmin() {
		filterUser = currentUser.ID
	}

	filterModel := r.URL.Query().Get("model")
	statusStr := r.URL.Query().Get("status")
	filterStatus, _ := strconv.Atoi(statusStr)
	startDate := parseDateParam(r.URL.Query().Get("start_date"), false)
	endDate := parseDateParam(r.URL.Query().Get("end_date"), true)
	filterRequestID := strings.TrimSpace(r.URL.Query().Get("request_id"))

	format := strings.ToLower(r.URL.Query().Get("format"))
	if format != "json" {
		format = "csv"
	}

	// Fetch up to 5000 logs for export (export bypasses the 100-row UI cap;
	// date-range filtering keeps the payload manageable).
	logs, _, err := h.logs.List(ctx, usecase.LogQuery{
		Limit:        5000,
		Cursor:       "",
		Direction:    "next",
		UserID:       filterUser,
		ModelFilter:  filterModel,
		StatusFilter: filterStatus,
		RequestID:    filterRequestID,
		StartDate:    startDate,
		EndDate:      endDate,
	})
	if err != nil {
		http.Error(w, "Failed to retrieve logs", http.StatusInternalServerError)
		return
	}

	timestamp := time.Now().Format("20060102_150405")

	if format == "json" {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=request_logs_%s.json", timestamp))
		_ = json.NewEncoder(w).Encode(logs)
		return
	}

	// CSV format
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=request_logs_%s.csv", timestamp))

	writer := csv.NewWriter(w)
	defer writer.Flush()

	// Write CSV Header
	_ = writer.Write([]string{
		"ID", "Timestamp_WIB", "User", "API_Key", "Model", "Method", "Path",
		"Stream", "Prompt_Tokens", "Completion_Tokens", "Total_Tokens",
		"Status_Code", "Duration_MS", "Client_IP", "User_Agent", "Error_Message", "Request_ID",
	})

	for _, l := range logs {
		timeWIB := l.CreatedAt.Add(7 * time.Hour).Format("2006-01-02 15:04:05")
		_ = writer.Write([]string{
			strconv.FormatInt(l.ID, 10),
			timeWIB,
			l.UserName,
			l.KeyName,
			l.Model,
			l.Method,
			l.Path,
			strconv.FormatBool(l.IsStream),
			strconv.Itoa(l.PromptTokens),
			strconv.Itoa(l.CompletionTokens),
			strconv.Itoa(l.TotalTokens),
			strconv.Itoa(l.StatusCode),
			strconv.FormatInt(l.DurationMs, 10),
			l.ClientIP,
			l.UserAgent,
			l.ErrorMessage,
			l.RequestID,
		})
	}
}

// parseDateParam parses a user-supplied date (YYYY-MM-DD or full RFC3339) into
// a UTC time pointer. Date-only input is interpreted as WIB (UTC+7)
// start-of-day so the filter matches the WIB timestamps users see in the UI.
// endOfDay makes a date-only input span the full WIB day. Invalid/empty input
// yields nil (no filter).
func parseDateParam(s string, endOfDay bool) *time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	layouts := []string{
		"2006-01-02",
		time.RFC3339,
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			if layout == "2006-01-02" {
				loc, _ := time.LoadLocation("Asia/Jakarta")
				t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
				if endOfDay {
					t = t.Add(24*time.Hour - time.Second)
				}
			}
			return &t
		}
	}
	return nil
}

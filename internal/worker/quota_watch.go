// Package worker runs background jobs such as periodic provider health checks.
package worker

import (
	"context"
	"fmt"
	"time"

	"github.com/rs/zerolog/log"

	"9router-gateway/internal/entity"
	"9router-gateway/internal/notify"
	"9router-gateway/internal/repository"
)

// Security event kinds emitted by the quota watcher.
const (
	QuotaWarnKind      = "quota_threshold"
	QuotaExhaustedKind = "quota_exhausted"
)

// QuotaWarnPercent is the usage percentage that triggers a warning alert.
const QuotaWarnPercent = 80.0

// quotaAlertCooldown suppresses duplicate alerts for the same user+level.
const quotaAlertCooldown = 12 * time.Hour

// QuotaWatcher periodically scans active non-admin users and raises an alert
// when lifetime token usage crosses 80% (warning) or 100% (exhausted) of their
// token_quota. Findings land in security_events (visible on /radar) and are
// pushed to Telegram when the notifier is configured.
type QuotaWatcher struct {
	repo     repository.Repository
	notifier *notify.Sender
	interval time.Duration
	stopChan chan struct{}
}

// NewQuotaWatcher builds the quota threshold watcher.
func NewQuotaWatcher(repo repository.Repository, notifier *notify.Sender) *QuotaWatcher {
	return &QuotaWatcher{
		repo:     repo,
		notifier: notifier,
		interval: 15 * time.Minute,
		stopChan: make(chan struct{}),
	}
}

// Start launches the background scan loop.
func (qw *QuotaWatcher) Start() {
	log.Info().Msg("Starting Quota Watcher...")
	go func() {
		ticker := time.NewTicker(qw.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				qw.scan()
			case <-qw.stopChan:
				return
			}
		}
	}()
}

// Stop signals the background goroutine to shut down.
func (qw *QuotaWatcher) Stop() {
	close(qw.stopChan)
}

func (qw *QuotaWatcher) scan() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	qw.ScanOnce(ctx)
}

// ScanOnce runs one quota threshold scan. Exposed for tests.
func (qw *QuotaWatcher) ScanOnce(ctx context.Context) {
	users, err := qw.repo.GetAllUsers(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("quota watcher: list users failed")
		return
	}

	events, err := qw.repo.ListSecurityEvents(ctx, 200)
	if err != nil {
		log.Warn().Err(err).Msg("quota watcher: list security events failed")
		events = nil
	}

	for i := range users {
		u := &users[i]
		// Admins are exempt from quota enforcement; unlimited (0) never trips.
		if !u.IsActive || u.IsAdmin() || u.TokenQuota <= 0 {
			continue
		}

		kind := ""
		switch {
		case u.TokensUsed >= u.TokenQuota:
			kind = QuotaExhaustedKind
		case u.QuotaPercent() >= QuotaWarnPercent:
			kind = QuotaWarnKind
		default:
			continue
		}

		if recentlyAlerted(events, kind, u.ID, quotaAlertCooldown) {
			continue
		}

		detail := fmt.Sprintf("user %s: %d / %d tokens used (%.0f%%)",
			u.Username, u.TokensUsed, u.TokenQuota, u.QuotaPercent())
		if err := qw.repo.CreateSecurityEvent(ctx, &entity.SecurityEvent{
			Kind:   kind,
			UserID: u.ID,
			Detail: detail,
			Action: "alerted",
		}); err != nil {
			log.Warn().Err(err).Msg("quota watcher: create security event failed")
			continue
		}

		if qw.notifier != nil {
			msg := "⚠️ Quota warning — " + detail + ". Top up soon to avoid 402s."
			if kind == QuotaExhaustedKind {
				msg = "🚨 Quota exhausted — " + detail + ". Requests are now rejected until topped up."
			}
			qw.notifier.Send(ctx, "quota:"+kind+":"+u.ID, quotaAlertCooldown, msg)
		}
	}
}

// recentlyAlerted reports whether an event of the same kind+user fired within cooldown.
func recentlyAlerted(events []entity.SecurityEvent, kind, userID string, cooldown time.Duration) bool {
	cutoff := time.Now().Add(-cooldown)
	for _, ev := range events {
		if ev.Kind == kind && ev.UserID == userID && ev.CreatedAt.After(cutoff) {
			return true
		}
	}
	return false
}

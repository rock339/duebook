// Package api exposes the /api/v1 contract.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"duebook/internal/fx"
	"duebook/internal/mailer"
	"duebook/internal/ratelimit"
	"duebook/internal/scheduler"
	"duebook/internal/store"
)

// Server wires HTTP handlers to the store.
type Server struct {
	store          *store.Store
	token          string
	webDir         string
	fx             *fx.Refresher
	reminders      ReminderRunner
	limiter        *ratelimit.Limiter
	rateLimitValue int
	exposeReset    bool
	mailer         mailer.Sender
	// trustedProxies lists proxy IPs (CIDR or exact) whose X-Forwarded-For
	// header may be trusted for real client IP detection. Empty by default so
	// the header is ignored unless explicitly configured.
	trustedProxies []netip.Prefix
}

// ReminderRunner can run one reminder pass on demand.
type ReminderRunner interface {
	RunOnce(ctx context.Context, now time.Time) (scheduler.Result, error)
}

// New creates the API server.
func New(st *store.Store, token, webDir string, refresher *fx.Refresher) *Server {
	return &Server{
		store: st, token: token, webDir: webDir, fx: refresher,
		mailer: mailer.NewLog(),
	}
}

// SetMailer replaces the email sender used by password recovery.
func (s *Server) SetMailer(sender mailer.Sender) {
	if sender != nil {
		s.mailer = sender
	}
}

// SetReminderRunner wires the background scheduler for the manual trigger.
func (s *Server) SetReminderRunner(r ReminderRunner) { s.reminders = r }

// SetRateLimiter enables per-token request limiting.
func (s *Server) SetRateLimiter(limiter *ratelimit.Limiter, limit int) {
	s.limiter = limiter
	s.rateLimitValue = limit
}

// SetExposeResetToken returns password reset tokens in the API response.
// Intended for single-user self-hosting without SMTP; keep it off on the internet.
func (s *Server) SetExposeResetToken(enabled bool) { s.exposeReset = enabled }

// SetTrustedProxies configures proxy IPs (CIDR or exact) that may append
// X-Forwarded-For. Only when the direct peer matches one of these is the
// header consulted for the real client IP. Leaving it empty disables header
// trust entirely, which is the safe default behind no reverse proxy.
func (s *Server) SetTrustedProxies(entries []string) {
	prefixes := make([]netip.Prefix, 0, len(entries))
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if !strings.Contains(e, "/") {
			if ip, err := netip.ParseAddr(e); err == nil {
				prefixes = append(prefixes, netip.PrefixFrom(ip, ip.BitLen()))
			}
			continue
		}
		if p, err := netip.ParsePrefix(e); err == nil {
			prefixes = append(prefixes, p)
		}
	}
	s.trustedProxies = prefixes
}

// Handler builds the route table.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/v1/healthz", s.health)
	mux.HandleFunc("GET /api/v1/setup/status", s.setupStatus)
	mux.HandleFunc("POST /api/v1/setup", s.setup)
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("POST /api/v1/auth/register", s.register)
	mux.HandleFunc("POST /api/v1/auth/forgot", s.forgotPassword)
	mux.HandleFunc("POST /api/v1/auth/reset", s.resetPassword)
	mux.HandleFunc("GET /api/v1/auth/me", s.currentUser)
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("POST /api/v1/auth/password", s.changePassword)
	mux.HandleFunc("GET /api/v1/auth/sessions", s.listSessions)
	mux.HandleFunc("DELETE /api/v1/auth/sessions/{id}", s.revokeSession)

	mux.HandleFunc("GET /api/v1/admin/users", s.adminListUsers)
	mux.HandleFunc("POST /api/v1/admin/users", s.adminCreateUser)
	mux.HandleFunc("PATCH /api/v1/admin/users/{id}", s.adminUpdateUser)
	mux.HandleFunc("DELETE /api/v1/admin/users/{id}", s.adminDeleteUser)
	mux.HandleFunc("POST /api/v1/admin/users/{id}/reset-password", s.adminResetPassword)
	mux.HandleFunc("GET /api/v1/admin/settings", s.adminGetSettings)
	mux.HandleFunc("PATCH /api/v1/admin/settings", s.adminUpdateSettings)
	mux.HandleFunc("GET /api/v1/admin/audit", s.adminListAudit)

	mux.HandleFunc("GET /api/v1/ledger", s.getLedger)
	mux.HandleFunc("PATCH /api/v1/ledger", s.patchLedger)
	mux.HandleFunc("GET /api/v1/currencies", s.listCurrencies)

	mux.HandleFunc("GET /api/v1/accounts", s.listAccounts)
	mux.HandleFunc("POST /api/v1/accounts", s.createAccount)
	mux.HandleFunc("GET /api/v1/accounts/{id}", s.getAccount)
	mux.HandleFunc("PATCH /api/v1/accounts/{id}", s.patchAccount)
	mux.HandleFunc("DELETE /api/v1/accounts/{id}", s.deleteAccount)

	mux.HandleFunc("GET /api/v1/categories", s.listCategories)
	mux.HandleFunc("POST /api/v1/categories", s.createCategory)
	mux.HandleFunc("PATCH /api/v1/categories/{id}", s.patchCategory)
	mux.HandleFunc("DELETE /api/v1/categories/{id}", s.deleteCategory)

	mux.HandleFunc("GET /api/v1/tags", s.listTags)
	mux.HandleFunc("POST /api/v1/tags", s.createTag)
	mux.HandleFunc("DELETE /api/v1/tags/{id}", s.deleteTag)

	mux.HandleFunc("GET /api/v1/transactions", s.listTransactions)
	mux.HandleFunc("POST /api/v1/transactions", s.createTransaction)
	mux.HandleFunc("GET /api/v1/transactions/{id}", s.getTransaction)
	mux.HandleFunc("PATCH /api/v1/transactions/{id}", s.patchTransaction)
	mux.HandleFunc("DELETE /api/v1/transactions/{id}", s.deleteTransaction)
	mux.HandleFunc("POST /api/v1/transactions/{id}/void", s.voidTransaction)
	mux.HandleFunc("POST /api/v1/transactions/{id}/restore", s.restoreTransaction)
	mux.HandleFunc("POST /api/v1/transactions/{id}/fx-rate", s.setTransactionFXRate)
	mux.HandleFunc("POST /api/v1/transfers", s.createTransfer)

	mux.HandleFunc("GET /api/v1/subscriptions", s.listSubscriptions)
	mux.HandleFunc("POST /api/v1/subscriptions", s.createSubscription)
	mux.HandleFunc("POST /api/v1/subscriptions/preview-schedule", s.previewSchedule)
	mux.HandleFunc("GET /api/v1/subscriptions/{id}", s.getSubscription)
	mux.HandleFunc("PATCH /api/v1/subscriptions/{id}", s.patchSubscription)
	mux.HandleFunc("DELETE /api/v1/subscriptions/{id}", s.deleteSubscription)
	mux.HandleFunc("POST /api/v1/subscriptions/{id}/cancel", s.cancelSubscription)
	mux.HandleFunc("POST /api/v1/subscriptions/{id}/pause", s.pauseSubscription)
	mux.HandleFunc("POST /api/v1/subscriptions/{id}/resume", s.resumeSubscription)
	mux.HandleFunc("POST /api/v1/subscriptions/{id}/skip", s.skipSubscriptionOccurrence)
	mux.HandleFunc("GET /api/v1/subscriptions/{id}/price-versions", s.listPriceVersions)
	mux.HandleFunc("POST /api/v1/subscriptions/{id}/price-versions", s.addPriceVersion)
	mux.HandleFunc("GET /api/v1/subscriptions/{id}/history", s.subscriptionHistory)
	mux.HandleFunc("GET /api/v1/subscriptions/{id}/occurrences", s.subscriptionOccurrences)

	mux.HandleFunc("GET /api/v1/occurrences", s.listOccurrences)
	mux.HandleFunc("GET /api/v1/calendar", s.calendar)
	mux.HandleFunc("POST /api/v1/occurrences/{id}/post", s.postOccurrence)
	mux.HandleFunc("POST /api/v1/occurrences/{id}/skip", s.skipOccurrence)
	mux.HandleFunc("POST /api/v1/occurrences/{id}/unpost", s.unpostOccurrence)

	mux.HandleFunc("GET /api/v1/budgets", s.listBudgets)
	mux.HandleFunc("POST /api/v1/budgets", s.createBudget)
	mux.HandleFunc("DELETE /api/v1/budgets/{id}", s.deleteBudget)
	mux.HandleFunc("GET /api/v1/budgets/usage", s.budgetUsage)

	mux.HandleFunc("GET /api/v1/reports/summary", s.reportSummary)
	mux.HandleFunc("GET /api/v1/reports/categories", s.reportCategories)
	mux.HandleFunc("GET /api/v1/reports/subscriptions/forecast", s.reportForecast)
	mux.HandleFunc("GET /api/v1/reports/subscriptions/summary", s.reportSubscriptionSummary)
	mux.HandleFunc("GET /api/v1/reports/trend", s.reportTrend)
	mux.HandleFunc("GET /api/v1/reports/categories/compare", s.reportCategoryCompare)
	mux.HandleFunc("GET /api/v1/reports/subscriptions/costs", s.reportSubscriptionCosts)
	mux.HandleFunc("GET /api/v1/reports/cashflow", s.reportCashflow)

	mux.HandleFunc("GET /api/v1/notifications", s.listNotifications)
	mux.HandleFunc("POST /api/v1/notifications/{id}/read", s.markNotificationRead)
	mux.HandleFunc("POST /api/v1/notifications/read-all", s.markAllNotificationsRead)
	mux.HandleFunc("GET /api/v1/reminder-rules", s.listReminderRules)
	mux.HandleFunc("PATCH /api/v1/reminder-rules/{id}", s.patchReminderRule)
	mux.HandleFunc("POST /api/v1/reminders/run", s.runReminders)

	mux.HandleFunc("POST /api/v1/fx-rates/refresh", s.refreshFXRates)
	mux.HandleFunc("GET /api/v1/fx-rates/latest", s.latestFXRates)
	mux.HandleFunc("PUT /api/v1/fx-rates/{base}/{quote}/{date}", s.setManualFXRate)

	mux.HandleFunc("POST /api/v1/backups/export", s.exportBackup)
	mux.HandleFunc("POST /api/v1/backups/restore", s.restoreBackup)

	mux.HandleFunc("GET /api/v1/imports", s.listImports)
	mux.HandleFunc("POST /api/v1/imports/preview", s.previewImport)
	mux.HandleFunc("GET /api/v1/imports/{id}", s.getImport)
	mux.HandleFunc("POST /api/v1/imports/{id}/commit", s.commitImport)
	mux.HandleFunc("PATCH /api/v1/imports/{id}/rows/{rowID}", s.patchImportRow)

	mux.HandleFunc("GET /api/v1/api-tokens", s.listAPITokens)
	mux.HandleFunc("POST /api/v1/api-tokens", s.createAPIToken)
	mux.HandleFunc("DELETE /api/v1/api-tokens/{id}", s.revokeAPIToken)

	mux.HandleFunc("GET /", s.static)

	return s.common(s.authenticate(s.rateLimit(mux)))
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeProblem(w, r, http.StatusNotFound, "not_found", "unknown endpoint", nil)
		return
	}
	http.FileServer(http.Dir(s.webDir)).ServeHTTP(w, r)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DB().PingContext(r.Context()); err != nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "unavailable", "database unreachable", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func newRequestID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "req-fallback"
	}
	return "req_" + hex.EncodeToString(b[:])
}

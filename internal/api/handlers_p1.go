package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"finance-suite/internal/backup"
	"finance-suite/internal/domain"
	"finance-suite/internal/fx"
)

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	unreadOnly := r.URL.Query().Get("unread") == "1"
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.store.ListNotifications(r.Context(), s.ledgerID(r), unreadOnly, limit)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	count, err := s.store.UnreadNotificationCount(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data": items,
		"meta": map[string]any{"unread_count": count, "has_more": false, "next_cursor": ""},
	})
}

func (s *Server) markNotificationRead(w http.ResponseWriter, r *http.Request) {
	if err := s.store.MarkNotificationRead(r.Context(), s.ledgerID(r), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) markAllNotificationsRead(w http.ResponseWriter, r *http.Request) {
	n, err := s.store.MarkAllNotificationsRead(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"read": n})
}

func (s *Server) listReminderRules(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListReminderRules(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) patchReminderRule(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	var body struct {
		OffsetsDays []int    `json:"offsets_days"`
		TimeOfDay   string   `json:"time_of_day"`
		Channels    []string `json:"channels"`
		Enabled     *bool    `json:"enabled"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	rules, err := s.store.ListReminderRules(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var current *domain.ReminderRule
	for i := range rules {
		if rules[i].ID == r.PathValue("id") {
			current = &rules[i]
			break
		}
	}
	if current == nil {
		s.fail(w, r, &domain.NotFoundError{Entity: "reminder_rule", ID: r.PathValue("id")})
		return
	}
	if len(body.OffsetsDays) == 0 {
		body.OffsetsDays = current.OffsetsDays
	}
	if body.TimeOfDay == "" {
		body.TimeOfDay = current.TimeOfDay
	}
	if len(body.Channels) == 0 {
		body.Channels = current.Channels
	}
	enabled := current.Enabled
	if body.Enabled != nil {
		enabled = *body.Enabled
	}
	updated, err := s.store.UpdateReminderRule(r.Context(), s.ledgerID(r), current.ID,
		body.OffsetsDays, body.TimeOfDay, body.Channels, enabled, version)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, updated.Version)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) runReminders(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.reminders == nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "scheduler_unavailable", "reminder scheduler is not running", nil)
		return
	}
	result, err := s.reminders.RunOnce(r.Context(), time.Now())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) refreshFXRates(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if s.fx == nil {
		writeProblem(w, r, http.StatusServiceUnavailable, "fx_unavailable", "fx refresher is not configured", nil)
		return
	}
	result, err := s.fx.Refresh(r.Context(), true)
	if err != nil {
		var fetchErr *fx.FetchError
		if errors.As(err, &fetchErr) {
			writeProblem(w, r, http.StatusBadGateway, "fx_fetch_failed",
				"upstream failed; previous rates were kept: "+fetchErr.Error(), nil)
			return
		}
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) latestFXRates(w http.ResponseWriter, r *http.Request) {
	base := r.URL.Query().Get("base")
	if base == "" {
		ledger, err := s.store.GetLedgerByID(r.Context(), s.ledgerID(r))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		base = ledger.BaseCurrency
	}
	rows, err := s.store.LatestRates(r.Context(), base)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"base": base, "rates": rows, "count": len(rows)})
}

func (s *Server) setManualFXRate(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Rate string `json:"rate"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	base := r.PathValue("base")
	quote := r.PathValue("quote")
	date := r.PathValue("date")
	if err := s.store.SetManualRate(r.Context(), base, quote, date, body.Rate); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"base_currency": base, "quote_currency": quote,
		"rate_date": date, "rate": body.Rate, "source": "manual",
	})
}

func (s *Server) setTransactionFXRate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Rate   string `json:"rate"`
		FxDate string `json:"fx_date"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	t, err := s.store.SetTransactionFXRate(r.Context(), s.ledgerID(r), r.PathValue("id"),
		body.Rate, body.FxDate)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, t.Version)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) exportBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Passphrase string `json:"passphrase"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &body); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	doc, err := backup.Build(r.Context(), s.store, s.ledgerID(r), body.Passphrase)
	if err != nil {
		if errors.Is(err, backup.ErrInvalidBackup) {
			s.fail(w, r, &domain.ValidationError{Field: "passphrase", Code: "too_short",
				Detail: "use at least 8 characters"})
			return
		}
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ledger-%s.json"`,
		time.Now().Format("20060102-150405")))
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) restoreBackup(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Backup     backup.Document `json:"backup"`
		Passphrase string          `json:"passphrase"`
		Confirm    bool            `json:"confirm"`
	}
	if err := decodeJSONLimit(w, r, &body, restoreJSONBodyLimit); err != nil {
		s.fail(w, r, err)
		return
	}
	if !body.Confirm {
		s.fail(w, r, &domain.ValidationError{Field: "confirm", Code: "required",
			Detail: "restore replaces all ledger data; send confirm=true"})
		return
	}
	counts, err := backup.Restore(r.Context(), s.store, s.ledgerID(r), body.Backup, body.Passphrase)
	if err != nil {
		if errors.Is(err, backup.ErrInvalidBackup) {
			s.fail(w, r, &domain.ValidationError{Field: "backup", Code: "invalid_backup", Detail: err.Error()})
			return
		}
		s.fail(w, r, err)
		return
	}
	total := 0
	for _, n := range counts {
		total += n
	}
	writeJSON(w, http.StatusOK, map[string]any{"restored": counts, "total": total})
}

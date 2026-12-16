package api

import (
	"net/http"
	"strconv"
	"strings"

	"finance-suite/internal/cycle"
	"finance-suite/internal/domain"
	"finance-suite/internal/store"
)

type subscriptionBody struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Vendor        string  `json:"vendor"`
	CategoryID    string  `json:"category_id"`
	AccountID     string  `json:"account_id"`
	CurrencyCode  string  `json:"currency_code"`
	AmountMinor   int64   `json:"amount_minor"`
	CycleUnit     string  `json:"cycle_unit"`
	CycleInterval int     `json:"cycle_interval"`
	AnchorDate    string  `json:"anchor_date"`
	TrialEndDate  *string `json:"trial_end_date"`
	AutoRenew     *bool   `json:"auto_renew"`
	URL           string  `json:"url"`
	Note          string  `json:"note"`
}

func validCycleUnit(unit string) bool {
	switch unit {
	case "day", "week", "month", "year":
		return true
	default:
		return false
	}
}

func (s *Server) createSubscription(w http.ResponseWriter, r *http.Request) {
	var body subscriptionBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		s.fail(w, r, &domain.ValidationError{Field: "name", Code: "required"})
		return
	}
	if body.AmountMinor <= 0 {
		s.fail(w, r, &domain.ValidationError{Field: "amount_minor", Code: "must_be_positive"})
		return
	}
	if !validCycleUnit(body.CycleUnit) {
		s.fail(w, r, &domain.ValidationError{Field: "cycle_unit", Code: "invalid_unit"})
		return
	}
	if body.CycleInterval < 1 {
		body.CycleInterval = 1
	}
	if err := parseDateField("anchor_date", body.AnchorDate); err != nil {
		s.fail(w, r, err)
		return
	}
	if body.TrialEndDate != nil && *body.TrialEndDate != "" {
		if err := parseDateField("trial_end_date", *body.TrialEndDate); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if body.CategoryID == "" || body.AccountID == "" || body.CurrencyCode == "" {
		s.fail(w, r, &domain.ValidationError{Field: "category_id", Code: "required",
			Detail: "category_id, account_id and currency_code are required"})
		return
	}
	if body.ID != "" {
		if existing, err := s.store.GetSubscription(r.Context(), s.ledgerID(r), body.ID); err == nil {
			setVersionHeader(w, existing.Version)
			writeJSON(w, http.StatusOK, existing)
			return
		}
	}
	autoRenew := true
	if body.AutoRenew != nil {
		autoRenew = *body.AutoRenew
	}
	sub, err := s.store.CreateSubscription(r.Context(), s.ledgerID(r), store.NewSubscription{
		ID: body.ID, Name: name, Vendor: body.Vendor, CategoryID: body.CategoryID,
		AccountID: body.AccountID, CurrencyCode: body.CurrencyCode,
		AmountMinor: body.AmountMinor, CycleUnit: body.CycleUnit,
		CycleInterval: body.CycleInterval, AnchorDate: body.AnchorDate,
		TrialEndDate: body.TrialEndDate, AutoRenew: autoRenew,
		URL: body.URL, Note: body.Note,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, sub.Version)
	writeJSON(w, http.StatusCreated, sub)
}

func (s *Server) listSubscriptions(w http.ResponseWriter, r *http.Request) {
	includeArchived := r.URL.Query().Get("include_archived") == "1"
	items, err := s.store.ListSubscriptions(r.Context(), s.ledgerID(r), includeArchived)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) getSubscription(w http.ResponseWriter, r *http.Request) {
	sub, err := s.store.GetSubscription(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, sub.Version)
	writeJSON(w, http.StatusOK, sub)
}

func (s *Server) patchSubscription(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	current, err := s.store.GetSubscription(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var body subscriptionBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	next := current
	if strings.TrimSpace(body.Name) != "" {
		next.Name = strings.TrimSpace(body.Name)
	}
	if body.Vendor != "" {
		next.Vendor = body.Vendor
	}
	if body.CategoryID != "" {
		next.CategoryID = body.CategoryID
	}
	if body.AccountID != "" {
		next.AccountID = body.AccountID
	}
	if body.CurrencyCode != "" {
		next.CurrencyCode = body.CurrencyCode
	}
	if body.AmountMinor > 0 {
		next.AmountMinor = body.AmountMinor
	}
	if body.CycleUnit != "" {
		if !validCycleUnit(body.CycleUnit) {
			s.fail(w, r, &domain.ValidationError{Field: "cycle_unit", Code: "invalid_unit"})
			return
		}
		next.CycleUnit = body.CycleUnit
	}
	if body.CycleInterval > 0 {
		next.CycleInterval = body.CycleInterval
	}
	if body.AnchorDate != "" {
		if err := parseDateField("anchor_date", body.AnchorDate); err != nil {
			s.fail(w, r, err)
			return
		}
		next.AnchorDate = body.AnchorDate
	}
	if body.TrialEndDate != nil {
		next.TrialEndDate = body.TrialEndDate
	}
	if body.AutoRenew != nil {
		next.AutoRenew = *body.AutoRenew
	}
	if body.URL != "" {
		next.URL = body.URL
	}
	if body.Note != "" {
		next.Note = body.Note
	}
	updated, err := s.store.UpdateSubscription(r.Context(), s.ledgerID(r), next, version)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, updated.Version)
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) deleteSubscription(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteSubscription(r.Context(), s.ledgerID(r), r.PathValue("id"), version); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) cancelSubscription(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EffectiveDate string `json:"effective_date"`
		Reason        string `json:"reason"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := parseDateField("effective_date", body.EffectiveDate); err != nil {
		s.fail(w, r, err)
		return
	}
	sub, err := s.store.CancelSubscription(r.Context(), s.ledgerID(r), r.PathValue("id"),
		body.EffectiveDate, body.Reason)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, sub.Version)
	writeJSON(w, http.StatusOK, sub)
}

func (s *Server) pauseSubscription(w http.ResponseWriter, r *http.Request) {
	var body struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	sub, err := s.store.PauseSubscription(r.Context(), s.ledgerID(r), r.PathValue("id"), body.From, body.To)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, sub.Version)
	writeJSON(w, http.StatusOK, sub)
}

func (s *Server) resumeSubscription(w http.ResponseWriter, r *http.Request) {
	sub, err := s.store.ResumeSubscription(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, sub.Version)
	writeJSON(w, http.StatusOK, sub)
}

func (s *Server) skipSubscriptionOccurrence(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DueDate string `json:"due_date"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := parseDateField("due_date", body.DueDate); err != nil {
		s.fail(w, r, err)
		return
	}
	occ, err := s.store.SkipSubscriptionDate(r.Context(), s.ledgerID(r), r.PathValue("id"), body.DueDate)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, occ)
}

func (s *Server) listPriceVersions(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListPriceVersions(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) addPriceVersion(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EffectiveFrom string `json:"effective_from"`
		AmountMinor   int64  `json:"amount_minor"`
		CurrencyCode  string `json:"currency_code"`
		Reason        string `json:"reason"`
		Note          string `json:"note"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	sub, err := s.store.GetSubscription(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if body.CurrencyCode == "" {
		body.CurrencyCode = sub.CurrencyCode
	}
	pv, err := s.store.AddPriceVersion(r.Context(), s.ledgerID(r), sub.ID, domain.PriceVersion{
		EffectiveFrom: body.EffectiveFrom, AmountMinor: body.AmountMinor,
		CurrencyCode: body.CurrencyCode, Reason: body.Reason, Note: body.Note,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, pv)
}

func (s *Server) subscriptionHistory(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListChangeEvents(r.Context(), s.ledgerID(r), "subscription", r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) subscriptionOccurrences(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := s.store.ListOccurrences(r.Context(), s.ledgerID(r), store.OccurrenceFilter{
		From: q.Get("from"), To: q.Get("to"), SourceType: "subscription",
		SourceID: r.PathValue("id"),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) previewSchedule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AnchorDate    string `json:"anchor_date"`
		CycleUnit     string `json:"cycle_unit"`
		CycleInterval int    `json:"cycle_interval"`
		MonthEnd      bool   `json:"month_end_anchor"`
		Count         int    `json:"count"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	anchor, err := cycle.Parse(body.AnchorDate)
	if err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "anchor_date", Code: "invalid_date"})
		return
	}
	if !validCycleUnit(body.CycleUnit) {
		s.fail(w, r, &domain.ValidationError{Field: "cycle_unit", Code: "invalid_unit"})
		return
	}
	if body.CycleInterval < 1 {
		body.CycleInterval = 1
	}
	if body.Count <= 0 || body.Count > 36 {
		body.Count = 12
	}
	todayStr, err := s.store.TodayFor(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	today, err := cycle.Parse(todayStr)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	dates, err := cycle.Preview(anchor, body.CycleUnit, body.CycleInterval, body.MonthEnd, today, body.Count)
	if err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "anchor_date", Code: "invalid_schedule"})
		return
	}
	out := make([]string, 0, len(dates))
	for _, d := range dates {
		out = append(out, d.String())
	}
	writeJSON(w, http.StatusOK, map[string]any{"dates": out})
}

func intQuery(r *http.Request, key string, fallback int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || v <= 0 {
		return fallback
	}
	return v
}

package api

import (
	"net/http"
	"time"

	"duebook/internal/cycle"
	"duebook/internal/domain"
	"duebook/internal/store"
)

func (s *Server) listOccurrences(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := s.store.ListOccurrences(r.Context(), s.ledgerID(r), store.OccurrenceFilter{
		From: q.Get("from"), To: q.Get("to"), Status: q.Get("status"),
		SourceType: q.Get("source_type"), SourceID: q.Get("source_id"),
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) calendar(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		today, err := s.store.TodayFor(r.Context(), s.ledgerID(r))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		month = today[:7]
	}
	if _, err := cycle.Parse(month + "-01"); err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "month", Code: "invalid_month"})
		return
	}
	days, err := s.store.CalendarMonth(r.Context(), s.ledgerID(r), month)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"month": month, "days": days})
}

func (s *Server) postOccurrence(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AccountID   string `json:"account_id"`
		AmountMinor int64  `json:"amount_minor"`
		OccurredOn  string `json:"occurred_on"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &body); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if body.OccurredOn != "" {
		if err := parseDateField("occurred_on", body.OccurredOn); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	occ, tx, created, err := s.store.PostOccurrence(r.Context(), s.ledgerID(r), r.PathValue("id"), store.PostInput{
		AccountID: body.AccountID, AmountMinor: body.AmountMinor, OccurredOn: body.OccurredOn,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"occurrence": occ, "transaction": tx, "created": created,
	})
}

func (s *Server) skipOccurrence(w http.ResponseWriter, r *http.Request) {
	occ, err := s.store.SkipOccurrence(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, occ)
}

func (s *Server) unpostOccurrence(w http.ResponseWriter, r *http.Request) {
	occ, err := s.store.UnpostOccurrence(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, occ)
}

func (s *Server) listBudgets(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		today, err := s.store.TodayFor(r.Context(), s.ledgerID(r))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		month = today[:7]
	}
	items, err := s.store.ListBudgets(r.Context(), s.ledgerID(r), month)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) createBudget(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID           string  `json:"id"`
		Period       string  `json:"period"`
		Scope        string  `json:"scope"`
		CategoryID   *string `json:"category_id"`
		AmountMinor  int64   `json:"amount_minor"`
		CurrencyCode string  `json:"currency_code"`
		StartMonth   string  `json:"start_month"`
		Rollover     bool    `json:"rollover"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	ledger, err := s.store.GetLedgerByID(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if body.Period == "" {
		body.Period = "month"
	}
	if body.Period != "month" && body.Period != "year" {
		s.fail(w, r, &domain.ValidationError{Field: "period", Code: "invalid_period"})
		return
	}
	if body.Scope == "" {
		body.Scope = "total"
	}
	if body.Scope != "total" && body.Scope != "category" {
		s.fail(w, r, &domain.ValidationError{Field: "scope", Code: "invalid_scope"})
		return
	}
	if body.AmountMinor <= 0 {
		s.fail(w, r, &domain.ValidationError{Field: "amount_minor", Code: "must_be_positive"})
		return
	}
	if body.CurrencyCode == "" {
		body.CurrencyCode = ledger.BaseCurrency
	}
	if body.CurrencyCode != ledger.BaseCurrency {
		s.fail(w, r, &domain.ValidationError{Field: "currency_code", Code: "must_be_base_currency"})
		return
	}
	if body.StartMonth == "" {
		today, terr := s.store.TodayFor(r.Context(), s.ledgerID(r))
		if terr != nil {
			s.fail(w, r, terr)
			return
		}
		body.StartMonth = today[:7]
	}
	if body.Scope == "category" && body.CategoryID != nil {
		if _, err := s.store.GetCategory(r.Context(), s.ledgerID(r), *body.CategoryID); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	b, err := s.store.CreateBudget(r.Context(), s.ledgerID(r), store.NewBudget{
		ID: body.ID, Period: body.Period, Scope: body.Scope, CategoryID: body.CategoryID,
		AmountMinor: body.AmountMinor, CurrencyCode: body.CurrencyCode,
		StartMonth: body.StartMonth, Rollover: body.Rollover,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

func (s *Server) deleteBudget(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteBudget(r.Context(), s.ledgerID(r), r.PathValue("id"), version); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) budgetUsage(w http.ResponseWriter, r *http.Request) {
	month := r.URL.Query().Get("month")
	if month == "" {
		today, err := s.store.TodayFor(r.Context(), s.ledgerID(r))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		month = today[:7]
	}
	items, err := s.store.BudgetUsageForMonth(r.Context(), s.ledgerID(r), month)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) reportSummary(w http.ResponseWriter, r *http.Request) {
	from, to := s.rangeParams(r)
	granularity := r.URL.Query().Get("granularity")
	if granularity != "year" {
		granularity = "month"
	}
	items, err := s.store.Summary(r.Context(), s.ledgerID(r), from, to, granularity)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) reportCategories(w http.ResponseWriter, r *http.Request) {
	from, to := s.rangeParams(r)
	items, err := s.store.CategoryReport(r.Context(), s.ledgerID(r), from, to)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) reportForecast(w http.ResponseWriter, r *http.Request) {
	months := intQuery(r, "months", 12)
	forecast, err := s.store.ForecastSubscriptions(r.Context(), s.ledgerID(r), months)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, forecast)
}

func (s *Server) reportSubscriptionSummary(w http.ResponseWriter, r *http.Request) {
	forecast, err := s.store.ForecastSubscriptions(r.Context(), s.ledgerID(r), 12)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	subs, err := s.store.ListSubscriptions(r.Context(), s.ledgerID(r), false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"currency":                 forecast.Currency,
		"active_count":             len(subs),
		"monthly_equivalent_minor": forecast.MonthlyEquivalentMinor,
		"annual_equivalent_minor":  forecast.MonthlyEquivalentMinor * 12,
	})
}

func (s *Server) rangeParams(r *http.Request) (string, string) {
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" || to == "" {
		today, err := s.store.TodayFor(r.Context(), s.ledgerID(r))
		if err == nil {
			month := today[:7]
			first, last := monthRange(month)
			if from == "" {
				from = first
			}
			if to == "" {
				to = last
			}
		}
	}
	return from, to
}

// monthRange returns the first and last calendar day of a YYYY-MM month.
func monthRange(month string) (string, string) {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return month + "-01", month + "-31"
	}
	last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	return t.Format("2006-01-02"), last.Format("2006-01-02")
}

func (s *Server) reportTrend(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.Trend(r.Context(), s.ledgerID(r), intQuery(r, "months", 12))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) reportCategoryCompare(w http.ResponseWriter, r *http.Request) {
	from, to := s.rangeParams(r)
	items, err := s.store.CategoryComparison(r.Context(), s.ledgerID(r), from, to)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": from, "to": to, "data": items,
		"meta": map[string]any{"previous_from": shiftYearForAPI(from, -1), "previous_to": shiftYearForAPI(to, -1)},
	})
}

func shiftYearForAPI(date string, delta int) string {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return ""
	}
	return t.AddDate(delta, 0, 0).Format("2006-01-02")
}

func (s *Server) reportSubscriptionCosts(w http.ResponseWriter, r *http.Request) {
	report, err := s.store.SubscriptionCosts(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) reportCashflow(w http.ResponseWriter, r *http.Request) {
	report, err := s.store.CashflowAlignment(r.Context(), s.ledgerID(r), intQuery(r, "months", 12))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

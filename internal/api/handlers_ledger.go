package api

import (
	"net/http"
	"strings"
	"time"

	"finance-suite/internal/cycle"
	"finance-suite/internal/domain"
	"finance-suite/internal/store"
)

func (s *Server) ledgerID(r *http.Request) string {
	if id := principalOf(r.Context()).LedgerID; id != "" {
		return id
	}
	return "ledger_default"
}

func (s *Server) ifMatch(w http.ResponseWriter, r *http.Request) (int64, bool) {
	v, err := parseIfMatch(r)
	if err != nil {
		writeProblem(w, r, http.StatusPreconditionFailed, "precondition_failed",
			"If-Match header with the current version is required", nil)
		return 0, false
	}
	return v, true
}

func (s *Server) getLedger(w http.ResponseWriter, r *http.Request) {
	l, err := s.store.GetLedgerByID(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) patchLedger(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	var body struct {
		Name         string `json:"name"`
		BaseCurrency string `json:"base_currency"`
		Timezone     string `json:"timezone"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	current, err := s.store.GetLedgerByID(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if strings.TrimSpace(body.Name) == "" {
		body.Name = current.Name
	}
	if body.BaseCurrency == "" {
		body.BaseCurrency = current.BaseCurrency
	}
	if body.Timezone == "" {
		body.Timezone = current.Timezone
	}
	if _, err := time.LoadLocation(body.Timezone); err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "timezone", Code: "invalid_timezone"})
		return
	}
	if _, err := s.store.CurrencyExponent(r.Context(), body.BaseCurrency); err != nil {
		s.fail(w, r, err)
		return
	}
	l, err := s.store.UpdateLedgerByID(r.Context(), s.ledgerID(r), body.Name,
		body.BaseCurrency, body.Timezone, version)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, l.Version)
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) listCurrencies(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListCurrencies(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) listAccounts(w http.ResponseWriter, r *http.Request) {
	includeArchived := r.URL.Query().Get("include_archived") == "1"
	items, err := s.store.ListAccounts(r.Context(), s.ledgerID(r), includeArchived)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

type accountBody struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Type                string  `json:"type"`
	CurrencyCode        string  `json:"currency_code"`
	OpeningBalanceMinor *int64  `json:"opening_balance_minor"`
	CreditLimitMinor    *int64  `json:"credit_limit_minor"`
	ArchivedAt          *string `json:"archived_at"`
}

func (s *Server) validateAccount(body *accountBody) error {
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		return &domain.ValidationError{Field: "name", Code: "required"}
	}
	switch body.Type {
	case "cash", "bank", "credit_card", "e_wallet", "prepaid", "other":
	case "":
		body.Type = "cash"
	default:
		return &domain.ValidationError{Field: "type", Code: "invalid_type"}
	}
	if body.CurrencyCode == "" {
		return &domain.ValidationError{Field: "currency_code", Code: "required"}
	}
	return nil
}

func (s *Server) createAccount(w http.ResponseWriter, r *http.Request) {
	var body accountBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.validateAccount(&body); err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.store.CurrencyExponent(r.Context(), body.CurrencyCode); err != nil {
		s.fail(w, r, err)
		return
	}
	if body.ID != "" {
		if existing, err := s.store.GetAccount(r.Context(), s.ledgerID(r), body.ID); err == nil {
			setVersionHeader(w, existing.Version)
			writeJSON(w, http.StatusOK, existing)
			return
		}
	}
	opening := int64(0)
	if body.OpeningBalanceMinor != nil {
		opening = *body.OpeningBalanceMinor
	}
	a, err := s.store.CreateAccount(r.Context(), s.ledgerID(r), store.NewAccount{
		ID: body.ID, Name: body.Name, Type: body.Type,
		CurrencyCode: body.CurrencyCode, OpeningBalanceMinor: opening,
		CreditLimitMinor: body.CreditLimitMinor,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, a.Version)
	writeJSON(w, http.StatusCreated, a)
}

func (s *Server) getAccount(w http.ResponseWriter, r *http.Request) {
	a, err := s.store.GetAccount(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, a.Version)
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) patchAccount(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	current, err := s.store.GetAccount(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var body accountBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if body.Name == "" {
		body.Name = current.Name
	}
	if body.Type == "" {
		body.Type = current.Type
	}
	if body.CurrencyCode == "" {
		body.CurrencyCode = current.CurrencyCode
	}
	if err := s.validateAccount(&body); err != nil {
		s.fail(w, r, err)
		return
	}
	opening := current.OpeningBalanceMinor
	if body.OpeningBalanceMinor != nil {
		opening = *body.OpeningBalanceMinor
	}
	credit := current.CreditLimitMinor
	if body.CreditLimitMinor != nil {
		credit = body.CreditLimitMinor
	}
	archived := current.ArchivedAt
	if body.ArchivedAt != nil {
		archived = body.ArchivedAt
	}
	a, err := s.store.UpdateAccount(r.Context(), s.ledgerID(r), current.ID, store.NewAccount{
		Name: body.Name, Type: body.Type, CurrencyCode: body.CurrencyCode,
		OpeningBalanceMinor: opening, CreditLimitMinor: credit,
	}, archived, version)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, a.Version)
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) deleteAccount(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteAccount(r.Context(), s.ledgerID(r), r.PathValue("id"), version); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listCategories(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListCategories(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		writeList(w, items, "")
		return
	}
	filtered := make([]domain.Category, 0, len(items))
	for _, c := range items {
		if c.Kind == kind {
			filtered = append(filtered, c)
		}
	}
	writeList(w, filtered, "")
}

type categoryBody struct {
	ID       string  `json:"id"`
	ParentID *string `json:"parent_id"`
	Kind     string  `json:"kind"`
	Name     string  `json:"name"`
	Icon     string  `json:"icon"`
}

func (s *Server) createCategory(w http.ResponseWriter, r *http.Request) {
	var body categoryBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		s.fail(w, r, &domain.ValidationError{Field: "name", Code: "required"})
		return
	}
	if body.Kind != "expense" && body.Kind != "income" {
		s.fail(w, r, &domain.ValidationError{Field: "kind", Code: "invalid_kind"})
		return
	}
	if body.ParentID != nil {
		parent, err := s.store.GetCategory(r.Context(), s.ledgerID(r), *body.ParentID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if parent.Kind != body.Kind {
			s.fail(w, r, &domain.ValidationError{Field: "parent_id", Code: "kind_mismatch"})
			return
		}
		if parent.ParentID != nil {
			s.fail(w, r, &domain.ValidationError{Field: "parent_id", Code: "max_two_levels"})
			return
		}
	}
	if body.ID != "" {
		if existing, err := s.store.GetCategory(r.Context(), s.ledgerID(r), body.ID); err == nil {
			setVersionHeader(w, existing.Version)
			writeJSON(w, http.StatusOK, existing)
			return
		}
	}
	c, err := s.store.CreateCategory(r.Context(), s.ledgerID(r), store.NewCategory{
		ID: body.ID, ParentID: body.ParentID, Kind: body.Kind, Name: body.Name, Icon: body.Icon,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, c.Version)
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) patchCategory(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	current, err := s.store.GetCategory(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var body categoryBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = current.Name
	}
	icon := body.Icon
	if icon == "" {
		icon = current.Icon
	}
	c, err := s.store.UpdateCategory(r.Context(), s.ledgerID(r), current.ID, name, icon, version)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, c.Version)
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) deleteCategory(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteCategory(r.Context(), s.ledgerID(r), r.PathValue("id"), version); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listTags(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListTags(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) createTag(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" {
		s.fail(w, r, &domain.ValidationError{Field: "name", Code: "required"})
		return
	}
	t, err := s.store.CreateTag(r.Context(), s.ledgerID(r), body.Name, body.Color)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) deleteTag(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteTag(r.Context(), s.ledgerID(r), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func parseDateField(field, value string) error {
	if value == "" {
		return &domain.ValidationError{Field: field, Code: "required"}
	}
	if _, err := cycle.Parse(value); err != nil {
		return &domain.ValidationError{Field: field, Code: "invalid_date"}
	}
	return nil
}

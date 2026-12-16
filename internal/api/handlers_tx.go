package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"duebook/internal/domain"
	"duebook/internal/store"
)

func (s *Server) checkCategoryKind(ctx context.Context, ledgerID, id, kind string) error {
	c, err := s.store.GetCategory(ctx, ledgerID, id)
	if err != nil {
		return err
	}
	if c.Kind != kind {
		return &domain.ValidationError{Field: "category_id", Code: "kind_mismatch"}
	}
	return nil
}

type txBody struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	AccountID   string  `json:"account_id"`
	AmountMinor int64   `json:"amount_minor"`
	CategoryID  *string `json:"category_id"`
	Payee       string  `json:"payee"`
	Note        string  `json:"note"`
	OccurredOn  string  `json:"occurred_on"`
	Status      string  `json:"status"`
}

func (s *Server) createTransaction(w http.ResponseWriter, r *http.Request) {
	var body txBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if body.Kind != "expense" && body.Kind != "income" {
		s.fail(w, r, &domain.ValidationError{Field: "kind", Code: "invalid_kind"})
		return
	}
	if body.AmountMinor <= 0 {
		s.fail(w, r, &domain.ValidationError{Field: "amount_minor", Code: "must_be_positive"})
		return
	}
	if body.AccountID == "" {
		s.fail(w, r, &domain.ValidationError{Field: "account_id", Code: "required"})
		return
	}
	if err := parseDateField("occurred_on", body.OccurredOn); err != nil {
		s.fail(w, r, err)
		return
	}
	if body.CategoryID != nil {
		if err := s.checkCategoryKind(r.Context(), s.ledgerID(r), *body.CategoryID, body.Kind); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	t, created, err := s.store.CreateTransaction(r.Context(), s.ledgerID(r), store.NewTransactionInput{
		ID: body.ID, Kind: body.Kind, AccountID: body.AccountID,
		AmountMinor: body.AmountMinor, CategoryID: body.CategoryID,
		Payee: body.Payee, Note: body.Note, OccurredOn: body.OccurredOn,
		Status: body.Status,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, t.Version)
	if created {
		writeJSON(w, http.StatusCreated, t)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) listTransactions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, next, err := s.store.ListTransactions(r.Context(), s.ledgerID(r), store.TxFilter{
		From: q.Get("from"), To: q.Get("to"), AccountID: q.Get("account_id"),
		CategoryID: q.Get("category_id"), Kind: q.Get("kind"), Status: q.Get("status"),
		Query: q.Get("q"), Cursor: q.Get("cursor"), Limit: limit,
		IncludeVoid:   q.Get("include_void") == "1",
		FxPendingOnly: q.Get("fx_pending") == "1",
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, next)
}

func (s *Server) getTransaction(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.GetTransaction(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, t.Version)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) patchTransaction(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	current, err := s.store.GetTransaction(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var body txBody
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	category := current.CategoryID
	if body.CategoryID != nil {
		if err := s.checkCategoryKind(r.Context(), s.ledgerID(r), *body.CategoryID, current.Kind); err != nil {
			s.fail(w, r, err)
			return
		}
		category = body.CategoryID
	}
	payee := current.Payee
	if strings.TrimSpace(body.Payee) != "" {
		payee = body.Payee
	}
	note := current.Note
	if strings.TrimSpace(body.Note) != "" {
		note = body.Note
	}
	occurredOn := current.OccurredOn
	if body.OccurredOn != "" {
		if err := parseDateField("occurred_on", body.OccurredOn); err != nil {
			s.fail(w, r, err)
			return
		}
		occurredOn = body.OccurredOn
	}
	t, err := s.store.UpdateTransaction(r.Context(), s.ledgerID(r), current.ID,
		category, payee, note, occurredOn, version)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, t.Version)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) deleteTransaction(w http.ResponseWriter, r *http.Request) {
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	if err := s.store.SoftDeleteTransaction(r.Context(), s.ledgerID(r), r.PathValue("id"), version); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) voidTransaction(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.VoidTransaction(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, t.Version)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) restoreTransaction(w http.ResponseWriter, r *http.Request) {
	t, err := s.store.RestoreTransaction(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, t.Version)
	writeJSON(w, http.StatusOK, t)
}

func (s *Server) createTransfer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID            string `json:"id"`
		FromAccountID string `json:"from_account_id"`
		ToAccountID   string `json:"to_account_id"`
		AmountMinor   int64  `json:"amount_minor"`
		OccurredOn    string `json:"occurred_on"`
		Note          string `json:"note"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if body.AmountMinor <= 0 {
		s.fail(w, r, &domain.ValidationError{Field: "amount_minor", Code: "must_be_positive"})
		return
	}
	if err := parseDateField("occurred_on", body.OccurredOn); err != nil {
		s.fail(w, r, err)
		return
	}
	legs, created, err := s.store.CreateTransfer(r.Context(), s.ledgerID(r), store.TransferInput{
		GroupID: body.ID, FromAccountID: body.FromAccountID, ToAccountID: body.ToAccountID,
		AmountMinor: body.AmountMinor, OccurredOn: body.OccurredOn, Note: body.Note,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if !created {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{"data": legs})
}

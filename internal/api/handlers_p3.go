package api

import (
	"net/http"
	"strings"

	"finance-suite/internal/domain"
)

func (s *Server) patchImportRow(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CategoryID *string `json:"category_id"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	category := ""
	if body.CategoryID != nil {
		category = strings.TrimSpace(*body.CategoryID)
	}
	row, err := s.store.UpdateImportRowCategory(r.Context(), s.ledgerID(r),
		r.PathValue("id"), r.PathValue("rowID"), category)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	if !principalOf(r.Context()).Admin {
		writeProblem(w, r, http.StatusForbidden, "forbidden",
			"administrator role required", nil)
		return false
	}
	return true
}

func (s *Server) listAPITokens(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	items, err := s.store.ListAPITokens(r.Context(), s.ledgerID(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) createAPIToken(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Name string `json:"name"`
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
	token, record, err := s.store.CreateAPIToken(r.Context(), s.ledgerID(r), body.Name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": token, "record": record})
}

func (s *Server) revokeAPIToken(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	if err := s.store.RevokeAPIToken(r.Context(), s.ledgerID(r), r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

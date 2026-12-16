package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"finance-suite/internal/domain"
	"finance-suite/internal/importer"
	"finance-suite/internal/store"
)

const maxImportBytes = 8 << 20

func (s *Server) listImports(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := s.store.ListImportBatches(r.Context(), s.ledgerID(r), limit)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeList(w, items, "")
}

func (s *Server) getImport(w http.ResponseWriter, r *http.Request) {
	batch, err := s.store.GetImportBatch(r.Context(), s.ledgerID(r), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := s.store.ImportRows(r.Context(), s.ledgerID(r), batch.ID, 200)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batch": batch, "rows": rows})
}

func (s *Server) previewImport(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxImportBytes); err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "file", Code: "invalid_multipart", Detail: err.Error()})
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "file", Code: "required"})
		return
	}
	defer func() { _ = file.Close() }()
	content, err := io.ReadAll(io.LimitReader(file, maxImportBytes))
	if err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "file", Code: "read_failed"})
		return
	}
	accountID := strings.TrimSpace(r.FormValue("account_id"))
	if accountID == "" {
		s.fail(w, r, &domain.ValidationError{Field: "account_id", Code: "required"})
		return
	}
	account, err := s.store.GetAccount(r.Context(), s.ledgerID(r), accountID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	exponent, err := s.store.CurrencyExponent(r.Context(), account.CurrencyCode)
	if err != nil {
		s.fail(w, r, err)
		return
	}

	override := map[string]string{}
	if raw := r.FormValue("mapping"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &override); err != nil {
			s.fail(w, r, &domain.ValidationError{Field: "mapping", Code: "invalid_json"})
			return
		}
	}
	format := r.FormValue("format")
	parsed, err := importer.Parse(content, format, account.CurrencyCode, exponent, override)
	if err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "file", Code: "parse_failed", Detail: err.Error()})
		return
	}

	rows := make([]store.ImportRowInput, 0, len(parsed.Rows))
	for _, row := range parsed.Rows {
		rows = append(rows, store.ImportRowInput{
			RowNo: row.RowNo, OccurredOn: row.OccurredOn, Kind: row.Kind,
			AmountMinor: row.AmountMinor, CurrencyCode: row.CurrencyCode,
			CategoryKey: row.CategoryKey, Payee: row.Payee, Note: row.Note,
			ExternalID: row.ExternalID, Fingerprint: row.Fingerprint,
			RawJSON: row.RawJSON, Valid: row.Valid, Error: row.Error,
		})
	}
	mappingJSON, _ := json.Marshal(parsed.Mapping)
	sum := sha256.Sum256(content)
	batch, saved, err := s.store.CreateImportBatch(r.Context(), s.ledgerID(r), store.ImportBatchInput{
		Filename: header.Filename, Format: parsed.Format, Encoding: parsed.Encoding,
		AccountID: accountID, FileHash: hex.EncodeToString(sum[:]),
		MappingJSON: string(mappingJSON), Rows: rows,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"batch": batch, "rows": saved, "mapping": parsed.Mapping,
		"headers": parsed.Headers, "format": parsed.Format,
		"encoding": parsed.Encoding, "skipped": parsed.Skipped,
	})
}

func (s *Server) commitImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DefaultCategoryID string `json:"default_category_id"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &body); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if body.DefaultCategoryID != "" {
		if _, err := s.store.GetCategory(r.Context(), s.ledgerID(r), body.DefaultCategoryID); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	result, err := s.store.CommitImportBatch(r.Context(), s.ledgerID(r), r.PathValue("id"), body.DefaultCategoryID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"finance-suite/internal/domain"
)

// ImportRowInput is one parsed line supplied by the importer.
type ImportRowInput struct {
	RowNo        int
	OccurredOn   string
	Kind         string
	AmountMinor  int64
	CurrencyCode string
	CategoryID   string
	CategoryKey  string
	Payee        string
	Note         string
	ExternalID   string
	Fingerprint  string
	RawJSON      string
	Valid        bool
	Error        string
}

// ImportBatchInput describes a preview upload.
type ImportBatchInput struct {
	Filename    string
	Format      string
	Encoding    string
	AccountID   string
	FileHash    string
	MappingJSON string
	Rows        []ImportRowInput
}

// CreateImportBatch stores parsed rows and marks duplicates.
func (s *Store) CreateImportBatch(ctx context.Context, ledgerID string, in ImportBatchInput) (domain.ImportBatch, []domain.ImportRow, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ImportBatch{}, nil, fmt.Errorf("begin import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	batchID := domain.NewID()
	now := domain.Now()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO import_batches(id, ledger_id, filename, format, account_id, file_hash,
			encoding, row_total, status, mapping_json, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'preview', ?, ?)`,
		batchID, ledgerID, in.Filename, in.Format, in.AccountID, in.FileHash,
		in.Encoding, len(in.Rows), in.MappingJSON, now); err != nil {
		return domain.ImportBatch{}, nil, fmt.Errorf("insert batch: %w", err)
	}

	seenExternal := make(map[string]bool, len(in.Rows))
	seenFingerprint := make(map[string]bool, len(in.Rows))
	keys, err := s.categoryKeysQ(ctx, tx, ledgerID)
	if err != nil {
		return domain.ImportBatch{}, nil, err
	}
	rows := make([]domain.ImportRow, 0, len(in.Rows))
	counts := map[string]int{"ok": 0, "duplicate": 0, "invalid": 0}

	for _, row := range in.Rows {
		status := "ok"
		reason := ""
		switch {
		case !row.Valid:
			status, reason = "invalid", row.Error
		case row.ExternalID != "" && seenExternal[row.ExternalID]:
			status, reason = "duplicate", "duplicate in file"
		case row.ExternalID != "" && s.externalIDExists(ctx, tx, ledgerID, row.ExternalID):
			status, reason = "duplicate", "external id already imported"
		case row.Fingerprint != "" && seenFingerprint[row.Fingerprint]:
			status, reason = "duplicate", "duplicate in file"
		case row.Fingerprint != "":
			exists, ferr := s.fingerprintExists(ctx, tx, ledgerID, row)
			if ferr != nil {
				return domain.ImportBatch{}, nil, ferr
			}
			if exists {
				status, reason = "duplicate", "same date, amount and payee already recorded"
			}
		}
		counts[status]++
		if row.ExternalID != "" {
			seenExternal[row.ExternalID] = true
		}
		if row.Fingerprint != "" {
			seenFingerprint[row.Fingerprint] = true
		}

		rowID := domain.NewID()
		categoryID := row.CategoryID
		if categoryID == "" && row.CategoryKey != "" {
			categoryID = keys[row.CategoryKey]
		}
		var category any
		if categoryID != "" {
			category = categoryID
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO import_rows(id, batch_id, row_no, occurred_on, kind, amount_minor,
				currency_code, category_id, payee, note, external_id, fingerprint,
				status, error, raw_json)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rowID, batchID, row.RowNo, row.OccurredOn, row.Kind, row.AmountMinor,
			row.CurrencyCode, category, row.Payee, row.Note, row.ExternalID,
			row.Fingerprint, status, reason, row.RawJSON); err != nil {
			return domain.ImportBatch{}, nil, fmt.Errorf("insert import row: %w", err)
		}
		rows = append(rows, domain.ImportRow{
			ID: rowID, RowNo: row.RowNo, OccurredOn: row.OccurredOn, Kind: row.Kind,
			AmountMinor: row.AmountMinor, CurrencyCode: row.CurrencyCode,
			CategoryID: nilIfEmpty(categoryID), Payee: row.Payee, Note: row.Note,
			ExternalID: row.ExternalID, Status: status, Error: reason,
		})
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE import_batches SET row_ok = ?, row_duplicate = ?, row_invalid = ?
		 WHERE id = ?`, counts["ok"], counts["duplicate"], counts["invalid"], batchID); err != nil {
		return domain.ImportBatch{}, nil, fmt.Errorf("update batch counts: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return domain.ImportBatch{}, nil, fmt.Errorf("commit import: %w", err)
	}
	batch, err := s.GetImportBatch(ctx, ledgerID, batchID)
	if err != nil {
		return domain.ImportBatch{}, nil, err
	}
	return batch, rows, nil
}

func (s *Store) externalIDExists(ctx context.Context, q querier, ledgerID, externalID string) bool {
	var n int
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM transactions WHERE ledger_id = ? AND external_id = ?
		   AND deleted_at IS NULL`, ledgerID, externalID).Scan(&n); err != nil {
		return false
	}
	return n > 0
}

func (s *Store) fingerprintExists(ctx context.Context, q querier, ledgerID string, row ImportRowInput) (bool, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT payee FROM transactions WHERE ledger_id = ? AND occurred_on = ?
		   AND kind = ? AND amount_minor = ? AND deleted_at IS NULL`,
		ledgerID, row.OccurredOn, row.Kind, row.AmountMinor)
	if err != nil {
		return false, fmt.Errorf("load fingerprint candidates: %w", err)
	}
	defer func() { _ = rows.Close() }()
	target := normalizePayee(row.Payee)
	for rows.Next() {
		var payee string
		if err := rows.Scan(&payee); err != nil {
			return false, fmt.Errorf("scan fingerprint candidate: %w", err)
		}
		if normalizePayee(payee) == target {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate fingerprint candidates: %w", err)
	}
	return false, nil
}

// categoryKeysQ maps semantic system keys to category IDs inside one ledger.
func (s *Store) categoryKeysQ(ctx context.Context, q querier, ledgerID string) (map[string]string, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT system_key, id FROM categories
		 WHERE ledger_id = ? AND system_key <> '' AND deleted_at IS NULL`, ledgerID)
	if err != nil {
		return nil, fmt.Errorf("load category keys: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]string, 12)
	for rows.Next() {
		var key, id string
		if err := rows.Scan(&key, &id); err != nil {
			return nil, fmt.Errorf("scan category key: %w", err)
		}
		out[key] = id
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate category keys: %w", err)
	}
	return out, nil
}

func normalizePayee(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), "")
}

// GetImportBatch loads a batch and its rows.
func (s *Store) GetImportBatch(ctx context.Context, ledgerID, id string) (domain.ImportBatch, error) {
	var b domain.ImportBatch
	var committed sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, filename, format, encoding, row_total, row_ok, row_duplicate,
			row_invalid, status, created_at, committed_at
		 FROM import_batches WHERE ledger_id = ? AND id = ?`, ledgerID, id).
		Scan(&b.ID, &b.Filename, &b.Format, &b.Encoding, &b.RowTotal, &b.RowOK,
			&b.RowDuplicate, &b.RowInvalid, &b.Status, &b.CreatedAt, &committed)
	if errors.Is(err, sql.ErrNoRows) {
		return b, &domain.NotFoundError{Entity: "import_batch", ID: id}
	}
	if err != nil {
		return b, fmt.Errorf("get import batch: %w", err)
	}
	if committed.Valid {
		v := committed.String
		b.CommittedAt = &v
	}
	return b, nil
}

// ListImportBatches returns recent uploads.
func (s *Store) ListImportBatches(ctx context.Context, ledgerID string, limit int) ([]domain.ImportBatch, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, filename, format, encoding, row_total, row_ok, row_duplicate,
			row_invalid, status, created_at, committed_at
		 FROM import_batches WHERE ledger_id = ? ORDER BY created_at DESC LIMIT ?`,
		ledgerID, limit)
	if err != nil {
		return nil, fmt.Errorf("list import batches: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.ImportBatch, 0, limit)
	for rows.Next() {
		var b domain.ImportBatch
		var committed sql.NullString
		if err := rows.Scan(&b.ID, &b.Filename, &b.Format, &b.Encoding, &b.RowTotal,
			&b.RowOK, &b.RowDuplicate, &b.RowInvalid, &b.Status, &b.CreatedAt,
			&committed); err != nil {
			return nil, fmt.Errorf("scan import batch: %w", err)
		}
		if committed.Valid {
			v := committed.String
			b.CommittedAt = &v
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate import batches: %w", err)
	}
	return out, nil
}

// ImportRows returns the parsed rows of a batch.
func (s *Store) ImportRows(ctx context.Context, ledgerID, batchID string, limit int) ([]domain.ImportRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.row_no, r.occurred_on, r.kind, r.amount_minor, r.currency_code,
			r.category_id, r.payee, r.note, r.external_id, r.status, r.error
		 FROM import_rows r JOIN import_batches b ON b.id = r.batch_id
		 WHERE b.ledger_id = ? AND r.batch_id = ? ORDER BY r.row_no LIMIT ?`,
		ledgerID, batchID, limit)
	if err != nil {
		return nil, fmt.Errorf("list import rows: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.ImportRow, 0, limit)
	for rows.Next() {
		var r domain.ImportRow
		var category sql.NullString
		if err := rows.Scan(&r.ID, &r.RowNo, &r.OccurredOn, &r.Kind, &r.AmountMinor,
			&r.CurrencyCode, &category, &r.Payee, &r.Note, &r.ExternalID,
			&r.Status, &r.Error); err != nil {
			return nil, fmt.Errorf("scan import row: %w", err)
		}
		r.CategoryID = nilIfEmpty(category.String)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate import rows: %w", err)
	}
	return out, nil
}

// CommitImportBatch writes all valid rows as transactions exactly once.
func (s *Store) CommitImportBatch(ctx context.Context, ledgerID, batchID, defaultCategory string) (domain.ImportCommit, error) {
	batch, err := s.GetImportBatch(ctx, ledgerID, batchID)
	if err != nil {
		return domain.ImportCommit{}, err
	}
	if batch.Status == "committed" {
		return domain.ImportCommit{BatchID: batchID, Imported: batch.RowOK,
			Duplicates: batch.RowDuplicate, Failed: batch.RowInvalid}, nil
	}

	var accountID, accountCurrency string
	if err := s.db.QueryRowContext(ctx,
		`SELECT account_id, currency_code FROM import_batches b
		 JOIN accounts a ON a.id = b.account_id
		 WHERE b.ledger_id = ? AND b.id = ?`, ledgerID, batchID).
		Scan(&accountID, &accountCurrency); err != nil {
		return domain.ImportCommit{}, fmt.Errorf("load import account: %w", err)
	}

	type pendingRow struct {
		id          string
		occurredOn  string
		kind        string
		amountMinor int64
		categoryID  sql.NullString
		payee       string
		note        string
		externalID  string
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, occurred_on, kind, amount_minor, category_id, payee, note, external_id
		 FROM import_rows WHERE batch_id = ? AND status = 'ok' ORDER BY row_no`, batchID)
	if err != nil {
		return domain.ImportCommit{}, fmt.Errorf("load import rows: %w", err)
	}
	pending := make([]pendingRow, 0, batch.RowOK)
	for rows.Next() {
		var p pendingRow
		if err := rows.Scan(&p.id, &p.occurredOn, &p.kind, &p.amountMinor,
			&p.categoryID, &p.payee, &p.note, &p.externalID); err != nil {
			_ = rows.Close()
			return domain.ImportCommit{}, fmt.Errorf("scan import row: %w", err)
		}
		pending = append(pending, p)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return domain.ImportCommit{}, fmt.Errorf("iterate import rows: %w", err)
	}
	_ = rows.Close()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ImportCommit{}, fmt.Errorf("begin commit import: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	result := domain.ImportCommit{BatchID: batchID, Duplicates: batch.RowDuplicate, Failed: batch.RowInvalid}
	now := domain.Now()
	for _, p := range pending {
		if p.externalID != "" && s.externalIDExists(ctx, tx, ledgerID, p.externalID) {
			if _, err := tx.ExecContext(ctx,
				`UPDATE import_rows SET status = 'duplicate', error = 'already imported'
				 WHERE id = ?`, p.id); err != nil {
				return domain.ImportCommit{}, fmt.Errorf("mark duplicate row: %w", err)
			}
			result.Duplicates++
			continue
		}
		rate, fxDate, base, convErr := s.conversion(ctx, tx, ledgerID, accountCurrency,
			p.occurredOn, p.amountMinor, true)
		pendingFX := false
		switch {
		case errors.Is(convErr, ErrFXMissing):
			pendingFX = true
			rate, fxDate, base = "", p.occurredOn, 0
		case convErr != nil:
			return domain.ImportCommit{}, convErr
		}
		categoryID := defaultCategory
		if p.categoryID.Valid && p.categoryID.String != "" {
			categoryID = p.categoryID.String
		}
		var category any
		if categoryID != "" {
			category = categoryID
		}
		var external any
		if p.externalID != "" {
			external = p.externalID
		}
		txID := domain.NewID()
		res, err := tx.ExecContext(ctx,
			`INSERT INTO transactions(id, ledger_id, kind, account_id, amount_minor,
				currency_code, fx_rate, fx_date, base_amount_minor, fx_pending, category_id,
				external_id, payee, note, occurred_on, status, created_by, created_at, updated_at, version)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'posted', 'import', ?, ?, 1)
			 ON CONFLICT DO NOTHING`,
			txID, ledgerID, p.kind, accountID, p.amountMinor, accountCurrency,
			rate, fxDate, base, boolInt(pendingFX), category, external, p.payee, p.note,
			p.occurredOn, now, now)
		if err != nil {
			return domain.ImportCommit{}, fmt.Errorf("insert imported transaction: %w", err)
		}
		if n, _ := res.RowsAffected(); n == 0 {
			result.Duplicates++
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE import_rows SET transaction_id = ? WHERE id = ?`, txID, p.id); err != nil {
			return domain.ImportCommit{}, fmt.Errorf("link imported row: %w", err)
		}
		if err := adjustBalanceQ(ctx, tx, accountID, txBalanceDelta(p.kind, "", p.amountMinor)); err != nil {
			return domain.ImportCommit{}, err
		}
		if err := applyTxRollupQ(ctx, tx, ledgerID, domain.Transaction{
			Kind: p.kind, Status: "posted", FxPending: pendingFX,
			BaseAmountMinor: base, OccurredOn: p.occurredOn,
		}, 1); err != nil {
			return domain.ImportCommit{}, err
		}
		result.Imported++
	}

	if _, err := tx.ExecContext(ctx,
		`UPDATE import_batches SET status = 'committed', committed_at = ?,
			row_ok = ?, row_duplicate = ? WHERE id = ?`,
		now, result.Imported, result.Duplicates, batchID); err != nil {
		return domain.ImportCommit{}, fmt.Errorf("update batch status: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return domain.ImportCommit{}, fmt.Errorf("commit import batch: %w", err)
	}
	return result, nil
}

func nilIfEmpty(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// UpdateImportRowCategory changes the category of a row while the batch is in preview.
func (s *Store) UpdateImportRowCategory(ctx context.Context, ledgerID, batchID, rowID, categoryID string) (domain.ImportRow, error) {
	var status string
	if err := s.db.QueryRowContext(ctx,
		`SELECT status FROM import_batches WHERE ledger_id = ? AND id = ?`,
		ledgerID, batchID).Scan(&status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ImportRow{}, &domain.NotFoundError{Entity: "import_batch", ID: batchID}
		}
		return domain.ImportRow{}, fmt.Errorf("load import batch: %w", err)
	}
	if status != "preview" {
		return domain.ImportRow{}, &domain.ConflictError{Code: "import_already_committed"}
	}

	var kind string
	if err := s.db.QueryRowContext(ctx,
		`SELECT kind FROM import_rows WHERE batch_id = ? AND id = ?`, batchID, rowID).Scan(&kind); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ImportRow{}, &domain.NotFoundError{Entity: "import_row", ID: rowID}
		}
		return domain.ImportRow{}, fmt.Errorf("load import row: %w", err)
	}
	if categoryID != "" {
		var categoryKind string
		if err := s.db.QueryRowContext(ctx,
			`SELECT kind FROM categories WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
			ledgerID, categoryID).Scan(&categoryKind); err != nil {
			return domain.ImportRow{}, &domain.ValidationError{Field: "category_id", Code: "unknown_category"}
		}
		if categoryKind != kind {
			return domain.ImportRow{}, &domain.ValidationError{Field: "category_id", Code: "kind_mismatch"}
		}
	}
	var category any
	if categoryID != "" {
		category = categoryID
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE import_rows SET category_id = ? WHERE batch_id = ? AND id = ?`,
		category, batchID, rowID); err != nil {
		return domain.ImportRow{}, fmt.Errorf("update import row: %w", err)
	}
	rows, err := s.ImportRows(ctx, ledgerID, batchID, 500)
	if err != nil {
		return domain.ImportRow{}, err
	}
	for _, row := range rows {
		if row.ID == rowID {
			return row, nil
		}
	}
	return domain.ImportRow{}, &domain.NotFoundError{Entity: "import_row", ID: rowID}
}

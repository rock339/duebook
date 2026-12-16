package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"duebook/internal/domain"
)

// PostInput lets the user confirm an occurrence with optional overrides.
type PostInput struct {
	AccountID   string
	AmountMinor int64
	OccurredOn  string
}

// OccurrenceFilter narrows an occurrence query.
type OccurrenceFilter struct {
	From       string
	To         string
	Status     string
	SourceType string
	SourceID   string
}

// ListOccurrences returns planned and posted charges in a date range.
func (s *Store) ListOccurrences(ctx context.Context, ledgerID string, f OccurrenceFilter) ([]domain.Occurrence, error) {
	var sb strings.Builder
	sb.WriteString(`SELECT id, ledger_id, source_type, source_id, due_date, amount_minor,
		currency_code, fx_rate, fx_date, base_amount_minor, price_version_id, status,
		transaction_id, version FROM occurrences WHERE ledger_id = ?`)
	args := []any{ledgerID}
	if f.From != "" {
		sb.WriteString(" AND due_date >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		sb.WriteString(" AND due_date <= ?")
		args = append(args, f.To)
	}
	if f.Status != "" {
		sb.WriteString(" AND status = ?")
		args = append(args, f.Status)
	}
	if f.SourceType != "" {
		sb.WriteString(" AND source_type = ?")
		args = append(args, f.SourceType)
	}
	if f.SourceID != "" {
		sb.WriteString(" AND source_id = ?")
		args = append(args, f.SourceID)
	}
	sb.WriteString(" ORDER BY due_date, source_id")

	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("list occurrences: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Occurrence, 0, 32)
	for rows.Next() {
		o, err := scanOccurrence(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan occurrence: %w", err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate occurrences: %w", err)
	}
	return out, nil
}

// GetOccurrence loads one occurrence.
func (s *Store) GetOccurrence(ctx context.Context, ledgerID, id string) (domain.Occurrence, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, ledger_id, source_type, source_id, due_date, amount_minor,
			currency_code, fx_rate, fx_date, base_amount_minor, price_version_id, status,
			transaction_id, version FROM occurrences WHERE ledger_id = ? AND id = ?`,
		ledgerID, id)
	o, err := scanOccurrence(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return o, &domain.NotFoundError{Entity: "occurrence", ID: id}
	}
	if err != nil {
		return o, fmt.Errorf("get occurrence: %w", err)
	}
	return o, nil
}

func scanOccurrence(scan func(...any) error) (domain.Occurrence, error) {
	var o domain.Occurrence
	var pv, txID sql.NullString
	err := scan(&o.ID, &o.LedgerID, &o.SourceType, &o.SourceID, &o.DueDate,
		&o.AmountMinor, &o.CurrencyCode, &o.FxRate, &o.FxDate, &o.BaseAmountMinor,
		&pv, &o.Status, &txID, &o.Version)
	if pv.Valid {
		v := pv.String
		o.PriceVersionID = &v
	}
	if txID.Valid {
		v := txID.String
		o.TransactionID = &v
	}
	return o, err
}

// PostOccurrence turns a planned charge into a ledger transaction exactly once.
// Repeating the call returns the original transaction with created=false.
func (s *Store) PostOccurrence(ctx context.Context, ledgerID, occID string, in PostInput) (domain.Occurrence, domain.Transaction, bool, error) {
	occ, err := s.GetOccurrence(ctx, ledgerID, occID)
	if err != nil {
		return occ, domain.Transaction{}, false, err
	}
	if occ.Status == "posted" {
		t, terr := s.transactionForOccurrence(ctx, ledgerID, occID)
		return occ, t, false, terr
	}
	if occ.Status != "planned" && occ.Status != "pending_confirmation" && occ.Status != "missed" {
		return occ, domain.Transaction{}, false, &domain.ConflictError{
			Code: "occurrence_" + occ.Status, Message: "occurrence cannot be posted from status " + occ.Status,
		}
	}
	if occ.SourceType != "subscription" {
		return occ, domain.Transaction{}, false, &domain.ConflictError{Code: "unsupported_source"}
	}

	var subAccount, subCategory, subCurrency string
	err = s.db.QueryRowContext(ctx,
		`SELECT account_id, category_id, currency_code FROM subscriptions WHERE id = ? AND ledger_id = ?`,
		occ.SourceID, ledgerID).Scan(&subAccount, &subCategory, &subCurrency)
	if errors.Is(err, sql.ErrNoRows) {
		return occ, domain.Transaction{}, false, &domain.NotFoundError{Entity: "subscription", ID: occ.SourceID}
	}
	if err != nil {
		return occ, domain.Transaction{}, false, fmt.Errorf("load subscription for posting: %w", err)
	}

	accountID := subAccount
	if in.AccountID != "" {
		accountID = in.AccountID
	}
	var accountCurrency string
	if err := s.db.QueryRowContext(ctx,
		`SELECT currency_code FROM accounts WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
		ledgerID, accountID).Scan(&accountCurrency); err != nil {
		return occ, domain.Transaction{}, false, &domain.ValidationError{Field: "account_id", Code: "unknown_account"}
	}
	if accountCurrency != occ.CurrencyCode {
		return occ, domain.Transaction{}, false, &domain.ValidationError{
			Field: "account_id", Code: "account_currency_mismatch",
			Detail: "payment account currency must match the charge currency",
		}
	}

	amount := occ.AmountMinor
	if in.AmountMinor > 0 {
		amount = in.AmountMinor
	}
	occurredOn := occ.DueDate
	if in.OccurredOn != "" {
		occurredOn = in.OccurredOn
	}
	rate, fxDate, base, convErr := s.conversion(ctx, s.db, ledgerID, occ.CurrencyCode, occurredOn, amount, true)
	pending := false
	switch {
	case errors.Is(convErr, ErrFXMissing):
		pending = true
		rate, fxDate, base = "", occurredOn, 0
	case convErr != nil:
		return occ, domain.Transaction{}, false, convErr
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return occ, domain.Transaction{}, false, fmt.Errorf("begin posting: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	txID := domain.NewID()
	now := domain.Now()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO transactions(id, ledger_id, kind, account_id, amount_minor, currency_code,
			fx_rate, fx_date, base_amount_minor, fx_pending, category_id, occurrence_id, payee, note,
			occurred_on, status, created_by, created_at, updated_at, version)
		 VALUES (?, ?, 'expense', ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '', ?, 'posted',
			'subscription', ?, ?, 1)
		 ON CONFLICT DO NOTHING`,
		txID, ledgerID, accountID, amount, occ.CurrencyCode, rate, fxDate, base, boolInt(pending),
		subCategory, occID, occurredOn, now, now)
	if err != nil {
		return occ, domain.Transaction{}, false, fmt.Errorf("insert subscription transaction: %w", err)
	}
	created, _ := res.RowsAffected()
	if created == 0 {
		// The unique occurrence index already had a row; release the connection
		// before reading the existing transaction back.
		_ = tx.Rollback()
		t, terr := s.transactionForOccurrence(ctx, ledgerID, occID)
		if terr != nil {
			return occ, domain.Transaction{}, false, terr
		}
		return occ, t, false, nil
	}

	if _, err = tx.ExecContext(ctx,
		`UPDATE occurrences SET status = 'posted', transaction_id = ?, updated_at = ?,
			version = version + 1 WHERE id = ?`, txID, now, occID); err != nil {
		return occ, domain.Transaction{}, false, fmt.Errorf("mark occurrence posted: %w", err)
	}
	if err := adjustBalanceQ(ctx, tx, accountID, -amount); err != nil {
		return occ, domain.Transaction{}, false, err
	}
	if err := applyTxRollupQ(ctx, tx, ledgerID, domain.Transaction{
		Kind: "expense", Status: "posted", FxPending: pending,
		BaseAmountMinor: base, OccurredOn: occurredOn,
	}, 1); err != nil {
		return occ, domain.Transaction{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return occ, domain.Transaction{}, false, fmt.Errorf("commit posting: %w", err)
	}
	updated, err := s.GetOccurrence(ctx, ledgerID, occID)
	if err != nil {
		return occ, domain.Transaction{}, false, err
	}
	t, err := s.GetTransaction(ctx, ledgerID, txID)
	return updated, t, true, err
}

func (s *Store) transactionForOccurrence(ctx context.Context, ledgerID, occID string) (domain.Transaction, error) {
	var id string
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM transactions WHERE ledger_id = ? AND occurrence_id = ?
		   AND status <> 'void' LIMIT 1`, ledgerID, occID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Transaction{}, &domain.NotFoundError{Entity: "transaction", ID: occID}
	}
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("find occurrence transaction: %w", err)
	}
	return s.GetTransaction(ctx, ledgerID, id)
}

// SkipOccurrence marks a planned charge as skipped.
func (s *Store) SkipOccurrence(ctx context.Context, ledgerID, id string) (domain.Occurrence, error) {
	occ, err := s.GetOccurrence(ctx, ledgerID, id)
	if err != nil {
		return occ, err
	}
	if occ.Status == "skipped" {
		return occ, nil
	}
	if occ.Status != "planned" && occ.Status != "pending_confirmation" {
		return occ, &domain.ConflictError{Code: "occurrence_" + occ.Status}
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE occurrences SET status = 'skipped', updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND status IN ('planned','pending_confirmation')`,
		domain.Now(), ledgerID, id); err != nil {
		return occ, fmt.Errorf("skip occurrence: %w", err)
	}
	return s.GetOccurrence(ctx, ledgerID, id)
}

// UnpostOccurrence voids the linked transaction and returns the charge to planned.
func (s *Store) UnpostOccurrence(ctx context.Context, ledgerID, id string) (domain.Occurrence, error) {
	occ, err := s.GetOccurrence(ctx, ledgerID, id)
	if err != nil {
		return occ, err
	}
	if occ.Status != "posted" {
		return occ, &domain.ConflictError{Code: "occurrence_not_posted"}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return occ, fmt.Errorf("begin unpost: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	linked, linkErr := scanTransaction(func(dest ...any) error {
		return tx.QueryRowContext(ctx,
			"SELECT "+txColumns+` FROM transactions
			 WHERE ledger_id = ? AND occurrence_id = ? AND status <> 'void'
			 ORDER BY created_at DESC LIMIT 1`, ledgerID, id).Scan(dest...)
	})
	if linkErr != nil && !errors.Is(linkErr, sql.ErrNoRows) {
		return occ, fmt.Errorf("load occurrence transaction: %w", linkErr)
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE transactions SET status = 'void', updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND occurrence_id = ? AND status <> 'void'`,
		domain.Now(), ledgerID, id); err != nil {
		return occ, fmt.Errorf("void occurrence transaction: %w", err)
	}
	if linkErr == nil {
		if err := adjustBalanceQ(ctx, tx, linked.AccountID,
			-txBalanceDelta(linked.Kind, deref(linked.TransferDirection), linked.AmountMinor)); err != nil {
			return occ, err
		}
		if err := applyTxRollupQ(ctx, tx, ledgerID, linked, -1); err != nil {
			return occ, err
		}
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE occurrences SET status = 'planned', transaction_id = NULL,
			updated_at = ?, version = version + 1 WHERE id = ?`, domain.Now(), id); err != nil {
		return occ, fmt.Errorf("reopen occurrence: %w", err)
	}
	if err = tx.Commit(); err != nil {
		return occ, fmt.Errorf("commit unpost: %w", err)
	}
	return s.GetOccurrence(ctx, ledgerID, id)
}

// CalendarDay aggregates charges for one date.
type CalendarDay struct {
	Date           string              `json:"date"`
	Count          int                 `json:"count"`
	BaseTotalMinor int64               `json:"base_total_minor"`
	Items          []domain.Occurrence `json:"items"`
}

// CalendarMonth groups occurrences by day for a YYYY-MM month.
func (s *Store) CalendarMonth(ctx context.Context, ledgerID, month string) ([]CalendarDay, error) {
	from, to := monthBounds(month)
	items, err := s.ListOccurrences(ctx, ledgerID, OccurrenceFilter{From: from, To: to})
	if err != nil {
		return nil, err
	}
	byDate := make(map[string]*CalendarDay, 31)
	order := make([]string, 0, 31)
	for _, o := range items {
		// Skipped and voided occurrences no longer represent an expected or
		// actual charge; including them would inflate both count and total.
		if o.Status == "skipped" || o.Status == "void" {
			continue
		}
		day, ok := byDate[o.DueDate]
		if !ok {
			day = &CalendarDay{Date: o.DueDate, Items: []domain.Occurrence{}}
			byDate[o.DueDate] = day
			order = append(order, o.DueDate)
		}
		day.Count++
		day.BaseTotalMinor += o.BaseAmountMinor
		day.Items = append(day.Items, o)
	}
	out := make([]CalendarDay, 0, len(order))
	for _, d := range order {
		out = append(out, *byDate[d])
	}
	return out, nil
}

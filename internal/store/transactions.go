package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"duebook/internal/cycle"
	"duebook/internal/domain"
	"duebook/internal/money"
)

// querier is implemented by both *sql.DB and *sql.Tx.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// NewTransactionInput is the API-facing input for a manual transaction.
type NewTransactionInput struct {
	ID          string
	Kind        string
	AccountID   string
	AmountMinor int64
	CategoryID  *string
	Payee       string
	Note        string
	OccurredOn  string
	Status      string
	CreatedBy   string
}

// ErrFXMissing means no usable rate exists; callers may store a pending row.
var ErrFXMissing = errors.New("fx rate missing")

// TxFilter narrows a transaction list query.
type TxFilter struct {
	From          string
	To            string
	AccountID     string
	CategoryID    string
	Kind          string
	Status        string
	Query         string
	Cursor        string
	Limit         int
	IncludeVoid   bool
	FxPendingOnly bool
}

const txColumns = `id, ledger_id, kind, account_id, amount_minor, currency_code,
	fx_rate, fx_date, base_amount_minor, fx_pending, category_id, transfer_group_id,
	transfer_peer_id, transfer_direction, occurrence_id, external_id, payee, note,
	occurred_on, status, created_by, created_at, updated_at, version`

func scanTransaction(scan func(...any) error) (domain.Transaction, error) {
	var t domain.Transaction
	var category, group, peer, direction, occurrence, external sql.NullString
	var fxPending int
	err := scan(&t.ID, &t.LedgerID, &t.Kind, &t.AccountID, &t.AmountMinor,
		&t.CurrencyCode, &t.FxRate, &t.FxDate, &t.BaseAmountMinor, &fxPending, &category,
		&group, &peer, &direction, &occurrence, &external, &t.Payee, &t.Note,
		&t.OccurredOn, &t.Status, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt, &t.Version)
	t.FxPending = fxPending == 1
	if category.Valid {
		v := category.String
		t.CategoryID = &v
	}
	if group.Valid {
		v := group.String
		t.TransferGroupID = &v
	}
	if peer.Valid {
		v := peer.String
		t.TransferPeerID = &v
	}
	if direction.Valid {
		v := direction.String
		t.TransferDirection = &v
	}
	if occurrence.Valid {
		v := occurrence.String
		t.OccurrenceID = &v
	}
	if external.Valid {
		v := external.String
		t.ExternalID = &v
	}
	return t, err
}

// conversion resolves the rate and computes the base amount for a currency.
func (s *Store) conversion(ctx context.Context, q querier, ledgerID, currency, date string, amount int64, strict bool) (string, string, int64, error) {
	var baseCurrency string
	if err := q.QueryRowContext(ctx,
		"SELECT base_currency FROM ledgers WHERE id = ?", ledgerID).Scan(&baseCurrency); err != nil {
		return "", "", 0, fmt.Errorf("load ledger base currency: %w", err)
	}
	baseExp, err := currencyExponentQ(ctx, q, baseCurrency)
	if err != nil {
		return "", "", 0, err
	}
	exp, err := currencyExponentQ(ctx, q, currency)
	if err != nil {
		return "", "", 0, err
	}
	if currency == baseCurrency {
		return "1", date, amount, nil
	}

	rate, rateDate, err := fxRateQ(ctx, q, baseCurrency, currency, date, strict)
	if err != nil {
		return "", "", 0, err
	}
	base, err := money.Convert(amount, exp, baseExp, rate)
	if err != nil {
		return "", "", 0, &domain.ValidationError{Field: "amount_minor", Code: "fx_conversion_failed", Detail: err.Error()}
	}
	return rate, rateDate, base, nil
}

// fxCache memoizes a ledger's base currency, base exponent and per-currency
// exponents so repeated conversions in a loop avoid re-querying constant
// metadata. The fx rate is still resolved per date, as it legitimately varies.
type fxCache struct {
	baseCurrency string
	baseExp      int
	exps         map[string]int
}

func (s *Store) newFxCache(ctx context.Context, q querier, ledgerID string) (*fxCache, error) {
	fc := &fxCache{exps: map[string]int{}}
	if err := q.QueryRowContext(ctx,
		"SELECT base_currency FROM ledgers WHERE id = ?", ledgerID).Scan(&fc.baseCurrency); err != nil {
		return nil, fmt.Errorf("load ledger base currency: %w", err)
	}
	baseExp, err := currencyExponentQ(ctx, q, fc.baseCurrency)
	if err != nil {
		return nil, err
	}
	fc.baseExp = baseExp
	fc.exps[fc.baseCurrency] = baseExp
	return fc, nil
}

// convert mirrors conversion but reuses cached base currency and exponents.
func (fc *fxCache) convert(ctx context.Context, q querier, currency, date string, amount int64, strict bool) (string, string, int64, error) {
	if currency == fc.baseCurrency {
		return "1", date, amount, nil
	}
	exp, ok := fc.exps[currency]
	if !ok {
		var err error
		exp, err = currencyExponentQ(ctx, q, currency)
		if err != nil {
			return "", "", 0, err
		}
		fc.exps[currency] = exp
	}
	rate, rateDate, err := fxRateQ(ctx, q, fc.baseCurrency, currency, date, strict)
	if err != nil {
		return "", "", 0, err
	}
	base, err := money.Convert(amount, exp, fc.baseExp, rate)
	if err != nil {
		return "", "", 0, &domain.ValidationError{Field: "amount_minor", Code: "fx_conversion_failed", Detail: err.Error()}
	}
	return rate, rateDate, base, nil
}

func currencyExponentQ(ctx context.Context, q querier, code string) (int, error) {
	var exp int
	err := q.QueryRowContext(ctx, "SELECT exponent FROM currencies WHERE code = ?", code).Scan(&exp)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, &domain.ValidationError{Field: "currency_code", Code: "unknown_currency", Detail: code}
	}
	if err != nil {
		return 0, fmt.Errorf("load currency exponent: %w", err)
	}
	return exp, nil
}

func fxRateQ(ctx context.Context, q querier, base, quote, date string, strict bool) (string, string, error) {
	var rate, rateDate string
	err := q.QueryRowContext(ctx,
		`SELECT rate, rate_date FROM fx_rates
		 WHERE base_currency = ? AND quote_currency = ? AND rate_date <= ?
		 ORDER BY rate_date DESC LIMIT 1`, base, quote, date).Scan(&rate, &rateDate)
	if errors.Is(err, sql.ErrNoRows) {
		if strict {
			return "", "", fmt.Errorf("%w: %s/%s on or before %s", ErrFXMissing, base, quote, date)
		}
		// Prediction may run before any rate exists; fall back to the earliest row.
		err = q.QueryRowContext(ctx,
			`SELECT rate, rate_date FROM fx_rates
			 WHERE base_currency = ? AND quote_currency = ? ORDER BY rate_date ASC LIMIT 1`,
			base, quote).Scan(&rate, &rateDate)
		if errors.Is(err, sql.ErrNoRows) {
			return "", "", &domain.ValidationError{Field: "fx_rate", Code: "fx_rate_missing"}
		}
	}
	if err != nil {
		return "", "", fmt.Errorf("load fx rate: %w", err)
	}
	if strict {
		got, perr := time.Parse("2006-01-02", rateDate)
		want, werr := time.Parse("2006-01-02", date)
		if perr == nil && werr == nil && want.Sub(got) > 7*24*time.Hour {
			return "", "", fmt.Errorf("%w: latest rate for %s is from %s", ErrFXMissing, quote, rateDate)
		}
	}
	return rate, rateDate, nil
}

// CreateTransaction inserts a manual transaction. It is idempotent by client ID.
func (s *Store) CreateTransaction(ctx context.Context, ledgerID string, in NewTransactionInput) (domain.Transaction, bool, error) {
	if existing, err := s.GetTransaction(ctx, ledgerID, in.ID); err == nil && in.ID != "" {
		return existing, false, nil
	} else if err != nil {
		var notFound *domain.NotFoundError
		if !errors.As(err, &notFound) {
			return domain.Transaction{}, false, err
		}
	}

	var accountCurrency string
	err := s.db.QueryRowContext(ctx,
		"SELECT currency_code FROM accounts WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL",
		ledgerID, in.AccountID).Scan(&accountCurrency)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Transaction{}, false, &domain.NotFoundError{Entity: "account", ID: in.AccountID}
	}
	if err != nil {
		return domain.Transaction{}, false, fmt.Errorf("load account: %w", err)
	}
	rate, fxDate, base, convErr := s.conversion(ctx, s.db, ledgerID, accountCurrency, in.OccurredOn, in.AmountMinor, true)
	pending := false
	switch {
	case errors.Is(convErr, ErrFXMissing):
		pending = true
		rate, fxDate, base = "", in.OccurredOn, 0
	case convErr != nil:
		return domain.Transaction{}, false, convErr
	}

	id := in.ID
	if id == "" {
		id = domain.NewID()
	}
	now := domain.Now()
	status := in.Status
	if status == "" {
		status = "posted"
	}
	createdBy := in.CreatedBy
	if createdBy == "" {
		createdBy = "manual"
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Transaction{}, false, fmt.Errorf("begin create transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO transactions(id, ledger_id, kind, account_id, amount_minor,
			currency_code, fx_rate, fx_date, base_amount_minor, fx_pending, category_id, payee,
			note, occurred_on, status, created_by, created_at, updated_at, version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
		 ON CONFLICT(id) DO NOTHING`,
		id, ledgerID, in.Kind, in.AccountID, in.AmountMinor, accountCurrency,
		rate, fxDate, base, boolInt(pending), in.CategoryID, in.Payee, in.Note, in.OccurredOn,
		status, createdBy, now, now)
	if err != nil {
		return domain.Transaction{}, false, fmt.Errorf("create transaction: %w", err)
	}
	created, _ := res.RowsAffected()
	if created > 0 && status == "posted" {
		if err := adjustBalanceQ(ctx, tx, in.AccountID,
			txBalanceDelta(in.Kind, "", in.AmountMinor)); err != nil {
			return domain.Transaction{}, false, err
		}
		if err := applyTxRollupQ(ctx, tx, ledgerID, domain.Transaction{
			Kind: in.Kind, Status: status, FxPending: pending,
			BaseAmountMinor: base, OccurredOn: in.OccurredOn,
		}, 1); err != nil {
			return domain.Transaction{}, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.Transaction{}, false, fmt.Errorf("commit create transaction: %w", err)
	}
	t, err := s.GetTransaction(ctx, ledgerID, id)
	return t, created > 0, err
}

// GetTransaction loads a transaction by ID.
func (s *Store) GetTransaction(ctx context.Context, ledgerID, id string) (domain.Transaction, error) {
	row := s.db.QueryRowContext(ctx,
		"SELECT "+txColumns+` FROM transactions
		 WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`, ledgerID, id)
	t, err := scanTransaction(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return t, &domain.NotFoundError{Entity: "transaction", ID: id}
	}
	if err != nil {
		return t, fmt.Errorf("get transaction: %w", err)
	}
	return t, nil
}

// ListTransactions returns a page of transactions in reverse chronological order.
func (s *Store) ListTransactions(ctx context.Context, ledgerID string, f TxFilter) ([]domain.Transaction, string, error) {
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var sb strings.Builder
	sb.WriteString("SELECT " + txColumns + " FROM transactions WHERE ledger_id = ? AND deleted_at IS NULL")
	args := []any{ledgerID}

	if !f.IncludeVoid {
		sb.WriteString(" AND status <> 'void'")
	}
	if f.Status != "" {
		sb.WriteString(" AND status = ?")
		args = append(args, f.Status)
	}
	if f.From != "" {
		sb.WriteString(" AND occurred_on >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		sb.WriteString(" AND occurred_on <= ?")
		args = append(args, f.To)
	}
	if f.AccountID != "" {
		sb.WriteString(" AND account_id = ?")
		args = append(args, f.AccountID)
	}
	if f.CategoryID != "" {
		sb.WriteString(" AND category_id = ?")
		args = append(args, f.CategoryID)
	}
	if f.Kind != "" {
		sb.WriteString(" AND kind = ?")
		args = append(args, f.Kind)
	}
	if f.Query != "" {
		sb.WriteString(" AND (payee LIKE ? OR note LIKE ?)")
		like := "%" + f.Query + "%"
		args = append(args, like, like)
	}
	if f.FxPendingOnly {
		sb.WriteString(" AND fx_pending = 1")
	}
	if f.Cursor != "" {
		date, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, "", &domain.ValidationError{Field: "cursor", Code: "invalid_cursor"}
		}
		sb.WriteString(" AND (occurred_on < ? OR (occurred_on = ? AND id < ?))")
		args = append(args, date, date, id)
	}
	sb.WriteString(" ORDER BY occurred_on DESC, id DESC LIMIT ?")
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, "", fmt.Errorf("list transactions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Transaction, 0, limit)
	for rows.Next() {
		t, err := scanTransaction(rows.Scan)
		if err != nil {
			return nil, "", fmt.Errorf("scan transaction: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, "", fmt.Errorf("iterate transactions: %w", err)
	}
	next := ""
	if len(out) > limit {
		last := out[limit-1]
		next = encodeCursor(last.OccurredOn, last.ID)
		out = out[:limit]
	}
	return out, next, nil
}

// UpdateTransaction edits descriptive fields only; amounts are immutable.
func (s *Store) UpdateTransaction(ctx context.Context, ledgerID, id string, categoryID *string, payee, note, occurredOn string, version int64) (domain.Transaction, error) {
	current, err := s.GetTransaction(ctx, ledgerID, id)
	if err != nil {
		return domain.Transaction{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("begin update transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE transactions SET category_id = ?, payee = ?, note = ?, occurred_on = ?,
		 updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ? AND deleted_at IS NULL`,
		categoryID, payee, note, occurredOn, domain.Now(), ledgerID, id, version)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("update transaction: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// The transaction still holds the only connection. Check existence
		// through tx instead of calling s.db, which would wait for another
		// connection and deadlock until the request context is cancelled.
		var exists int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM transactions
			 WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
			ledgerID, id).Scan(&exists); err != nil {
			return domain.Transaction{}, fmt.Errorf("check transaction after version conflict: %w", err)
		}
		if exists == 0 {
			return domain.Transaction{}, &domain.NotFoundError{Entity: "transaction", ID: id}
		}
		return domain.Transaction{}, &domain.ConflictError{Code: "version_conflict", Message: "transaction version mismatch"}
	}
	if monthOf(current.OccurredOn) != monthOf(occurredOn) {
		if err := applyTxRollupQ(ctx, tx, ledgerID, current, -1); err != nil {
			return domain.Transaction{}, err
		}
		next := current
		next.OccurredOn = occurredOn
		if err := applyTxRollupQ(ctx, tx, ledgerID, next, 1); err != nil {
			return domain.Transaction{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return domain.Transaction{}, fmt.Errorf("commit update transaction: %w", err)
	}
	return s.GetTransaction(ctx, ledgerID, id)
}

// VoidTransaction marks a transaction (and its transfer peer) as void.
func (s *Store) VoidTransaction(ctx context.Context, ledgerID, id string) (domain.Transaction, error) {
	t, err := s.GetTransaction(ctx, ledgerID, id)
	if err != nil {
		return t, err
	}
	if t.Status == "void" {
		return t, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return t, fmt.Errorf("begin void transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	affected, err := s.liveTransactionRowsQ(ctx, tx, ledgerID, id, nullableString(t.TransferGroupID))
	if err != nil {
		return t, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE transactions SET status = 'void', updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND (id = ? OR (transfer_group_id IS NOT NULL AND transfer_group_id = ?))`,
		domain.Now(), ledgerID, id, nullableString(t.TransferGroupID)); err != nil {
		return t, fmt.Errorf("void transaction: %w", err)
	}
	for _, row := range affected {
		if err := adjustBalanceQ(ctx, tx, row.AccountID,
			-txBalanceDelta(row.Kind, deref(row.TransferDirection), row.AmountMinor)); err != nil {
			return t, err
		}
		if err := applyTxRollupQ(ctx, tx, ledgerID, row, -1); err != nil {
			return t, err
		}
	}
	if err := tx.Commit(); err != nil {
		return t, fmt.Errorf("commit void transaction: %w", err)
	}
	return s.GetTransaction(ctx, ledgerID, id)
}

// RestoreTransaction returns a voided transaction to posted.
func (s *Store) RestoreTransaction(ctx context.Context, ledgerID, id string) (domain.Transaction, error) {
	t, err := s.GetTransaction(ctx, ledgerID, id)
	if err != nil {
		return t, err
	}
	if t.Status == "posted" {
		return t, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return t, fmt.Errorf("begin restore transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE transactions SET status = 'posted', updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND status = 'void'`,
		domain.Now(), ledgerID, id)
	if err != nil {
		if isUniqueViolation(err) {
			return t, &domain.ConflictError{Code: "occurrence_already_posted",
				Message: "another transaction already covers this occurrence"}
		}
		return t, fmt.Errorf("restore transaction: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if err := adjustBalanceQ(ctx, tx, t.AccountID,
			txBalanceDelta(t.Kind, deref(t.TransferDirection), t.AmountMinor)); err != nil {
			return t, err
		}
		restored := t
		restored.Status = "posted"
		if err := applyTxRollupQ(ctx, tx, ledgerID, restored, 1); err != nil {
			return t, err
		}
	}
	if err := tx.Commit(); err != nil {
		return t, fmt.Errorf("commit restore transaction: %w", err)
	}
	return s.GetTransaction(ctx, ledgerID, id)
}

func (s *Store) liveTransactionRowsQ(ctx context.Context, q querier, ledgerID, id string, group any) ([]domain.Transaction, error) {
	rows, err := q.QueryContext(ctx,
		"SELECT "+txColumns+` FROM transactions
		 WHERE ledger_id = ? AND deleted_at IS NULL AND status <> 'void'
		   AND (id = ? OR (transfer_group_id IS NOT NULL AND transfer_group_id = ?))
		 ORDER BY id`, ledgerID, id, group)
	if err != nil {
		return nil, fmt.Errorf("load transactions to void: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Transaction, 0, 2)
	for rows.Next() {
		row, err := scanTransaction(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan transaction to void: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transactions to void: %w", err)
	}
	return out, nil
}

func deref(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// TransferInput describes a transfer between two accounts.
type TransferInput struct {
	// GroupID, when set, is the idempotency key: a transfer with this group id
	// already present for the ledger is returned instead of inserted again.
	GroupID       string
	FromAccountID string
	ToAccountID   string
	AmountMinor   int64
	OccurredOn    string
	Note          string
}

// CreateTransfer creates the paired legs of a transfer. It returns created=false
// when an identical transfer (same GroupID) is already recorded for the ledger.
func (s *Store) CreateTransfer(ctx context.Context, ledgerID string, in TransferInput) ([]domain.Transaction, bool, error) {
	if in.GroupID != "" {
		if existing, err := s.transferByGroup(ctx, ledgerID, in.GroupID); err == nil {
			return existing, false, nil
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, false, err
		}
	}
	if in.FromAccountID == in.ToAccountID {
		return nil, false, &domain.ValidationError{Field: "to_account_id", Code: "same_account"}
	}
	from, err := s.GetAccount(ctx, ledgerID, in.FromAccountID)
	if err != nil {
		return nil, false, err
	}
	to, err := s.GetAccount(ctx, ledgerID, in.ToAccountID)
	if err != nil {
		return nil, false, err
	}
	if from.CurrencyCode != to.CurrencyCode {
		return nil, false, &domain.ValidationError{Field: "to_account_id", Code: "currency_mismatch",
			Detail: "cross-currency transfers are not supported in P0"}
	}
	rate, fxDate, base, err := s.conversion(ctx, s.db, ledgerID, from.CurrencyCode, in.OccurredOn, in.AmountMinor, true)
	if errors.Is(err, ErrFXMissing) {
		return nil, false, &domain.ValidationError{Field: "fx_rate", Code: "fx_rate_missing",
			Detail: "transfers require a rate on or before " + in.OccurredOn}
	}
	if err != nil {
		return nil, false, err
	}

	group := in.GroupID
	if group == "" {
		group = domain.NewID()
	}
	outID := domain.NewID()
	inID := domain.NewID()
	now := domain.Now()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("begin transfer: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	insert := `INSERT INTO transactions(id, ledger_id, kind, account_id, amount_minor,
		currency_code, fx_rate, fx_date, base_amount_minor, category_id,
		transfer_group_id, transfer_peer_id, transfer_direction, payee, note,
		occurred_on, status, created_by, created_at, updated_at, version)
		VALUES (?, ?, 'transfer', ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?, '', ?, ?, 'posted', 'manual', ?, ?, 1)`
	if _, err = tx.ExecContext(ctx, insert, outID, ledgerID, from.ID, in.AmountMinor,
		from.CurrencyCode, rate, fxDate, base, group, inID, "out", in.Note, in.OccurredOn, now, now); err != nil {
		return nil, false, fmt.Errorf("insert transfer out: %w", err)
	}
	if _, err = tx.ExecContext(ctx, insert, inID, ledgerID, to.ID, in.AmountMinor,
		to.CurrencyCode, rate, fxDate, base, group, outID, "in", in.Note, in.OccurredOn, now, now); err != nil {
		return nil, false, fmt.Errorf("insert transfer in: %w", err)
	}
	if err = adjustBalanceQ(ctx, tx, from.ID, -in.AmountMinor); err != nil {
		return nil, false, err
	}
	if err = adjustBalanceQ(ctx, tx, to.ID, in.AmountMinor); err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("commit transfer: %w", err)
	}

	outTx, err := s.GetTransaction(ctx, ledgerID, outID)
	if err != nil {
		return nil, false, err
	}
	inTx, err := s.GetTransaction(ctx, ledgerID, inID)
	if err != nil {
		return nil, false, err
	}
	return []domain.Transaction{outTx, inTx}, true, nil
}

// transferByGroup returns the two legs of an existing transfer group.
func (s *Store) transferByGroup(ctx context.Context, ledgerID, groupID string) ([]domain.Transaction, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+txColumns+` FROM transactions
		 WHERE ledger_id = ? AND transfer_group_id = ? AND kind = 'transfer'
		 ORDER BY transfer_direction`, ledgerID, groupID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Transaction, 0, 2)
	for rows.Next() {
		t, err := scanTransaction(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, sql.ErrNoRows
	}
	return out, nil
}

// SetTransactionFXRate fills a pending rate and recomputes the base amount.
func (s *Store) SetTransactionFXRate(ctx context.Context, ledgerID, id, rate, fxDate string) (domain.Transaction, error) {
	t, err := s.GetTransaction(ctx, ledgerID, id)
	if err != nil {
		return t, err
	}
	if fxDate == "" {
		fxDate = t.FxDate
	}
	if fxDate == "" {
		fxDate = t.OccurredOn
	}
	if _, err := time.Parse("2006-01-02", fxDate); err != nil {
		return t, &domain.ValidationError{Field: "fx_date", Code: "invalid_date"}
	}
	var baseCurrency string
	if err := s.db.QueryRowContext(ctx,
		"SELECT base_currency FROM ledgers WHERE id = ?", ledgerID).Scan(&baseCurrency); err != nil {
		return t, fmt.Errorf("load base currency: %w", err)
	}
	baseExp, err := currencyExponentQ(ctx, s.db, baseCurrency)
	if err != nil {
		return t, err
	}
	exp, err := currencyExponentQ(ctx, s.db, t.CurrencyCode)
	if err != nil {
		return t, err
	}
	base, err := money.Convert(t.AmountMinor, exp, baseExp, rate)
	if err != nil {
		return t, &domain.ValidationError{Field: "fx_rate", Code: "invalid_rate", Detail: err.Error()}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return t, fmt.Errorf("begin set fx rate: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if err := applyTxRollupQ(ctx, tx, ledgerID, t, -1); err != nil {
		return t, err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE transactions SET fx_rate = ?, fx_date = ?, base_amount_minor = ?,
			fx_pending = 0, updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
		rate, fxDate, base, domain.Now(), ledgerID, id)
	if err != nil {
		return t, fmt.Errorf("set transaction rate: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return t, &domain.NotFoundError{Entity: "transaction", ID: id}
	}
	updated := t
	updated.FxRate = rate
	updated.FxDate = fxDate
	updated.BaseAmountMinor = base
	updated.FxPending = false
	if err := applyTxRollupQ(ctx, tx, ledgerID, updated, 1); err != nil {
		return t, err
	}
	if err := tx.Commit(); err != nil {
		return t, fmt.Errorf("commit set fx rate: %w", err)
	}
	return s.GetTransaction(ctx, ledgerID, id)
}

func nullableString(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func encodeCursor(date, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(date + "|" + id))
}

func decodeCursor(cursor string) (string, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", "", err
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 {
		return "", "", errors.New("bad cursor")
	}
	if _, err := cycle.Parse(parts[0]); err != nil {
		return "", "", err
	}
	return parts[0], parts[1], nil
}

// SoftDeleteTransaction hides a manual transaction. Subscription-generated
// rows must be unposted instead so the occurrence link stays consistent.
func (s *Store) SoftDeleteTransaction(ctx context.Context, ledgerID, id string, version int64) error {
	t, err := s.GetTransaction(ctx, ledgerID, id)
	if err != nil {
		return err
	}
	if t.OccurrenceID != nil {
		return &domain.ConflictError{Code: "use_unpost", Message: "unpost the occurrence instead of deleting its transaction"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE transactions SET deleted_at = ?, updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ? AND deleted_at IS NULL`,
		domain.Now(), domain.Now(), ledgerID, id, version)
	if err != nil {
		return fmt.Errorf("delete transaction: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.ConflictError{Code: "version_conflict"}
	}
	if t.Status == "posted" {
		if err := adjustBalanceQ(ctx, tx, t.AccountID,
			-txBalanceDelta(t.Kind, deref(t.TransferDirection), t.AmountMinor)); err != nil {
			return err
		}
		if err := applyTxRollupQ(ctx, tx, ledgerID, t, -1); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete transaction: %w", err)
	}
	return nil
}

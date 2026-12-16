package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"finance-suite/internal/domain"
)

// NewAccount is the input for creating an account.
type NewAccount struct {
	ID                  string
	Name                string
	Type                string
	CurrencyCode        string
	OpeningBalanceMinor int64
	CreditLimitMinor    *int64
}

func (s *Store) scanAccount(scan func(...any) error) (domain.Account, error) {
	var a domain.Account
	var credit sql.NullInt64
	var archived sql.NullString
	err := scan(&a.ID, &a.LedgerID, &a.Name, &a.Type, &a.CurrencyCode,
		&a.OpeningBalanceMinor, &credit, &archived, &a.CreatedAt, &a.UpdatedAt,
		&a.Version, &a.BalanceMinor)
	if credit.Valid {
		v := credit.Int64
		a.CreditLimitMinor = &v
	}
	if archived.Valid {
		v := archived.String
		a.ArchivedAt = &v
	}
	return a, err
}

const accountColumns = `a.id, a.ledger_id, a.name, a.type, a.currency_code,
	a.opening_balance_minor, a.credit_limit_minor, a.archived_at,
	a.created_at, a.updated_at, a.version, a.balance_minor`

// ListAccounts returns accounts with computed balances.
func (s *Store) ListAccounts(ctx context.Context, ledgerID string, includeArchived bool) ([]domain.Account, error) {
	q := "SELECT " + accountColumns + ` FROM accounts a
		WHERE a.ledger_id = ? AND a.deleted_at IS NULL`
	if !includeArchived {
		q += " AND a.archived_at IS NULL"
	}
	q += " ORDER BY a.created_at, a.id"
	rows, err := s.db.QueryContext(ctx, q, ledgerID)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Account, 0, 8)
	for rows.Next() {
		a, err := s.scanAccount(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("scan account: %w", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate accounts: %w", err)
	}
	return out, nil
}

// GetAccount loads one account with its balance.
func (s *Store) GetAccount(ctx context.Context, ledgerID, id string) (domain.Account, error) {
	row := s.db.QueryRowContext(ctx,
		"SELECT "+accountColumns+` FROM accounts a
		 WHERE a.ledger_id = ? AND a.id = ? AND a.deleted_at IS NULL`, ledgerID, id)
	a, err := s.scanAccount(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return a, &domain.NotFoundError{Entity: "account", ID: id}
	}
	if err != nil {
		return a, fmt.Errorf("get account: %w", err)
	}
	return a, nil
}

// CreateAccount inserts an account.
func (s *Store) CreateAccount(ctx context.Context, ledgerID string, in NewAccount) (domain.Account, error) {
	id := in.ID
	if id == "" {
		id = domain.NewID()
	}
	now := domain.Now()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO accounts(id, ledger_id, name, type, currency_code,
			opening_balance_minor, balance_minor, credit_limit_minor, created_at, updated_at, version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
		id, ledgerID, in.Name, in.Type, in.CurrencyCode,
		in.OpeningBalanceMinor, in.OpeningBalanceMinor, in.CreditLimitMinor, now, now)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Account{}, &domain.ConflictError{Code: "account_name_taken", Message: "account name already exists"}
		}
		return domain.Account{}, fmt.Errorf("create account: %w", err)
	}
	return s.GetAccount(ctx, ledgerID, id)
}

// UpdateAccount updates mutable account fields using optimistic concurrency.
func (s *Store) UpdateAccount(ctx context.Context, ledgerID, id string, in NewAccount, archivedAt *string, version int64) (domain.Account, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET name = ?, type = ?, currency_code = ?,
			opening_balance_minor = ?,
			balance_minor = balance_minor + (? - opening_balance_minor),
			credit_limit_minor = ?, archived_at = ?,
			updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ? AND deleted_at IS NULL`,
		in.Name, in.Type, in.CurrencyCode, in.OpeningBalanceMinor, in.OpeningBalanceMinor,
		in.CreditLimitMinor, archivedAt, domain.Now(), ledgerID, id, version)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Account{}, &domain.ConflictError{Code: "account_name_taken"}
		}
		return domain.Account{}, fmt.Errorf("update account: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetAccount(ctx, ledgerID, id); err != nil {
			return domain.Account{}, err
		}
		return domain.Account{}, &domain.ConflictError{Code: "version_conflict", Message: "account version mismatch"}
	}
	return s.GetAccount(ctx, ledgerID, id)
}

// DeleteAccount soft deletes an account only when it has no transactions.
func (s *Store) DeleteAccount(ctx context.Context, ledgerID, id string, version int64) error {
	var used int
	err := s.db.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(1) FROM transactions WHERE account_id = ? AND deleted_at IS NULL)
		      + (SELECT COUNT(1) FROM subscriptions WHERE account_id = ? AND deleted_at IS NULL)
		      + (SELECT COUNT(1) FROM recurring_entries WHERE account_id = ? AND deleted_at IS NULL)`,
		id, id, id).Scan(&used)
	if err != nil {
		return fmt.Errorf("check account usage: %w", err)
	}
	if used > 0 {
		return &domain.ConflictError{Code: "account_in_use", Message: "account has transactions or subscriptions; archive it instead"}
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE accounts SET deleted_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ? AND deleted_at IS NULL`,
		domain.Now(), ledgerID, id, version)
	if err != nil {
		return fmt.Errorf("delete account: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.ConflictError{Code: "version_conflict", Message: "account version mismatch"}
	}
	return nil
}

// NewCategory is the input for creating a category.
type NewCategory struct {
	ID       string
	ParentID *string
	Kind     string
	Name     string
	Icon     string
}

// ListCategories returns categories ordered for tree rendering.
func (s *Store) ListCategories(ctx context.Context, ledgerID string) ([]domain.Category, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, ledger_id, parent_id, kind, name, icon, sort_order, is_system, version
		 FROM categories WHERE ledger_id = ? AND deleted_at IS NULL
		 ORDER BY kind, COALESCE(parent_id, ''), sort_order, name`, ledgerID)
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Category, 0, 16)
	for rows.Next() {
		var c domain.Category
		var parent sql.NullString
		var system int
		if err := rows.Scan(&c.ID, &c.LedgerID, &parent, &c.Kind, &c.Name,
			&c.Icon, &c.SortOrder, &system, &c.Version); err != nil {
			return nil, fmt.Errorf("scan category: %w", err)
		}
		if parent.Valid {
			v := parent.String
			c.ParentID = &v
		}
		c.IsSystem = system == 1
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate categories: %w", err)
	}
	return out, nil
}

// CreateCategory inserts a category.
func (s *Store) CreateCategory(ctx context.Context, ledgerID string, in NewCategory) (domain.Category, error) {
	id := in.ID
	if id == "" {
		id = domain.NewID()
	}
	now := domain.Now()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO categories(id, ledger_id, parent_id, kind, name, icon,
			sort_order, is_system, created_at, updated_at, version)
		 VALUES (?, ?, ?, ?, ?, ?, 0, 0, ?, ?, 1)`,
		id, ledgerID, in.ParentID, in.Kind, in.Name, in.Icon, now, now)
	if err != nil {
		return domain.Category{}, fmt.Errorf("create category: %w", err)
	}
	return s.GetCategory(ctx, ledgerID, id)
}

// GetCategory loads one category.
func (s *Store) GetCategory(ctx context.Context, ledgerID, id string) (domain.Category, error) {
	var c domain.Category
	var parent sql.NullString
	var system int
	err := s.db.QueryRowContext(ctx,
		`SELECT id, ledger_id, parent_id, kind, name, icon, sort_order, is_system, version
		 FROM categories WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
		ledgerID, id).Scan(&c.ID, &c.LedgerID, &parent, &c.Kind, &c.Name,
		&c.Icon, &c.SortOrder, &system, &c.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return c, &domain.NotFoundError{Entity: "category", ID: id}
	}
	if err != nil {
		return c, fmt.Errorf("get category: %w", err)
	}
	if parent.Valid {
		v := parent.String
		c.ParentID = &v
	}
	c.IsSystem = system == 1
	return c, nil
}

// UpdateCategory updates name/icon/sort order.
func (s *Store) UpdateCategory(ctx context.Context, ledgerID, id, name, icon string, version int64) (domain.Category, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE categories SET name = ?, icon = ?, updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ? AND deleted_at IS NULL`,
		name, icon, domain.Now(), ledgerID, id, version)
	if err != nil {
		return domain.Category{}, fmt.Errorf("update category: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		if _, err := s.GetCategory(ctx, ledgerID, id); err != nil {
			return domain.Category{}, err
		}
		return domain.Category{}, &domain.ConflictError{Code: "version_conflict"}
	}
	return s.GetCategory(ctx, ledgerID, id)
}

// DeleteCategory soft deletes a category when it is unused and has no children.
func (s *Store) DeleteCategory(ctx context.Context, ledgerID, id string, version int64) error {
	var children, used int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM categories WHERE parent_id = ? AND deleted_at IS NULL`, id).Scan(&children); err != nil {
		return fmt.Errorf("check category children: %w", err)
	}
	if children > 0 {
		return &domain.ConflictError{Code: "category_has_children"}
	}
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM transactions WHERE category_id = ? AND deleted_at IS NULL`, id).Scan(&used); err != nil {
		return fmt.Errorf("check category usage: %w", err)
	}
	if used > 0 {
		return &domain.ConflictError{Code: "category_in_use"}
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE categories SET deleted_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ? AND deleted_at IS NULL`,
		domain.Now(), ledgerID, id, version)
	if err != nil {
		return fmt.Errorf("delete category: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.ConflictError{Code: "version_conflict"}
	}
	return nil
}

// ListTags returns tags for a ledger.
func (s *Store) ListTags(ctx context.Context, ledgerID string) ([]domain.Tag, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, ledger_id, name, color, version, created_at FROM tags
		 WHERE ledger_id = ? AND deleted_at IS NULL ORDER BY name`, ledgerID)
	if err != nil {
		return nil, fmt.Errorf("list tags: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Tag, 0, 8)
	for rows.Next() {
		var t domain.Tag
		if err := rows.Scan(&t.ID, &t.LedgerID, &t.Name, &t.Color, &t.Version, &t.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan tag: %w", err)
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tags: %w", err)
	}
	return out, nil
}

// CreateTag inserts a tag.
func (s *Store) CreateTag(ctx context.Context, ledgerID, name, color string) (domain.Tag, error) {
	t := domain.Tag{
		ID: domain.NewID(), LedgerID: ledgerID, Name: name, Color: color,
		Version: 1, CreatedAt: domain.Now(),
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO tags(id, ledger_id, name, color, created_at, version)
		 VALUES (?, ?, ?, ?, ?, 1)`, t.ID, ledgerID, name, color, t.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Tag{}, &domain.ConflictError{Code: "tag_name_taken"}
		}
		return domain.Tag{}, fmt.Errorf("create tag: %w", err)
	}
	return t, nil
}

// DeleteTag soft deletes a tag.
func (s *Store) DeleteTag(ctx context.Context, ledgerID, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE tags SET deleted_at = ? WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
		domain.Now(), ledgerID, id)
	if err != nil {
		return fmt.Errorf("delete tag: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.NotFoundError{Entity: "tag", ID: id}
	}
	return nil
}

func isUniqueViolation(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "UNIQUE constraint failed") ||
		strings.Contains(err.Error(), "constraint failed: UNIQUE"))
}

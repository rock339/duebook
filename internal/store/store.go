// Package store persists the ledger in SQLite.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite" // register the pure-Go SQLite driver

	"finance-suite/internal/domain"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Store owns the database handle.
type Store struct {
	db *sql.DB
}

// Open opens (and creates if needed) the SQLite database at path.
func Open(path string) (*Store, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// A single writer avoids SQLITE_BUSY upgrade races for a self-hosted book.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enable wal: %w", err)
	}
	if _, err := db.Exec("PRAGMA synchronous=NORMAL"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("set synchronous: %w", err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// DB exposes the handle for health checks.
func (s *Store) DB() *sql.DB { return s.db }

// Migrate applies embedded forward-only migrations.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TEXT NOT NULL
		)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	for _, name := range names {
		var exists int
		err := s.db.QueryRowContext(ctx,
			"SELECT COUNT(1) FROM schema_migrations WHERE version = ?", name).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if exists > 0 {
			continue
		}
		body, err := migrationFS.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, string(body)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO schema_migrations(version, applied_at) VALUES (?, ?)",
			name, domain.Now()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}
	return nil
}

// Seed inserts the local user, ledger, currencies and default categories.
func (s *Store) Seed(ctx context.Context) error {
	now := domain.Now()
	stmts := []struct {
		sql  string
		args []any
	}{
		{`INSERT OR IGNORE INTO users(id, email, display_name, created_at)
		  VALUES (?, ?, ?, ?)`, []any{"usr_local", "local@ledger", "本地用户", now}},
		{`INSERT OR IGNORE INTO ledgers(id, owner_user_id, name, base_currency, timezone,
		  week_start, auto_post, created_at, updated_at, version)
		  VALUES (?, ?, ?, ?, ?, 1, 0, ?, ?, 1)`,
			[]any{"ledger_default", "usr_local", "我的账本", "CNY", "Asia/Shanghai", now, now}},
	}
	currencies := [][4]any{
		{"CNY", "人民币", "¥", 2},
		{"USD", "美元", "$", 2},
		{"EUR", "欧元", "€", 2},
		{"JPY", "日元", "¥", 0},
		{"KWD", "科威特第纳尔", "KD", 3},
		{"HKD", "港币", "HK$", 2},
		{"GBP", "英镑", "£", 2},
	}
	for _, c := range currencies {
		stmts = append(stmts, struct {
			sql  string
			args []any
		}{`INSERT OR IGNORE INTO currencies(code, name, symbol, exponent) VALUES (?, ?, ?, ?)`,
			[]any{c[0], c[1], c[2], c[3]}})
	}

	expense := []struct{ id, key, name string }{
		{"cat_food", domain.CategoryKeyFood, "餐饮"},
		{"cat_transport", domain.CategoryKeyTransport, "交通"},
		{"cat_shopping", domain.CategoryKeyShopping, "购物"},
		{"cat_home", domain.CategoryKeyHome, "居住"},
		{"cat_fun", domain.CategoryKeyFun, "娱乐"},
		{"cat_subscription", domain.CategoryKeySubscription, "订阅服务"},
		{"cat_health", domain.CategoryKeyHealth, "医疗"},
		{"cat_other", domain.CategoryKeyOther, "其他"},
	}
	for i, c := range expense {
		stmts = append(stmts, struct {
			sql  string
			args []any
		}{`INSERT OR IGNORE INTO categories(id, ledger_id, parent_id, kind, name, icon,
			sort_order, is_system, system_key, created_at, updated_at, version)
			VALUES (?, 'ledger_default', NULL, 'expense', ?, '', ?, 1, ?, ?, ?, 1)`,
			[]any{c.id, c.name, i, c.key, now, now}})
	}
	income := []struct{ id, key, name string }{
		{"cat_salary", domain.CategoryKeySalary, "工资"},
		{"cat_bonus", domain.CategoryKeyBonus, "奖金"},
		{"cat_other_income", domain.CategoryKeyOtherIncome, "其他收入"},
	}
	for i, c := range income {
		stmts = append(stmts, struct {
			sql  string
			args []any
		}{`INSERT OR IGNORE INTO categories(id, ledger_id, parent_id, kind, name, icon,
			sort_order, is_system, system_key, created_at, updated_at, version)
			VALUES (?, 'ledger_default', NULL, 'income', ?, '', ?, 1, ?, ?, ?, 1)`,
			[]any{c.id, c.name, i, c.key, now, now}})
	}
	stmts = append(stmts, struct {
		sql  string
		args []any
	}{`INSERT OR IGNORE INTO accounts(id, ledger_id, name, type, currency_code,
		opening_balance_minor, balance_minor, created_at, updated_at, version)
		VALUES ('acc_cash', 'ledger_default', '现金', 'cash', 'CNY', 0, 0, ?, ?, 1)`,
		[]any{now, now}})

	for _, st := range stmts {
		if _, err := s.db.ExecContext(ctx, st.sql, st.args...); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
	}
	return nil
}

// GetLedger returns the single local ledger.
func (s *Store) GetLedger(ctx context.Context) (domain.Ledger, error) {
	l, err := s.scanLedger(s.db.QueryRowContext(ctx,
		`SELECT id, name, base_currency, timezone, week_start, auto_post, version
		 FROM ledgers ORDER BY created_at LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return l, &domain.NotFoundError{Entity: "ledger"}
	}
	if err != nil {
		return l, fmt.Errorf("get ledger: %w", err)
	}
	return l, nil
}

// ListLedgers returns every ledger owned by an account or legacy bootstrap.
func (s *Store) ListLedgers(ctx context.Context) ([]domain.Ledger, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, base_currency, timezone, week_start, auto_post, version
		 FROM ledgers ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list ledgers: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Ledger, 0, 8)
	for rows.Next() {
		var l domain.Ledger
		var autoPost int
		if err := rows.Scan(&l.ID, &l.Name, &l.BaseCurrency, &l.Timezone, &l.WeekStart,
			&autoPost, &l.Version); err != nil {
			return nil, fmt.Errorf("scan ledger: %w", err)
		}
		l.AutoPost = autoPost == 1
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate ledgers: %w", err)
	}
	return out, nil
}

// GetLedgerByID scopes ledger settings to the signed-in user's ledger.
func (s *Store) GetLedgerByID(ctx context.Context, id string) (domain.Ledger, error) {
	l, err := s.scanLedger(s.db.QueryRowContext(ctx,
		`SELECT id, name, base_currency, timezone, week_start, auto_post, version
		 FROM ledgers WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return l, &domain.NotFoundError{Entity: "ledger", ID: id}
	}
	if err != nil {
		return l, fmt.Errorf("get ledger: %w", err)
	}
	return l, nil
}

func (s *Store) scanLedger(row *sql.Row) (domain.Ledger, error) {
	var l domain.Ledger
	var autoPost int
	err := row.Scan(&l.ID, &l.Name, &l.BaseCurrency, &l.Timezone, &l.WeekStart,
		&autoPost, &l.Version)
	l.AutoPost = autoPost == 1
	return l, err
}

// UpdateLedgerByID updates one ledger with optimistic concurrency.
func (s *Store) UpdateLedgerByID(ctx context.Context, id, name, baseCurrency, timezone string, version int64) (domain.Ledger, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE ledgers SET name = ?, base_currency = ?, timezone = ?,
		 updated_at = ?, version = version + 1 WHERE id = ? AND version = ?`,
		name, baseCurrency, timezone, domain.Now(), id, version)
	if err != nil {
		return domain.Ledger{}, fmt.Errorf("update ledger: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Ledger{}, &domain.ConflictError{Code: "version_conflict", Message: "ledger version mismatch"}
	}
	return s.GetLedgerByID(ctx, id)
}

// UpdateLedger updates the first ledger (legacy single-ledger callers).
func (s *Store) UpdateLedger(ctx context.Context, name, baseCurrency, timezone string, version int64) (domain.Ledger, error) {
	l, err := s.GetLedger(ctx)
	if err != nil {
		return domain.Ledger{}, err
	}
	return s.UpdateLedgerByID(ctx, l.ID, name, baseCurrency, timezone, version)
}

// Today returns the current date in the first ledger timezone (legacy callers).
func (s *Store) Today(ctx context.Context) (string, error) {
	l, err := s.GetLedger(ctx)
	if err != nil {
		return "", err
	}
	return s.TodayFor(ctx, l.ID)
}

// TodayFor returns today's business date in one ledger's timezone.
func (s *Store) TodayFor(ctx context.Context, ledgerID string) (string, error) {
	l, err := s.GetLedgerByID(ctx, ledgerID)
	if err != nil {
		return "", err
	}
	loc, err := time.LoadLocation(l.Timezone)
	if err != nil {
		loc = time.UTC
	}
	return time.Now().In(loc).Format("2006-01-02"), nil
}

// LoadLocation resolves the first ledger timezone (legacy callers).
func (s *Store) LoadLocation(ctx context.Context) (*time.Location, error) {
	l, err := s.GetLedger(ctx)
	if err != nil {
		return nil, err
	}
	return s.LoadLocationFor(ctx, l.ID)
}

// LoadLocationFor resolves one ledger's timezone.
func (s *Store) LoadLocationFor(ctx context.Context, ledgerID string) (*time.Location, error) {
	l, err := s.GetLedgerByID(ctx, ledgerID)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(l.Timezone)
	if err != nil {
		return nil, fmt.Errorf("load timezone %q: %w", l.Timezone, err)
	}
	return loc, nil
}

// ListCurrencies returns the currency table.
func (s *Store) ListCurrencies(ctx context.Context) ([]map[string]any, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT code, name, symbol, exponent FROM currencies ORDER BY code")
	if err != nil {
		return nil, fmt.Errorf("list currencies: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]map[string]any, 0, 8)
	for rows.Next() {
		var code, name, symbol string
		var exp int
		if err := rows.Scan(&code, &name, &symbol, &exp); err != nil {
			return nil, fmt.Errorf("scan currency: %w", err)
		}
		out = append(out, map[string]any{
			"code": code, "name": name, "symbol": symbol, "exponent": exp,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate currencies: %w", err)
	}
	return out, nil
}

// CurrencyExponent returns the minor-unit exponent for a currency.
func (s *Store) CurrencyExponent(ctx context.Context, code string) (int, error) {
	var exp int
	err := s.db.QueryRowContext(ctx, "SELECT exponent FROM currencies WHERE code = ?", code).Scan(&exp)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, &domain.ValidationError{Field: "currency_code", Code: "unknown_currency"}
	}
	if err != nil {
		return 0, fmt.Errorf("currency exponent: %w", err)
	}
	return exp, nil
}

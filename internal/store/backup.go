package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// backupTables are the per-ledger tables included in an export, in insert order.
var backupTables = []string{
	"accounts",
	"categories",
	"tags",
	"transactions",
	"transaction_tags",
	"recurring_entries",
	"subscriptions",
	"price_versions",
	"occurrences",
	"budgets",
	"change_events",
	"reminder_rules",
	"reminder_jobs",
}

// globalBackupTables hold reference data shared by every ledger. They are
// exported for standalone restores but never deleted, and inserts are ignored
// when the row already exists.
var globalBackupTables = []string{
	"currencies",
	"fx_rates",
}

// deleteOrder is the reverse dependency order used before a per-ledger restore.
var deleteOrder = []string{
	"transaction_tags",
	"reminder_jobs",
	"reminder_rules",
	"change_events",
	"budgets",
	"occurrences",
	"price_versions",
	"subscriptions",
	"recurring_entries",
	"transactions",
	"tags",
	"categories",
	"accounts",
}

// BackupTables returns the whitelist of exported per-ledger tables.
func BackupTables() []string {
	out := make([]string, len(backupTables))
	copy(out, backupTables)
	return out
}

// DumpBackup reads one ledger's business tables into plain JSON-compatible rows.
func (s *Store) DumpBackup(ctx context.Context, ledgerID string) (map[string][]map[string]any, error) {
	out := make(map[string][]map[string]any, len(backupTables)+len(globalBackupTables))
	for _, table := range globalBackupTables {
		rows, err := s.dumpTable(ctx, table, "")
		if err != nil {
			return nil, err
		}
		out[table] = rows
	}
	for _, table := range backupTables {
		rows, err := s.dumpTable(ctx, table, ledgerID)
		if err != nil {
			return nil, err
		}
		out[table] = rows
	}
	return out, nil
}

func (s *Store) dumpTable(ctx context.Context, table, ledgerID string) ([]map[string]any, error) {
	query := "SELECT * FROM " + table
	args := []any{}
	switch {
	case table == "transaction_tags":
		query += " WHERE transaction_id IN (SELECT id FROM transactions WHERE ledger_id = ?)"
		args = append(args, ledgerID)
	case table == "price_versions":
		query += " WHERE subscription_id IN (SELECT id FROM subscriptions WHERE ledger_id = ?)"
		args = append(args, ledgerID)
	case ledgerID != "" && !containsString(globalBackupTables, table):
		query += " WHERE ledger_id = ?"
		args = append(args, ledgerID)
	}
	res, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("dump %s: %w", table, err)
	}
	defer func() { _ = res.Close() }()

	cols, err := res.Columns()
	if err != nil {
		return nil, fmt.Errorf("columns %s: %w", table, err)
	}
	rows := make([]map[string]any, 0, 64)
	for res.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := res.Scan(ptrs...); err != nil {
			return nil, fmt.Errorf("scan %s: %w", table, err)
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			switch v := values[i].(type) {
			case []byte:
				row[col] = string(v)
			default:
				row[col] = v
			}
		}
		rows = append(rows, row)
	}
	if err := res.Err(); err != nil {
		return nil, fmt.Errorf("iterate %s: %w", table, err)
	}
	return rows, nil
}

// RestoreBackup replaces the current ledger's business tables with the supplied
// rows. Other ledgers, users, ledgers and sessions are never touched.
func (s *Store) RestoreBackup(ctx context.Context, ledgerID string, data map[string][]map[string]any) (map[string]int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin restore: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, "PRAGMA defer_foreign_keys = ON"); err != nil {
		return nil, fmt.Errorf("defer foreign keys: %w", err)
	}
	for _, table := range deleteOrder {
		if _, err := tx.ExecContext(ctx, deleteScopeSQL(table), scopeArgs(table, ledgerID)...); err != nil {
			return nil, fmt.Errorf("clear %s: %w", table, err)
		}
	}

	counts := make(map[string]int, len(backupTables)+len(globalBackupTables))
	for _, table := range globalBackupTables {
		rows := data[table]
		if len(rows) == 0 {
			counts[table] = 0
			continue
		}
		cols, types, err := tableColumns(ctx, tx, table)
		if err != nil {
			return nil, err
		}
		inserted, err := insertRows(ctx, tx, table, cols, types, rows, "", true)
		if err != nil {
			return nil, err
		}
		counts[table] = inserted
	}
	for _, table := range backupTables {
		rows := data[table]
		if len(rows) == 0 {
			counts[table] = 0
			continue
		}
		cols, types, err := tableColumns(ctx, tx, table)
		if err != nil {
			return nil, err
		}
		inserted, err := insertRows(ctx, tx, table, cols, types, rows, ledgerID, false)
		if err != nil {
			return nil, err
		}
		counts[table] = inserted
	}
	if err := s.rebuildLedgerAggregatesQ(ctx, tx, ledgerID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit restore: %w", err)
	}
	return counts, nil
}

func deleteScopeSQL(table string) string {
	switch table {
	case "transaction_tags":
		return "DELETE FROM transaction_tags WHERE transaction_id IN (SELECT id FROM transactions WHERE ledger_id = ?)"
	case "price_versions":
		return "DELETE FROM price_versions WHERE subscription_id IN (SELECT id FROM subscriptions WHERE ledger_id = ?)"
	default:
		return "DELETE FROM " + table + " WHERE ledger_id = ?"
	}
}

func scopeArgs(_ string, ledgerID string) []any {
	return []any{ledgerID}
}

func tableColumns(ctx context.Context, tx *sql.Tx, table string) ([]string, map[string]string, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return nil, nil, fmt.Errorf("columns %s: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	cols := make([]string, 0, 16)
	types := make(map[string]string, 16)
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			return nil, nil, fmt.Errorf("scan columns %s: %w", table, err)
		}
		cols = append(cols, name)
		types[name] = strings.ToUpper(typ)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate columns %s: %w", table, err)
	}
	return cols, types, nil
}

func insertRows(ctx context.Context, tx *sql.Tx, table string, cols []string,
	types map[string]string, rows []map[string]any, ledgerID string, ignore bool) (int, error) {
	quoted := make([]string, len(cols))
	marks := make([]string, len(cols))
	for i, col := range cols {
		quoted[i] = `"` + col + `"`
		marks[i] = "?"
	}
	verb := "INSERT INTO "
	if ignore {
		verb = "INSERT OR IGNORE INTO "
	}
	stmt := verb + table + " (" + strings.Join(quoted, ",") + ") VALUES (" +
		strings.Join(marks, ",") + ")"

	prepared, err := tx.PrepareContext(ctx, stmt)
	if err != nil {
		return 0, fmt.Errorf("prepare restore %s: %w", table, err)
	}
	defer func() { _ = prepared.Close() }()

	inserted := 0
	for _, row := range rows {
		values := make([]any, len(cols))
		for i, col := range cols {
			switch {
			case col == "ledger_id" && ledgerID != "":
				values[i] = ledgerID
			default:
				values[i] = normalizeValue(row[col], types[col])
			}
		}
		if _, err := prepared.ExecContext(ctx, values...); err != nil {
			return inserted, fmt.Errorf("restore %s: %w", table, err)
		}
		inserted++
	}
	return inserted, nil
}

func normalizeValue(value any, columnType string) any {
	if value == nil {
		return nil
	}
	switch v := value.(type) {
	case json.Number:
		if strings.Contains(columnType, "INT") {
			if n, err := v.Int64(); err == nil {
				return n
			}
		}
		if f, err := v.Float64(); err == nil {
			return f
		}
		return v.String()
	case float64:
		if strings.Contains(columnType, "INT") {
			return int64(v)
		}
		return v
	case bool:
		if v {
			return int64(1)
		}
		return int64(0)
	case string:
		if strings.Contains(columnType, "INT") {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				return n
			}
		}
		return v
	default:
		return v
	}
}

package store

import (
	"context"
	"fmt"

	"finance-suite/internal/domain"
)

// txBalanceDelta is the signed effect of one transaction on its account
// balance, expressed in the transaction's own currency minor units.
func txBalanceDelta(kind, direction string, amount int64) int64 {
	switch kind {
	case "income":
		return amount
	case "expense":
		return -amount
	case "transfer":
		if direction == "in" {
			return amount
		}
		return -amount
	default:
		return 0
	}
}

func adjustBalanceQ(ctx context.Context, q querier, accountID string, delta int64) error {
	if delta == 0 || accountID == "" {
		return nil
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE accounts SET balance_minor = balance_minor + ? WHERE id = ?`,
		delta, accountID); err != nil {
		return fmt.Errorf("adjust account balance: %w", err)
	}
	return nil
}

func monthOf(date string) string {
	if len(date) > 7 {
		return date[:7]
	}
	return date
}

// rollupAdjustQ applies a signed delta to the monthly summary rollup.
func rollupAdjustQ(ctx context.Context, q querier, ledgerID, occurredOn, kind string, amount, count int64) error {
	if occurredOn == "" || kind == "" || (amount == 0 && count == 0) {
		return nil
	}
	month := monthOf(occurredOn)
	if _, err := q.ExecContext(ctx,
		`INSERT INTO monthly_rollup(ledger_id, month, kind, base_amount_minor, tx_count)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(ledger_id, month, kind) DO UPDATE SET
			base_amount_minor = base_amount_minor + excluded.base_amount_minor,
			tx_count = tx_count + excluded.tx_count`,
		ledgerID, month, kind, amount, count); err != nil {
		return fmt.Errorf("adjust monthly rollup: %w", err)
	}
	return nil
}

func txRollupApplies(t domain.Transaction) bool {
	return t.Status == "posted" && !t.FxPending && (t.Kind == "income" || t.Kind == "expense")
}

// applyTxRollupQ adds (sign=+1) or removes (sign=-1) a live transaction from
// the monthly rollup. Callers must pass the state that was/is persisted.
func applyTxRollupQ(ctx context.Context, q querier, ledgerID string, t domain.Transaction, sign int64) error {
	if !txRollupApplies(t) {
		return nil
	}
	return rollupAdjustQ(ctx, q, ledgerID, t.OccurredOn, t.Kind, sign*t.BaseAmountMinor, sign)
}

// rebuildLedgerAggregatesQ recomputes account balances and the monthly rollup
// for one ledger from the transactions table. Used by restore only.
func (s *Store) rebuildLedgerAggregatesQ(ctx context.Context, q querier, ledgerID string) error {
	if _, err := q.ExecContext(ctx,
		`UPDATE accounts SET balance_minor = opening_balance_minor + COALESCE((
			SELECT SUM(CASE t.kind
				WHEN 'income' THEN t.amount_minor
				WHEN 'expense' THEN -t.amount_minor
				WHEN 'transfer' THEN CASE WHEN t.transfer_direction = 'in' THEN t.amount_minor ELSE -t.amount_minor END
				ELSE 0 END)
			FROM transactions t
			WHERE t.account_id = accounts.id AND t.status = 'posted' AND t.deleted_at IS NULL
		), 0) WHERE ledger_id = ?`, ledgerID); err != nil {
		return fmt.Errorf("rebuild balances: %w", err)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM monthly_rollup WHERE ledger_id = ?`, ledgerID); err != nil {
		return fmt.Errorf("clear rollup: %w", err)
	}
	if _, err := q.ExecContext(ctx,
		`INSERT INTO monthly_rollup(ledger_id, month, kind, base_amount_minor, tx_count)
		 SELECT ledger_id, substr(occurred_on, 1, 7), kind, SUM(base_amount_minor), COUNT(*)
		 FROM transactions
		 WHERE ledger_id = ? AND status = 'posted' AND deleted_at IS NULL AND fx_pending = 0
		   AND kind IN ('income','expense')
		 GROUP BY ledger_id, substr(occurred_on, 1, 7), kind`, ledgerID); err != nil {
		return fmt.Errorf("rebuild rollup: %w", err)
	}
	return nil
}

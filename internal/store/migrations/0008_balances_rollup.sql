-- P6: read-path acceleration.
-- 1) accounts.balance_minor keeps the live balance so /accounts no longer sums
--    every transaction on each request.
-- 2) monthly_rollup materialises posted, non-pending income/expense per month so
--    /reports/summary reads a handful of rows instead of scanning transactions.

ALTER TABLE accounts ADD COLUMN balance_minor INTEGER NOT NULL DEFAULT 0;

UPDATE accounts SET balance_minor = opening_balance_minor + COALESCE((
    SELECT SUM(CASE t.kind
        WHEN 'income' THEN t.amount_minor
        WHEN 'expense' THEN -t.amount_minor
        WHEN 'transfer' THEN CASE WHEN t.transfer_direction = 'in' THEN t.amount_minor ELSE -t.amount_minor END
        ELSE 0 END)
    FROM transactions t
    WHERE t.account_id = accounts.id AND t.status = 'posted' AND t.deleted_at IS NULL
), 0);

CREATE TABLE monthly_rollup (
    ledger_id        TEXT NOT NULL,
    month            TEXT NOT NULL,
    kind             TEXT NOT NULL CHECK (kind IN ('income','expense')),
    base_amount_minor INTEGER NOT NULL DEFAULT 0,
    tx_count         INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (ledger_id, month, kind)
);

INSERT INTO monthly_rollup(ledger_id, month, kind, base_amount_minor, tx_count)
SELECT ledger_id, substr(occurred_on, 1, 7), kind, SUM(base_amount_minor), COUNT(*)
FROM transactions
WHERE status = 'posted' AND deleted_at IS NULL AND fx_pending = 0
  AND kind IN ('income','expense')
GROUP BY ledger_id, substr(occurred_on, 1, 7), kind;

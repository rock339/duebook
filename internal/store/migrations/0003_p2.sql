-- P2: bill import (batches + parsed rows) and external transaction IDs.

ALTER TABLE transactions ADD COLUMN external_id TEXT;
CREATE UNIQUE INDEX ux_tx_external ON transactions(ledger_id, external_id)
    WHERE external_id IS NOT NULL;

CREATE TABLE import_batches (
    id            TEXT PRIMARY KEY,
    ledger_id     TEXT NOT NULL REFERENCES ledgers(id),
    filename      TEXT NOT NULL,
    format        TEXT NOT NULL,
    account_id    TEXT NOT NULL REFERENCES accounts(id),
    file_hash     TEXT NOT NULL,
    encoding      TEXT NOT NULL DEFAULT 'utf-8',
    row_total     INTEGER NOT NULL DEFAULT 0,
    row_ok        INTEGER NOT NULL DEFAULT 0,
    row_duplicate INTEGER NOT NULL DEFAULT 0,
    row_invalid   INTEGER NOT NULL DEFAULT 0,
    status        TEXT NOT NULL DEFAULT 'preview'
                  CHECK (status IN ('preview','committed','discarded')),
    mapping_json  TEXT NOT NULL DEFAULT '{}',
    created_at    TEXT NOT NULL,
    committed_at  TEXT
);
CREATE INDEX ix_import_batches_ledger ON import_batches(ledger_id, created_at DESC);

CREATE TABLE import_rows (
    id             TEXT PRIMARY KEY,
    batch_id       TEXT NOT NULL REFERENCES import_batches(id),
    row_no         INTEGER NOT NULL,
    occurred_on    TEXT NOT NULL DEFAULT '',
    kind           TEXT NOT NULL DEFAULT '',
    amount_minor   INTEGER NOT NULL DEFAULT 0,
    currency_code  TEXT NOT NULL,
    category_id    TEXT,
    payee          TEXT NOT NULL DEFAULT '',
    note           TEXT NOT NULL DEFAULT '',
    external_id    TEXT NOT NULL DEFAULT '',
    fingerprint    TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT 'ok'
                   CHECK (status IN ('ok','duplicate','invalid')),
    error          TEXT NOT NULL DEFAULT '',
    transaction_id TEXT,
    raw_json       TEXT NOT NULL DEFAULT '{}',
    UNIQUE (batch_id, row_no)
);
CREATE INDEX ix_import_rows_status ON import_rows(batch_id, status);

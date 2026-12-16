-- P3: API tokens. Rate limiting is in-memory and needs no table.

CREATE TABLE api_tokens (
    id           TEXT PRIMARY KEY,
    ledger_id    TEXT NOT NULL REFERENCES ledgers(id),
    name         TEXT NOT NULL,
    token_hash   TEXT NOT NULL UNIQUE,
    prefix       TEXT NOT NULL,
    scope        TEXT NOT NULL DEFAULT 'write' CHECK (scope IN ('write','admin')),
    created_at   TEXT NOT NULL,
    last_used_at TEXT,
    revoked_at   TEXT
);
CREATE INDEX ix_api_tokens_ledger ON api_tokens(ledger_id, created_at DESC);

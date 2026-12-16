-- P4: accounts, sessions, password resets, audit and system settings.

ALTER TABLE users ADD COLUMN password_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN role TEXT NOT NULL DEFAULT 'user';
ALTER TABLE users ADD COLUMN status TEXT NOT NULL DEFAULT 'active';
ALTER TABLE users ADD COLUMN ledger_id TEXT;
ALTER TABLE users ADD COLUMN updated_at TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN last_login_at TEXT;
ALTER TABLE users ADD COLUMN deleted_at TEXT;
ALTER TABLE users ADD COLUMN version INTEGER NOT NULL DEFAULT 1;

UPDATE users SET role = 'admin', status = 'active', ledger_id = 'ledger_default',
  updated_at = created_at WHERE id = 'usr_local';
UPDATE users SET updated_at = created_at WHERE updated_at = '';

CREATE INDEX ix_users_created ON users(created_at DESC, id);
CREATE INDEX ix_users_ledger ON users(ledger_id);

-- The P0 sessions table was never used by the single-token server; replace it
-- with the login-session shape used by the account lifecycle.
DROP TABLE IF EXISTS sessions;

CREATE TABLE sessions (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id),
    token_hash   TEXT NOT NULL UNIQUE,
    user_agent   TEXT NOT NULL DEFAULT '',
    ip           TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    last_seen_at TEXT NOT NULL,
    expires_at   TEXT NOT NULL,
    revoked_at   TEXT
);
CREATE INDEX ix_sessions_user ON sessions(user_id, created_at DESC);
CREATE INDEX ix_sessions_hash ON sessions(token_hash);

CREATE TABLE password_resets (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id),
    token_hash TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    used_at    TEXT
);
CREATE INDEX ix_password_resets_user ON password_resets(user_id, created_at DESC);

CREATE TABLE audit_log (
    id            TEXT PRIMARY KEY,
    actor_user_id TEXT NOT NULL DEFAULT '',
    action        TEXT NOT NULL,
    entity_type   TEXT NOT NULL DEFAULT '',
    entity_id     TEXT NOT NULL DEFAULT '',
    detail        TEXT NOT NULL DEFAULT '',
    ip            TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL
);
CREATE INDEX ix_audit_created ON audit_log(created_at DESC, id);
CREATE INDEX ix_audit_actor ON audit_log(actor_user_id, created_at DESC);

CREATE TABLE system_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    updated_by TEXT NOT NULL DEFAULT ''
);

INSERT OR IGNORE INTO system_settings(key, value, updated_at, updated_by) VALUES
  ('site_name', 'Duebook', '2026-12-15T00:00:00Z', 'system'),
  ('allow_registration', '0', '2026-12-15T00:00:00Z', 'system'),
  ('session_ttl_days', '30', '2026-12-15T00:00:00Z', 'system');

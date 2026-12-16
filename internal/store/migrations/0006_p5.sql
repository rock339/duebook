-- P5: login attempt tracking for IP + account lockout.

CREATE TABLE login_attempts (
    scope           TEXT NOT NULL CHECK (scope IN ('ip','account')),
    subject         TEXT NOT NULL,
    failures        INTEGER NOT NULL DEFAULT 0,
    first_failed_at TEXT NOT NULL,
    last_failed_at  TEXT NOT NULL,
    locked_until    TEXT,
    updated_at      TEXT NOT NULL,
    PRIMARY KEY (scope, subject)
);

INSERT OR IGNORE INTO system_settings(key, value, updated_at, updated_by) VALUES
  ('login_max_failures', '5', '2026-12-15T00:00:00Z', 'system'),
  ('login_lockout_minutes', '15', '2026-12-15T00:00:00Z', 'system');

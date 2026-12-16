-- P1: reminders, pending FX and small key/value settings.

ALTER TABLE transactions ADD COLUMN fx_pending INTEGER NOT NULL DEFAULT 0;

CREATE TABLE reminder_rules (
    id          TEXT PRIMARY KEY,
    ledger_id   TEXT NOT NULL REFERENCES ledgers(id),
    source_type TEXT NOT NULL CHECK (source_type IN ('subscription')),
    source_id   TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('renewal','trial_end')),
    offsets_days TEXT NOT NULL DEFAULT '[7,3,1]',
    time_of_day TEXT NOT NULL DEFAULT '09:00',
    channels    TEXT NOT NULL DEFAULT '["inapp"]',
    enabled     INTEGER NOT NULL DEFAULT 1,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    version     INTEGER NOT NULL DEFAULT 1,
    UNIQUE (source_type, source_id, kind)
);

CREATE TABLE reminder_jobs (
    id           TEXT PRIMARY KEY,
    ledger_id    TEXT NOT NULL REFERENCES ledgers(id),
    rule_id      TEXT NOT NULL REFERENCES reminder_rules(id),
    dedupe_key   TEXT NOT NULL UNIQUE,
    title        TEXT NOT NULL,
    body         TEXT NOT NULL,
    scheduled_at TEXT NOT NULL,
    channel      TEXT NOT NULL CHECK (channel IN ('inapp','email')),
    status       TEXT NOT NULL DEFAULT 'pending'
                 CHECK (status IN ('pending','sent','failed','skipped')),
    attempt      INTEGER NOT NULL DEFAULT 0,
    last_error   TEXT NOT NULL DEFAULT '',
    read_at      TEXT,
    created_at   TEXT NOT NULL
);
CREATE INDEX ix_reminder_due ON reminder_jobs(status, scheduled_at);
CREATE INDEX ix_reminder_inapp ON reminder_jobs(channel, status, scheduled_at);

CREATE TABLE app_settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

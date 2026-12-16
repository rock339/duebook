-- P0 schema: 16 business tables.
-- 1 users
CREATE TABLE users (
    id           TEXT PRIMARY KEY,
    email        TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL
);

-- 2 ledgers
CREATE TABLE ledgers (
    id             TEXT PRIMARY KEY,
    owner_user_id  TEXT NOT NULL REFERENCES users(id),
    name           TEXT NOT NULL,
    base_currency  TEXT NOT NULL,
    timezone       TEXT NOT NULL DEFAULT 'Asia/Shanghai',
    week_start     INTEGER NOT NULL DEFAULT 1,
    auto_post      INTEGER NOT NULL DEFAULT 0,
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,
    version        INTEGER NOT NULL DEFAULT 1
);

-- 3 currencies
CREATE TABLE currencies (
    code     TEXT PRIMARY KEY,
    name     TEXT NOT NULL,
    symbol   TEXT NOT NULL,
    exponent INTEGER NOT NULL CHECK (exponent BETWEEN 0 AND 4)
);

-- 4 fx_rates
CREATE TABLE fx_rates (
    base_currency  TEXT NOT NULL,
    quote_currency TEXT NOT NULL,
    rate_date      TEXT NOT NULL,
    rate           TEXT NOT NULL,
    source         TEXT NOT NULL,
    fetched_at     TEXT NOT NULL,
    PRIMARY KEY (base_currency, quote_currency, rate_date)
);

-- 5 accounts
CREATE TABLE accounts (
    id                    TEXT PRIMARY KEY,
    ledger_id             TEXT NOT NULL REFERENCES ledgers(id),
    name                  TEXT NOT NULL,
    type                  TEXT NOT NULL CHECK (type IN ('cash','bank','credit_card','e_wallet','prepaid','other')),
    currency_code         TEXT NOT NULL REFERENCES currencies(code),
    opening_balance_minor INTEGER NOT NULL DEFAULT 0,
    credit_limit_minor    INTEGER,
    archived_at           TEXT,
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL,
    deleted_at            TEXT,
    version               INTEGER NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX ux_accounts_name ON accounts(ledger_id, name) WHERE deleted_at IS NULL;

-- 6 categories
CREATE TABLE categories (
    id         TEXT PRIMARY KEY,
    ledger_id  TEXT NOT NULL REFERENCES ledgers(id),
    parent_id  TEXT REFERENCES categories(id),
    kind       TEXT NOT NULL CHECK (kind IN ('expense','income')),
    name       TEXT NOT NULL,
    icon       TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0,
    is_system  INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    deleted_at TEXT,
    version    INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX ix_categories_ledger ON categories(ledger_id, kind, parent_id);

-- 7 tags
CREATE TABLE tags (
    id         TEXT PRIMARY KEY,
    ledger_id  TEXT NOT NULL REFERENCES ledgers(id),
    name       TEXT NOT NULL,
    color      TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    deleted_at TEXT,
    version    INTEGER NOT NULL DEFAULT 1
);
CREATE UNIQUE INDEX ux_tags_name ON tags(ledger_id, name) WHERE deleted_at IS NULL;

-- 8 transaction_tags
CREATE TABLE transaction_tags (
    transaction_id TEXT NOT NULL REFERENCES transactions(id) ON DELETE CASCADE,
    tag_id         TEXT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (transaction_id, tag_id)
);

-- 9 transactions
CREATE TABLE transactions (
    id                TEXT PRIMARY KEY,
    ledger_id         TEXT NOT NULL REFERENCES ledgers(id),
    kind              TEXT NOT NULL CHECK (kind IN ('expense','income','transfer')),
    account_id        TEXT NOT NULL REFERENCES accounts(id),
    amount_minor      INTEGER NOT NULL CHECK (amount_minor > 0),
    currency_code     TEXT NOT NULL REFERENCES currencies(code),
    fx_rate           TEXT NOT NULL DEFAULT '1',
    fx_date           TEXT NOT NULL,
    base_amount_minor INTEGER NOT NULL,
    category_id       TEXT REFERENCES categories(id),
    transfer_group_id TEXT,
    transfer_peer_id  TEXT,
    transfer_direction TEXT CHECK (transfer_direction IN ('in','out')),
    occurrence_id     TEXT,
    payee             TEXT NOT NULL DEFAULT '',
    note              TEXT NOT NULL DEFAULT '',
    occurred_on       TEXT NOT NULL,
    status            TEXT NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','pending','void')),
    created_by        TEXT NOT NULL DEFAULT 'manual',
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    deleted_at        TEXT,
    version           INTEGER NOT NULL DEFAULT 1,
    CHECK (kind <> 'transfer' OR category_id IS NULL)
);
CREATE INDEX ix_tx_ledger_date ON transactions(ledger_id, occurred_on DESC, id DESC);
CREATE INDEX ix_tx_account_date ON transactions(account_id, occurred_on);
CREATE INDEX ix_tx_category_date ON transactions(category_id, occurred_on);
CREATE INDEX ix_tx_transfer_group ON transactions(transfer_group_id);
CREATE UNIQUE INDEX ux_tx_occurrence ON transactions(occurrence_id)
    WHERE occurrence_id IS NOT NULL AND status <> 'void';

-- 10 recurring_entries
CREATE TABLE recurring_entries (
    id             TEXT PRIMARY KEY,
    ledger_id      TEXT NOT NULL REFERENCES ledgers(id),
    name           TEXT NOT NULL,
    kind           TEXT NOT NULL CHECK (kind IN ('expense','income')),
    account_id     TEXT NOT NULL REFERENCES accounts(id),
    category_id    TEXT REFERENCES categories(id),
    amount_minor   INTEGER NOT NULL CHECK (amount_minor > 0),
    currency_code  TEXT NOT NULL REFERENCES currencies(code),
    cycle_unit     TEXT NOT NULL CHECK (cycle_unit IN ('day','week','month','year')),
    cycle_interval INTEGER NOT NULL CHECK (cycle_interval >= 1),
    anchor_date    TEXT NOT NULL,
    start_date     TEXT NOT NULL,
    end_date       TEXT,
    auto_post      INTEGER NOT NULL DEFAULT 0,
    status         TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','paused','ended')),
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL,
    deleted_at     TEXT,
    version        INTEGER NOT NULL DEFAULT 1
);

-- 11 subscriptions
CREATE TABLE subscriptions (
    id                    TEXT PRIMARY KEY,
    ledger_id             TEXT NOT NULL REFERENCES ledgers(id),
    name                  TEXT NOT NULL,
    vendor                TEXT NOT NULL DEFAULT '',
    category_id           TEXT NOT NULL REFERENCES categories(id),
    account_id            TEXT NOT NULL REFERENCES accounts(id),
    currency_code         TEXT NOT NULL REFERENCES currencies(code),
    amount_minor          INTEGER NOT NULL CHECK (amount_minor > 0),
    cycle_unit            TEXT NOT NULL CHECK (cycle_unit IN ('day','week','month','year')),
    cycle_interval        INTEGER NOT NULL CHECK (cycle_interval >= 1),
    anchor_date           TEXT NOT NULL,
    month_end_anchor      INTEGER NOT NULL DEFAULT 0,
    trial_end_date        TEXT,
    auto_renew            INTEGER NOT NULL DEFAULT 1,
    status                TEXT NOT NULL DEFAULT 'active'
                          CHECK (status IN ('active','trial','paused','canceled','ended','archived')),
    cancel_effective_date TEXT,
    cancel_reason         TEXT NOT NULL DEFAULT '',
    pause_from            TEXT,
    pause_to              TEXT,
    url                   TEXT NOT NULL DEFAULT '',
    note                  TEXT NOT NULL DEFAULT '',
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL,
    deleted_at            TEXT,
    version               INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX ix_subscriptions_ledger ON subscriptions(ledger_id, status, anchor_date);

-- 12 price_versions
CREATE TABLE price_versions (
    id              TEXT PRIMARY KEY,
    subscription_id TEXT NOT NULL REFERENCES subscriptions(id),
    effective_from  TEXT NOT NULL,
    amount_minor    INTEGER NOT NULL CHECK (amount_minor > 0),
    currency_code   TEXT NOT NULL REFERENCES currencies(code),
    reason          TEXT NOT NULL CHECK (reason IN
                    ('initial','promo','promo_end','price_change','plan_change','tax','manual')),
    note            TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_price_version ON price_versions(subscription_id, effective_from);

-- 13 occurrences
CREATE TABLE occurrences (
    id                TEXT PRIMARY KEY,
    ledger_id         TEXT NOT NULL REFERENCES ledgers(id),
    source_type       TEXT NOT NULL CHECK (source_type IN ('subscription','recurring_entry')),
    source_id         TEXT NOT NULL,
    due_date          TEXT NOT NULL,
    amount_minor      INTEGER NOT NULL CHECK (amount_minor > 0),
    currency_code     TEXT NOT NULL REFERENCES currencies(code),
    fx_rate           TEXT NOT NULL DEFAULT '1',
    fx_date           TEXT NOT NULL,
    base_amount_minor INTEGER NOT NULL,
    price_version_id  TEXT REFERENCES price_versions(id),
    status            TEXT NOT NULL DEFAULT 'planned'
                      CHECK (status IN ('planned','pending_confirmation','posted','skipped','missed','void')),
    transaction_id    TEXT,
    dedupe_key        TEXT NOT NULL UNIQUE,
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    version           INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX ix_occ_ledger_date ON occurrences(ledger_id, due_date, status);
CREATE INDEX ix_occ_source ON occurrences(source_type, source_id, due_date);

-- 14 budgets
CREATE TABLE budgets (
    id           TEXT PRIMARY KEY,
    ledger_id    TEXT NOT NULL REFERENCES ledgers(id),
    period       TEXT NOT NULL CHECK (period IN ('month','year')),
    scope        TEXT NOT NULL CHECK (scope IN ('total','category')),
    category_id  TEXT REFERENCES categories(id),
    amount_minor INTEGER NOT NULL CHECK (amount_minor > 0),
    currency_code TEXT NOT NULL REFERENCES currencies(code),
    start_month  TEXT NOT NULL,
    rollover     INTEGER NOT NULL DEFAULT 0,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    deleted_at   TEXT,
    version      INTEGER NOT NULL DEFAULT 1,
    CHECK ((scope = 'total' AND category_id IS NULL) OR (scope = 'category' AND category_id IS NOT NULL))
);
CREATE UNIQUE INDEX ux_budget_scope ON budgets(ledger_id, period, start_month, COALESCE(category_id, ''))
    WHERE deleted_at IS NULL;

-- 15 change_events
CREATE TABLE change_events (
    id             TEXT PRIMARY KEY,
    ledger_id      TEXT NOT NULL REFERENCES ledgers(id),
    entity_type    TEXT NOT NULL,
    entity_id      TEXT NOT NULL,
    action         TEXT NOT NULL,
    effective_date TEXT NOT NULL,
    before_json    TEXT NOT NULL DEFAULT '{}',
    after_json     TEXT NOT NULL DEFAULT '{}',
    actor          TEXT NOT NULL DEFAULT 'local',
    created_at     TEXT NOT NULL
);
CREATE INDEX ix_change_entity ON change_events(entity_type, entity_id, created_at);

-- 16 sessions
CREATE TABLE sessions (
    id                 TEXT PRIMARY KEY,
    user_id            TEXT NOT NULL REFERENCES users(id),
    refresh_token_hash TEXT NOT NULL,
    device_id          TEXT NOT NULL DEFAULT '',
    platform           TEXT NOT NULL DEFAULT 'web',
    expires_at         TEXT NOT NULL,
    revoked_at         TEXT,
    created_at         TEXT NOT NULL,
    last_seen_at       TEXT NOT NULL
);
CREATE INDEX ix_sessions_user ON sessions(user_id, expires_at);

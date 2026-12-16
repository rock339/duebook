// Package domain holds the data shapes shared by the store, service and API layers.
package domain

// Account is a wallet or bank account in a ledger.
type Account struct {
	ID                  string  `json:"id"`
	LedgerID            string  `json:"ledger_id"`
	Name                string  `json:"name"`
	Type                string  `json:"type"`
	CurrencyCode        string  `json:"currency_code"`
	OpeningBalanceMinor int64   `json:"opening_balance_minor"`
	CreditLimitMinor    *int64  `json:"credit_limit_minor,omitempty"`
	BalanceMinor        int64   `json:"balance_minor"`
	ArchivedAt          *string `json:"archived_at,omitempty"`
	CreatedAt           string  `json:"created_at"`
	UpdatedAt           string  `json:"updated_at"`
	Version             int64   `json:"version"`
}

// Currency describes a supported money unit: code, display name, symbol and
// the number of minor-unit digits (e.g. 2 for most currencies, 0 for JPY).
type Currency struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Symbol   string `json:"symbol"`
	Exponent int    `json:"exponent"`
}

// Category is a two-level income or expense category.
type Category struct {
	ID        string  `json:"id"`
	LedgerID  string  `json:"ledger_id"`
	ParentID  *string `json:"parent_id,omitempty"`
	Kind      string  `json:"kind"`
	Name      string  `json:"name"`
	Icon      string  `json:"icon"`
	SortOrder int     `json:"sort_order"`
	IsSystem  bool    `json:"is_system"`
	Version   int64   `json:"version"`
}

// Tag is a free-form label attached to transactions.
type Tag struct {
	ID        string `json:"id"`
	LedgerID  string `json:"ledger_id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	Version   int64  `json:"version"`
	CreatedAt string `json:"created_at"`
}

// Transaction is a posted or pending movement of money.
type Transaction struct {
	ID                string  `json:"id"`
	LedgerID          string  `json:"ledger_id"`
	Kind              string  `json:"kind"`
	AccountID         string  `json:"account_id"`
	AmountMinor       int64   `json:"amount_minor"`
	CurrencyCode      string  `json:"currency_code"`
	FxRate            string  `json:"fx_rate"`
	FxDate            string  `json:"fx_date"`
	BaseAmountMinor   int64   `json:"base_amount_minor"`
	CategoryID        *string `json:"category_id,omitempty"`
	TransferGroupID   *string `json:"transfer_group_id,omitempty"`
	TransferPeerID    *string `json:"transfer_peer_id,omitempty"`
	TransferDirection *string `json:"transfer_direction,omitempty"`
	OccurrenceID      *string `json:"occurrence_id,omitempty"`
	ExternalID        *string `json:"external_id,omitempty"`
	Payee             string  `json:"payee"`
	Note              string  `json:"note"`
	OccurredOn        string  `json:"occurred_on"`
	Status            string  `json:"status"`
	FxPending         bool    `json:"fx_pending"`
	CreatedBy         string  `json:"created_by"`
	CreatedAt         string  `json:"created_at"`
	UpdatedAt         string  `json:"updated_at"`
	Version           int64   `json:"version"`
}

// Subscription is a recurring paid service with price history.
type Subscription struct {
	ID                  string   `json:"id"`
	LedgerID            string   `json:"ledger_id"`
	Name                string   `json:"name"`
	Vendor              string   `json:"vendor"`
	CategoryID          string   `json:"category_id"`
	AccountID           string   `json:"account_id"`
	CurrencyCode        string   `json:"currency_code"`
	AmountMinor         int64    `json:"amount_minor"`
	CycleUnit           string   `json:"cycle_unit"`
	CycleInterval       int      `json:"cycle_interval"`
	AnchorDate          string   `json:"anchor_date"`
	MonthEndAnchor      bool     `json:"month_end_anchor"`
	TrialEndDate        *string  `json:"trial_end_date,omitempty"`
	AutoRenew           bool     `json:"auto_renew"`
	Status              string   `json:"status"`
	CancelEffectiveDate *string  `json:"cancel_effective_date,omitempty"`
	CancelReason        string   `json:"cancel_reason"`
	PauseFrom           *string  `json:"pause_from,omitempty"`
	PauseTo             *string  `json:"pause_to,omitempty"`
	URL                 string   `json:"url"`
	Note                string   `json:"note"`
	NextDueDate         *string  `json:"next_due_date,omitempty"`
	NextThree           []string `json:"next_three"`
	Version             int64    `json:"version"`
	CreatedAt           string   `json:"created_at,omitempty"`
	UpdatedAt           string   `json:"updated_at,omitempty"`
}

// PriceVersion is an append-only price change record.
type PriceVersion struct {
	ID             string `json:"id"`
	SubscriptionID string `json:"subscription_id"`
	EffectiveFrom  string `json:"effective_from"`
	AmountMinor    int64  `json:"amount_minor"`
	CurrencyCode   string `json:"currency_code"`
	Reason         string `json:"reason"`
	Note           string `json:"note"`
	CreatedAt      string `json:"created_at"`
}

// Occurrence is a planned charge belonging to a subscription.
type Occurrence struct {
	ID              string  `json:"id"`
	LedgerID        string  `json:"ledger_id"`
	SourceType      string  `json:"source_type"`
	SourceID        string  `json:"source_id"`
	DueDate         string  `json:"due_date"`
	AmountMinor     int64   `json:"amount_minor"`
	CurrencyCode    string  `json:"currency_code"`
	FxRate          string  `json:"fx_rate"`
	FxDate          string  `json:"fx_date"`
	BaseAmountMinor int64   `json:"base_amount_minor"`
	PriceVersionID  *string `json:"price_version_id,omitempty"`
	Status          string  `json:"status"`
	TransactionID   *string `json:"transaction_id,omitempty"`
	Version         int64   `json:"version"`
}

// Budget is a monthly or yearly spending limit.
type Budget struct {
	ID           string  `json:"id"`
	LedgerID     string  `json:"ledger_id"`
	Period       string  `json:"period"`
	Scope        string  `json:"scope"`
	CategoryID   *string `json:"category_id,omitempty"`
	AmountMinor  int64   `json:"amount_minor"`
	CurrencyCode string  `json:"currency_code"`
	StartMonth   string  `json:"start_month"`
	Rollover     bool    `json:"rollover"`
	Version      int64   `json:"version"`
}

// BudgetUsage is the computed execution state for one budget in a month.
type BudgetUsage struct {
	BudgetID       string `json:"budget_id"`
	Scope          string `json:"scope"`
	CategoryID     string `json:"category_id,omitempty"`
	LimitMinor     int64  `json:"limit_minor"`
	SpentMinor     int64  `json:"spent_minor"`
	RemainingMinor int64  `json:"remaining_minor"`
	UsedRatio      string `json:"used_ratio"`
}

// ChangeEvent is an append-only audit record.
type ChangeEvent struct {
	ID            string `json:"id"`
	EntityType    string `json:"entity_type"`
	EntityID      string `json:"entity_id"`
	Action        string `json:"action"`
	EffectiveDate string `json:"effective_date"`
	BeforeJSON    string `json:"before_json"`
	AfterJSON     string `json:"after_json"`
	Actor         string `json:"actor"`
	CreatedAt     string `json:"created_at"`
}

// Ledger is the single book owned by the local user.
type Ledger struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	BaseCurrency string `json:"base_currency"`
	Timezone     string `json:"timezone"`
	WeekStart    int    `json:"week_start"`
	AutoPost     bool   `json:"auto_post"`
	Version      int64  `json:"version"`
}

// NewTransaction is the input for creating a transaction.
type NewTransaction struct {
	ID              string
	Kind            string
	AccountID       string
	AmountMinor     int64
	CategoryID      *string
	Payee           string
	Note            string
	OccurredOn      string
	Status          string
	CreatedBy       string
	TransferGroupID string
	TransferPeerID  string
}

// ReminderRule configures when a subscription reminder fires.
type ReminderRule struct {
	ID          string   `json:"id"`
	LedgerID    string   `json:"ledger_id"`
	SourceType  string   `json:"source_type"`
	SourceID    string   `json:"source_id"`
	Kind        string   `json:"kind"`
	OffsetsDays []int    `json:"offsets_days"`
	TimeOfDay   string   `json:"time_of_day"`
	Channels    []string `json:"channels"`
	Enabled     bool     `json:"enabled"`
	Version     int64    `json:"version"`
}

// ReminderJob is a scheduled notification delivery.
type ReminderJob struct {
	ID          string  `json:"id"`
	LedgerID    string  `json:"ledger_id"`
	RuleID      string  `json:"rule_id"`
	DedupeKey   string  `json:"-"`
	Title       string  `json:"title"`
	Body        string  `json:"body"`
	ScheduledAt string  `json:"scheduled_at"`
	Channel     string  `json:"channel"`
	Status      string  `json:"status"`
	Attempt     int     `json:"attempt"`
	LastError   string  `json:"last_error,omitempty"`
	ReadAt      *string `json:"read_at,omitempty"`
	Recipient   string  `json:"-"`
}

// ImportBatch is one uploaded bill file awaiting confirmation.
type ImportBatch struct {
	ID           string  `json:"id"`
	Filename     string  `json:"filename"`
	Format       string  `json:"format"`
	Encoding     string  `json:"encoding"`
	RowTotal     int     `json:"row_total"`
	RowOK        int     `json:"row_ok"`
	RowDuplicate int     `json:"row_duplicate"`
	RowInvalid   int     `json:"row_invalid"`
	Status       string  `json:"status"`
	CreatedAt    string  `json:"created_at"`
	CommittedAt  *string `json:"committed_at,omitempty"`
}

// ImportRow is one parsed line with its dedupe verdict.
type ImportRow struct {
	ID           string  `json:"id"`
	RowNo        int     `json:"row_no"`
	OccurredOn   string  `json:"occurred_on"`
	Kind         string  `json:"kind"`
	AmountMinor  int64   `json:"amount_minor"`
	CurrencyCode string  `json:"currency_code"`
	CategoryID   *string `json:"category_id,omitempty"`
	Payee        string  `json:"payee"`
	Note         string  `json:"note"`
	ExternalID   string  `json:"external_id,omitempty"`
	Status       string  `json:"status"`
	Error        string  `json:"error,omitempty"`
}

// ImportCommit summarises a confirmed import.
type ImportCommit struct {
	BatchID    string `json:"batch_id"`
	Imported   int    `json:"imported"`
	Duplicates int    `json:"duplicates"`
	Failed     int    `json:"failed"`
}

// APIToken is a hashed API credential. The plaintext is only returned on create.
type APIToken struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Prefix     string  `json:"prefix"`
	Scope      string  `json:"scope"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at,omitempty"`
	RevokedAt  *string `json:"revoked_at,omitempty"`
}

// User is an account that can sign in with email and password.
type User struct {
	ID          string  `json:"id"`
	Email       string  `json:"email"`
	DisplayName string  `json:"display_name"`
	Role        string  `json:"role"`
	Status      string  `json:"status"`
	LedgerID    string  `json:"ledger_id"`
	LastLoginAt *string `json:"last_login_at,omitempty"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
	Version     int64   `json:"version"`
}

// Session is a bearer login session owned by a user.
type Session struct {
	ID         string  `json:"id"`
	UserID     string  `json:"user_id"`
	UserAgent  string  `json:"user_agent"`
	IP         string  `json:"ip"`
	CreatedAt  string  `json:"created_at"`
	LastSeenAt string  `json:"last_seen_at"`
	ExpiresAt  string  `json:"expires_at"`
	RevokedAt  *string `json:"revoked_at,omitempty"`
	Current    bool    `json:"current"`
}

// AuditEntry is an append-only security and administration record.
type AuditEntry struct {
	ID          string `json:"id"`
	ActorUserID string `json:"actor_user_id"`
	Action      string `json:"action"`
	EntityType  string `json:"entity_type"`
	EntityID    string `json:"entity_id"`
	Detail      string `json:"detail"`
	IP          string `json:"ip"`
	CreatedAt   string `json:"created_at"`
}

// Category system keys are stable semantic identifiers shared by the seed data
// and the bill importer. They must never be confused with category IDs.
const (
	CategoryKeyFood         = "food"
	CategoryKeyTransport    = "transport"
	CategoryKeyShopping     = "shopping"
	CategoryKeyHome         = "home"
	CategoryKeyFun          = "fun"
	CategoryKeySubscription = "subscription"
	CategoryKeyHealth       = "health"
	CategoryKeyOther        = "other"
	CategoryKeySalary       = "salary"
	CategoryKeyBonus        = "bonus"
	CategoryKeyOtherIncome  = "other_income"
)

// SystemSettings are runtime switches editable by administrators.
type SystemSettings struct {
	SiteName            string `json:"site_name"`
	AllowRegistration   bool   `json:"allow_registration"`
	SessionTTLDays      int    `json:"session_ttl_days"`
	LoginMaxFailures    int    `json:"login_max_failures"`
	LoginLockoutMinutes int    `json:"login_lockout_minutes"`
	UpdatedAt           string `json:"updated_at"`
	UpdatedBy           string `json:"updated_by"`
}

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"duebook/internal/cycle"
	"duebook/internal/domain"
)

// NewSubscription is the input for creating a subscription.
type NewSubscription struct {
	ID            string
	Name          string
	Vendor        string
	CategoryID    string
	AccountID     string
	CurrencyCode  string
	AmountMinor   int64
	CycleUnit     string
	CycleInterval int
	AnchorDate    string
	TrialEndDate  *string
	AutoRenew     bool
	URL           string
	Note          string
}

const subColumns = `id, ledger_id, name, vendor, category_id, account_id, currency_code,
	amount_minor, cycle_unit, cycle_interval, anchor_date, month_end_anchor,
	trial_end_date, auto_renew, status, cancel_effective_date, cancel_reason,
	pause_from, pause_to, url, note, version, created_at, updated_at`

func scanSubscription(scan func(...any) error) (domain.Subscription, error) {
	var s domain.Subscription
	var monthEnd, autoRenew int
	var trial, cancel, pauseFrom, pauseTo sql.NullString
	err := scan(&s.ID, &s.LedgerID, &s.Name, &s.Vendor, &s.CategoryID, &s.AccountID,
		&s.CurrencyCode, &s.AmountMinor, &s.CycleUnit, &s.CycleInterval, &s.AnchorDate,
		&monthEnd, &trial, &autoRenew, &s.Status, &cancel, &s.CancelReason,
		&pauseFrom, &pauseTo, &s.URL, &s.Note, &s.Version, &s.CreatedAt, &s.UpdatedAt)
	s.MonthEndAnchor = monthEnd == 1
	s.AutoRenew = autoRenew == 1
	if trial.Valid {
		v := trial.String
		s.TrialEndDate = &v
	}
	if cancel.Valid {
		v := cancel.String
		s.CancelEffectiveDate = &v
	}
	if pauseFrom.Valid {
		v := pauseFrom.String
		s.PauseFrom = &v
	}
	if pauseTo.Valid {
		v := pauseTo.String
		s.PauseTo = &v
	}
	s.NextThree = []string{}
	return s, err
}

func deriveStatus(s *domain.Subscription, today string) {
	switch {
	case s.Status == "archived":
	case s.CancelEffectiveDate != nil && today > *s.CancelEffectiveDate:
		s.Status = "ended"
	case s.PauseTo != nil && today <= *s.PauseTo:
		s.Status = "paused"
	case s.TrialEndDate != nil && today <= *s.TrialEndDate:
		s.Status = "trial"
	default:
		s.Status = "active"
	}
}

// CreateSubscription inserts a subscription, its first price version and future occurrences.
func (s *Store) CreateSubscription(ctx context.Context, ledgerID string, in NewSubscription) (domain.Subscription, error) {
	anchor, err := cycle.Parse(in.AnchorDate)
	if err != nil {
		return domain.Subscription{}, &domain.ValidationError{Field: "anchor_date", Code: "invalid_date"}
	}
	if in.TrialEndDate != nil {
		trial, terr := cycle.Parse(*in.TrialEndDate)
		if terr != nil {
			return domain.Subscription{}, &domain.ValidationError{Field: "trial_end_date", Code: "invalid_date"}
		}
		if trial.After(anchor) {
			return domain.Subscription{}, &domain.ValidationError{Field: "trial_end_date", Code: "must_not_be_after_anchor"}
		}
	}
	if err := s.validateSubscriptionRefs(ctx, ledgerID, in.AccountID, in.CategoryID, in.CurrencyCode); err != nil {
		return domain.Subscription{}, err
	}
	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return domain.Subscription{}, err
	}

	sub := domain.Subscription{
		ID:             in.ID,
		LedgerID:       ledgerID,
		Name:           in.Name,
		Vendor:         in.Vendor,
		CategoryID:     in.CategoryID,
		AccountID:      in.AccountID,
		CurrencyCode:   in.CurrencyCode,
		AmountMinor:    in.AmountMinor,
		CycleUnit:      in.CycleUnit,
		CycleInterval:  in.CycleInterval,
		AnchorDate:     in.AnchorDate,
		MonthEndAnchor: cycle.IsMonthEnd(anchor),
		TrialEndDate:   in.TrialEndDate,
		AutoRenew:      in.AutoRenew,
		Status:         "active",
		URL:            in.URL,
		Note:           in.Note,
		Version:        1,
	}
	if sub.ID == "" {
		sub.ID = domain.NewID()
	}
	deriveStatus(&sub, today)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Subscription{}, fmt.Errorf("begin subscription: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := domain.Now()
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO subscriptions(id, ledger_id, name, vendor, category_id, account_id,
			currency_code, amount_minor, cycle_unit, cycle_interval, anchor_date,
			month_end_anchor, trial_end_date, auto_renew, status, url, note,
			created_at, updated_at, version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
		sub.ID, ledgerID, sub.Name, sub.Vendor, sub.CategoryID, sub.AccountID,
		sub.CurrencyCode, sub.AmountMinor, sub.CycleUnit, sub.CycleInterval,
		sub.AnchorDate, boolInt(sub.MonthEndAnchor), sub.TrialEndDate,
		boolInt(sub.AutoRenew), sub.Status, sub.URL, sub.Note, now, now); err != nil {
		return domain.Subscription{}, fmt.Errorf("insert subscription: %w", err)
	}

	pvID := domain.NewID()
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO price_versions(id, subscription_id, effective_from, amount_minor,
			currency_code, reason, note, created_at)
		 VALUES (?, ?, ?, ?, ?, 'initial', '', ?)`,
		pvID, sub.ID, sub.AnchorDate, sub.AmountMinor, sub.CurrencyCode, now); err != nil {
		return domain.Subscription{}, fmt.Errorf("insert initial price: %w", err)
	}
	if err = s.recordChangeQ(ctx, tx, ledgerID, "subscription", sub.ID, "create",
		today, "{}", changeJSON("name", sub.Name)); err != nil {
		return domain.Subscription{}, err
	}
	if err = s.ensureReminderRulesQ(ctx, tx, ledgerID, sub.ID, sub.TrialEndDate); err != nil {
		return domain.Subscription{}, err
	}
	if err = s.generateOccurrencesQ(ctx, tx, sub, today); err != nil {
		return domain.Subscription{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Subscription{}, fmt.Errorf("commit subscription: %w", err)
	}
	return s.GetSubscription(ctx, ledgerID, sub.ID)
}

// ListSubscriptions returns subscriptions with the next due date.
func (s *Store) ListSubscriptions(ctx context.Context, ledgerID string, includeArchived bool) ([]domain.Subscription, error) {
	q := "SELECT " + subColumns + ` FROM subscriptions
		WHERE ledger_id = ? AND deleted_at IS NULL`
	if !includeArchived {
		q += " AND status <> 'archived'"
	}
	q += " ORDER BY created_at, id"
	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, q, ledgerID)
	if err != nil {
		return nil, fmt.Errorf("list subscriptions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Subscription, 0, 16)
	for rows.Next() {
		sub, scanErr := scanSubscription(rows.Scan)
		if scanErr != nil {
			return nil, fmt.Errorf("scan subscription: %w", scanErr)
		}
		deriveStatus(&sub, today)
		out = append(out, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate subscriptions: %w", err)
	}
	if err := s.fillSchedules(ctx, out, today); err != nil {
		return nil, err
	}
	return out, nil
}

// GetSubscription loads one subscription with schedule preview.
func (s *Store) GetSubscription(ctx context.Context, ledgerID, id string) (domain.Subscription, error) {
	row := s.db.QueryRowContext(ctx,
		"SELECT "+subColumns+` FROM subscriptions
		 WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`, ledgerID, id)
	sub, err := scanSubscription(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return sub, &domain.NotFoundError{Entity: "subscription", ID: id}
	}
	if err != nil {
		return sub, fmt.Errorf("get subscription: %w", err)
	}
	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return sub, err
	}
	deriveStatus(&sub, today)
	if err := s.fillSchedule(ctx, &sub, today); err != nil {
		return sub, err
	}
	return sub, nil
}

func (s *Store) fillSchedule(ctx context.Context, sub *domain.Subscription, today string) error {
	rows, err := s.db.QueryContext(ctx,
		`SELECT due_date FROM occurrences
		 WHERE source_type = 'subscription' AND source_id = ?
		   AND status IN ('planned','pending_confirmation') AND due_date >= ?
		 ORDER BY due_date LIMIT 3`, sub.ID, today)
	if err != nil {
		return fmt.Errorf("load schedule: %w", err)
	}
	defer func() { _ = rows.Close() }()

	dates := make([]string, 0, 3)
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return fmt.Errorf("scan schedule: %w", err)
		}
		dates = append(dates, d)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate schedule: %w", err)
	}
	sub.NextThree = dates
	if len(dates) > 0 {
		sub.NextDueDate = &dates[0]
	}
	return nil
}

// fillSchedules loads the next planned dates for many subscriptions in one query.
func (s *Store) fillSchedules(ctx context.Context, subs []domain.Subscription, today string) error {
	if len(subs) == 0 {
		return nil
	}
	placeholders := make([]string, len(subs))
	args := make([]any, 0, len(subs)+1)
	for i := range subs {
		placeholders[i] = "?"
		args = append(args, subs[i].ID)
	}
	args = append(args, today)
	rows, err := s.db.QueryContext(ctx,
		`SELECT source_id, due_date FROM occurrences
		 WHERE source_type = 'subscription' AND source_id IN (`+strings.Join(placeholders, ",")+`)
		   AND status IN ('planned','pending_confirmation') AND due_date >= ?
		 ORDER BY source_id, due_date`, args...)
	if err != nil {
		return fmt.Errorf("load schedules: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byID := make(map[string][]string, len(subs))
	for rows.Next() {
		var id, due string
		if err := rows.Scan(&id, &due); err != nil {
			return fmt.Errorf("scan schedule: %w", err)
		}
		if len(byID[id]) < 3 {
			byID[id] = append(byID[id], due)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate schedules: %w", err)
	}
	for i := range subs {
		dates := byID[subs[i].ID]
		if dates == nil {
			dates = []string{}
		}
		subs[i].NextThree = dates
		if len(dates) > 0 {
			first := dates[0]
			subs[i].NextDueDate = &first
		}
	}
	return nil
}

// UpdateSubscription updates mutable fields and regenerates future planned occurrences.
func (s *Store) UpdateSubscription(ctx context.Context, ledgerID string, in domain.Subscription, version int64) (domain.Subscription, error) {
	current, err := s.GetSubscription(ctx, ledgerID, in.ID)
	if err != nil {
		return domain.Subscription{}, err
	}
	if err := s.validateSubscriptionRefs(ctx, ledgerID, in.AccountID, in.CategoryID, in.CurrencyCode); err != nil {
		return domain.Subscription{}, err
	}
	anchor, err := cycle.Parse(in.AnchorDate)
	if err != nil {
		return domain.Subscription{}, &domain.ValidationError{Field: "anchor_date", Code: "invalid_date"}
	}
	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return domain.Subscription{}, err
	}
	monthEnd := cycle.IsMonthEnd(anchor)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Subscription{}, fmt.Errorf("begin update subscription: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE subscriptions SET name = ?, vendor = ?, category_id = ?, account_id = ?,
			currency_code = ?, amount_minor = ?, cycle_unit = ?, cycle_interval = ?,
			anchor_date = ?, month_end_anchor = ?, trial_end_date = ?, auto_renew = ?,
			url = ?, note = ?, updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ? AND deleted_at IS NULL`,
		in.Name, in.Vendor, in.CategoryID, in.AccountID, in.CurrencyCode,
		in.AmountMinor, in.CycleUnit, in.CycleInterval, in.AnchorDate, boolInt(monthEnd),
		in.TrialEndDate, boolInt(in.AutoRenew), in.URL, in.Note, domain.Now(),
		ledgerID, in.ID, version)
	if err != nil {
		return domain.Subscription{}, fmt.Errorf("update subscription: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.Subscription{}, &domain.ConflictError{Code: "version_conflict", Message: "subscription version mismatch"}
	}

	priceChanged := current.AmountMinor != in.AmountMinor || current.CurrencyCode != in.CurrencyCode
	if priceChanged {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO price_versions(id, subscription_id, effective_from, amount_minor,
				currency_code, reason, note, created_at)
			 VALUES (?, ?, ?, ?, ?, 'price_change', 'updated via API', ?)
			 ON CONFLICT(subscription_id, effective_from) DO UPDATE SET
				amount_minor = excluded.amount_minor,
				currency_code = excluded.currency_code,
				reason = 'price_change',
				note = 'updated via API'`,
			domain.NewID(), in.ID, today, in.AmountMinor, in.CurrencyCode, domain.Now())
		if err != nil {
			return domain.Subscription{}, fmt.Errorf("insert price change: %w", err)
		}
	}
	if err = s.recordChangeQ(ctx, tx, ledgerID, "subscription", in.ID, "update",
		today, "{}", changeJSON("name", in.Name)); err != nil {
		return domain.Subscription{}, err
	}
	if err = s.ensureReminderRulesQ(ctx, tx, ledgerID, in.ID, in.TrialEndDate); err != nil {
		return domain.Subscription{}, err
	}

	// Rebuild the future plan; posted and skipped rows stay untouched.
	if _, err = tx.ExecContext(ctx,
		`DELETE FROM occurrences WHERE source_type = 'subscription' AND source_id = ?
		   AND status = 'planned' AND due_date >= ?`, in.ID, today); err != nil {
		return domain.Subscription{}, fmt.Errorf("clear future occurrences: %w", err)
	}
	updated, err := scanSubscription(func(dest ...any) error {
		return tx.QueryRowContext(ctx, "SELECT "+subColumns+" FROM subscriptions WHERE id = ?", in.ID).Scan(dest...)
	})
	if err != nil {
		return domain.Subscription{}, fmt.Errorf("reload subscription: %w", err)
	}
	if err = s.generateOccurrencesQ(ctx, tx, updated, today); err != nil {
		return domain.Subscription{}, err
	}
	// Cancel any not-yet-delivered reminder jobs so stale plans from the old
	// schedule never fire; the next expand pass rebuilds them from the new plan.
	if _, err = s.cancelPendingReminderJobsQ(ctx, tx, in.ID); err != nil {
		return domain.Subscription{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Subscription{}, fmt.Errorf("commit update subscription: %w", err)
	}
	return s.GetSubscription(ctx, ledgerID, in.ID)
}

// DeleteSubscription soft deletes a subscription and voids future plans.
func (s *Store) DeleteSubscription(ctx context.Context, ledgerID, id string, version int64) error {
	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete subscription: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`UPDATE subscriptions SET deleted_at = ?, status = 'archived', version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ? AND deleted_at IS NULL`,
		domain.Now(), ledgerID, id, version)
	if err != nil {
		return fmt.Errorf("delete subscription: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.ConflictError{Code: "version_conflict"}
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE occurrences SET status = 'void', version = version + 1
		 WHERE source_type = 'subscription' AND source_id = ?
		   AND status = 'planned' AND due_date >= ?`, id, today); err != nil {
		return fmt.Errorf("void future occurrences: %w", err)
	}
	if _, err = s.cancelPendingReminderJobsQ(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

// CancelSubscription stops renewal after the effective date.
func (s *Store) CancelSubscription(ctx context.Context, ledgerID, id, effectiveDate, reason string) (domain.Subscription, error) {
	if _, err := cycle.Parse(effectiveDate); err != nil {
		return domain.Subscription{}, &domain.ValidationError{Field: "effective_date", Code: "invalid_date"}
	}
	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return domain.Subscription{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Subscription{}, fmt.Errorf("begin cancel: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err = tx.ExecContext(ctx,
		`UPDATE subscriptions SET auto_renew = 0, cancel_effective_date = ?,
		 cancel_reason = ?, status = CASE WHEN ? > ? THEN 'ended' ELSE status END,
		 updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
		effectiveDate, reason, today, effectiveDate, domain.Now(), ledgerID, id); err != nil {
		return domain.Subscription{}, fmt.Errorf("cancel subscription: %w", err)
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE occurrences SET status = 'void', version = version + 1
		 WHERE source_type = 'subscription' AND source_id = ?
		   AND status = 'planned' AND due_date > ?`, id, effectiveDate); err != nil {
		return domain.Subscription{}, fmt.Errorf("void occurrences after cancel: %w", err)
	}
	if err = s.recordChangeQ(ctx, tx, ledgerID, "subscription", id, "cancel",
		effectiveDate, "{}", changeJSON("reason", reason)); err != nil {
		return domain.Subscription{}, err
	}
	if _, err = s.cancelPendingReminderJobsQ(ctx, tx, id); err != nil {
		return domain.Subscription{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Subscription{}, fmt.Errorf("commit cancel: %w", err)
	}
	return s.GetSubscription(ctx, ledgerID, id)
}

// PauseSubscription skips occurrences in the paused window.
func (s *Store) PauseSubscription(ctx context.Context, ledgerID, id, from, to string) (domain.Subscription, error) {
	if _, err := cycle.Parse(from); err != nil {
		return domain.Subscription{}, &domain.ValidationError{Field: "pause_from", Code: "invalid_date"}
	}
	if _, err := cycle.Parse(to); err != nil {
		return domain.Subscription{}, &domain.ValidationError{Field: "pause_to", Code: "invalid_date"}
	}
	if to < from {
		return domain.Subscription{}, &domain.ValidationError{Field: "pause_to", Code: "must_not_be_before_from"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Subscription{}, fmt.Errorf("begin pause: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err = tx.ExecContext(ctx,
		`UPDATE subscriptions SET status = 'paused', pause_from = ?, pause_to = ?,
		 updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
		from, to, domain.Now(), ledgerID, id); err != nil {
		return domain.Subscription{}, fmt.Errorf("pause subscription: %w", err)
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE occurrences SET status = 'skipped', version = version + 1
		 WHERE source_type = 'subscription' AND source_id = ? AND status = 'planned'
		   AND due_date BETWEEN ? AND ?`, id, from, to); err != nil {
		return domain.Subscription{}, fmt.Errorf("skip paused occurrences: %w", err)
	}
	if err = s.recordChangeQ(ctx, tx, ledgerID, "subscription", id, "pause", from, "{}", changeJSON("pause_to", to)); err != nil {
		return domain.Subscription{}, err
	}
	if _, err = s.cancelPendingReminderJobsQ(ctx, tx, id); err != nil {
		return domain.Subscription{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.Subscription{}, fmt.Errorf("commit pause: %w", err)
	}
	return s.GetSubscription(ctx, ledgerID, id)
}

// ResumeSubscription clears the pause window and restores its occurrences.
func (s *Store) ResumeSubscription(ctx context.Context, ledgerID, id string) (domain.Subscription, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Subscription{}, fmt.Errorf("begin resume: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var from, to sql.NullString
	if err = tx.QueryRowContext(ctx,
		`SELECT pause_from, pause_to FROM subscriptions WHERE ledger_id = ? AND id = ?`,
		ledgerID, id).Scan(&from, &to); err != nil {
		return domain.Subscription{}, &domain.NotFoundError{Entity: "subscription", ID: id}
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE subscriptions SET status = 'active', pause_from = NULL, pause_to = NULL,
		 updated_at = ?, version = version + 1 WHERE ledger_id = ? AND id = ?`,
		domain.Now(), ledgerID, id); err != nil {
		return domain.Subscription{}, fmt.Errorf("resume subscription: %w", err)
	}
	if from.Valid && to.Valid {
		if _, err = tx.ExecContext(ctx,
			`UPDATE occurrences SET status = 'planned', version = version + 1
			 WHERE source_type = 'subscription' AND source_id = ? AND status = 'skipped'
			   AND due_date BETWEEN ? AND ?`, id, from.String, to.String); err != nil {
			return domain.Subscription{}, fmt.Errorf("restore paused occurrences: %w", err)
		}
	}
	if err = tx.Commit(); err != nil {
		return domain.Subscription{}, fmt.Errorf("commit resume: %w", err)
	}
	return s.GetSubscription(ctx, ledgerID, id)
}

// AddPriceVersion appends a price change and refreshes future occurrences.
func (s *Store) AddPriceVersion(ctx context.Context, ledgerID, id string, pv domain.PriceVersion) (domain.PriceVersion, error) {
	if _, err := cycle.Parse(pv.EffectiveFrom); err != nil {
		return domain.PriceVersion{}, &domain.ValidationError{Field: "effective_from", Code: "invalid_date"}
	}
	if pv.AmountMinor <= 0 {
		return domain.PriceVersion{}, &domain.ValidationError{Field: "amount_minor", Code: "must_be_positive"}
	}
	if pv.Reason == "" {
		pv.Reason = "manual"
	}
	if _, err := s.GetSubscription(ctx, ledgerID, id); err != nil {
		return domain.PriceVersion{}, err
	}
	if _, err := s.CurrencyExponent(ctx, pv.CurrencyCode); err != nil {
		return domain.PriceVersion{}, err
	}
	pv.ID = domain.NewID()
	pv.SubscriptionID = id
	pv.CreatedAt = domain.Now()

	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return domain.PriceVersion{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.PriceVersion{}, fmt.Errorf("begin price version: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(ctx,
		`INSERT INTO price_versions(id, subscription_id, effective_from, amount_minor,
			currency_code, reason, note, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		pv.ID, id, pv.EffectiveFrom, pv.AmountMinor, pv.CurrencyCode, pv.Reason, pv.Note, pv.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.PriceVersion{}, &domain.ConflictError{Code: "price_version_overlap"}
		}
		return domain.PriceVersion{}, fmt.Errorf("insert price version: %w", err)
	}

	if pv.EffectiveFrom <= today {
		if _, err = tx.ExecContext(ctx,
			`UPDATE subscriptions SET amount_minor = ?, currency_code = ?, updated_at = ?,
			 version = version + 1 WHERE id = ?`,
			pv.AmountMinor, pv.CurrencyCode, domain.Now(), id); err != nil {
			return domain.PriceVersion{}, fmt.Errorf("sync current price: %w", err)
		}
	}
	if err = s.recordChangeQ(ctx, tx, ledgerID, "subscription", id, "price_change",
		pv.EffectiveFrom, "{}", fmt.Sprintf(`{"amount_minor":%d}`, pv.AmountMinor)); err != nil {
		return domain.PriceVersion{}, err
	}
	cutoff := today
	if pv.EffectiveFrom > cutoff {
		cutoff = pv.EffectiveFrom
	}
	if _, err = tx.ExecContext(ctx,
		`DELETE FROM occurrences WHERE source_type = 'subscription' AND source_id = ?
		   AND status = 'planned' AND due_date >= ?`,
		id, cutoff); err != nil {
		return domain.PriceVersion{}, fmt.Errorf("clear priced occurrences: %w", err)
	}
	reloaded, err := scanSubscription(func(dest ...any) error {
		return tx.QueryRowContext(ctx, "SELECT "+subColumns+" FROM subscriptions WHERE id = ?", id).Scan(dest...)
	})
	if err != nil {
		return domain.PriceVersion{}, fmt.Errorf("reload subscription: %w", err)
	}
	if err = s.generateOccurrencesQ(ctx, tx, reloaded, today); err != nil {
		return domain.PriceVersion{}, err
	}
	if _, err = s.cancelPendingReminderJobsQ(ctx, tx, id); err != nil {
		return domain.PriceVersion{}, err
	}
	if err = tx.Commit(); err != nil {
		return domain.PriceVersion{}, fmt.Errorf("commit price version: %w", err)
	}
	return pv, nil
}

// ListPriceVersions returns the append-only price history.
func (s *Store) ListPriceVersions(ctx context.Context, ledgerID, subID string) ([]domain.PriceVersion, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.id, p.subscription_id, p.effective_from, p.amount_minor,
			p.currency_code, p.reason, p.note, p.created_at
		 FROM price_versions p JOIN subscriptions s ON s.id = p.subscription_id
		 WHERE s.ledger_id = ? AND p.subscription_id = ? ORDER BY p.effective_from`,
		ledgerID, subID)
	if err != nil {
		return nil, fmt.Errorf("list price versions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.PriceVersion, 0, 8)
	for rows.Next() {
		var pv domain.PriceVersion
		if err := rows.Scan(&pv.ID, &pv.SubscriptionID, &pv.EffectiveFrom, &pv.AmountMinor,
			&pv.CurrencyCode, &pv.Reason, &pv.Note, &pv.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan price version: %w", err)
		}
		out = append(out, pv)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate price versions: %w", err)
	}
	return out, nil
}

// ListChangeEvents returns the audit history for an entity.
func (s *Store) ListChangeEvents(ctx context.Context, ledgerID, entityType, entityID string) ([]domain.ChangeEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, entity_type, entity_id, action, effective_date, before_json,
			after_json, actor, created_at FROM change_events
		 WHERE ledger_id = ? AND entity_type = ? AND entity_id = ?
		 ORDER BY created_at DESC`, ledgerID, entityType, entityID)
	if err != nil {
		return nil, fmt.Errorf("list change events: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.ChangeEvent, 0, 8)
	for rows.Next() {
		var e domain.ChangeEvent
		if err := rows.Scan(&e.ID, &e.EntityType, &e.EntityID, &e.Action, &e.EffectiveDate,
			&e.BeforeJSON, &e.AfterJSON, &e.Actor, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan change event: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate change events: %w", err)
	}
	return out, nil
}

func (s *Store) validateSubscriptionRefs(ctx context.Context, ledgerID, accountID, categoryID, currency string) error {
	var accountCurrency string
	err := s.db.QueryRowContext(ctx,
		`SELECT currency_code FROM accounts WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
		ledgerID, accountID).Scan(&accountCurrency)
	if errors.Is(err, sql.ErrNoRows) {
		return &domain.ValidationError{Field: "account_id", Code: "unknown_account"}
	}
	if err != nil {
		return fmt.Errorf("validate account: %w", err)
	}
	if accountCurrency != currency {
		return &domain.ValidationError{Field: "currency_code", Code: "account_currency_mismatch",
			Detail: "subscription currency must match its payment account in P0"}
	}
	var kind string
	err = s.db.QueryRowContext(ctx,
		`SELECT kind FROM categories WHERE ledger_id = ? AND id = ? AND deleted_at IS NULL`,
		ledgerID, categoryID).Scan(&kind)
	if errors.Is(err, sql.ErrNoRows) {
		return &domain.ValidationError{Field: "category_id", Code: "unknown_category"}
	}
	if err != nil {
		return fmt.Errorf("validate category: %w", err)
	}
	if kind != "expense" {
		return &domain.ValidationError{Field: "category_id", Code: "must_be_expense_category"}
	}
	return nil
}

type pricePoint struct {
	effectiveFrom string
	amountMinor   int64
	currencyCode  string
	id            string
}

func (s *Store) loadPricePoints(ctx context.Context, q querier, subID string) ([]pricePoint, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, effective_from, amount_minor, currency_code
		 FROM price_versions WHERE subscription_id = ? ORDER BY effective_from`, subID)
	if err != nil {
		return nil, fmt.Errorf("load price versions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]pricePoint, 0, 4)
	for rows.Next() {
		var p pricePoint
		if err := rows.Scan(&p.id, &p.effectiveFrom, &p.amountMinor, &p.currencyCode); err != nil {
			return nil, fmt.Errorf("scan price version: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate price versions: %w", err)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].effectiveFrom < out[j].effectiveFrom })
	return out, nil
}

func priceAt(points []pricePoint, date string) (pricePoint, bool) {
	best := pricePoint{}
	found := false
	for _, p := range points {
		if p.effectiveFrom <= date {
			best = p
			found = true
		}
	}
	return best, found
}

// generateOccurrencesQ creates occurrences from today through a 13-month horizon.
func (s *Store) generateOccurrencesQ(ctx context.Context, q querier, sub domain.Subscription, from string) error {
	anchor, err := cycle.Parse(sub.AnchorDate)
	if err != nil {
		return &domain.ValidationError{Field: "anchor_date", Code: "invalid_date"}
	}
	start, err := cycle.Parse(from)
	if err != nil {
		return err
	}
	horizon := start.AddMonthsClamped(13, false)
	if anchor.After(horizon) {
		horizon = anchor
	}
	points, err := s.loadPricePoints(ctx, q, sub.ID)
	if err != nil {
		return err
	}
	if len(points) == 0 {
		points = []pricePoint{{effectiveFrom: sub.AnchorDate, amountMinor: sub.AmountMinor, currencyCode: sub.CurrencyCode}}
	}

	fc, err := s.newFxCache(ctx, q, sub.LedgerID)
	if err != nil {
		return err
	}
	startIndex := cycle.EstimateIndex(anchor, sub.CycleUnit, sub.CycleInterval, start)
	if startIndex > 0 {
		startIndex--
	}
	for k := startIndex; k < 10000; k++ {
		due, err := cycle.OccurrenceAt(anchor, sub.CycleUnit, sub.CycleInterval, sub.MonthEndAnchor, k)
		if err != nil {
			return err
		}
		if due.After(horizon) {
			break
		}
		if due.Before(start) {
			continue
		}
		if sub.CancelEffectiveDate != nil && due.String() > *sub.CancelEffectiveDate {
			break
		}
		p, ok := priceAt(points, due.String())
		if !ok {
			continue
		}
		rate, fxDate, base, err := fc.convert(ctx, q, p.currencyCode, due.String(), p.amountMinor, false)
		if err != nil {
			return err
		}
		status := "planned"
		if sub.PauseFrom != nil && sub.PauseTo != nil &&
			due.String() >= *sub.PauseFrom && due.String() <= *sub.PauseTo {
			status = "skipped"
		}
		now := domain.Now()
		var pvID any
		if p.id != "" {
			pvID = p.id
		}
		if _, err := q.ExecContext(ctx,
			`INSERT INTO occurrences(id, ledger_id, source_type, source_id, due_date,
				amount_minor, currency_code, fx_rate, fx_date, base_amount_minor,
				price_version_id, status, dedupe_key, created_at, updated_at, version)
			 VALUES (?, ?, 'subscription', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
			 ON CONFLICT(dedupe_key) DO NOTHING`,
			domain.NewID(), sub.LedgerID, sub.ID, due.String(), p.amountMinor,
			p.currencyCode, rate, fxDate, base, pvID, status,
			"subscription:"+sub.ID+":"+due.String(), now, now); err != nil {
			return fmt.Errorf("insert occurrence: %w", err)
		}
	}
	return nil
}

func (s *Store) recordChangeQ(ctx context.Context, q querier, ledgerID, entityType, entityID, action, effectiveDate, before, after string) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO change_events(id, ledger_id, entity_type, entity_id, action,
			effective_date, before_json, after_json, actor, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'local', ?)`,
		domain.NewID(), ledgerID, entityType, entityID, action, effectiveDate,
		before, after, domain.Now())
	if err != nil {
		return fmt.Errorf("record change: %w", err)
	}
	return nil
}

// changeJSON encodes a single-field JSON object for change_events payloads.
func changeJSON(key, value string) string {
	b, err := json.Marshal(map[string]string{key: value})
	if err != nil {
		return "{}"
	}
	return string(b)
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// SkipSubscriptionDate skips the occurrence matching a due date.
func (s *Store) SkipSubscriptionDate(ctx context.Context, ledgerID, subID, dueDate string) (domain.Occurrence, error) {
	var id string
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM occurrences WHERE ledger_id = ? AND source_type = 'subscription'
		   AND source_id = ? AND due_date = ? LIMIT 1`, ledgerID, subID, dueDate).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Occurrence{}, &domain.NotFoundError{Entity: "occurrence", ID: subID + "@" + dueDate}
	}
	if err != nil {
		return domain.Occurrence{}, fmt.Errorf("find occurrence by date: %w", err)
	}
	return s.SkipOccurrence(ctx, ledgerID, id)
}

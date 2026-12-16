package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"duebook/internal/cycle"
	"duebook/internal/domain"
	"duebook/internal/money"
)

// reminderWindow is how far ahead occurrences are expanded into jobs.
const reminderWindowDays = 30

// reminderRetention is how long past-due jobs are still created (catch-up).
const reminderRetentionDays = 7

type reminderRuleRow struct {
	rule        domain.ReminderRule
	subName     string
	status      string
	currency    string
	amountMinor int64
	trialEnd    sql.NullString
	recipient   string
}

func (s *Store) ensureReminderRulesQ(ctx context.Context, q querier, ledgerID, subID string, trialEnd *string) error {
	now := domain.Now()
	if _, err := q.ExecContext(ctx,
		`INSERT OR IGNORE INTO reminder_rules(id, ledger_id, source_type, source_id, kind,
			offsets_days, time_of_day, channels, enabled, created_at, updated_at, version)
		 VALUES (?, ?, 'subscription', ?, 'renewal', '[7,3,1]', '09:00', '["inapp"]', 1, ?, ?, 1)`,
		domain.NewID(), ledgerID, subID, now, now); err != nil {
		return fmt.Errorf("ensure renewal rule: %w", err)
	}
	if trialEnd != nil && *trialEnd != "" {
		if _, err := q.ExecContext(ctx,
			`INSERT OR IGNORE INTO reminder_rules(id, ledger_id, source_type, source_id, kind,
				offsets_days, time_of_day, channels, enabled, created_at, updated_at, version)
			 VALUES (?, ?, 'subscription', ?, 'trial_end', '[3,1]', '09:00', '["inapp"]', 1, ?, ?, 1)`,
			domain.NewID(), ledgerID, subID, now, now); err != nil {
			return fmt.Errorf("ensure trial rule: %w", err)
		}
	}
	return nil
}

// ExpandReminders creates reminder jobs for the next 30 days.
// extraChannels lets the scheduler mirror reminders to an optional channel.
// ExpandReminders creates reminder jobs for every ledger.
func (s *Store) ExpandReminders(ctx context.Context, now time.Time, extraChannels []string) (int, error) {
	ledgers, err := s.ListLedgers(ctx)
	if err != nil {
		return 0, err
	}
	// Currency exponents are global, so load them once for all ledgers instead
	// of querying the same rows again inside every ledger's expansion.
	exponents, err := s.currencyExponents(ctx)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, ledger := range ledgers {
		n, err := s.expandRemindersForLedger(ctx, now, extraChannels, ledger.ID, exponents)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

func (s *Store) expandRemindersForLedger(ctx context.Context, now time.Time, extraChannels []string, ledgerID string, exponents map[string]int) (int, error) {
	ledger, err := s.GetLedgerByID(ctx, ledgerID)
	if err != nil {
		return 0, err
	}
	loc, err := s.LoadLocationFor(ctx, ledgerID)
	if err != nil {
		return 0, err
	}
	localNow := now.In(loc)
	today := localNow.Format("2006-01-02")
	windowEnd := localNow.AddDate(0, 0, reminderWindowDays).Format("2006-01-02")

	rules, err := s.loadReminderRules(ctx, ledger.ID)
	if err != nil {
		return 0, err
	}

	inserted := 0
	for _, row := range rules {
		channels := append([]string{}, row.rule.Channels...)
		for _, extra := range extraChannels {
			if !containsString(channels, extra) {
				channels = append(channels, extra)
			}
		}
		if len(channels) == 0 {
			channels = []string{"inapp"}
		}

		switch row.rule.Kind {
		case "renewal":
			occurrences, err := s.upcomingOccurrences(ctx, row.rule.SourceID, today, windowEnd)
			if err != nil {
				return inserted, err
			}
			for _, occ := range occurrences {
				for _, offset := range row.rule.OffsetsDays {
					at, err := scheduledAt(occ.dueDate, offset, row.rule.TimeOfDay, loc)
					if err != nil {
						continue
					}
					if at.Before(localNow.AddDate(0, 0, -reminderRetentionDays)) {
						continue
					}
					title := "订阅即将扣费"
					body := fmt.Sprintf("%s 将于 %s 扣费 %s %s",
						row.subName, occ.dueDate,
						money.FormatMinor(occ.amountMinor, exponents[occ.currency]), occ.currency)
					inserted += s.insertReminderJobs(ctx, ledger.ID, row.rule.ID, "renewal",
						row.rule.SourceID, occ.dueDate, offset, row.recipient, title, body, at, channels)
				}
			}
		case "trial_end":
			if !row.trialEnd.Valid || row.status == "canceled" || row.status == "ended" {
				continue
			}
			due := row.trialEnd.String
			if due < today || due > windowEnd {
				continue
			}
			for _, offset := range row.rule.OffsetsDays {
				at, err := scheduledAt(due, offset, row.rule.TimeOfDay, loc)
				if err != nil {
					continue
				}
				if at.Before(localNow.AddDate(0, 0, -reminderRetentionDays)) {
					continue
				}
				title := "试用即将到期"
				body := fmt.Sprintf("%s 的试用将于 %s 结束，之后按 %s %s 续费",
					row.subName, due,
					money.FormatMinor(row.amountMinor, exponents[row.currency]), row.currency)
				inserted += s.insertReminderJobs(ctx, ledger.ID, row.rule.ID, "trial_end",
					row.rule.SourceID, due, offset, row.recipient, title, body, at, channels)
			}
		}
	}
	return inserted, nil
}

type upcomingOccurrence struct {
	dueDate     string
	amountMinor int64
	currency    string
}

func (s *Store) upcomingOccurrences(ctx context.Context, subID, from, to string) ([]upcomingOccurrence, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT due_date, amount_minor, currency_code FROM occurrences
		 WHERE source_type = 'subscription' AND source_id = ?
		   AND status IN ('planned','pending_confirmation') AND due_date BETWEEN ? AND ?
		 ORDER BY due_date`, subID, from, to)
	if err != nil {
		return nil, fmt.Errorf("load upcoming occurrences: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]upcomingOccurrence, 0, 4)
	for rows.Next() {
		var o upcomingOccurrence
		if err := rows.Scan(&o.dueDate, &o.amountMinor, &o.currency); err != nil {
			return nil, fmt.Errorf("scan upcoming occurrence: %w", err)
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate upcoming occurrences: %w", err)
	}
	return out, nil
}

func (s *Store) insertReminderJobs(ctx context.Context, ledgerID, ruleID, kind, sourceID, due string,
	offset int, recipient, title, body string, at time.Time, channels []string) int {
	inserted := 0
	for _, channel := range channels {
		if channel != "inapp" && channel != "email" {
			continue
		}
		key := fmt.Sprintf("%s:%s:%s:%d:%s", kind, sourceID, due, offset, channel)
		res, err := s.db.ExecContext(ctx,
			`INSERT INTO reminder_jobs(id, ledger_id, rule_id, dedupe_key, title, body,
				scheduled_at, channel, status, recipient, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)
			 ON CONFLICT(dedupe_key) DO NOTHING`,
			domain.NewID(), ledgerID, ruleID, key, title, body,
			at.UTC().Format(time.RFC3339), channel, recipient, domain.Now())
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted++
		}
	}
	return inserted
}

func (s *Store) loadReminderRules(ctx context.Context, ledgerID string) ([]reminderRuleRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.ledger_id, r.source_type, r.source_id, r.kind, r.offsets_days,
			r.time_of_day, r.channels, r.enabled, r.version,
			s.name, s.status, s.currency_code, s.amount_minor, s.trial_end_date,
			COALESCE(u.email, '')
		 FROM reminder_rules r
		 JOIN subscriptions s ON s.id = r.source_id
		 LEFT JOIN ledgers l ON l.id = r.ledger_id
		 LEFT JOIN users u ON u.id = l.owner_user_id
		 WHERE r.ledger_id = ? AND r.enabled = 1 AND s.deleted_at IS NULL
		 ORDER BY r.kind, r.source_id`, ledgerID)
	if err != nil {
		return nil, fmt.Errorf("load reminder rules: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]reminderRuleRow, 0, 16)
	for rows.Next() {
		var row reminderRuleRow
		var offsets, channels string
		var enabled int
		if err := rows.Scan(&row.rule.ID, &row.rule.LedgerID, &row.rule.SourceType,
			&row.rule.SourceID, &row.rule.Kind, &offsets, &row.rule.TimeOfDay, &channels,
			&enabled, &row.rule.Version, &row.subName, &row.status, &row.currency,
			&row.amountMinor, &row.trialEnd, &row.recipient); err != nil {
			return nil, fmt.Errorf("scan reminder rule: %w", err)
		}
		row.rule.Enabled = enabled == 1
		row.rule.OffsetsDays = decodeInts(offsets)
		row.rule.Channels = decodeStrings(channels)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate reminder rules: %w", err)
	}
	return out, nil
}

func scheduledAt(date string, offsetDays int, timeOfDay string, loc *time.Location) (time.Time, error) {
	d, err := cycle.Parse(date)
	if err != nil {
		return time.Time{}, err
	}
	hour, minute, err := parseClock(timeOfDay)
	if err != nil {
		return time.Time{}, err
	}
	target := d.AddDays(-offsetDays)
	return time.Date(target.Y, target.M, target.D, hour, minute, 0, 0, loc), nil
}

func parseClock(value string) (int, int, error) {
	parts := strings.SplitN(value, ":", 2)
	if len(parts) != 2 {
		return 0, 0, errors.New("invalid time_of_day")
	}
	hour, err := strconv.Atoi(parts[0])
	if err != nil || hour < 0 || hour > 23 {
		return 0, 0, errors.New("invalid hour")
	}
	minute, err := strconv.Atoi(parts[1])
	if err != nil || minute < 0 || minute > 59 {
		return 0, 0, errors.New("invalid minute")
	}
	return hour, minute, nil
}

// DueReminderJobs returns pending jobs whose scheduled time has passed.
func (s *Store) DueReminderJobs(ctx context.Context, now time.Time, limit int) ([]domain.ReminderJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, ledger_id, rule_id, dedupe_key, title, body, scheduled_at, channel, status,
			attempt, last_error, read_at, recipient
		 FROM reminder_jobs WHERE status = 'pending' AND scheduled_at <= ?
		 ORDER BY scheduled_at LIMIT ?`, now.UTC().Format(time.RFC3339), limit)
	if err != nil {
		return nil, fmt.Errorf("due reminders: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.ReminderJob, 0, limit)
	for rows.Next() {
		var j domain.ReminderJob
		var readAt sql.NullString
		if err := rows.Scan(&j.ID, &j.LedgerID, &j.RuleID, &j.DedupeKey, &j.Title, &j.Body,
			&j.ScheduledAt, &j.Channel, &j.Status, &j.Attempt, &j.LastError, &readAt,
			&j.Recipient); err != nil {
			return nil, fmt.Errorf("scan reminder job: %w", err)
		}
		if readAt.Valid {
			v := readAt.String
			j.ReadAt = &v
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate reminder jobs: %w", err)
	}
	return out, nil
}

// MarkReminderSent marks a job as delivered.
func (s *Store) MarkReminderSent(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE reminder_jobs SET status = 'sent', last_error = '' WHERE id = ?`, id); err != nil {
		return fmt.Errorf("mark reminder sent: %w", err)
	}
	return nil
}

// MarkReminderFailed records a failure and retries up to three times.
func (s *Store) MarkReminderFailed(ctx context.Context, id, message string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE reminder_jobs SET attempt = attempt + 1, last_error = ?,
			status = CASE WHEN attempt + 1 >= 3 THEN 'failed' ELSE 'pending' END
		 WHERE id = ?`, truncate(message, 300), id); err != nil {
		return fmt.Errorf("mark reminder failed: %w", err)
	}
	return nil
}

// MarkReminderSkipped disables a job without treating it as an error.
func (s *Store) MarkReminderSkipped(ctx context.Context, id, reason string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE reminder_jobs SET status = 'skipped', last_error = ? WHERE id = ?`,
		truncate(reason, 300), id); err != nil {
		return fmt.Errorf("mark reminder skipped: %w", err)
	}
	return nil
}

// SkipStaleReminderJobs is a TTL backstop: it retires jobs that stayed pending
// far past their scheduled delivery time or that exhausted their retries, so the
// due-cursor stops re-attempting them. pending jobs whose scheduled_at is older
// than maxAge (or whose attempt already reached maxAttempts) are moved to skipped.
func (s *Store) SkipStaleReminderJobs(ctx context.Context, now time.Time, maxAge time.Duration, maxAttempts int) (int, error) {
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	cutoff := now.UTC().Add(-maxAge).Format(time.RFC3339)
	return s.skipStaleReminderJobsQ(ctx, s.db, cutoff, maxAttempts)
}

func (s *Store) skipStaleReminderJobsQ(ctx context.Context, q querier, cutoff string, maxAttempts int) (int, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE reminder_jobs SET status = 'skipped', last_error = 'past due (ttl)'
		 WHERE status = 'pending' AND (scheduled_at < ? OR attempt >= ?)`, cutoff, maxAttempts)
	if err != nil {
		return 0, fmt.Errorf("skip stale reminders: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// CancelPendingReminderJobs cancels every not-yet-delivered job tied to a
// subscription's rules (renewal and trial_end), used after the rule or subscription
// changes so stale reminders no longer fire. It is idempotent.
func (s *Store) CancelPendingReminderJobs(ctx context.Context, sourceID string) (int, error) {
	return s.cancelPendingReminderJobsQ(ctx, s.db, sourceID)
}

func (s *Store) cancelPendingReminderJobsQ(ctx context.Context, q querier, sourceID string) (int, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE reminder_jobs SET status = 'skipped', last_error = 'rule changed'
		 WHERE status = 'pending' AND rule_id IN (
		   SELECT id FROM reminder_rules WHERE source_id = ?)`, sourceID)
	if err != nil {
		return 0, fmt.Errorf("cancel pending reminders: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ListNotifications returns delivered in-app reminders.
func (s *Store) ListNotifications(ctx context.Context, ledgerID string, unreadOnly bool, limit int) ([]domain.ReminderJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT id, ledger_id, rule_id, title, body, scheduled_at, channel, status,
			attempt, last_error, read_at
		  FROM reminder_jobs WHERE ledger_id = ? AND channel = 'inapp' AND status = 'sent'`
	if unreadOnly {
		q += " AND read_at IS NULL"
	}
	q += " ORDER BY scheduled_at DESC LIMIT ?"

	rows, err := s.db.QueryContext(ctx, q, ledgerID, limit)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.ReminderJob, 0, limit)
	for rows.Next() {
		var j domain.ReminderJob
		var readAt sql.NullString
		if err := rows.Scan(&j.ID, &j.LedgerID, &j.RuleID, &j.Title, &j.Body,
			&j.ScheduledAt, &j.Channel, &j.Status, &j.Attempt, &j.LastError, &readAt); err != nil {
			return nil, fmt.Errorf("scan notification: %w", err)
		}
		if readAt.Valid {
			v := readAt.String
			j.ReadAt = &v
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate notifications: %w", err)
	}
	return out, nil
}

// UnreadNotificationCount returns the number of unread in-app reminders.
func (s *Store) UnreadNotificationCount(ctx context.Context, ledgerID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM reminder_jobs
		 WHERE ledger_id = ? AND channel = 'inapp' AND status = 'sent' AND read_at IS NULL`,
		ledgerID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("unread notifications: %w", err)
	}
	return n, nil
}

// MarkNotificationRead marks one in-app reminder as read.
func (s *Store) MarkNotificationRead(ctx context.Context, ledgerID, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE reminder_jobs SET read_at = ? WHERE ledger_id = ? AND id = ?
		   AND channel = 'inapp' AND status = 'sent'`, domain.Now(), ledgerID, id)
	if err != nil {
		return fmt.Errorf("mark notification read: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.NotFoundError{Entity: "notification", ID: id}
	}
	return nil
}

// MarkAllNotificationsRead marks every unread in-app reminder as read.
func (s *Store) MarkAllNotificationsRead(ctx context.Context, ledgerID string) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE reminder_jobs SET read_at = ? WHERE ledger_id = ?
		   AND channel = 'inapp' AND status = 'sent' AND read_at IS NULL`, domain.Now(), ledgerID)
	if err != nil {
		return 0, fmt.Errorf("mark all notifications read: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// ListReminderRules returns configured rules.
func (s *Store) ListReminderRules(ctx context.Context, ledgerID string) ([]domain.ReminderRule, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, ledger_id, source_type, source_id, kind, offsets_days, time_of_day,
			channels, enabled, version FROM reminder_rules
		 WHERE ledger_id = ? ORDER BY kind, source_id`, ledgerID)
	if err != nil {
		return nil, fmt.Errorf("list reminder rules: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.ReminderRule, 0, 16)
	for rows.Next() {
		var r domain.ReminderRule
		var offsets, channels string
		var enabled int
		if err := rows.Scan(&r.ID, &r.LedgerID, &r.SourceType, &r.SourceID, &r.Kind,
			&offsets, &r.TimeOfDay, &channels, &enabled, &r.Version); err != nil {
			return nil, fmt.Errorf("scan reminder rule: %w", err)
		}
		r.Enabled = enabled == 1
		r.OffsetsDays = decodeInts(offsets)
		r.Channels = decodeStrings(channels)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate reminder rules: %w", err)
	}
	return out, nil
}

// UpdateReminderRule changes offsets, time, channels or the enabled flag.
func (s *Store) UpdateReminderRule(ctx context.Context, ledgerID, id string, offsets []int,
	timeOfDay string, channels []string, enabled bool, version int64) (domain.ReminderRule, error) {
	if _, _, err := parseClock(timeOfDay); err != nil {
		return domain.ReminderRule{}, &domain.ValidationError{Field: "time_of_day", Code: "invalid_time"}
	}
	if len(offsets) == 0 || len(offsets) > 10 {
		return domain.ReminderRule{}, &domain.ValidationError{Field: "offsets_days", Code: "invalid_offsets"}
	}
	for _, off := range offsets {
		if off < 0 || off > 90 {
			return domain.ReminderRule{}, &domain.ValidationError{Field: "offsets_days", Code: "invalid_offsets"}
		}
	}
	for _, ch := range channels {
		if ch != "inapp" && ch != "email" {
			return domain.ReminderRule{}, &domain.ValidationError{Field: "channels", Code: "invalid_channel"}
		}
	}
	offsetsJSON, _ := json.Marshal(offsets)
	channelsJSON, _ := json.Marshal(channels)
	res, err := s.db.ExecContext(ctx,
		`UPDATE reminder_rules SET offsets_days = ?, time_of_day = ?, channels = ?,
			enabled = ?, updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ?`,
		string(offsetsJSON), timeOfDay, string(channelsJSON), boolInt(enabled),
		domain.Now(), ledgerID, id, version)
	if err != nil {
		return domain.ReminderRule{}, fmt.Errorf("update reminder rule: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ReminderRule{}, &domain.ConflictError{Code: "version_conflict"}
	}
	rules, err := s.ListReminderRules(ctx, ledgerID)
	if err != nil {
		return domain.ReminderRule{}, err
	}
	for _, r := range rules {
		if r.ID == id {
			return r, nil
		}
	}
	return domain.ReminderRule{}, &domain.NotFoundError{Entity: "reminder_rule", ID: id}
}

func (s *Store) currencyExponents(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT code, exponent FROM currencies")
	if err != nil {
		return nil, fmt.Errorf("load currency exponents: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]int, 8)
	for rows.Next() {
		var code string
		var exp int
		if err := rows.Scan(&code, &exp); err != nil {
			return nil, fmt.Errorf("scan currency exponent: %w", err)
		}
		out[code] = exp
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate currency exponents: %w", err)
	}
	return out, nil
}

func decodeInts(raw string) []int {
	var out []int
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func decodeStrings(raw string) []string {
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
}

func containsString(items []string, target string) bool {
	for _, v := range items {
		if v == target {
			return true
		}
	}
	return false
}

func truncate(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	// Cut at the last full UTF-8 rune that still fits within max bytes, so a
	// multi-byte character whose tail would exceed the limit is dropped whole.
	cut := 0
	for i := range s {
		if i >= max {
			break
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		if i+size > max {
			break
		}
		cut = i + size
	}
	return s[:cut]
}

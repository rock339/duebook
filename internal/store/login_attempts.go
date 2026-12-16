package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// LoginLocked reports the latest active lock for an account or IP.
func (s *Store) LoginLocked(ctx context.Context, accountKey, ip string, now time.Time) (time.Time, bool, error) {
	var lockedUntil sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT MAX(locked_until) FROM login_attempts
		 WHERE ((scope = 'account' AND subject = ?) OR (scope = 'ip' AND subject = ?))
		   AND locked_until IS NOT NULL AND locked_until > ?`,
		accountKey, ip, now.Format(time.RFC3339)).Scan(&lockedUntil)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return time.Time{}, false, nil
		}
		return time.Time{}, false, fmt.Errorf("check login lock: %w", err)
	}
	if !lockedUntil.Valid {
		return time.Time{}, false, nil
	}
	until, err := time.Parse(time.RFC3339, lockedUntil.String)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("parse login lock: %w", err)
	}
	return until, true, nil
}

// RecordLoginFailure increments account and IP counters and locks at the threshold.
// It returns the active lock deadline, or zero when no lock is active.
func (s *Store) RecordLoginFailure(ctx context.Context, accountKey, ip string, maxFailures int, lockout time.Duration, now time.Time) (time.Time, error) {
	if maxFailures < 1 {
		maxFailures = 5
	}
	if lockout <= 0 {
		lockout = 15 * time.Minute
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return time.Time{}, fmt.Errorf("begin login failure: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var latest time.Time
	for _, item := range []struct{ scope, subject string }{
		{"account", accountKey},
		{"ip", ip},
	} {
		if item.subject == "" {
			continue
		}
		until, err := s.recordFailureQ(ctx, tx, item.scope, item.subject, maxFailures, lockout, now)
		if err != nil {
			return time.Time{}, err
		}
		if until.After(latest) {
			latest = until
		}
	}
	if err := tx.Commit(); err != nil {
		return time.Time{}, fmt.Errorf("commit login failure: %w", err)
	}
	return latest, nil
}

func (s *Store) recordFailureQ(
	ctx context.Context,
	tx *sql.Tx,
	scope, subject string,
	maxFailures int,
	lockout time.Duration,
	now time.Time,
) (time.Time, error) {
	var failures int
	var lastFailed string
	var locked sql.NullString
	err := tx.QueryRowContext(ctx,
		`SELECT failures, last_failed_at, locked_until FROM login_attempts
		 WHERE scope = ? AND subject = ?`, scope, subject).
		Scan(&failures, &lastFailed, &locked)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, fmt.Errorf("load login attempt: %w", err)
	}
	// Counters decay after a full lockout window without failures.
	if ts, perr := time.Parse(time.RFC3339, lastFailed); perr == nil && now.Sub(ts) > lockout {
		failures = 0
	}
	failures++
	var lockedUntil any
	var active time.Time
	if failures >= maxFailures {
		active = now.Add(lockout)
		lockedUntil = active.Format(time.RFC3339)
	} else if locked.Valid {
		lockedUntil = locked.String
	}
	nowStr := now.Format(time.RFC3339)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO login_attempts(scope, subject, failures, first_failed_at,
			 last_failed_at, locked_until, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			scope, subject, failures, nowStr, nowStr, lockedUntil, nowStr); err != nil {
			return time.Time{}, fmt.Errorf("insert login attempt: %w", err)
		}
		return active, nil
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE login_attempts SET failures = ?, last_failed_at = ?, locked_until = ?,
		 updated_at = ? WHERE scope = ? AND subject = ?`,
		failures, nowStr, lockedUntil, nowStr, scope, subject); err != nil {
		return time.Time{}, fmt.Errorf("update login attempt: %w", err)
	}
	return active, nil
}

// ClearLoginFailures removes counters after a successful sign-in.
func (s *Store) ClearLoginFailures(ctx context.Context, accountKey, ip string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM login_attempts
		 WHERE (scope = 'account' AND subject = ?) OR (scope = 'ip' AND subject = ?)`,
		accountKey, ip)
	if err != nil {
		return fmt.Errorf("clear login failures: %w", err)
	}
	return nil
}

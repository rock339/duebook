package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"duebook/internal/domain"
)

// NewUser is the input for creating an account with its own ledger.
type NewUser struct {
	Email        string
	DisplayName  string
	PasswordHash string
	Role         string
	LedgerName   string
	BaseCurrency string
	Timezone     string
	// LedgerID reuses an existing ledger (used by first-run setup to keep legacy data).
	LedgerID string
}

const userColumns = `id, email, display_name, role, status, COALESCE(ledger_id, ''),
	last_login_at, created_at, updated_at, version`

const userColumnsU = `u.id, u.email, u.display_name, u.role, u.status,
	COALESCE(u.ledger_id, ''), u.last_login_at, u.created_at, u.updated_at, u.version`

func scanUser(scan func(...any) error) (domain.User, error) {
	var u domain.User
	var last sql.NullString
	err := scan(&u.ID, &u.Email, &u.DisplayName, &u.Role, &u.Status, &u.LedgerID,
		&last, &u.CreatedAt, &u.UpdatedAt, &u.Version)
	if last.Valid {
		v := last.String
		u.LastLoginAt = &v
	}
	return u, err
}

// CreateUser inserts a user, a private ledger and that ledger's default data.
func (s *Store) CreateUser(ctx context.Context, in NewUser) (domain.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, fmt.Errorf("begin create user: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	user, err := s.createUserQ(ctx, tx, in)
	if err != nil {
		return domain.User{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.User{}, fmt.Errorf("commit create user: %w", err)
	}
	return user, nil
}

// CreateInitialAdmin atomically creates the first administrator and rejects races.
func (s *Store) CreateInitialAdmin(ctx context.Context, in NewUser) (domain.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.User{}, fmt.Errorf("begin initial admin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var existing int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM users WHERE deleted_at IS NULL
		 AND role = 'admin' AND password_hash <> ''`).Scan(&existing); err != nil {
		return domain.User{}, fmt.Errorf("count admins: %w", err)
	}
	if existing > 0 {
		return domain.User{}, &domain.ConflictError{Code: "setup_completed",
			Message: "administrator already initialized"}
	}
	ledgerName := strings.TrimSpace(in.LedgerName)
	if ledgerName == "" {
		ledgerName = "我的账本"
	}
	var legacyLedger string
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM ledgers WHERE id = 'ledger_default'`).Scan(&legacyLedger)
	switch {
	case err == nil:
		// Keep any data created by the previous single-token version.
		if _, err := tx.ExecContext(ctx,
			`UPDATE ledgers SET name = ?, base_currency = ?, timezone = ?,
			 updated_at = ?, version = version + 1 WHERE id = 'ledger_default'`,
			ledgerName, defaultCurrency(in.BaseCurrency), defaultTimezone(in.Timezone),
			domain.Now()); err != nil {
			return domain.User{}, fmt.Errorf("rename legacy ledger: %w", err)
		}
		in.LedgerID = legacyLedger
	case errors.Is(err, sql.ErrNoRows):
	default:
		return domain.User{}, fmt.Errorf("find legacy ledger: %w", err)
	}
	in.Role = "admin"
	user, err := s.createUserQ(ctx, tx, in)
	if err != nil {
		return domain.User{}, err
	}
	if legacyLedger != "" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE ledgers SET owner_user_id = ? WHERE id = ?`, user.ID, legacyLedger); err != nil {
			return domain.User{}, fmt.Errorf("adopt legacy ledger: %w", err)
		}
		user.LedgerID = legacyLedger
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO system_settings(key, value, updated_at, updated_by)
		 VALUES ('setup_completed', '1', ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = '1', updated_at = excluded.updated_at,
		 updated_by = excluded.updated_by`,
		domain.Now(), user.ID); err != nil {
		return domain.User{}, fmt.Errorf("mark setup complete: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return domain.User{}, fmt.Errorf("commit initial admin: %w", err)
	}
	return user, nil
}

func (s *Store) createUserQ(ctx context.Context, tx *sql.Tx, in NewUser) (domain.User, error) {
	role := in.Role
	if role == "" {
		role = "user"
	}
	ledgerName := in.LedgerName
	if strings.TrimSpace(ledgerName) == "" {
		ledgerName = "我的账本"
	}
	baseCurrency := defaultCurrency(in.BaseCurrency)
	timezone := defaultTimezone(in.Timezone)
	now := domain.Now()
	ledgerID := in.LedgerID
	if ledgerID == "" {
		ledgerID = domain.NewID()
	}
	user := domain.User{
		ID:          domain.NewID(),
		Email:       strings.ToLower(strings.TrimSpace(in.Email)),
		DisplayName: strings.TrimSpace(in.DisplayName),
		Role:        role,
		Status:      "active",
		LedgerID:    ledgerID,
		CreatedAt:   now,
		UpdatedAt:   now,
		Version:     1,
	}
	if user.DisplayName == "" {
		user.DisplayName = strings.Split(user.Email, "@")[0]
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO users(id, email, display_name, password_hash, role, status,
		 ledger_id, created_at, updated_at, version)
		 VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, 1)`,
		user.ID, user.Email, user.DisplayName, in.PasswordHash, user.Role,
		user.LedgerID, now, now)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.User{}, &domain.ConflictError{Code: "email_taken",
				Message: "email is already registered"}
		}
		return domain.User{}, fmt.Errorf("insert user: %w", err)
	}
	if in.LedgerID == "" {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO ledgers(id, owner_user_id, name, base_currency, timezone,
			 week_start, auto_post, created_at, updated_at, version)
			 VALUES (?, ?, ?, ?, ?, 1, 0, ?, ?, 1)`,
			user.LedgerID, user.ID, ledgerName, baseCurrency, timezone, now, now); err != nil {
			return domain.User{}, fmt.Errorf("insert user ledger: %w", err)
		}
		if err := seedLedgerQ(ctx, tx, user.LedgerID, baseCurrency, now); err != nil {
			return domain.User{}, err
		}
	}
	return user, nil
}

func seedLedgerQ(ctx context.Context, tx *sql.Tx, ledgerID, baseCurrency, now string) error {
	expense := []struct{ key, name string }{
		{domain.CategoryKeyFood, "餐饮"},
		{domain.CategoryKeyTransport, "交通"},
		{domain.CategoryKeyShopping, "购物"},
		{domain.CategoryKeyHome, "居住"},
		{domain.CategoryKeyFun, "娱乐"},
		{domain.CategoryKeySubscription, "订阅服务"},
		{domain.CategoryKeyHealth, "医疗"},
		{domain.CategoryKeyOther, "其他"},
	}
	income := []struct{ key, name string }{
		{domain.CategoryKeySalary, "工资"},
		{domain.CategoryKeyBonus, "奖金"},
		{domain.CategoryKeyOtherIncome, "其他收入"},
	}
	for i, c := range expense {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO categories(id, ledger_id, parent_id, kind, name, icon,
			 sort_order, is_system, system_key, created_at, updated_at, version)
			 VALUES (?, ?, NULL, 'expense', ?, '', ?, 1, ?, ?, ?, 1)`,
			domain.NewID(), ledgerID, c.name, i, c.key, now, now); err != nil {
			return fmt.Errorf("seed category: %w", err)
		}
	}
	for i, c := range income {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO categories(id, ledger_id, parent_id, kind, name, icon,
			 sort_order, is_system, system_key, created_at, updated_at, version)
			 VALUES (?, ?, NULL, 'income', ?, '', ?, 1, ?, ?, ?, 1)`,
			domain.NewID(), ledgerID, c.name, i, c.key, now, now); err != nil {
			return fmt.Errorf("seed category: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO accounts(id, ledger_id, name, type, currency_code,
		 opening_balance_minor, balance_minor, created_at, updated_at, version)
		 VALUES (?, ?, '现金', 'cash', ?, 0, 0, ?, ?, 1)`,
		domain.NewID(), ledgerID, baseCurrency, now, now); err != nil {
		return fmt.Errorf("seed account: %w", err)
	}
	return nil
}

// GetUser loads a live user by ID.
func (s *Store) GetUser(ctx context.Context, id string) (domain.User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM users WHERE id = ? AND deleted_at IS NULL", id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return u, &domain.NotFoundError{Entity: "user", ID: id}
	}
	if err != nil {
		return u, fmt.Errorf("get user: %w", err)
	}
	return u, nil
}

// GetUserByEmail returns the user and its password hash for authentication.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (domain.User, string, error) {
	var hash string
	row := s.db.QueryRowContext(ctx,
		"SELECT "+userColumns+", password_hash FROM users WHERE email = ? AND deleted_at IS NULL",
		strings.ToLower(strings.TrimSpace(email)))
	u, err := scanUser(func(dest ...any) error {
		return row.Scan(append(dest, &hash)...)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return u, "", &domain.NotFoundError{Entity: "user"}
	}
	if err != nil {
		return u, "", fmt.Errorf("get user by email: %w", err)
	}
	return u, hash, nil
}

// GetPasswordHash returns the encoded password hash for one user.
func (s *Store) GetPasswordHash(ctx context.Context, id string) (string, error) {
	var hash string
	err := s.db.QueryRowContext(ctx,
		`SELECT password_hash FROM users WHERE id = ? AND deleted_at IS NULL`, id).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", &domain.NotFoundError{Entity: "user", ID: id}
	}
	if err != nil {
		return "", fmt.Errorf("get password hash: %w", err)
	}
	return hash, nil
}

// NeedsSetup reports whether no password-protected administrator exists yet.
func (s *Store) NeedsSetup(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM users WHERE deleted_at IS NULL
		 AND role = 'admin' AND password_hash <> ''`).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("needs setup: %w", err)
	}
	return n == 0, nil
}

// CountActiveAdmins counts administrators that can still sign in.
func (s *Store) CountActiveAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM users WHERE deleted_at IS NULL
		 AND role = 'admin' AND status = 'active' AND password_hash <> ''`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count active admins: %w", err)
	}
	return n, nil
}

// ListUsers returns a page of users plus the total count.
func (s *Store) ListUsers(ctx context.Context, page, limit int, query string) ([]domain.User, int, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	where := " WHERE deleted_at IS NULL AND password_hash <> ''"
	args := []any{}
	if q := strings.TrimSpace(query); q != "" {
		where += " AND (email LIKE ? OR display_name LIKE ?)"
		like := "%" + q + "%"
		args = append(args, like, like)
	}
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM users"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count users: %w", err)
	}
	args = append(args, limit, (page-1)*limit)
	rows, err := s.db.QueryContext(ctx,
		"SELECT "+userColumns+" FROM users"+where+
			" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list users: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.User, 0, limit)
	for rows.Next() {
		u, err := scanUser(rows.Scan)
		if err != nil {
			return nil, 0, fmt.Errorf("scan user: %w", err)
		}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate users: %w", err)
	}
	return out, total, nil
}

// UpdateUserAdmin updates role, status and display name with optimistic concurrency.
func (s *Store) UpdateUserAdmin(ctx context.Context, id, displayName, role, status string, version int64) (domain.User, error) {
	if role != "admin" && role != "user" {
		return domain.User{}, &domain.ValidationError{Field: "role", Code: "invalid_role"}
	}
	if status != "active" && status != "disabled" {
		return domain.User{}, &domain.ValidationError{Field: "status", Code: "invalid_status"}
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET display_name = ?, role = ?, status = ?, updated_at = ?,
		 version = version + 1 WHERE id = ? AND version = ? AND deleted_at IS NULL`,
		strings.TrimSpace(displayName), role, status, domain.Now(), id, version)
	if err != nil {
		return domain.User{}, fmt.Errorf("update user: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.User{}, &domain.ConflictError{Code: "version_conflict",
			Message: "user version mismatch"}
	}
	if status == "disabled" {
		if err := s.RevokeAllSessions(ctx, id); err != nil {
			return domain.User{}, err
		}
	}
	return s.GetUser(ctx, id)
}

// DeleteUser soft deletes a user and revokes every session.
func (s *Store) DeleteUser(ctx context.Context, id string, version int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete user: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET deleted_at = ?, status = 'deleted', updated_at = ?,
		 version = version + 1 WHERE id = ? AND version = ? AND deleted_at IS NULL`,
		domain.Now(), domain.Now(), id, version)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.ConflictError{Code: "version_conflict"}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`,
		domain.Now(), id); err != nil {
		return fmt.Errorf("revoke deleted user sessions: %w", err)
	}
	return tx.Commit()
}

// SetPassword replaces the password hash and revokes all sessions.
func (s *Store) SetPassword(ctx context.Context, userID, hash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin set password: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, updated_at = ?, version = version + 1
		 WHERE id = ? AND deleted_at IS NULL`, hash, domain.Now(), userID)
	if err != nil {
		return fmt.Errorf("set password: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.NotFoundError{Entity: "user", ID: userID}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`,
		domain.Now(), userID); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	return tx.Commit()
}

// SetPasswordKeepSession replaces the password hash and revokes all sessions
// except the currently authenticated one, so a password change does not log
// the requesting client out.
func (s *Store) SetPasswordKeepSession(ctx context.Context, userID, keepID, hash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin set password: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, updated_at = ?, version = version + 1
		 WHERE id = ? AND deleted_at IS NULL`, hash, domain.Now(), userID)
	if err != nil {
		return fmt.Errorf("set password: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.NotFoundError{Entity: "user", ID: userID}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND id <> ? AND revoked_at IS NULL`,
		domain.Now(), userID, keepID); err != nil {
		return fmt.Errorf("revoke other sessions: %w", err)
	}
	return tx.Commit()
}

// TouchLogin records the latest successful sign-in.
func (s *Store) TouchLogin(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET last_login_at = ?, updated_at = ? WHERE id = ?`,
		domain.Now(), domain.Now(), userID)
	if err != nil {
		return fmt.Errorf("touch login: %w", err)
	}
	return nil
}

// CreateSession stores only the token hash.
func (s *Store) CreateSession(ctx context.Context, userID, tokenHash, userAgent, ip string, ttl time.Duration) (domain.Session, error) {
	now := time.Now().UTC()
	session := domain.Session{
		ID:         domain.NewID(),
		UserID:     userID,
		UserAgent:  userAgent,
		IP:         ip,
		CreatedAt:  now.Format(time.RFC3339),
		LastSeenAt: now.Format(time.RFC3339),
		ExpiresAt:  now.Add(ttl).Format(time.RFC3339),
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO sessions(id, user_id, token_hash, user_agent, ip, created_at,
		 last_seen_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		session.ID, session.UserID, tokenHash, session.UserAgent, session.IP,
		session.CreatedAt, session.LastSeenAt, session.ExpiresAt); err != nil {
		return domain.Session{}, fmt.Errorf("create session: %w", err)
	}
	return session, nil
}

// ValidateSession resolves a token hash to an active user and session.
func (s *Store) ValidateSession(ctx context.Context, tokenHash string, now time.Time) (domain.User, string, error) {
	var sessionID string
	var expires string
	var lastSeen string
	var revoked sql.NullString
	row := s.db.QueryRowContext(ctx,
		`SELECT s.id, s.expires_at, s.last_seen_at, s.revoked_at, `+userColumnsU+`
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ? AND u.deleted_at IS NULL`, tokenHash)
	var u domain.User
	var lastLogin sql.NullString
	err := row.Scan(&sessionID, &expires, &lastSeen, &revoked,
		&u.ID, &u.Email, &u.DisplayName, &u.Role, &u.Status, &u.LedgerID,
		&lastLogin, &u.CreatedAt, &u.UpdatedAt, &u.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return u, "", &domain.NotFoundError{Entity: "session"}
	}
	if err != nil {
		return u, "", fmt.Errorf("validate session: %w", err)
	}
	if revoked.Valid {
		return u, "", &domain.NotFoundError{Entity: "session"}
	}
	expiry, err := time.Parse(time.RFC3339, expires)
	if err != nil || !now.Before(expiry) {
		return u, "", &domain.NotFoundError{Entity: "session"}
	}
	if u.Status != "active" {
		return u, "", &domain.ConflictError{Code: "account_disabled", Message: "account is disabled"}
	}
	if lastLogin.Valid {
		v := lastLogin.String
		u.LastLoginAt = &v
	}
	if seen, err := time.Parse(time.RFC3339, lastSeen); err == nil && now.Sub(seen) > 5*time.Minute {
		if _, err := s.db.ExecContext(ctx,
			`UPDATE sessions SET last_seen_at = ? WHERE id = ?`,
			now.Format(time.RFC3339), sessionID); err != nil {
			return u, "", fmt.Errorf("touch session: %w", err)
		}
	}
	return u, sessionID, nil
}

// ListSessions returns live sessions for a user.
func (s *Store) ListSessions(ctx context.Context, userID string) ([]domain.Session, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, user_id, user_agent, ip, created_at, last_seen_at, expires_at, revoked_at
		 FROM sessions WHERE user_id = ? AND revoked_at IS NULL ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.Session, 0, 8)
	for rows.Next() {
		var item domain.Session
		var revoked sql.NullString
		if err := rows.Scan(&item.ID, &item.UserID, &item.UserAgent, &item.IP,
			&item.CreatedAt, &item.LastSeenAt, &item.ExpiresAt, &revoked); err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		if revoked.Valid {
			v := revoked.String
			item.RevokedAt = &v
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate sessions: %w", err)
	}
	return out, nil
}

// RevokeSession revokes one of the user's sessions.
func (s *Store) RevokeSession(ctx context.Context, userID, sessionID string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL`,
		domain.Now(), sessionID, userID)
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.NotFoundError{Entity: "session", ID: sessionID}
	}
	return nil
}

// RevokeOtherSessions revokes every session except the current one.
func (s *Store) RevokeOtherSessions(ctx context.Context, userID, keepID string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND id <> ? AND revoked_at IS NULL`,
		domain.Now(), userID, keepID)
	if err != nil {
		return fmt.Errorf("revoke other sessions: %w", err)
	}
	return nil
}

// RevokeAllSessions revokes every live session of a user.
func (s *Store) RevokeAllSessions(ctx context.Context, userID string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`,
		domain.Now(), userID)
	if err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	return nil
}

// CreatePasswordReset stores a one-time reset token.
func (s *Store) CreatePasswordReset(ctx context.Context, userID, tokenHash string, ttl time.Duration) error {
	now := time.Now().UTC()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO password_resets(id, user_id, token_hash, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?)`,
		domain.NewID(), userID, tokenHash, now.Format(time.RFC3339),
		now.Add(ttl).Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("create password reset: %w", err)
	}
	return nil
}

// ConsumePasswordReset validates and marks a reset token used.
func (s *Store) ConsumePasswordReset(ctx context.Context, tokenHash string, now time.Time) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("begin consume reset: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var id, userID, expires string
	var used sql.NullString
	err = tx.QueryRowContext(ctx,
		`SELECT id, user_id, expires_at, used_at FROM password_resets WHERE token_hash = ?`,
		tokenHash).Scan(&id, &userID, &expires, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return "", &domain.ValidationError{Field: "token", Code: "invalid_reset_token"}
	}
	if err != nil {
		return "", fmt.Errorf("load reset token: %w", err)
	}
	if used.Valid {
		return "", &domain.ValidationError{Field: "token", Code: "reset_token_used"}
	}
	expiry, err := time.Parse(time.RFC3339, expires)
	if err != nil || !now.Before(expiry) {
		return "", &domain.ValidationError{Field: "token", Code: "reset_token_expired"}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE password_resets SET used_at = ? WHERE id = ?`, now.Format(time.RFC3339), id); err != nil {
		return "", fmt.Errorf("mark reset used: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("commit reset: %w", err)
	}
	return userID, nil
}

// PurgeExpiredPasswordResets deletes password-reset tokens that have expired or
// already been used, keeping the table from growing unbounded.
func (s *Store) PurgeExpiredPasswordResets(ctx context.Context, now time.Time) (int64, error) {
	stamp := now.Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM password_resets WHERE expires_at < ? OR used_at IS NOT NULL`,
		stamp)
	if err != nil {
		return 0, fmt.Errorf("purge password resets: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// RecordAudit appends a security or administration event.
func (s *Store) RecordAudit(ctx context.Context, entry domain.AuditEntry) error {
	if entry.ID == "" {
		entry.ID = domain.NewID()
	}
	if entry.CreatedAt == "" {
		entry.CreatedAt = domain.Now()
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO audit_log(id, actor_user_id, action, entity_type, entity_id,
		 detail, ip, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID, entry.ActorUserID, entry.Action, entry.EntityType, entry.EntityID,
		entry.Detail, entry.IP, entry.CreatedAt)
	if err != nil {
		return fmt.Errorf("record audit: %w", err)
	}
	return nil
}

// ListAudit returns a page of audit entries plus the total count.
func (s *Store) ListAudit(ctx context.Context, page, limit int, action, query string) ([]domain.AuditEntry, int, error) {
	if page < 1 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	where := " WHERE 1 = 1"
	args := []any{}
	if action != "" {
		where += " AND action = ?"
		args = append(args, action)
	}
	if q := strings.TrimSpace(query); q != "" {
		where += " AND (actor_user_id LIKE ? OR entity_id LIKE ? OR detail LIKE ?)"
		like := "%" + q + "%"
		args = append(args, like, like, like)
	}
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM audit_log"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count audit: %w", err)
	}
	args = append(args, limit, (page-1)*limit)
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, actor_user_id, action, entity_type, entity_id, detail, ip, created_at
		 FROM audit_log`+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list audit: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.AuditEntry, 0, limit)
	for rows.Next() {
		var item domain.AuditEntry
		if err := rows.Scan(&item.ID, &item.ActorUserID, &item.Action, &item.EntityType,
			&item.EntityID, &item.Detail, &item.IP, &item.CreatedAt); err != nil {
			return nil, 0, fmt.Errorf("scan audit: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate audit: %w", err)
	}
	return out, total, nil
}

// GetSettings returns runtime settings with safe defaults.
func (s *Store) GetSettings(ctx context.Context) (domain.SystemSettings, error) {
	out := domain.SystemSettings{
		SiteName: "Duebook", SessionTTLDays: 30,
		LoginMaxFailures: 5, LoginLockoutMinutes: 15,
	}
	rows, err := s.db.QueryContext(ctx,
		"SELECT key, value, updated_at, updated_by FROM system_settings")
	if err != nil {
		return out, fmt.Errorf("get settings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var key, value, updatedAt, updatedBy string
		if err := rows.Scan(&key, &value, &updatedAt, &updatedBy); err != nil {
			return out, fmt.Errorf("scan setting: %w", err)
		}
		switch key {
		case "site_name":
			out.SiteName = value
		case "allow_registration":
			out.AllowRegistration = value == "1"
		case "session_ttl_days":
			if days, err := strconv.Atoi(value); err == nil && days > 0 {
				out.SessionTTLDays = days
			}
		case "login_max_failures":
			if n, err := strconv.Atoi(value); err == nil && n > 0 {
				out.LoginMaxFailures = n
			}
		case "login_lockout_minutes":
			if n, err := strconv.Atoi(value); err == nil && n > 0 {
				out.LoginLockoutMinutes = n
			}
		}
		out.UpdatedAt = updatedAt
		out.UpdatedBy = updatedBy
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("iterate settings: %w", err)
	}
	if out.SessionTTLDays <= 0 {
		out.SessionTTLDays = 30
	}
	if out.LoginMaxFailures <= 0 {
		out.LoginMaxFailures = 5
	}
	if out.LoginLockoutMinutes <= 0 {
		out.LoginLockoutMinutes = 15
	}
	return out, nil
}

// UpdateSettings persists all editable settings atomically.
func (s *Store) UpdateSettings(ctx context.Context, in domain.SystemSettings, actor string) error {
	if in.SiteName == "" {
		in.SiteName = "Duebook"
	}
	if in.SessionTTLDays < 1 || in.SessionTTLDays > 365 {
		return &domain.ValidationError{Field: "session_ttl_days", Code: "out_of_range"}
	}
	if in.LoginMaxFailures < 1 || in.LoginMaxFailures > 100 {
		return &domain.ValidationError{Field: "login_max_failures", Code: "out_of_range"}
	}
	if in.LoginLockoutMinutes < 1 || in.LoginLockoutMinutes > 1440 {
		return &domain.ValidationError{Field: "login_lockout_minutes", Code: "out_of_range"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin update settings: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	now := domain.Now()
	values := map[string]string{
		"site_name":             in.SiteName,
		"allow_registration":    boolString(in.AllowRegistration),
		"session_ttl_days":      fmt.Sprintf("%d", in.SessionTTLDays),
		"login_max_failures":    fmt.Sprintf("%d", in.LoginMaxFailures),
		"login_lockout_minutes": fmt.Sprintf("%d", in.LoginLockoutMinutes),
	}
	for key, value := range values {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO system_settings(key, value, updated_at, updated_by)
			 VALUES (?, ?, ?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value,
			 updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			key, value, now, actor); err != nil {
			return fmt.Errorf("upsert setting %s: %w", key, err)
		}
	}
	return tx.Commit()
}

func boolString(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func defaultCurrency(value string) string {
	if strings.TrimSpace(value) == "" {
		return "CNY"
	}
	return value
}

func defaultTimezone(value string) string {
	if strings.TrimSpace(value) == "" {
		return "Asia/Shanghai"
	}
	return value
}

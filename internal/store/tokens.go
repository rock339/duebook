package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"finance-suite/internal/domain"
)

// CreateAPIToken issues a token and stores only its hash.
func (s *Store) CreateAPIToken(ctx context.Context, ledgerID, name string) (string, domain.APIToken, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", domain.APIToken{}, fmt.Errorf("token entropy: %w", err)
	}
	token := "fs_" + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	t := domain.APIToken{
		ID:        domain.NewID(),
		Name:      name,
		Prefix:    token[:10],
		Scope:     "write",
		CreatedAt: domain.Now(),
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO api_tokens(id, ledger_id, name, token_hash, prefix, scope, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		t.ID, ledgerID, t.Name, hex.EncodeToString(sum[:]), t.Prefix, t.Scope, t.CreatedAt); err != nil {
		return "", domain.APIToken{}, fmt.Errorf("insert token: %w", err)
	}
	return token, t, nil
}

// ListAPITokens returns token metadata; hashes and plaintext never leave the store.
func (s *Store) ListAPITokens(ctx context.Context, ledgerID string) ([]domain.APIToken, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, prefix, scope, created_at, last_used_at, revoked_at
		 FROM api_tokens WHERE ledger_id = ? ORDER BY created_at DESC`, ledgerID)
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.APIToken, 0, 8)
	for rows.Next() {
		var t domain.APIToken
		var last, revoked sql.NullString
		if err := rows.Scan(&t.ID, &t.Name, &t.Prefix, &t.Scope, &t.CreatedAt, &last, &revoked); err != nil {
			return nil, fmt.Errorf("scan token: %w", err)
		}
		if last.Valid {
			v := last.String
			t.LastUsedAt = &v
		}
		if revoked.Valid {
			v := revoked.String
			t.RevokedAt = &v
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tokens: %w", err)
	}
	return out, nil
}

// RevokeAPIToken marks a token unusable.
func (s *Store) RevokeAPIToken(ctx context.Context, ledgerID, id string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE api_tokens SET revoked_at = ? WHERE ledger_id = ? AND id = ? AND revoked_at IS NULL`,
		domain.Now(), ledgerID, id)
	if err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.NotFoundError{Entity: "api_token", ID: id}
	}
	return nil
}

// ValidateAPIToken returns the token ID when the token exists and is active.
// last_used_at is refreshed at most once every five minutes to avoid writes.
func (s *Store) ValidateAPIToken(ctx context.Context, token string) (string, error) {
	id, _, _, err := s.ResolveAPIToken(ctx, token)
	return id, err
}

// ResolveAPIToken returns the token metadata needed to scope a request.
func (s *Store) ResolveAPIToken(ctx context.Context, token string) (string, string, string, error) {
	sum := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(sum[:])
	var id, ledgerID, scope string
	var last sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, ledger_id, scope, last_used_at FROM api_tokens
		 WHERE token_hash = ? AND revoked_at IS NULL`,
		hash).Scan(&id, &ledgerID, &scope, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", &domain.NotFoundError{Entity: "api_token"}
	}
	if err != nil {
		return "", "", "", fmt.Errorf("validate token: %w", err)
	}
	refresh := !last.Valid
	if last.Valid {
		if t, err := time.Parse(time.RFC3339, last.String); err != nil || time.Since(t) > 5*time.Minute {
			refresh = true
		}
	}
	if refresh {
		if _, err := s.db.ExecContext(ctx,
			`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, domain.Now(), id); err != nil {
			return "", "", "", fmt.Errorf("touch token: %w", err)
		}
	}
	return id, ledgerID, scope, nil
}

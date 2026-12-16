package store

import (
	"context"
	"strings"
	"testing"
)

func TestAPITokenLifecycle(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	token, record, err := st.CreateAPIToken(ctx, testLedger, "CI")
	if err != nil {
		t.Fatalf("create token: %v", err)
	}
	if !strings.HasPrefix(token, "fs_") || record.Prefix != token[:10] {
		t.Fatalf("unexpected token/prefix: %q %+v", token, record)
	}
	if n := countRows(t, st, `SELECT COUNT(1) FROM api_tokens WHERE token_hash = ?`, token); n != 0 {
		t.Fatal("plaintext token must not be stored")
	}

	id, err := st.ValidateAPIToken(ctx, token)
	if err != nil || id != record.ID {
		t.Fatalf("validate: id=%q err=%v", id, err)
	}
	if _, err := st.ValidateAPIToken(ctx, "fs_invalid"); err == nil {
		t.Fatal("invalid token must fail")
	}

	items, err := st.ListAPITokens(ctx, testLedger)
	if err != nil || len(items) != 1 || items[0].RevokedAt != nil {
		t.Fatalf("list: %+v err=%v", items, err)
	}
	if err := st.RevokeAPIToken(ctx, testLedger, record.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := st.ValidateAPIToken(ctx, token); err == nil {
		t.Fatal("revoked token must fail")
	}
}

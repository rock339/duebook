package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"duebook/internal/store"
)

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "backup.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.Seed(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return st
}

func seedExpense(t *testing.T, st *store.Store) {
	t.Helper()
	category := "cat_food"
	_, _, err := st.CreateTransaction(context.Background(), "ledger_default", store.NewTransactionInput{
		Kind: "expense", AccountID: "acc_cash", AmountMinor: 6800,
		CategoryID: &category, Payee: "午餐", OccurredOn: "2026-12-15",
	})
	if err != nil {
		t.Fatalf("create transaction: %v", err)
	}
}

func TestPlainBackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	source := newTestStore(t)
	seedExpense(t, source)
	if _, err := source.CreateSubscription(ctx, "ledger_default", store.NewSubscription{
		Name: "iCloud+", CategoryID: "cat_subscription", AccountID: "acc_cash",
		CurrencyCode: "CNY", AmountMinor: 2100, CycleUnit: "month", CycleInterval: 1,
		AnchorDate: "2026-12-31", AutoRenew: true,
	}); err != nil {
		t.Fatalf("create subscription: %v", err)
	}

	doc, err := Build(ctx, source, "ledger_default", "")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if doc.Encrypted {
		t.Fatal("plain backup must not be encrypted")
	}

	// Simulate writing and reading the file.
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var loaded Document
	if err := json.Unmarshal(raw, &loaded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	target := newTestStore(t)
	if _, err := target.CreateAccount(ctx, "ledger_default", store.NewAccount{
		Name: "应被覆盖", Type: "cash", CurrencyCode: "CNY",
	}); err != nil {
		t.Fatalf("create extra account: %v", err)
	}

	counts, err := Restore(ctx, target, "ledger_default", loaded, "")
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if counts["transactions"] != 1 {
		t.Fatalf("restored transactions = %d, want 1", counts["transactions"])
	}
	accounts, err := target.ListAccounts(ctx, "ledger_default", true)
	if err != nil {
		t.Fatalf("list accounts: %v", err)
	}
	if len(accounts) != 1 || accounts[0].Name != "现金" {
		t.Fatalf("restore must replace accounts, got %+v", accounts)
	}
	if accounts[0].BalanceMinor != -6800 {
		t.Fatalf("balance = %d, want -6800", accounts[0].BalanceMinor)
	}
	subs, err := target.ListSubscriptions(ctx, "ledger_default", false)
	if err != nil {
		t.Fatalf("list subscriptions: %v", err)
	}
	if len(subs) != 1 || subs[0].Name != "iCloud+" {
		t.Fatalf("subscriptions not restored: %+v", subs)
	}
}

func TestEncryptedBackup(t *testing.T) {
	ctx := context.Background()
	source := newTestStore(t)
	seedExpense(t, source)

	doc, err := Build(ctx, source, "ledger_default", "correct-horse")
	if err != nil {
		t.Fatalf("build encrypted: %v", err)
	}
	if !doc.Encrypted || doc.Data != nil || doc.Payload == "" {
		t.Fatalf("unexpected encrypted envelope: %+v", doc)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if bytes.Contains(raw, []byte("午餐")) {
		t.Fatal("encrypted envelope leaks plaintext")
	}

	if _, err := Decode(doc, "wrong-passphrase"); err == nil {
		t.Fatal("wrong passphrase must fail")
	}
	data, err := Decode(doc, "correct-horse")
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(data["transactions"]) != 1 {
		t.Fatalf("decoded transactions = %d, want 1", len(data["transactions"]))
	}

	target := newTestStore(t)
	counts, err := Restore(ctx, target, "ledger_default", doc, "correct-horse")
	if err != nil {
		t.Fatalf("restore encrypted: %v", err)
	}
	if counts["transactions"] != 1 {
		t.Fatalf("restored transactions = %d", counts["transactions"])
	}
}

func TestBuildRejectsShortPassphrase(t *testing.T) {
	source := newTestStore(t)
	if _, err := Build(context.Background(), source, "ledger_default", "short"); err == nil {
		t.Fatal("short passphrase must be rejected")
	}
}

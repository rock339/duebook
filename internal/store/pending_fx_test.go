package store

import (
	"context"
	"testing"
)

func TestForeignTransactionWithoutRateBecomesPending(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	usd, err := st.CreateAccount(ctx, testLedger, NewAccount{
		Name: "美元卡", Type: "bank", CurrencyCode: "USD",
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	category := "cat_food"
	tx, _, err := st.CreateTransaction(ctx, testLedger, NewTransactionInput{
		Kind: "expense", AccountID: usd.ID, AmountMinor: 1000,
		CategoryID: &category, OccurredOn: "2099-01-05", Payee: "海外订阅",
	})
	if err != nil {
		t.Fatalf("missing rate must not fail creation: %v", err)
	}
	if !tx.FxPending {
		t.Fatal("transaction should be marked fx_pending")
	}
	if tx.BaseAmountMinor != 0 || tx.FxRate != "" {
		t.Fatalf("pending transaction must not guess a base amount: %+v", tx)
	}

	pending, _, err := st.ListTransactions(ctx, testLedger, TxFilter{FxPendingOnly: true})
	if err != nil {
		t.Fatalf("list pending: %v", err)
	}
	if len(pending) != 1 {
		t.Fatalf("pending rows = %d, want 1", len(pending))
	}

	summary, err := st.Summary(ctx, testLedger, "2099-01-01", "2099-12-31", "month")
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if len(summary) != 0 {
		t.Fatalf("pending rows must be excluded from reports: %+v", summary)
	}

	updated, err := st.SetTransactionFXRate(ctx, testLedger, tx.ID, "7.2", "2099-01-05")
	if err != nil {
		t.Fatalf("set rate: %v", err)
	}
	if updated.FxPending || updated.BaseAmountMinor != 7200 {
		t.Fatalf("unexpected updated transaction: %+v", updated)
	}

	summary, err = st.Summary(ctx, testLedger, "2099-01-01", "2099-12-31", "month")
	if err != nil {
		t.Fatalf("summary after rate: %v", err)
	}
	if len(summary) != 1 || summary[0].ExpenseMinor != 7200 {
		t.Fatalf("summary after rate = %+v, want expense 7200", summary)
	}
	pending, _, err = st.ListTransactions(ctx, testLedger, TxFilter{FxPendingOnly: true})
	if err != nil {
		t.Fatalf("list pending after rate: %v", err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending rows after rate = %d, want 0", len(pending))
	}
}

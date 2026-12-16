package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"duebook/internal/domain"
)

const testLedger = "ledger_default"

func newTestStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := st.Close(); err != nil {
			t.Logf("close store: %v", err)
		}
	})
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.Seed(context.Background()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return st
}

func countRows(t *testing.T, st *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := st.DB().QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

func TestCalendarMonthExcludesSkippedAndVoid(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	for _, tc := range []struct {
		id     string
		status string
		amount int64
	}{
		{id: "occ_planned", status: "planned", amount: 100},
		{id: "occ_posted", status: "posted", amount: 200},
		{id: "occ_skipped", status: "skipped", amount: 300},
		{id: "occ_void", status: "void", amount: 400},
	} {
		_, err := st.DB().ExecContext(ctx,
			`INSERT INTO occurrences(id, ledger_id, source_type, source_id, due_date,
			 amount_minor, currency_code, fx_rate, fx_date, base_amount_minor,
			 status, dedupe_key, created_at, updated_at, version)
			 VALUES (?, ?, 'subscription', 'sub_calendar', '2026-12-15',
			 ?, 'CNY', '1', '2026-12-15', ?, ?, ?, ?, ?, 1)`,
			tc.id, testLedger, tc.amount, tc.amount, tc.status,
			"calendar-test:"+tc.id, "2026-12-15T00:00:00Z", "2026-12-15T00:00:00Z")
		if err != nil {
			t.Fatalf("insert %s: %v", tc.id, err)
		}
	}

	days, err := st.CalendarMonth(ctx, testLedger, "2026-12")
	if err != nil {
		t.Fatalf("calendar: %v", err)
	}
	if len(days) != 1 {
		t.Fatalf("days = %d, want 1", len(days))
	}
	day := days[0]
	if day.Count != 2 || day.BaseTotalMinor != 300 {
		t.Fatalf("day count/total = %d/%d, want 2/300", day.Count, day.BaseTotalMinor)
	}
	if len(day.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(day.Items))
	}
	for _, item := range day.Items {
		if item.Status == "skipped" || item.Status == "void" {
			t.Fatalf("excluded status %q returned in calendar", item.Status)
		}
	}
}

func TestUpdateTransactionStaleVersionDoesNotDeadlock(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	created, _, err := st.CreateTransaction(ctx, testLedger, NewTransactionInput{
		ID: "tx_stale_version", Kind: "expense", AccountID: "acc_cash",
		AmountMinor: 100, OccurredOn: "2026-12-15", Payee: "test",
	})
	if err != nil {
		t.Fatalf("create transaction: %v", err)
	}

	// Bound the call so a regression to the single-connection deadlock fails
	// this test instead of hanging the whole package.
	updateCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	_, err = st.UpdateTransaction(updateCtx, testLedger, created.ID,
		nil, "test", "stale", created.OccurredOn, created.Version+1)
	var conflict *domain.ConflictError
	if !errors.As(err, &conflict) || conflict.Code != "version_conflict" {
		t.Fatalf("update with stale version error = %v, want version_conflict", err)
	}
}

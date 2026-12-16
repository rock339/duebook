package store

import (
	"context"
	"sync"
	"testing"

	"finance-suite/internal/domain"
)

func newSubscription(t *testing.T, st *Store, name string, anchor string) domain.Subscription {
	t.Helper()
	sub, err := st.CreateSubscription(context.Background(), testLedger, NewSubscription{
		Name: name, CategoryID: "cat_subscription", AccountID: "acc_cash",
		CurrencyCode: "CNY", AmountMinor: 2100, CycleUnit: "month", CycleInterval: 1,
		AnchorDate: anchor, AutoRenew: true,
	})
	if err != nil {
		t.Fatalf("create subscription: %v", err)
	}
	return sub
}

func firstOccurrence(t *testing.T, st *Store, subID string) domain.Occurrence {
	t.Helper()
	items, err := st.ListOccurrences(context.Background(), testLedger, OccurrenceFilter{SourceID: subID})
	if err != nil {
		t.Fatalf("list occurrences: %v", err)
	}
	if len(items) == 0 {
		t.Fatal("expected at least one occurrence")
	}
	return items[0]
}

func TestPostOccurrenceIsIdempotent(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	sub := newSubscription(t, st, "iCloud+", today)
	occ := firstOccurrence(t, st, sub.ID)

	var firstID string
	for i := 0; i < 3; i++ {
		got, tx, created, err := st.PostOccurrence(ctx, testLedger, occ.ID, PostInput{})
		if err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
		if got.Status != "posted" {
			t.Fatalf("status %s, want posted", got.Status)
		}
		if i == 0 && !created {
			t.Fatal("first post must report created=true")
		}
		if i > 0 && created {
			t.Fatal("repeat post must report created=false")
		}
		if firstID == "" {
			firstID = tx.ID
		}
		if tx.ID != firstID {
			t.Fatalf("transaction changed: %s != %s", tx.ID, firstID)
		}
	}

	if n := countRows(t, st, `SELECT COUNT(1) FROM transactions WHERE occurrence_id = ? AND status <> 'void'`, occ.ID); n != 1 {
		t.Fatalf("transaction count = %d, want 1", n)
	}
	if n := countRows(t, st, `SELECT COUNT(1) FROM occurrences WHERE source_id = ? AND status = 'posted'`, sub.ID); n != 1 {
		t.Fatalf("posted occurrence count = %d, want 1", n)
	}
	if n := countRows(t, st, `SELECT COUNT(1) FROM occurrences WHERE source_id = ?`, sub.ID); n == 0 {
		t.Fatal("expected generated occurrences")
	}
}

func TestPostOccurrenceConcurrent(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	sub := newSubscription(t, st, "Apple Music", today)
	occ := firstOccurrence(t, st, sub.ID)

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := make(map[string]int)
	createdCount := 0
	errs := make([]error, 0, workers)

	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			_, tx, created, err := st.PostOccurrence(ctx, testLedger, occ.ID, PostInput{})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			ids[tx.ID]++
			if created {
				createdCount++
			}
		}()
	}
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("post errors: %v", errs)
	}
	if len(ids) != 1 {
		t.Fatalf("distinct transactions = %d, want 1 (%v)", len(ids), ids)
	}
	if createdCount != 1 {
		t.Fatalf("created count = %d, want 1", createdCount)
	}
	if n := countRows(t, st, `SELECT COUNT(1) FROM transactions WHERE occurrence_id = ?`, occ.ID); n != 1 {
		t.Fatalf("transaction rows = %d, want 1", n)
	}
}

func TestPostOccurrenceAmountOverride(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	sub := newSubscription(t, st, "Netflix", today)
	occ := firstOccurrence(t, st, sub.ID)

	_, tx, _, err := st.PostOccurrence(ctx, testLedger, occ.ID, PostInput{AmountMinor: 2350})
	if err != nil {
		t.Fatalf("post with override: %v", err)
	}
	if tx.AmountMinor != 2350 {
		t.Fatalf("transaction amount = %d, want 2350", tx.AmountMinor)
	}

	reloaded, err := st.GetOccurrence(ctx, testLedger, occ.ID)
	if err != nil {
		t.Fatalf("reload occurrence: %v", err)
	}
	if reloaded.AmountMinor != 2100 {
		t.Fatalf("occurrence amount = %d, want the planned 2100", reloaded.AmountMinor)
	}
}

func TestUnpostThenRepost(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	sub := newSubscription(t, st, "Notion", today)
	occ := firstOccurrence(t, st, sub.ID)

	_, firstTx, _, err := st.PostOccurrence(ctx, testLedger, occ.ID, PostInput{})
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if _, err := st.UnpostOccurrence(ctx, testLedger, occ.ID); err != nil {
		t.Fatalf("unpost: %v", err)
	}

	var voided domain.Transaction
	voided, err = st.GetTransaction(ctx, testLedger, firstTx.ID)
	if err != nil {
		t.Fatalf("load voided: %v", err)
	}
	if voided.Status != "void" {
		t.Fatalf("status = %s, want void", voided.Status)
	}

	_, secondTx, created, err := st.PostOccurrence(ctx, testLedger, occ.ID, PostInput{})
	if err != nil {
		t.Fatalf("repost: %v", err)
	}
	if !created {
		t.Fatal("repost after unpost must create a new transaction")
	}
	if secondTx.ID == firstTx.ID {
		t.Fatal("repost should not reuse the voided transaction")
	}
	if n := countRows(t, st, `SELECT COUNT(1) FROM transactions WHERE occurrence_id = ? AND status <> 'void'`, occ.ID); n != 1 {
		t.Fatalf("active transactions = %d, want 1", n)
	}
}

func TestSkipOccurrenceCannotBePosted(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	sub := newSubscription(t, st, "Skipped", today)
	occ := firstOccurrence(t, st, sub.ID)

	if _, err := st.SkipOccurrence(ctx, testLedger, occ.ID); err != nil {
		t.Fatalf("skip: %v", err)
	}
	if _, _, _, err := st.PostOccurrence(ctx, testLedger, occ.ID, PostInput{}); err == nil {
		t.Fatal("posting a skipped occurrence must fail")
	}
}

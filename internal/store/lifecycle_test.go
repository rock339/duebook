package store

import (
	"context"
	"testing"
	"time"
)

// Regression: listing subscriptions used to query the ledger while the row
// cursor still held the only SQLite connection, deadlocking every request.
func TestListSubscriptionsCompletes(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	newSubscription(t, st, "List guard", today)

	done := make(chan error, 1)
	go func() {
		_, err := st.ListSubscriptions(ctx, testLedger, false)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("list subscriptions: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ListSubscriptions did not complete within 3s")
	}
}

// Regression: the forecast used to run a nested query per subscription while
// iterating rows, which blocked on the single connection.
func TestForecastCompletes(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	newSubscription(t, st, "Forecast guard", today)
	newSubscription(t, st, "Forecast guard 2", today)

	done := make(chan error, 1)
	go func() {
		_, err := st.ForecastSubscriptions(ctx, testLedger, 12)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("forecast: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("ForecastSubscriptions did not complete within 3s")
	}
}

func TestUpdateSubscriptionSameDayPrice(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	sub := newSubscription(t, st, "Same day edit", today)
	sub.AmountMinor = 2500

	updated, err := st.UpdateSubscription(ctx, testLedger, sub, sub.Version)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.AmountMinor != 2500 {
		t.Fatalf("amount = %d, want 2500", updated.AmountMinor)
	}
	versions, err := st.ListPriceVersions(ctx, testLedger, sub.ID)
	if err != nil {
		t.Fatalf("price versions: %v", err)
	}
	if len(versions) != 1 {
		t.Fatalf("price versions = %d, want 1", len(versions))
	}
	if versions[0].AmountMinor != 2500 {
		t.Fatalf("version amount = %d, want 2500", versions[0].AmountMinor)
	}
}

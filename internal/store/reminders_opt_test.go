package store

import (
	"context"
	"testing"
	"time"
)

func testRuleID(t *testing.T, st *Store, sourceID string) string {
	t.Helper()
	var id string
	if err := st.DB().QueryRow(
		`SELECT id FROM reminder_rules WHERE source_id = ? LIMIT 1`, sourceID).Scan(&id); err != nil {
		t.Fatalf("load rule id for %s: %v", sourceID, err)
	}
	return id
}

func countPendingForRule(t *testing.T, st *Store, ruleID string) int {
	t.Helper()
	var n int
	if err := st.DB().QueryRow(
		`SELECT COUNT(1) FROM reminder_jobs WHERE rule_id = ? AND status = 'pending'`, ruleID).Scan(&n); err != nil {
		t.Fatalf("count pending jobs: %v", err)
	}
	return n
}

func TestSkipStaleReminderJobs(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	sub := newSubscription(t, st, "TTL", "2026-12-31")
	ruleID := testRuleID(t, st, sub.ID)
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	// Stale: scheduled long before the TTL window.
	st.insertReminderJobs(ctx, testLedger, ruleID, "renewal", sub.ID, "2026-12-10",
		1, "me@example.com", "title", "body", now.AddDate(0, 0, -20), []string{"email"})
	// Fresh: still within the window.
	st.insertReminderJobs(ctx, testLedger, ruleID, "renewal", sub.ID, "2026-12-31",
		3, "me@example.com", "title", "body", now.Add(2*time.Hour), []string{"email"})
	// Exhausted: recent but already at the retry cap.
	st.insertReminderJobs(ctx, testLedger, ruleID, "renewal", sub.ID, "2026-11-05",
		7, "me@example.com", "title", "body", now.Add(1*time.Hour), []string{"email"})
	if _, err := st.DB().Exec(
		`UPDATE reminder_jobs SET attempt = 3 WHERE rule_id = ? AND dedupe_key LIKE '%:2026-11-05:%'`, ruleID); err != nil {
		t.Fatalf("set attempt: %v", err)
	}

	if want := 3; countPendingForRule(t, st, ruleID) != want {
		t.Fatalf("pending before = %d, want %d", countPendingForRule(t, st, ruleID), want)
	}

	skipped, err := st.SkipStaleReminderJobs(ctx, now, 7*24*time.Hour, 3)
	if err != nil {
		t.Fatalf("skip stale: %v", err)
	}
	if skipped != 2 {
		t.Fatalf("skipped = %d, want 2 (one too old, one exhausted)", skipped)
	}
	if want := 1; countPendingForRule(t, st, ruleID) != want {
		t.Fatalf("pending after = %d, want %d", countPendingForRule(t, st, ruleID), want)
	}
}

func TestCancelPendingReminderJobs(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	sub := newSubscription(t, st, "Cancel me", "2026-12-31")
	other := newSubscription(t, st, "Keep me", "2026-12-05")
	ruleID := testRuleID(t, st, sub.ID)
	otherRuleID := testRuleID(t, st, other.ID)
	at := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)

	st.insertReminderJobs(ctx, testLedger, ruleID, "renewal", sub.ID, "2026-12-31",
		1, "me@example.com", "title", "body", at, []string{"email"})
	st.insertReminderJobs(ctx, testLedger, otherRuleID, "renewal", other.ID, "2026-12-31",
		1, "me@example.com", "title", "body", at, []string{"email"})

	cancelled, err := st.CancelPendingReminderJobs(ctx, sub.ID)
	if err != nil {
		t.Fatalf("cancel pending: %v", err)
	}
	if cancelled != 1 {
		t.Fatalf("cancelled = %d, want 1", cancelled)
	}
	if want := 0; countPendingForRule(t, st, ruleID) != want {
		t.Fatalf("pending for cancelled sub = %d, want %d", countPendingForRule(t, st, ruleID), want)
	}
	if want := 1; countPendingForRule(t, st, otherRuleID) != want {
		t.Fatalf("pending for unrelated sub = %d, want %d", countPendingForRule(t, st, otherRuleID), want)
	}
}

func TestMonthlyAmountIntegerRounding(t *testing.T) {
	cases := []struct {
		amount   int64
		unit     string
		interval int
		want     int64
	}{
		{2100, "month", 1, 2100},
		{2100, "year", 1, 175},
		{2100, "week", 1, 9100},
		{2100, "day", 1, 63919},
		{100, "month", 2, 50},
		{7, "year", 1, 1}, // 7/12 = 0.58 -> rounds up to 1
		{8, "year", 1, 1}, // 8/12 = 0.67 -> 1
		{5, "year", 2, 0}, // 5/24 = 0.21 -> 0
	}
	for _, tc := range cases {
		if got := monthlyAmount(tc.amount, tc.unit, tc.interval); got != tc.want {
			t.Errorf("monthlyAmount(%d, %s, %d) = %d, want %d", tc.amount, tc.unit, tc.interval, got, tc.want)
		}
	}
}

func TestTruncateKeepsUTF8Boundary(t *testing.T) {
	if got := truncate("", 10); got != "" {
		t.Fatalf("truncate empty = %q", got)
	}
	if got := truncate("hello", 0); got != "" {
		t.Fatalf("truncate max<=0 = %q", got)
	}
	// 我 is 3 bytes; max 2 lands mid-rune and the rune is dropped whole.
	if got := truncate("我xx", 2); got != "" {
		t.Fatalf("truncate mid-rune = %q, want %q", got, "")
	}
	// max 3 lands exactly on the rune boundary.
	if got := truncate("我xx", 3); got != "我" {
		t.Fatalf("truncate boundary = %q, want %q", got, "我")
	}
	full := truncate("我xx", 10)
	if full != "我xx" {
		t.Fatalf("truncate fits = %q, want %q", full, "我xx")
	}
}

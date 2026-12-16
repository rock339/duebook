package scheduler

import (
	"context"
	"io"
	"log"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"duebook/internal/store"
)

type fakeSender struct {
	mu       sync.Mutex
	messages []string
}

func (f *fakeSender) Send(_ context.Context, _ string, subject, body string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.messages = append(f.messages, subject+" | "+body)
	return nil
}

func (f *fakeSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.messages)
}

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "sched.db"))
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

func TestRunOnceExpandsAndDelivers(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	_, err := st.CreateSubscription(ctx, "ledger_default", store.NewSubscription{
		Name: "iCloud+", CategoryID: "cat_subscription", AccountID: "acc_cash",
		CurrencyCode: "CNY", AmountMinor: 2100, CycleUnit: "month", CycleInterval: 1,
		AnchorDate: "2026-12-31", TrialEndDate: strPtr("2026-12-20"), AutoRenew: true,
	})
	if err != nil {
		t.Fatalf("create subscription: %v", err)
	}

	sender := &fakeSender{}
	sched := New(st, nil, sender, "me@example.com", log.New(io.Discard, "", 0),
		time.Minute, time.Hour)

	first := time.Date(2026, 12, 15, 0, 30, 0, 0, time.UTC) // 08:30 in Asia/Shanghai
	res, err := sched.RunOnce(ctx, first)
	if err != nil {
		t.Fatalf("first run: %v", err)
	}
	// 3 renewal + 2 trial, each mirrored to in-app and email.
	if res.Expanded != 10 {
		t.Fatalf("expanded = %d, want 10", res.Expanded)
	}
	if res.Sent != 0 {
		t.Fatalf("nothing should be due yet, sent = %d", res.Sent)
	}

	second := time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC) // 10:00 in Asia/Shanghai
	res, err = sched.RunOnce(ctx, second)
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if res.Expanded != 0 {
		t.Fatalf("expansion is not idempotent: %d new jobs", res.Expanded)
	}
	// Catch-up collapses each event to its closest offset: 2 events x 2 channels.
	if res.Sent != 4 {
		t.Fatalf("sent = %d, want 4", res.Sent)
	}
	if res.Skipped != 6 {
		t.Fatalf("skipped = %d, want 6", res.Skipped)
	}
	if sender.count() != 2 {
		t.Fatalf("email count = %d, want 2", sender.count())
	}

	notes, err := st.ListNotifications(ctx, "ledger_default", true, 50)
	if err != nil {
		t.Fatalf("notifications: %v", err)
	}
	if len(notes) != 2 {
		t.Fatalf("unread notifications = %d, want 2", len(notes))
	}
	if notes[0].ReadAt != nil {
		t.Fatal("new notifications must be unread")
	}

	read, err := st.MarkAllNotificationsRead(ctx, "ledger_default")
	if err != nil {
		t.Fatalf("mark all read: %v", err)
	}
	if read != 2 {
		t.Fatalf("marked read = %d, want 2", read)
	}
	notes, err = st.ListNotifications(ctx, "ledger_default", true, 50)
	if err != nil {
		t.Fatalf("notifications after read: %v", err)
	}
	if len(notes) != 0 {
		t.Fatalf("unread after read = %d, want 0", len(notes))
	}
}

func TestEmailDisabledSkipsEmailJobs(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	_, err := st.CreateSubscription(ctx, "ledger_default", store.NewSubscription{
		Name: "No email", CategoryID: "cat_subscription", AccountID: "acc_cash",
		CurrencyCode: "CNY", AmountMinor: 900, CycleUnit: "month", CycleInterval: 1,
		AnchorDate: "2026-12-18", AutoRenew: true,
	})
	if err != nil {
		t.Fatalf("create subscription: %v", err)
	}

	sched := New(st, nil, nil, "", log.New(io.Discard, "", 0), time.Minute, time.Hour)
	now := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	res, err := sched.RunOnce(ctx, now)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Expanded != 3 {
		t.Fatalf("expanded = %d, want 3 in-app jobs", res.Expanded)
	}
	// T-7 and T-3 are due; the closer one wins and the other is superseded.
	if res.Sent != 1 {
		t.Fatalf("sent = %d, want 1", res.Sent)
	}
	if res.Skipped != 1 {
		t.Fatalf("skipped = %d, want 1", res.Skipped)
	}
}

func strPtr(v string) *string { return &v }

// TestRunOnceRetiresStaleJobs verifies the TTL backstop retires a pending job
// scheduled far before the stale window instead of re-attempting it.
func TestRunOnceRetiresStaleJobs(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	_, err := st.CreateSubscription(ctx, "ledger_default", store.NewSubscription{
		Name: "TTL", CategoryID: "cat_subscription", AccountID: "acc_cash",
		CurrencyCode: "CNY", AmountMinor: 2100, CycleUnit: "month", CycleInterval: 1,
		AnchorDate: "2026-12-31", AutoRenew: true,
	})
	if err != nil {
		t.Fatalf("create subscription: %v", err)
	}
	var ruleID string
	if err := st.DB().QueryRow(
		`SELECT r.id FROM reminder_rules r JOIN subscriptions s ON s.id = r.source_id
		 WHERE s.ledger_id = 'ledger_default' AND r.kind = 'renewal' LIMIT 1`).Scan(&ruleID); err != nil {
		t.Fatalf("load rule id: %v", err)
	}
	sched := New(st, nil, nil, "", log.New(io.Discard, "", 0), time.Minute, time.Hour)
	now := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	// A job that went pending months ago and was never delivered.
	at := time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC).Format(time.RFC3339)
	if _, err := st.DB().Exec(
		`INSERT INTO reminder_jobs(id, ledger_id, rule_id, dedupe_key, title, body,
			scheduled_at, channel, status, recipient, created_at)
		 VALUES ('job_stale', 'ledger_default', ?, 'ttl:stale:2026-01-01:1:email',
		          't', 'b', ?, 'email', 'pending', 'me@example.com', ?)`,
		ruleID, at, now); err != nil {
		t.Fatalf("insert stale job: %v", err)
	}

	res, err := sched.RunOnce(ctx, now)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if res.Skipped != 1 {
		t.Fatalf("skipped = %d, want 1 (stale job retired)", res.Skipped)
	}
	var status string
	if err := st.DB().QueryRow(`SELECT status FROM reminder_jobs WHERE id = 'job_stale'`).Scan(&status); err != nil {
		t.Fatalf("load status: %v", err)
	}
	if status != "skipped" {
		t.Fatalf("status = %q, want skipped", status)
	}
}

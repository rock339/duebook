package api

import (
	"net/http"
	"strconv"
	"testing"
	"time"
)

type subscriptionPayload struct {
	ID                  string   `json:"id"`
	Name                string   `json:"name"`
	Currency            string   `json:"currency_code"`
	AmountMinor         int64    `json:"amount_minor"`
	Status              string   `json:"status"`
	NextDueDate         string   `json:"next_due_date"`
	NextThree           []string `json:"next_three"`
	AutoRenew           bool     `json:"auto_renew"`
	CancelEffectiveDate *string  `json:"cancel_effective_date"`
	Version             int64    `json:"version"`
}

type occurrencePayload struct {
	ID            string  `json:"id"`
	SourceID      string  `json:"source_id"`
	DueDate       string  `json:"due_date"`
	AmountMinor   int64   `json:"amount_minor"`
	Currency      string  `json:"currency_code"`
	Status        string  `json:"status"`
	TransactionID *string `json:"transaction_id"`
}

func addDays(t *testing.T, day string, delta int) string {
	t.Helper()
	parsed, err := time.Parse("2006-01-02", day)
	if err != nil {
		t.Fatalf("parse date %q: %v", day, err)
	}
	return parsed.AddDate(0, 0, delta).Format("2006-01-02")
}

func (h *harness) createSubscription(anchor string) subscriptionPayload {
	h.t.Helper()
	resp := h.do(http.MethodPost, "/api/v1/subscriptions", map[string]any{
		"id": "sub_icloud", "name": "iCloud+ 200GB", "vendor": "Apple",
		"category_id": "cat_subscription", "account_id": "acc_cash",
		"currency_code": "CNY", "amount_minor": 2100,
		"cycle_unit": "month", "cycle_interval": 1,
		"anchor_date": anchor, "auto_renew": true,
	})
	h.expectStatus(resp, http.StatusCreated, "create subscription")
	var sub subscriptionPayload
	resp.decode(h.t, &sub)
	return sub
}

func TestSubscriptionCreateIdempotent(t *testing.T) {
	h := newHarness(t)
	anchor := addDays(t, h.today(), 5)
	sub := h.createSubscription(anchor)

	if sub.ID != "sub_icloud" || sub.Version != 1 {
		t.Fatalf("unexpected subscription: %+v", sub)
	}
	if sub.NextDueDate != anchor {
		t.Fatalf("next_due_date = %q, want %q", sub.NextDueDate, anchor)
	}
	if len(sub.NextThree) != 3 || sub.NextThree[0] != anchor {
		t.Fatalf("next_three = %v", sub.NextThree)
	}

	replay := h.do(http.MethodPost, "/api/v1/subscriptions", map[string]any{
		"id": "sub_icloud", "name": "iCloud+ 200GB", "category_id": "cat_subscription",
		"account_id": "acc_cash", "currency_code": "CNY", "amount_minor": 2100,
		"cycle_unit": "month", "anchor_date": anchor,
	})
	h.expectStatus(replay, http.StatusOK, "idempotent subscription create")
	if got := h.count("SELECT COUNT(1) FROM subscriptions WHERE id = ?", "sub_icloud"); got != 1 {
		t.Fatalf("subscription rows = %d, want 1", got)
	}
	if h.count("SELECT COUNT(1) FROM price_versions WHERE subscription_id = ?", "sub_icloud") != 1 {
		t.Fatal("initial price version should be inserted once")
	}
	if h.count("SELECT COUNT(1) FROM occurrences WHERE source_id = ?", "sub_icloud") == 0 {
		t.Fatal("subscription occurrences were not generated")
	}

	t.Run("list and detail", func(t *testing.T) {
		list := h.do(http.MethodGet, "/api/v1/subscriptions", nil)
		h.expectStatus(list, http.StatusOK, "list subscriptions")
		var out listEnvelope[subscriptionPayload]
		list.decode(t, &out)
		if len(out.Data) != 1 || out.Data[0].ID != "sub_icloud" {
			t.Fatalf("unexpected subscriptions: %+v", out.Data)
		}

		detail := h.do(http.MethodGet, "/api/v1/subscriptions/sub_icloud", nil)
		h.expectStatus(detail, http.StatusOK, "get subscription")
		if got := detail.header.Get("ETag"); got != `"1"` {
			t.Fatalf("ETag = %q, want %q", got, `"1"`)
		}
	})

	t.Run("currency must match payment account", func(t *testing.T) {
		resp := h.do(http.MethodPost, "/api/v1/subscriptions", map[string]any{
			"name": "Netflix", "category_id": "cat_subscription", "account_id": "acc_cash",
			"currency_code": "USD", "amount_minor": 999,
			"cycle_unit": "month", "anchor_date": anchor,
		})
		h.expectStatus(resp, http.StatusUnprocessableEntity, "currency mismatch")
		p := resp.problem(t)
		if p.Code != "validation_failed" || len(p.Errors) == 0 ||
			p.Errors[0].Code != "account_currency_mismatch" {
			t.Fatalf("unexpected problem: %+v", p)
		}
	})

	t.Run("patch requires If-Match", func(t *testing.T) {
		h.expectStatus(h.do(http.MethodPatch, "/api/v1/subscriptions/sub_icloud",
			map[string]any{"name": "iCloud 2TB"}), http.StatusPreconditionFailed, "missing If-Match")
		ok := h.request(http.MethodPatch, "/api/v1/subscriptions/sub_icloud",
			map[string]any{"name": "iCloud 2TB"}, h.withVersion(`"1"`))
		h.expectStatus(ok, http.StatusOK, "patch subscription")
		var updated subscriptionPayload
		ok.decode(t, &updated)
		if updated.Name != "iCloud 2TB" || updated.Version != 2 {
			t.Fatalf("unexpected patch result: %+v", updated)
		}
	})
}

func TestOccurrencePostIsIdempotent(t *testing.T) {
	h := newHarness(t)
	anchor := addDays(t, h.today(), 5)
	h.createSubscription(anchor)

	var occurrences listEnvelope[occurrencePayload]
	h.do(http.MethodGet, "/api/v1/subscriptions/sub_icloud/occurrences", nil).decode(t, &occurrences)
	if len(occurrences.Data) == 0 {
		t.Fatal("no occurrences generated")
	}
	var target occurrencePayload
	for _, occ := range occurrences.Data {
		if occ.Status == "planned" {
			target = occ
			break
		}
	}
	if target.ID == "" {
		t.Fatal("no planned occurrence found")
	}

	type postResult struct {
		Occurrence  occurrencePayload `json:"occurrence"`
		Transaction txPayload         `json:"transaction"`
		Created     bool              `json:"created"`
	}
	first := h.do(http.MethodPost, "/api/v1/occurrences/"+target.ID+"/post", nil)
	h.expectStatus(first, http.StatusOK, "post occurrence")
	var posted postResult
	first.decode(t, &posted)
	if !posted.Created || posted.Occurrence.Status != "posted" {
		t.Fatalf("first post = %+v", posted)
	}
	if posted.Transaction.OccurrenceID == "" {
		t.Fatalf("transaction is not linked to occurrence: %+v", posted.Transaction)
	}
	if posted.Transaction.AmountMinor != 2100 {
		t.Fatalf("posted amount = %d, want 2100", posted.Transaction.AmountMinor)
	}

	second := h.do(http.MethodPost, "/api/v1/occurrences/"+target.ID+"/post", nil)
	h.expectStatus(second, http.StatusOK, "repeat post")
	var repeated postResult
	second.decode(t, &repeated)
	if repeated.Created {
		t.Fatal("repeat post reported created=true")
	}
	if repeated.Transaction.ID != posted.Transaction.ID {
		t.Fatalf("repeat post returned a different transaction: %s vs %s",
			repeated.Transaction.ID, posted.Transaction.ID)
	}
	if got := h.count("SELECT COUNT(1) FROM transactions WHERE occurrence_id = ?", target.ID); got != 1 {
		t.Fatalf("occurrence transactions = %d, want 1", got)
	}

	unpost := h.do(http.MethodPost, "/api/v1/occurrences/"+target.ID+"/unpost", nil)
	h.expectStatus(unpost, http.StatusOK, "unpost")
	var unposted occurrencePayload
	unpost.decode(t, &unposted)
	if unposted.Status != "planned" {
		t.Fatalf("status after unpost = %q", unposted.Status)
	}
	again := h.do(http.MethodPost, "/api/v1/occurrences/"+target.ID+"/unpost", nil)
	h.expectStatus(again, http.StatusConflict, "repeat unpost")
	if p := again.problem(t); p.Code != "occurrence_not_posted" {
		t.Fatalf("code = %q, want occurrence_not_posted", p.Code)
	}

	t.Run("delete subscription transaction is rejected", func(t *testing.T) {
		reposted := h.do(http.MethodPost, "/api/v1/occurrences/"+target.ID+"/post", nil)
		h.expectStatus(reposted, http.StatusOK, "repost")
		var result postResult
		reposted.decode(t, &result)
		resp := h.request(http.MethodDelete, "/api/v1/transactions/"+result.Transaction.ID, nil,
			h.withVersion(`"1"`))
		h.expectStatus(resp, http.StatusConflict, "delete generated transaction")
		if p := resp.problem(t); p.Code != "use_unpost" {
			t.Fatalf("code = %q, want use_unpost", p.Code)
		}
	})
}

func TestOccurrenceSkipAndSubscriptionSkip(t *testing.T) {
	h := newHarness(t)
	anchor := addDays(t, h.today(), 5)
	sub := h.createSubscription(anchor)

	var occurrences listEnvelope[occurrencePayload]
	h.do(http.MethodGet, "/api/v1/subscriptions/sub_icloud/occurrences", nil).decode(t, &occurrences)
	planned := ""
	for _, occ := range occurrences.Data {
		if occ.Status == "planned" {
			planned = occ.ID
			break
		}
	}
	if planned == "" {
		t.Fatal("no planned occurrence")
	}

	skipped := h.do(http.MethodPost, "/api/v1/occurrences/"+planned+"/skip", nil)
	h.expectStatus(skipped, http.StatusOK, "skip occurrence")
	var occ occurrencePayload
	skipped.decode(t, &occ)
	if occ.Status != "skipped" {
		t.Fatalf("status = %q", occ.Status)
	}
	repeat := h.do(http.MethodPost, "/api/v1/occurrences/"+planned+"/skip", nil)
	h.expectStatus(repeat, http.StatusOK, "repeat skip is safe")

	// Skipping by due date must be idempotent as well.
	first := h.do(http.MethodPost, "/api/v1/subscriptions/"+sub.ID+"/skip",
		map[string]any{"due_date": anchor})
	h.expectStatus(first, http.StatusOK, "skip by due date")
	second := h.do(http.MethodPost, "/api/v1/subscriptions/"+sub.ID+"/skip",
		map[string]any{"due_date": anchor})
	h.expectStatus(second, http.StatusOK, "repeat skip by due date")
}

func TestPriceVersionOverlapAndHistory(t *testing.T) {
	h := newHarness(t)
	anchor := addDays(t, h.today(), 5)
	h.createSubscription(anchor)

	effective := addDays(t, h.today(), 40)
	created := h.do(http.MethodPost, "/api/v1/subscriptions/sub_icloud/price-versions", map[string]any{
		"effective_from": effective, "amount_minor": 2500, "reason": "price_change",
	})
	h.expectStatus(created, http.StatusCreated, "add price version")

	overlap := h.do(http.MethodPost, "/api/v1/subscriptions/sub_icloud/price-versions", map[string]any{
		"effective_from": effective, "amount_minor": 3000, "reason": "manual",
	})
	h.expectStatus(overlap, http.StatusConflict, "overlapping price version")
	if p := overlap.problem(t); p.Code != "price_version_overlap" {
		t.Fatalf("code = %q, want price_version_overlap", p.Code)
	}

	versions := h.do(http.MethodGet, "/api/v1/subscriptions/sub_icloud/price-versions", nil)
	h.expectStatus(versions, http.StatusOK, "list price versions")
	var list listEnvelope[struct {
		EffectiveFrom string `json:"effective_from"`
		AmountMinor   int64  `json:"amount_minor"`
	}]
	versions.decode(t, &list)
	if len(list.Data) != 2 {
		t.Fatalf("price versions = %d, want 2", len(list.Data))
	}

	cancel := h.do(http.MethodPost, "/api/v1/subscriptions/sub_icloud/cancel", map[string]any{
		"effective_date": addDays(t, h.today(), 60), "reason": "换家庭组",
	})
	h.expectStatus(cancel, http.StatusOK, "cancel subscription")
	var canceled subscriptionPayload
	cancel.decode(t, &canceled)
	if canceled.AutoRenew {
		t.Fatal("auto_renew should be false after cancel")
	}
	if canceled.CancelEffectiveDate == nil {
		t.Fatal("cancel_effective_date is missing")
	}

	history := h.do(http.MethodGet, "/api/v1/subscriptions/sub_icloud/history", nil)
	h.expectStatus(history, http.StatusOK, "history")
	var events listEnvelope[struct {
		Action string `json:"action"`
	}]
	history.decode(t, &events)
	seen := map[string]bool{}
	for _, e := range events.Data {
		seen[e.Action] = true
	}
	for _, want := range []string{"create", "price_change", "cancel"} {
		if !seen[want] {
			t.Fatalf("history is missing %q: %+v", want, events.Data)
		}
	}

	t.Run("delete requires If-Match", func(t *testing.T) {
		h.expectStatus(h.do(http.MethodDelete, "/api/v1/subscriptions/sub_icloud", nil),
			http.StatusPreconditionFailed, "missing If-Match")
		// Cancelling bumped the version; the current version comes from the response.
		del := h.request(http.MethodDelete, "/api/v1/subscriptions/sub_icloud", nil,
			h.withVersion(`"`+strconv.FormatInt(canceled.Version, 10)+`"`))
		h.expectStatus(del, http.StatusNoContent, "delete subscription")
		h.expectStatus(h.do(http.MethodGet, "/api/v1/subscriptions/sub_icloud", nil),
			http.StatusNotFound, "get deleted subscription")
	})
}

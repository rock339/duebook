package api

import (
	"net/http"
	"net/url"
	"testing"
)

func TestTransactionCreateIdempotent(t *testing.T) {
	h := newHarness(t)
	day := h.today()
	payload := txPayload{
		ID: "tx_fixed", Kind: "expense", AccountID: "acc_cash",
		AmountMinor: 1234, CategoryID: "cat_food", Payee: "楼下咖啡",
		Note: "手冲", OccurredOn: day,
	}

	created := h.do(http.MethodPost, "/api/v1/transactions", payload)
	h.expectStatus(created, http.StatusCreated, "create transaction")
	if got := created.header.Get("ETag"); got != `"1"` {
		t.Fatalf("ETag = %q, want %q", got, `"1"`)
	}
	var tx txPayload
	created.decode(t, &tx)
	if tx.Currency != "CNY" {
		t.Fatalf("currency = %q, want CNY (server decides)", tx.Currency)
	}
	if tx.BaseAmount != 1234 || tx.FxPending {
		t.Fatalf("base amount = %d pending = %v", tx.BaseAmount, tx.FxPending)
	}

	replay := h.do(http.MethodPost, "/api/v1/transactions", payload)
	h.expectStatus(replay, http.StatusOK, "replay create")
	if got := h.count("SELECT COUNT(1) FROM transactions WHERE id = ?", "tx_fixed"); got != 1 {
		t.Fatalf("transaction rows = %d, want 1", got)
	}

	t.Run("list filters", func(t *testing.T) {
		query := url.Values{
			"from": {day}, "to": {day}, "account_id": {"acc_cash"},
			"kind": {"expense"}, "category_id": {"cat_food"},
		}
		list := h.do(http.MethodGet, "/api/v1/transactions?"+query.Encode(), nil)
		h.expectStatus(list, http.StatusOK, "list transactions")
		var out listEnvelope[txPayload]
		list.decode(t, &out)
		if len(out.Data) != 1 || out.Data[0].ID != "tx_fixed" {
			t.Fatalf("unexpected list: %+v", out.Data)
		}

		miss := h.do(http.MethodGet,
			"/api/v1/transactions?"+url.Values{"q": {"不存在的商家"}}.Encode(), nil)
		h.expectStatus(miss, http.StatusOK, "search miss")
		var empty listEnvelope[txPayload]
		miss.decode(t, &empty)
		if len(empty.Data) != 0 {
			t.Fatalf("search returned %d rows", len(empty.Data))
		}
	})

	t.Run("patch keeps amount immutable", func(t *testing.T) {
		patched := h.request(http.MethodPatch, "/api/v1/transactions/tx_fixed",
			map[string]any{"note": "改过备注", "amount_minor": 999999},
			h.withVersion(`"1"`))
		h.expectStatus(patched, http.StatusOK, "patch transaction")
		var updated txPayload
		patched.decode(t, &updated)
		if updated.Note != "改过备注" {
			t.Fatalf("note = %q", updated.Note)
		}
		if updated.AmountMinor != 1234 {
			t.Fatalf("amount = %d, want 1234 (amount must not change)", updated.AmountMinor)
		}
		if updated.Version != 2 {
			t.Fatalf("version = %d, want 2", updated.Version)
		}
	})
}

func TestTransactionIfMatchAndSoftDelete(t *testing.T) {
	h := newHarness(t)
	day := h.today()
	h.expectStatus(h.do(http.MethodPost, "/api/v1/transactions", txPayload{
		ID: "tx_delete", Kind: "expense", AccountID: "acc_cash",
		AmountMinor: 800, OccurredOn: day, Payee: "临时",
	}), http.StatusCreated, "create")

	missing := h.do(http.MethodPatch, "/api/v1/transactions/tx_delete",
		map[string]any{"note": "x"})
	h.expectStatus(missing, http.StatusPreconditionFailed, "patch without If-Match")

	stale := h.request(http.MethodPatch, "/api/v1/transactions/tx_delete",
		map[string]any{"note": "x"}, h.withVersion(`"9"`))
	h.expectStatus(stale, http.StatusConflict, "patch stale version")
	if p := stale.problem(t); p.Code != "version_conflict" {
		t.Fatalf("code = %q", p.Code)
	}

	ok := h.request(http.MethodPatch, "/api/v1/transactions/tx_delete",
		map[string]any{"note": "已更新"}, h.withVersion(`"1"`))
	h.expectStatus(ok, http.StatusOK, "patch current version")

	h.expectStatus(h.do(http.MethodDelete, "/api/v1/transactions/tx_delete", nil),
		http.StatusPreconditionFailed, "delete without If-Match")
	h.expectStatus(h.request(http.MethodDelete, "/api/v1/transactions/tx_delete", nil,
		h.withVersion(`"2"`)), http.StatusNoContent, "delete")
	h.expectStatus(h.do(http.MethodGet, "/api/v1/transactions/tx_delete", nil),
		http.StatusNotFound, "get deleted transaction")

	list := h.do(http.MethodGet, "/api/v1/transactions?limit=200", nil)
	h.expectStatus(list, http.StatusOK, "list after delete")
	var out listEnvelope[txPayload]
	list.decode(t, &out)
	for _, tx := range out.Data {
		if tx.ID == "tx_delete" {
			t.Fatal("soft-deleted transaction is still listed")
		}
	}
}

func TestTransactionVoidAndRestore(t *testing.T) {
	h := newHarness(t)
	day := h.today()
	h.expectStatus(h.do(http.MethodPost, "/api/v1/transactions", txPayload{
		ID: "tx_void", Kind: "income", AccountID: "acc_cash",
		AmountMinor: 5000, CategoryID: "cat_salary", OccurredOn: day,
	}), http.StatusCreated, "create income")

	voided := h.do(http.MethodPost, "/api/v1/transactions/tx_void/void", nil)
	h.expectStatus(voided, http.StatusOK, "void")
	var tx txPayload
	voided.decode(t, &tx)
	if tx.Status != "void" {
		t.Fatalf("status = %q, want void", tx.Status)
	}

	defaultList := h.do(http.MethodGet, "/api/v1/transactions?limit=200", nil)
	h.expectStatus(defaultList, http.StatusOK, "default list")
	var visible listEnvelope[txPayload]
	defaultList.decode(t, &visible)
	for _, row := range visible.Data {
		if row.ID == "tx_void" {
			t.Fatal("void transaction should be hidden by default")
		}
	}

	withVoid := h.do(http.MethodGet, "/api/v1/transactions?include_void=1&limit=200", nil)
	h.expectStatus(withVoid, http.StatusOK, "include_void list")
	var all listEnvelope[txPayload]
	withVoid.decode(t, &all)
	if len(all.Data) != 1 || all.Data[0].Status != "void" {
		t.Fatalf("include_void list = %+v", all.Data)
	}

	restored := h.do(http.MethodPost, "/api/v1/transactions/tx_void/restore", nil)
	h.expectStatus(restored, http.StatusOK, "restore")
	var back txPayload
	restored.decode(t, &back)
	if back.Status != "posted" {
		t.Fatalf("status = %q, want posted", back.Status)
	}
}

func TestTransactionValidation(t *testing.T) {
	h := newHarness(t)
	day := h.today()

	for _, tc := range []struct {
		name    string
		payload txPayload
		code    string
	}{
		{
			name:    "non-positive amount",
			payload: txPayload{Kind: "expense", AccountID: "acc_cash", AmountMinor: 0, OccurredOn: day},
			code:    "must_be_positive",
		},
		{
			name:    "unknown kind",
			payload: txPayload{Kind: "refund", AccountID: "acc_cash", AmountMinor: 100, OccurredOn: day},
			code:    "invalid_kind",
		},
		{
			name:    "category kind mismatch",
			payload: txPayload{Kind: "expense", AccountID: "acc_cash", AmountMinor: 100, CategoryID: "cat_salary", OccurredOn: day},
			code:    "kind_mismatch",
		},
		{
			name:    "invalid date",
			payload: txPayload{Kind: "expense", AccountID: "acc_cash", AmountMinor: 100, OccurredOn: "2026-13-40"},
			code:    "invalid_date",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := h.do(http.MethodPost, "/api/v1/transactions", tc.payload)
			h.expectStatus(resp, http.StatusUnprocessableEntity, tc.name)
			if p := resp.problem(t); p.Code != "validation_failed" {
				t.Fatalf("code = %q, want validation_failed", p.Code)
			}
		})
	}

	unknownAccount := h.do(http.MethodPost, "/api/v1/transactions", txPayload{
		Kind: "expense", AccountID: "acc_missing", AmountMinor: 100, OccurredOn: day,
	})
	h.expectStatus(unknownAccount, http.StatusNotFound, "unknown account")
}

func TestTransferCreatesTwoLegs(t *testing.T) {
	h := newHarness(t)
	day := h.today()
	h.expectStatus(h.do(http.MethodPost, "/api/v1/accounts", accountPayload{
		ID: "acc_bank", Name: "工资卡", Type: "bank", CurrencyCode: "CNY",
	}), http.StatusCreated, "create target account")

	resp := h.do(http.MethodPost, "/api/v1/transfers", map[string]any{
		"from_account_id": "acc_cash", "to_account_id": "acc_bank",
		"amount_minor": 20000, "occurred_on": day, "note": "存钱",
	})
	h.expectStatus(resp, http.StatusCreated, "transfer")
	var out struct {
		Data []txPayload `json:"data"`
	}
	resp.decode(t, &out)
	if len(out.Data) != 2 {
		t.Fatalf("legs = %d, want 2", len(out.Data))
	}
	for _, leg := range out.Data {
		if leg.Kind != "transfer" {
			t.Fatalf("leg kind = %q", leg.Kind)
		}
		if leg.AmountMinor != 20000 || leg.Currency != "CNY" {
			t.Fatalf("unexpected leg: %+v", leg)
		}
	}
	if h.count("SELECT COUNT(1) FROM transactions WHERE kind = 'transfer'") != 2 {
		t.Fatal("transfer legs were not persisted pairwise")
	}

	h.expectStatus(h.do(http.MethodPost, "/api/v1/accounts", accountPayload{
		ID: "acc_usd", Name: "美元账户", Type: "bank", CurrencyCode: "USD",
	}), http.StatusCreated, "create USD account")
	mismatch := h.do(http.MethodPost, "/api/v1/transfers", map[string]any{
		"from_account_id": "acc_cash", "to_account_id": "acc_usd",
		"amount_minor": 100, "occurred_on": day,
	})
	h.expectStatus(mismatch, http.StatusUnprocessableEntity, "cross-currency transfer")
	if p := mismatch.problem(t); p.Code != "validation_failed" {
		t.Fatalf("code = %q", p.Code)
	}
}

func TestForeignTransactionBecomesFXPending(t *testing.T) {
	h := newHarness(t)
	day := h.today()
	h.expectStatus(h.do(http.MethodPost, "/api/v1/accounts", accountPayload{
		ID: "acc_usd", Name: "美元账户", Type: "bank", CurrencyCode: "USD",
	}), http.StatusCreated, "create USD account")

	created := h.do(http.MethodPost, "/api/v1/transactions", txPayload{
		ID: "tx_usd", Kind: "expense", AccountID: "acc_usd",
		AmountMinor: 1200, OccurredOn: day, Payee: "OpenAI",
	})
	h.expectStatus(created, http.StatusCreated, "create USD transaction")
	var tx txPayload
	created.decode(t, &tx)
	if !tx.FxPending || tx.BaseAmount != 0 {
		t.Fatalf("fx_pending = %v, base = %d; want pending with zero base", tx.FxPending, tx.BaseAmount)
	}

	pending := h.do(http.MethodGet, "/api/v1/transactions?fx_pending=1&limit=50", nil)
	h.expectStatus(pending, http.StatusOK, "pending fx list")
	var out listEnvelope[txPayload]
	pending.decode(t, &out)
	if len(out.Data) != 1 || out.Data[0].ID != "tx_usd" {
		t.Fatalf("pending fx list = %+v", out.Data)
	}

	backfill := h.do(http.MethodPost, "/api/v1/transactions/tx_usd/fx-rate", map[string]any{
		"rate": "7.20", "fx_date": day,
	})
	h.expectStatus(backfill, http.StatusOK, "backfill fx")
	var fixed txPayload
	backfill.decode(t, &fixed)
	if fixed.FxPending || fixed.BaseAmount != 8640 {
		t.Fatalf("after backfill: pending=%v base=%d, want 8640", fixed.FxPending, fixed.BaseAmount)
	}
}

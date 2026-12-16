package api

import (
	"net/http"
	"testing"
)

// seedOtherLedger writes a second ledger directly through SQL. The public API is
// single-ledger (ledger_default); these rows must never leak into responses.
func (h *harness) seedOtherLedger(day string) {
	h.t.Helper()
	stmts := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO ledgers(id, owner_user_id, name, base_currency, timezone,
			week_start, auto_post, created_at, updated_at, version)
			VALUES ('ledger_other', 'usr_local', '他人账本', 'CNY', 'Asia/Shanghai', 1, 0, ?, ?, 1)`,
			[]any{day + "T00:00:00Z", day + "T00:00:00Z"}},
		{`INSERT INTO accounts(id, ledger_id, name, type, currency_code,
			opening_balance_minor, created_at, updated_at, version)
			VALUES ('acc_other', 'ledger_other', '他人账户', 'cash', 'CNY', 0, ?, ?, 1)`,
			[]any{day + "T00:00:00Z", day + "T00:00:00Z"}},
		{`INSERT INTO transactions(id, ledger_id, kind, account_id, amount_minor,
			currency_code, fx_rate, fx_date, base_amount_minor, payee, note,
			occurred_on, status, created_by, created_at, updated_at, version)
			VALUES ('tx_other', 'ledger_other', 'expense', 'acc_other', 99999,
			'CNY', '1', ?, 99999, '他人商家', '', ?, 'posted', 'manual', ?, ?, 1)`,
			[]any{day, day, day + "T00:00:00Z", day + "T00:00:00Z"}},
		{`INSERT INTO categories(id, ledger_id, parent_id, kind, name, icon,
			sort_order, is_system, created_at, updated_at, version)
			VALUES ('cat_ledger_other', 'ledger_other', NULL, 'expense', '他人分类', '', 0, 0, ?, ?, 1)`,
			[]any{day + "T00:00:00Z", day + "T00:00:00Z"}},
		{`INSERT INTO subscriptions(id, ledger_id, name, vendor, category_id, account_id,
			currency_code, amount_minor, cycle_unit, cycle_interval, anchor_date,
			month_end_anchor, auto_renew, status, url, note, created_at, updated_at, version)
			VALUES ('sub_other', 'ledger_other', '他人订阅', '', 'cat_ledger_other', 'acc_other',
			'CNY', 5000, 'month', 1, ?, 0, 1, 'active', '', '', ?, ?, 1)`,
			[]any{day, day + "T00:00:00Z", day + "T00:00:00Z"}},
	}
	for _, stmt := range stmts {
		if _, err := h.st.DB().Exec(stmt.sql, stmt.args...); err != nil {
			h.t.Fatalf("seed other ledger: %v", err)
		}
	}
}

func TestCrossLedgerIsolation(t *testing.T) {
	h := newHarness(t)
	day := h.today()
	h.seedOtherLedger(day)

	t.Run("other ledger accounts are invisible", func(t *testing.T) {
		list := h.do(http.MethodGet, "/api/v1/accounts?include_archived=1", nil)
		h.expectStatus(list, http.StatusOK, "list accounts")
		var out listEnvelope[accountPayload]
		list.decode(t, &out)
		for _, a := range out.Data {
			if a.ID == "acc_other" {
				t.Fatal("account from another ledger leaked into the list")
			}
		}

		h.expectStatus(h.do(http.MethodGet, "/api/v1/accounts/acc_other", nil),
			http.StatusNotFound, "get other ledger account")
	})

	t.Run("other ledger transactions are invisible", func(t *testing.T) {
		list := h.do(http.MethodGet, "/api/v1/transactions?limit=200", nil)
		h.expectStatus(list, http.StatusOK, "list transactions")
		var out listEnvelope[txPayload]
		list.decode(t, &out)
		for _, tx := range out.Data {
			if tx.ID == "tx_other" {
				t.Fatal("transaction from another ledger leaked into the list")
			}
		}
		h.expectStatus(h.do(http.MethodGet, "/api/v1/transactions/tx_other", nil),
			http.StatusNotFound, "get other ledger transaction")
		h.expectStatus(h.request(http.MethodDelete, "/api/v1/transactions/tx_other", nil,
			h.withVersion(`"1"`)), http.StatusNotFound, "delete other ledger transaction")
	})

	t.Run("writes cannot target another ledger", func(t *testing.T) {
		resp := h.do(http.MethodPost, "/api/v1/transactions", txPayload{
			Kind: "expense", AccountID: "acc_other", AmountMinor: 100, OccurredOn: day,
		})
		h.expectStatus(resp, http.StatusNotFound, "create against other account")
		if got := h.count("SELECT COUNT(1) FROM transactions WHERE ledger_id = 'ledger_other'"); got != 1 {
			t.Fatalf("other ledger rows = %d, want 1", got)
		}

		sub := h.do(http.MethodPost, "/api/v1/subscriptions", map[string]any{
			"name": "越界订阅", "category_id": "cat_ledger_other", "account_id": "acc_other",
			"currency_code": "CNY", "amount_minor": 1000,
			"cycle_unit": "month", "anchor_date": day,
		})
		h.expectStatus(sub, http.StatusUnprocessableEntity, "create against other account")
	})

	t.Run("other ledger subscriptions are invisible", func(t *testing.T) {
		list := h.do(http.MethodGet, "/api/v1/subscriptions?include_archived=1", nil)
		h.expectStatus(list, http.StatusOK, "list subscriptions")
		var out listEnvelope[subscriptionPayload]
		list.decode(t, &out)
		for _, s := range out.Data {
			if s.ID == "sub_other" {
				t.Fatal("subscription from another ledger leaked into the list")
			}
		}
		h.expectStatus(h.do(http.MethodGet, "/api/v1/subscriptions/sub_other", nil),
			http.StatusNotFound, "get other ledger subscription")
	})
}

func TestReportsUseOnlyCurrentLedger(t *testing.T) {
	h := newHarness(t)
	day := h.today()
	h.seedOtherLedger(day)

	h.expectStatus(h.do(http.MethodPost, "/api/v1/transactions", txPayload{
		Kind: "expense", AccountID: "acc_cash", AmountMinor: 3000,
		CategoryID: "cat_food", OccurredOn: day,
	}), http.StatusCreated, "create expense")
	h.expectStatus(h.do(http.MethodPost, "/api/v1/transactions", txPayload{
		Kind: "income", AccountID: "acc_cash", AmountMinor: 10000,
		CategoryID: "cat_salary", OccurredOn: day,
	}), http.StatusCreated, "create income")

	summary := h.do(http.MethodGet,
		"/api/v1/reports/summary?from="+day+"&to="+day+"&granularity=month", nil)
	h.expectStatus(summary, http.StatusOK, "summary")
	var buckets listEnvelope[struct {
		Bucket       string `json:"bucket"`
		IncomeMinor  int64  `json:"income_minor"`
		ExpenseMinor int64  `json:"expense_minor"`
		NetMinor     int64  `json:"net_minor"`
	}]
	summary.decode(t, &buckets)
	if len(buckets.Data) != 1 {
		t.Fatalf("summary buckets = %d, want 1", len(buckets.Data))
	}
	bucket := buckets.Data[0]
	if bucket.IncomeMinor != 10000 || bucket.ExpenseMinor != 3000 || bucket.NetMinor != 7000 {
		t.Fatalf("summary excludes other ledger? got %+v", bucket)
	}

	categories := h.do(http.MethodGet,
		"/api/v1/reports/categories?from="+day+"&to="+day, nil)
	h.expectStatus(categories, http.StatusOK, "category report")
	var rows listEnvelope[struct {
		CategoryID  string `json:"category_id"`
		AmountMinor int64  `json:"amount_minor"`
	}]
	categories.decode(t, &rows)
	if len(rows.Data) != 1 || rows.Data[0].CategoryID != "cat_food" || rows.Data[0].AmountMinor != 3000 {
		t.Fatalf("category report = %+v", rows.Data)
	}

	forecast := h.do(http.MethodGet, "/api/v1/reports/subscriptions/forecast?months=12", nil)
	h.expectStatus(forecast, http.StatusOK, "subscription forecast")
	var fc struct {
		Currency               string `json:"currency"`
		MonthlyEquivalentMinor int64  `json:"monthly_equivalent_minor"`
		Months                 []struct {
			Month string `json:"month"`
		} `json:"months"`
	}
	forecast.decode(t, &fc)
	if fc.Currency != "CNY" || len(fc.Months) != 12 {
		t.Fatalf("forecast = %+v", fc)
	}
}

package api

import (
	"net/http"
	"testing"
)

func TestAuthentication(t *testing.T) {
	h := newHarness(t)

	for _, tc := range []struct {
		name   string
		header string
		want   int
		code   string
	}{
		{name: "missing token", header: "", want: http.StatusUnauthorized, code: "unauthorized"},
		{name: "wrong token", header: "Bearer nope", want: http.StatusUnauthorized, code: "unauthorized"},
		{name: "valid token", header: "Bearer " + testToken, want: http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, h.srv.URL+"/api/v1/ledger", nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			if tc.header != "" {
				req.Header.Set("Authorization", tc.header)
			}
			resp, err := h.srv.Client().Do(req)
			if err != nil {
				t.Fatalf("request: %v", err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
			if tc.code != "" && resp.Header.Get("X-Request-Id") == "" {
				t.Fatal("X-Request-Id header is missing")
			}
		})
	}

	t.Run("healthz is public", func(t *testing.T) {
		resp, err := h.srv.Client().Get(h.srv.URL + "/api/v1/healthz")
		if err != nil {
			t.Fatalf("healthz: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d, want 200", resp.StatusCode)
		}
	})
}

func TestAccountCreateIdempotentAndVersioning(t *testing.T) {
	h := newHarness(t)
	payload := accountPayload{
		ID: "acc_test", Name: "测试储蓄卡", Type: "bank",
		CurrencyCode: "CNY", OpeningBalanceMinor: 150000,
	}

	created := h.do(http.MethodPost, "/api/v1/accounts", payload)
	h.expectStatus(created, http.StatusCreated, "create account")
	if got := created.header.Get("ETag"); got != `"1"` {
		t.Fatalf("ETag = %q, want %q", got, `"1"`)
	}
	var account accountPayload
	created.decode(t, &account)
	if account.ID != "acc_test" || account.Version != 1 {
		t.Fatalf("unexpected account: %+v", account)
	}

	replay := h.do(http.MethodPost, "/api/v1/accounts", payload)
	h.expectStatus(replay, http.StatusOK, "idempotent create")
	if h.count("SELECT COUNT(1) FROM accounts WHERE id = ?", "acc_test") != 1 {
		t.Fatal("idempotent create inserted a second row")
	}

	t.Run("patch requires If-Match", func(t *testing.T) {
		missing := h.do(http.MethodPatch, "/api/v1/accounts/acc_test",
			map[string]any{"name": "改名"})
		h.expectStatus(missing, http.StatusPreconditionFailed, "missing If-Match")
		if p := missing.problem(t); p.Code != "precondition_failed" {
			t.Fatalf("code = %q, want precondition_failed", p.Code)
		}
	})

	t.Run("stale If-Match conflicts", func(t *testing.T) {
		h.expectStatus(h.do(http.MethodPatch, "/api/v1/accounts/acc_test",
			map[string]any{"name": "改名"}), http.StatusPreconditionFailed, "no header")
		updated := h.request(http.MethodPatch, "/api/v1/accounts/acc_test",
			map[string]any{"name": "改名"}, h.withVersion(`"1"`))
		h.expectStatus(updated, http.StatusOK, "patch")
		if got := updated.header.Get("ETag"); got != `"2"` {
			t.Fatalf("ETag = %q, want %q", got, `"2"`)
		}
		stale := h.request(http.MethodPatch, "/api/v1/accounts/acc_test",
			map[string]any{"name": "再改"}, h.withVersion(`"1"`))
		h.expectStatus(stale, http.StatusConflict, "stale patch")
		if p := stale.problem(t); p.Code != "version_conflict" {
			t.Fatalf("code = %q, want version_conflict", p.Code)
		}
	})

	t.Run("name uniqueness", func(t *testing.T) {
		h.expectStatus(h.do(http.MethodPost, "/api/v1/accounts", accountPayload{
			ID: "acc_unique", Name: "唯一账户", Type: "cash", CurrencyCode: "CNY",
		}), http.StatusCreated, "first account")
		dup := h.do(http.MethodPost, "/api/v1/accounts", accountPayload{
			Name: "唯一账户", Type: "cash", CurrencyCode: "CNY",
		})
		h.expectStatus(dup, http.StatusConflict, "duplicate name")
		if p := dup.problem(t); p.Code != "account_name_taken" {
			t.Fatalf("code = %q, want account_name_taken", p.Code)
		}
	})

	t.Run("list includes live balance", func(t *testing.T) {
		list := h.do(http.MethodGet, "/api/v1/accounts", nil)
		h.expectStatus(list, http.StatusOK, "list accounts")
		var out listEnvelope[struct {
			ID           string `json:"id"`
			BalanceMinor int64  `json:"balance_minor"`
		}]
		list.decode(t, &out)
		found := false
		for _, a := range out.Data {
			if a.ID == "acc_test" {
				found = true
				if a.BalanceMinor != 150000 {
					t.Fatalf("balance = %d, want 150000", a.BalanceMinor)
				}
			}
		}
		if !found {
			t.Fatal("created account missing from list")
		}
	})
}

func TestAccountDeleteRules(t *testing.T) {
	h := newHarness(t)
	h.expectStatus(h.do(http.MethodPost, "/api/v1/accounts", accountPayload{
		ID: "acc_unused", Name: "未使用账户", Type: "cash", CurrencyCode: "CNY",
	}), http.StatusCreated, "create unused account")

	h.expectStatus(h.do(http.MethodDelete, "/api/v1/accounts/acc_unused", nil),
		http.StatusPreconditionFailed, "delete without If-Match")
	h.expectStatus(h.request(http.MethodDelete, "/api/v1/accounts/acc_unused", nil,
		h.withVersion(`"1"`)), http.StatusNoContent, "delete unused account")

	h.expectStatus(h.do(http.MethodPost, "/api/v1/transactions", txPayload{
		Kind: "expense", AccountID: "acc_cash", AmountMinor: 500,
		OccurredOn: h.today(), Payee: "占用账户",
	}), http.StatusCreated, "create transaction")

	inUse := h.request(http.MethodDelete, "/api/v1/accounts/acc_cash", nil,
		h.withVersion(`"1"`))
	h.expectStatus(inUse, http.StatusConflict, "delete account in use")
	if p := inUse.problem(t); p.Code != "account_in_use" {
		t.Fatalf("code = %q, want account_in_use", p.Code)
	}
}

func TestCategoryValidationAndKindFilter(t *testing.T) {
	h := newHarness(t)

	list := h.do(http.MethodGet, "/api/v1/categories?kind=income", nil)
	h.expectStatus(list, http.StatusOK, "list income categories")
	var out listEnvelope[struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	}]
	list.decode(t, &out)
	if len(out.Data) == 0 {
		t.Fatal("expected seeded income categories")
	}
	for _, c := range out.Data {
		if c.Kind != "income" {
			t.Fatalf("category %s has kind %q", c.ID, c.Kind)
		}
	}

	bad := h.do(http.MethodPost, "/api/v1/categories", map[string]any{
		"name": "错误分类", "kind": "transfer",
	})
	h.expectStatus(bad, http.StatusUnprocessableEntity, "invalid category kind")
	if p := bad.problem(t); p.Code != "validation_failed" {
		t.Fatalf("code = %q, want validation_failed", p.Code)
	}

	child := h.do(http.MethodPost, "/api/v1/categories", map[string]any{
		"name": "咖啡", "kind": "expense", "parent_id": "cat_food",
	})
	h.expectStatus(child, http.StatusCreated, "create child category")

	mismatch := h.do(http.MethodPost, "/api/v1/categories", map[string]any{
		"name": "错挂", "kind": "income", "parent_id": "cat_food",
	})
	h.expectStatus(mismatch, http.StatusUnprocessableEntity, "parent kind mismatch")
}

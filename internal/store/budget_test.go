package store

import (
	"context"
	"testing"

	"finance-suite/internal/domain"
)

func addExpense(t *testing.T, st *Store, accountID, categoryID, date string, amount int64) domain.Transaction {
	t.Helper()
	tx, _, err := st.CreateTransaction(context.Background(), testLedger, NewTransactionInput{
		Kind: "expense", AccountID: accountID, AmountMinor: amount,
		CategoryID: &categoryID, OccurredOn: date,
	})
	if err != nil {
		t.Fatalf("create expense: %v", err)
	}
	return tx
}

func TestBudgetUsageSemantics(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	wallet, err := st.CreateAccount(ctx, testLedger, NewAccount{
		Name: "钱包", Type: "cash", CurrencyCode: "CNY",
	})
	if err != nil {
		t.Fatalf("create wallet: %v", err)
	}
	usd, err := st.CreateAccount(ctx, testLedger, NewAccount{
		Name: "美元卡", Type: "bank", CurrencyCode: "USD",
	})
	if err != nil {
		t.Fatalf("create usd account: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx,
		`INSERT INTO fx_rates(base_currency, quote_currency, rate_date, rate, source, fetched_at)
		 VALUES ('CNY','USD','2026-12-01','7.20','test',?)`, domain.Now()); err != nil {
		t.Fatalf("insert fx rate: %v", err)
	}

	parent := "cat_food"
	child, err := st.CreateCategory(ctx, testLedger, NewCategory{
		ParentID: &parent, Kind: "expense", Name: "咖啡",
	})
	if err != nil {
		t.Fatalf("create child category: %v", err)
	}

	addExpense(t, st, "acc_cash", child.ID, "2026-12-05", 10000)
	addExpense(t, st, "acc_cash", parent, "2026-12-06", 5000)
	addExpense(t, st, "acc_cash", parent, "2026-11-20", 7000)

	if _, _, err := st.CreateTransaction(ctx, testLedger, NewTransactionInput{
		Kind: "income", AccountID: "acc_cash", AmountMinor: 500000,
		CategoryID: strPtr("cat_salary"), OccurredOn: "2026-12-01",
	}); err != nil {
		t.Fatalf("create income: %v", err)
	}
	if _, err := st.CreateTransfer(ctx, testLedger, TransferInput{
		FromAccountID: "acc_cash", ToAccountID: wallet.ID,
		AmountMinor: 3000, OccurredOn: "2026-12-07",
	}); err != nil {
		t.Fatalf("create transfer: %v", err)
	}
	voided := addExpense(t, st, "acc_cash", parent, "2026-12-08", 9900)
	if _, err := st.VoidTransaction(ctx, testLedger, voided.ID); err != nil {
		t.Fatalf("void expense: %v", err)
	}

	// 10.00 USD at 7.20 becomes 7200 CNY minor units.
	addExpense(t, st, usd.ID, "cat_shopping", "2026-12-06", 1000)

	categoryBudget, err := st.CreateBudget(ctx, testLedger, NewBudget{
		Period: "month", Scope: "category", CategoryID: &parent,
		AmountMinor: 30000, CurrencyCode: "CNY", StartMonth: "2026-12",
	})
	if err != nil {
		t.Fatalf("create category budget: %v", err)
	}
	totalBudget, err := st.CreateBudget(ctx, testLedger, NewBudget{
		Period: "month", Scope: "total",
		AmountMinor: 40000, CurrencyCode: "CNY", StartMonth: "2026-12",
	})
	if err != nil {
		t.Fatalf("create total budget: %v", err)
	}
	yearBudget, err := st.CreateBudget(ctx, testLedger, NewBudget{
		Period: "year", Scope: "total",
		AmountMinor: 100000, CurrencyCode: "CNY", StartMonth: "2026-01",
	})
	if err != nil {
		t.Fatalf("create year budget: %v", err)
	}

	usage, err := st.BudgetUsageForMonth(ctx, testLedger, "2026-12")
	if err != nil {
		t.Fatalf("budget usage: %v", err)
	}
	byID := make(map[string]domain.BudgetUsage, len(usage))
	for _, u := range usage {
		byID[u.BudgetID] = u
	}

	check := func(id string, spent, remaining int64, ratio string) {
		t.Helper()
		u, ok := byID[id]
		if !ok {
			t.Fatalf("budget %s missing from usage", id)
		}
		if u.SpentMinor != spent {
			t.Fatalf("budget %s spent = %d, want %d", id, u.SpentMinor, spent)
		}
		if u.RemainingMinor != remaining {
			t.Fatalf("budget %s remaining = %d, want %d", id, u.RemainingMinor, remaining)
		}
		if u.UsedRatio != ratio {
			t.Fatalf("budget %s ratio = %s, want %s", id, u.UsedRatio, ratio)
		}
	}

	// 100.00 + 50.00 from the parent subtree; income, transfer and void are excluded.
	check(categoryBudget.ID, 15000, 15000, "0.5000")
	// Adds 10.00 USD = 72.00 CNY; the November expense is outside the month.
	check(totalBudget.ID, 22200, 17800, "0.5550")
	// Year budget includes November: 222.00 + 70.00.
	check(yearBudget.ID, 29200, 70800, "0.2920")
}

func TestBudgetExcludesOtherCategories(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	parent := "cat_food"
	b, err := st.CreateBudget(ctx, testLedger, NewBudget{
		Period: "month", Scope: "category", CategoryID: &parent,
		AmountMinor: 10000, CurrencyCode: "CNY", StartMonth: "2026-12",
	})
	if err != nil {
		t.Fatalf("create budget: %v", err)
	}
	addExpense(t, st, "acc_cash", "cat_transport", "2026-12-05", 5000)
	addExpense(t, st, "acc_cash", parent, "2026-12-06", 4000)

	usage, err := st.BudgetUsageForMonth(ctx, testLedger, "2026-12")
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if len(usage) != 1 || usage[0].BudgetID != b.ID {
		t.Fatalf("unexpected usage: %+v", usage)
	}
	if usage[0].SpentMinor != 4000 {
		t.Fatalf("spent = %d, want 4000", usage[0].SpentMinor)
	}
}

func strPtr(v string) *string { return &v }

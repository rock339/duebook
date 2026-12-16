package store

import (
	"context"
	"testing"

	"finance-suite/internal/cycle"
)

func addIncome(t *testing.T, st *Store, amount int64, date string) {
	t.Helper()
	category := "cat_salary"
	if _, _, err := st.CreateTransaction(context.Background(), testLedger, NewTransactionInput{
		Kind: "income", AccountID: "acc_cash", AmountMinor: amount,
		CategoryID: &category, OccurredOn: date,
	}); err != nil {
		t.Fatalf("create income: %v", err)
	}
}

func TestTrendFillsEmptyMonths(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	now, _ := cycle.Parse(today)
	addExpense(t, st, "acc_cash", "cat_food", today, 1000)
	twoAgoDate := now.AddMonthsClamped(-2, false).String()
	twoAgo := twoAgoDate[:7]
	addExpense(t, st, "acc_cash", "cat_food", twoAgoDate, 2000)

	trend, err := st.Trend(ctx, testLedger, 3)
	if err != nil {
		t.Fatalf("trend: %v", err)
	}
	if len(trend) != 3 {
		t.Fatalf("buckets = %d, want 3", len(trend))
	}
	if trend[2].Bucket != today[:7] || trend[2].ExpenseMinor != 1000 {
		t.Fatalf("latest bucket: %+v", trend[2])
	}
	if trend[0].Bucket != twoAgo || trend[0].ExpenseMinor != 2000 {
		t.Fatalf("oldest bucket: %+v", trend[0])
	}
	if trend[1].ExpenseMinor != 0 {
		t.Fatalf("empty month should be zero: %+v", trend[1])
	}
}

func TestCategoryComparison(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	addExpense(t, st, "acc_cash", "cat_food", "2026-12-05", 10000)
	addExpense(t, st, "acc_cash", "cat_food", "2025-12-05", 5000)
	addExpense(t, st, "acc_cash", "cat_transport", "2026-12-06", 3000)

	items, err := st.CategoryComparison(ctx, testLedger, "2026-12-01", "2026-12-31")
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	byID := map[string]CategoryCompare{}
	for _, item := range items {
		byID[item.CategoryID] = item
	}
	food, ok := byID["cat_food"]
	if !ok {
		t.Fatalf("food missing: %+v", items)
	}
	if food.CurrentMinor != 10000 || food.PreviousMinor != 5000 ||
		food.DeltaMinor != 5000 || food.ChangeRatio != "1.0000" {
		t.Fatalf("food compare: %+v", food)
	}
	transport, ok := byID["cat_transport"]
	if !ok || !transport.IsNew || transport.PreviousMinor != 0 {
		t.Fatalf("transport should be new: %+v", transport)
	}
}

func TestSubscriptionCostsAnnualise(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	newSubscription(t, st, "Yearly cost", today)

	report, err := st.SubscriptionCosts(ctx, testLedger)
	if err != nil {
		t.Fatalf("costs: %v", err)
	}
	if len(report.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(report.Items))
	}
	if report.Items[0].AnnualMinor != 25200 {
		t.Fatalf("annual = %d, want 25200", report.Items[0].AnnualMinor)
	}
	if report.TotalAnnualBaseMinor != 25200 || report.MonthlyEquivalentMinor != 2100 {
		t.Fatalf("totals: %+v", report)
	}
}

func TestCashflowAlignsActualAndForecast(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()
	today, err := st.Today(ctx)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	addExpense(t, st, "acc_cash", "cat_food", today, 5000)
	addIncome(t, st, 100000, today)
	newSubscription(t, st, "Cashflow sub", today)

	report, err := st.CashflowAlignment(ctx, testLedger, 12)
	if err != nil {
		t.Fatalf("cashflow: %v", err)
	}
	if len(report.Points) != 17 {
		t.Fatalf("points = %d, want 6 actual + 11 forecast", len(report.Points))
	}
	if report.Points[0].Phase != "actual" {
		t.Fatalf("first phase = %s", report.Points[0].Phase)
	}
	last := report.Points[len(report.Points)-1]
	if last.Phase != "forecast" || last.SubscriptionMinor != 2100 {
		t.Fatalf("forecast tail: %+v", last)
	}
	if report.BaselineOtherMinor != 5000 || report.BaselineIncomeMinor != 100000 {
		t.Fatalf("baselines: %+v", report)
	}
	if last.ExpenseMinor != 2100+5000 {
		t.Fatalf("forecast expense = %d, want 7100", last.ExpenseMinor)
	}
}

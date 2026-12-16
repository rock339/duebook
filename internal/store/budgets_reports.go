package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"math/big"
	"sort"
	"strconv"
	"time"

	"duebook/internal/cycle"
	"duebook/internal/domain"
	"duebook/internal/money"
)

// NewBudget is the input for creating a budget.
type NewBudget struct {
	ID           string
	Period       string
	Scope        string
	CategoryID   *string
	AmountMinor  int64
	CurrencyCode string
	StartMonth   string
	Rollover     bool
}

// ListBudgets returns budgets applicable to the given month.
func (s *Store) ListBudgets(ctx context.Context, ledgerID, month string) ([]domain.Budget, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, ledger_id, period, scope, category_id, amount_minor, currency_code,
			start_month, rollover, version FROM budgets
		 WHERE ledger_id = ? AND deleted_at IS NULL
		   AND ((period = 'month' AND start_month = ?) OR (period = 'year' AND substr(start_month,1,4) = substr(?,1,4)))
		 ORDER BY scope, category_id`, ledgerID, month, month)
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.Budget, 0, 8)
	for rows.Next() {
		var b domain.Budget
		var category sql.NullString
		var rollover int
		if err := rows.Scan(&b.ID, &b.LedgerID, &b.Period, &b.Scope, &category,
			&b.AmountMinor, &b.CurrencyCode, &b.StartMonth, &rollover, &b.Version); err != nil {
			return nil, fmt.Errorf("scan budget: %w", err)
		}
		if category.Valid {
			v := category.String
			b.CategoryID = &v
		}
		b.Rollover = rollover == 1
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate budgets: %w", err)
	}
	return out, nil
}

// CreateBudget inserts a budget.
func (s *Store) CreateBudget(ctx context.Context, ledgerID string, in NewBudget) (domain.Budget, error) {
	if _, err := cycle.Parse(in.StartMonth + "-01"); err != nil {
		return domain.Budget{}, &domain.ValidationError{Field: "start_month", Code: "invalid_month"}
	}
	if in.Scope == "category" && in.CategoryID == nil {
		return domain.Budget{}, &domain.ValidationError{Field: "category_id", Code: "required"}
	}
	id := in.ID
	if id == "" {
		id = domain.NewID()
	}
	b := domain.Budget{
		ID: id, LedgerID: ledgerID, Period: in.Period, Scope: in.Scope,
		CategoryID: in.CategoryID, AmountMinor: in.AmountMinor,
		CurrencyCode: in.CurrencyCode, StartMonth: in.StartMonth,
		Rollover: in.Rollover, Version: 1,
	}
	now := domain.Now()
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO budgets(id, ledger_id, period, scope, category_id, amount_minor,
			currency_code, start_month, rollover, created_at, updated_at, version)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`,
		b.ID, ledgerID, b.Period, b.Scope, b.CategoryID, b.AmountMinor,
		b.CurrencyCode, b.StartMonth, boolInt(b.Rollover), now, now)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Budget{}, &domain.ConflictError{Code: "budget_overlap"}
		}
		return domain.Budget{}, fmt.Errorf("create budget: %w", err)
	}
	return b, nil
}

// DeleteBudget soft deletes a budget.
func (s *Store) DeleteBudget(ctx context.Context, ledgerID, id string, version int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE budgets SET deleted_at = ?, updated_at = ?, version = version + 1
		 WHERE ledger_id = ? AND id = ? AND version = ? AND deleted_at IS NULL`,
		domain.Now(), domain.Now(), ledgerID, id, version)
	if err != nil {
		return fmt.Errorf("delete budget: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return &domain.ConflictError{Code: "version_conflict"}
	}
	return nil
}

// BudgetUsageForMonth computes spending against each applicable budget.
// Transfers, voided rows and other months are excluded by construction.
func (s *Store) BudgetUsageForMonth(ctx context.Context, ledgerID, month string) ([]domain.BudgetUsage, error) {
	budgets, err := s.ListBudgets(ctx, ledgerID, month)
	if err != nil {
		return nil, err
	}
	out := make([]domain.BudgetUsage, 0, len(budgets))
	if len(budgets) == 0 {
		return out, nil
	}
	type span struct{ from, to string }
	sums := make(map[span]map[string]int64, 2)
	for _, b := range budgets {
		from, to := budgetRange(b, month)
		key := span{from, to}
		if _, ok := sums[key]; ok {
			continue
		}
		byCategory, err := s.categorySpendQ(ctx, ledgerID, from, to)
		if err != nil {
			return nil, err
		}
		sums[key] = byCategory
	}
	children, err := s.categoryChildren(ctx, ledgerID)
	if err != nil {
		return nil, err
	}
	for _, b := range budgets {
		from, to := budgetRange(b, month)
		byCategory := sums[span{from, to}]
		var spent int64
		if b.Scope == "category" && b.CategoryID != nil {
			spent = subtreeSum(byCategory, children, *b.CategoryID)
		} else {
			for _, amount := range byCategory {
				spent += amount
			}
		}
		ratio := "0.0000"
		if b.AmountMinor > 0 {
			ratio = strconv.FormatFloat(float64(spent)/float64(b.AmountMinor), 'f', 4, 64)
		}
		usage := domain.BudgetUsage{
			BudgetID: b.ID, Scope: b.Scope, LimitMinor: b.AmountMinor,
			SpentMinor: spent, RemainingMinor: b.AmountMinor - spent, UsedRatio: ratio,
		}
		if b.CategoryID != nil {
			usage.CategoryID = *b.CategoryID
		}
		out = append(out, usage)
	}
	return out, nil
}

// categorySpendQ returns expense totals per category for one date span.
func (s *Store) categorySpendQ(ctx context.Context, ledgerID, from, to string) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT COALESCE(category_id, ''), SUM(base_amount_minor) FROM transactions
		 WHERE ledger_id = ? AND kind = 'expense' AND status = 'posted'
		   AND deleted_at IS NULL AND fx_pending = 0 AND occurred_on BETWEEN ? AND ?
		 GROUP BY category_id`, ledgerID, from, to)
	if err != nil {
		return nil, fmt.Errorf("budget spent: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]int64, 8)
	for rows.Next() {
		var category string
		var amount int64
		if err := rows.Scan(&category, &amount); err != nil {
			return nil, fmt.Errorf("scan budget spent: %w", err)
		}
		out[category] = amount
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate budget spent: %w", err)
	}
	return out, nil
}

// categoryChildren maps a parent category to its direct children.
func (s *Store) categoryChildren(ctx context.Context, ledgerID string) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT parent_id, id FROM categories
		 WHERE ledger_id = ? AND parent_id IS NOT NULL AND deleted_at IS NULL`, ledgerID)
	if err != nil {
		return nil, fmt.Errorf("load category tree: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string][]string, 8)
	for rows.Next() {
		var parent, id string
		if err := rows.Scan(&parent, &id); err != nil {
			return nil, fmt.Errorf("scan category tree: %w", err)
		}
		out[parent] = append(out[parent], id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate category tree: %w", err)
	}
	return out, nil
}

func subtreeSum(byCategory map[string]int64, children map[string][]string, root string) int64 {
	total := byCategory[root]
	stack := append([]string(nil), children[root]...)
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		total += byCategory[node]
		stack = append(stack, children[node]...)
	}
	return total
}

func budgetRange(b domain.Budget, month string) (string, string) {
	if b.Period == "year" {
		year := month[:4]
		return year + "-01-01", year + "-12-31"
	}
	return monthBounds(month)
}

// monthBounds returns the first and last calendar day of a YYYY-MM month.
func monthBounds(month string) (string, string) {
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return month + "-01", month + "-31"
	}
	last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	return t.Format("2006-01-02"), last.Format("2006-01-02")
}

// SummaryBucket is one row of the income/expense report.
type SummaryBucket struct {
	Bucket       string `json:"bucket"`
	IncomeMinor  int64  `json:"income_minor"`
	ExpenseMinor int64  `json:"expense_minor"`
	NetMinor     int64  `json:"net_minor"`
}

// Summary aggregates income and expenses by month or year. Month-aligned
// ranges read the materialised rollup; partial ranges fall back to the
// transactions table so arbitrary date windows stay exact.
func (s *Store) Summary(ctx context.Context, ledgerID, from, to, granularity string) ([]SummaryBucket, error) {
	if monthAlignedRange(from, to) {
		return s.summaryFromRollup(ctx, ledgerID, from[:7], to[:7], granularity)
	}
	expr := "substr(occurred_on, 1, 7)"
	if granularity == "year" {
		expr = "substr(occurred_on, 1, 4)"
	}
	q := `SELECT ` + expr + ` AS bucket,
		COALESCE(SUM(CASE WHEN kind = 'income' THEN base_amount_minor END), 0),
		COALESCE(SUM(CASE WHEN kind = 'expense' THEN base_amount_minor END), 0)
		FROM transactions
		WHERE ledger_id = ? AND status = 'posted' AND deleted_at IS NULL AND fx_pending = 0
		  AND kind IN ('income','expense') AND occurred_on BETWEEN ? AND ?
		GROUP BY bucket ORDER BY bucket`
	rows, err := s.db.QueryContext(ctx, q, ledgerID, from, to)
	if err != nil {
		return nil, fmt.Errorf("summary: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]SummaryBucket, 0, 12)
	for rows.Next() {
		var b SummaryBucket
		if err := rows.Scan(&b.Bucket, &b.IncomeMinor, &b.ExpenseMinor); err != nil {
			return nil, fmt.Errorf("scan summary: %w", err)
		}
		b.NetMinor = b.IncomeMinor - b.ExpenseMinor
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate summary: %w", err)
	}
	return out, nil
}

func (s *Store) summaryFromRollup(ctx context.Context, ledgerID, fromMonth, toMonth, granularity string) ([]SummaryBucket, error) {
	expr := "month"
	if granularity == "year" {
		expr = "substr(month, 1, 4)"
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+expr+` AS bucket,
			COALESCE(SUM(CASE WHEN kind = 'income' THEN base_amount_minor END), 0),
			COALESCE(SUM(CASE WHEN kind = 'expense' THEN base_amount_minor END), 0)
		 FROM monthly_rollup
		 WHERE ledger_id = ? AND month BETWEEN ? AND ?
		 GROUP BY bucket ORDER BY bucket`, ledgerID, fromMonth, toMonth)
	if err != nil {
		return nil, fmt.Errorf("summary rollup: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]SummaryBucket, 0, 12)
	for rows.Next() {
		var b SummaryBucket
		if err := rows.Scan(&b.Bucket, &b.IncomeMinor, &b.ExpenseMinor); err != nil {
			return nil, fmt.Errorf("scan summary rollup: %w", err)
		}
		b.NetMinor = b.IncomeMinor - b.ExpenseMinor
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate summary rollup: %w", err)
	}
	return out, nil
}

// monthAlignedRange reports whether [from,to] covers whole calendar months.
func monthAlignedRange(from, to string) bool {
	if len(from) != 10 || len(to) != 10 || from[8:] != "01" {
		return false
	}
	first, err := cycle.Parse(to[:7] + "-01")
	if err != nil {
		return false
	}
	last := cycle.DaysIn(first.Y, first.M)
	return to[8:] == "31" || to == fmt.Sprintf("%s-%02d", to[:7], last)
}

// CategoryShare is one row of the category breakdown.
type CategoryShare struct {
	CategoryID  string `json:"category_id"`
	Name        string `json:"name"`
	AmountMinor int64  `json:"amount_minor"`
	Ratio       string `json:"ratio"`
}

// CategoryReport aggregates expenses by category.
func (s *Store) CategoryReport(ctx context.Context, ledgerID, from, to string) ([]CategoryShare, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT COALESCE(c.id, ''), COALESCE(c.name, '未分类'),
			SUM(t.base_amount_minor) AS amount
		 FROM transactions t LEFT JOIN categories c ON c.id = t.category_id
		 WHERE t.ledger_id = ? AND t.status = 'posted' AND t.deleted_at IS NULL
		   AND t.fx_pending = 0 AND t.kind = 'expense' AND t.occurred_on BETWEEN ? AND ?
		 GROUP BY c.id, c.name ORDER BY amount DESC`, ledgerID, from, to)
	if err != nil {
		return nil, fmt.Errorf("category report: %w", err)
	}
	defer func() { _ = rows.Close() }()

	raw := make([]CategoryShare, 0, 12)
	var total int64
	for rows.Next() {
		var c CategoryShare
		if err := rows.Scan(&c.CategoryID, &c.Name, &c.AmountMinor); err != nil {
			return nil, fmt.Errorf("scan category share: %w", err)
		}
		total += c.AmountMinor
		raw = append(raw, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate category report: %w", err)
	}
	for i := range raw {
		if total > 0 {
			raw[i].Ratio = strconv.FormatFloat(float64(raw[i].AmountMinor)/float64(total), 'f', 4, 64)
		} else {
			raw[i].Ratio = "0.0000"
		}
	}
	return raw, nil
}

// ForecastMonth is one month of the subscription forecast.
type ForecastMonth struct {
	Month                string `json:"month"`
	CommittedMinor       int64  `json:"committed_minor"`
	TrialConversionMinor int64  `json:"trial_conversion_minor"`
}

// SubscriptionForecast is the 12-month subscription outlook.
type SubscriptionForecast struct {
	Currency               string          `json:"currency"`
	MonthlyEquivalentMinor int64           `json:"monthly_equivalent_minor"`
	Months                 []ForecastMonth `json:"months"`
	TotalCommittedMinor    int64           `json:"total_committed_minor"`
	Assumption             string          `json:"assumption"`
	Excluded               []string        `json:"excluded"`
}

// ForecastSubscriptions projects committed charges for the next N months.
// It intentionally excludes discretionary spending and unknown price changes.
func (s *Store) ForecastSubscriptions(ctx context.Context, ledgerID string, months int) (SubscriptionForecast, error) {
	if months <= 0 || months > 36 {
		months = 12
	}
	ledger, err := s.GetLedgerByID(ctx, ledgerID)
	if err != nil {
		return SubscriptionForecast{}, err
	}
	todayStr, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return SubscriptionForecast{}, err
	}
	today, err := cycle.Parse(todayStr)
	if err != nil {
		return SubscriptionForecast{}, err
	}
	end := today.AddMonthsClamped(months, false)

	rows, err := s.db.QueryContext(ctx,
		`SELECT substr(o.due_date, 1, 7),
			COALESCE(SUM(o.base_amount_minor), 0),
			COALESCE(SUM(CASE WHEN s.trial_end_date IS NOT NULL AND s.trial_end_date >= ?
				THEN o.base_amount_minor ELSE 0 END), 0)
		 FROM occurrences o JOIN subscriptions s ON s.id = o.source_id
		 WHERE o.ledger_id = ? AND o.source_type = 'subscription'
		   AND o.status IN ('planned','pending_confirmation')
		   AND o.due_date >= ? AND o.due_date <= ?
		 GROUP BY substr(o.due_date, 1, 7) ORDER BY 1`,
		todayStr, ledgerID, todayStr, end.String())
	if err != nil {
		return SubscriptionForecast{}, fmt.Errorf("forecast months: %w", err)
	}
	defer func() { _ = rows.Close() }()

	byMonth := make(map[string]ForecastMonth, months)
	var total int64
	for rows.Next() {
		var m ForecastMonth
		if err := rows.Scan(&m.Month, &m.CommittedMinor, &m.TrialConversionMinor); err != nil {
			return SubscriptionForecast{}, fmt.Errorf("scan forecast month: %w", err)
		}
		byMonth[m.Month] = m
		total += m.CommittedMinor
	}
	if err := rows.Err(); err != nil {
		return SubscriptionForecast{}, fmt.Errorf("iterate forecast: %w", err)
	}

	for i := 0; i < months; i++ {
		key := today.AddMonthsClamped(i, false).String()[:7]
		if _, ok := byMonth[key]; !ok {
			byMonth[key] = ForecastMonth{Month: key}
		}
	}
	ordered := make([]ForecastMonth, 0, months)
	for i := 0; i < months; i++ {
		key := today.AddMonthsClamped(i, false).String()[:7]
		ordered = append(ordered, byMonth[key])
	}

	monthly, err := s.monthlyEquivalent(ctx, ledgerID, ledger.BaseCurrency, todayStr)
	if err != nil {
		return SubscriptionForecast{}, err
	}
	return SubscriptionForecast{
		Currency:               ledger.BaseCurrency,
		MonthlyEquivalentMinor: monthly,
		Months:                 ordered,
		TotalCommittedMinor:    total,
		Assumption:             "current_price_no_unknown_hike",
		Excluded:               []string{"canceled_after_effective", "paused_range"},
	}, nil
}

func (s *Store) monthlyEquivalent(ctx context.Context, ledgerID, baseCurrency, today string) (int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT currency_code, amount_minor, cycle_unit, cycle_interval
		 FROM subscriptions WHERE ledger_id = ? AND deleted_at IS NULL
		   AND status IN ('active','trial') AND auto_renew = 1`, ledgerID)
	if err != nil {
		return 0, fmt.Errorf("load subscriptions for forecast: %w", err)
	}

	type plan struct {
		currency string
		amount   int64
		unit     string
		interval int
	}
	plans := make([]plan, 0, 16)
	for rows.Next() {
		var p plan
		if err := rows.Scan(&p.currency, &p.amount, &p.unit, &p.interval); err != nil {
			_ = rows.Close()
			return 0, fmt.Errorf("scan subscription for forecast: %w", err)
		}
		plans = append(plans, p)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, fmt.Errorf("iterate forecast subscriptions: %w", err)
	}
	_ = rows.Close()

	baseExp, err := currencyExponentQ(ctx, s.db, baseCurrency)
	if err != nil {
		return 0, err
	}

	// Resolve the exponent and rate once per currency instead of issuing the
	// same metadata/fx queries for every subscription sharing that currency.
	type fx struct {
		exp  int
		rate string
	}
	fxByCurrency := make(map[string]fx, len(plans))
	var total int64
	for _, p := range plans {
		monthly := monthlyAmount(p.amount, p.unit, p.interval)
		if p.currency == baseCurrency {
			total += monthly
			continue
		}
		got, ok := fxByCurrency[p.currency]
		if !ok {
			exp, err := currencyExponentQ(ctx, s.db, p.currency)
			if err != nil {
				return 0, err
			}
			rate, _, err := fxRateQ(ctx, s.db, baseCurrency, p.currency, today, false)
			if err != nil {
				return 0, err
			}
			got = fx{exp: exp, rate: rate}
			fxByCurrency[p.currency] = got
		}
		base, err := money.Convert(monthly, got.exp, baseExp, got.rate)
		if err != nil {
			return 0, &domain.ValidationError{Field: "amount_minor", Code: "fx_conversion_failed", Detail: err.Error()}
		}
		total += base
	}
	return total, nil
}

func monthlyAmount(amount int64, unit string, interval int) int64 {
	if interval < 1 {
		interval = 1
	}
	// Integer rounding half up: round((q + r/d)) -> (n + d/2) / d.
	switch unit {
	case "year":
		d := int64(12) * int64(interval)
		return (amount + d/2) / d
	case "week":
		d := int64(12) * int64(interval)
		return mulDivRound(amount, 52, d)
	case "day":
		// 30.4375 == 487/16, kept as integers to avoid float rounding.
		d := int64(16) * int64(interval)
		return mulDivRound(amount, 487, d)
	default:
		d := int64(interval)
		return (amount + d/2) / d
	}
}

// mulDivRound computes (amount*num + den/2) / den using a big.Int intermediate
// so large amounts cannot overflow before the division, clamping the result to
// the int64 range.
func mulDivRound(amount, num, den int64) int64 {
	v := new(big.Int).Mul(big.NewInt(amount), big.NewInt(num))
	v.Add(v, big.NewInt(den/2))
	v.Quo(v, big.NewInt(den))
	if !v.IsInt64() {
		if v.Sign() > 0 {
			return math.MaxInt64
		}
		return math.MinInt64
	}
	return v.Int64()
}

// Trend fills every month in the window, including months without activity.
func (s *Store) Trend(ctx context.Context, ledgerID string, months int) ([]SummaryBucket, error) {
	if months <= 0 || months > 36 {
		months = 12
	}
	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return nil, err
	}
	end, err := cycle.Parse(today[:7] + "-01")
	if err != nil {
		return nil, err
	}
	start := end.AddMonthsClamped(-(months - 1), false)
	lastDay := end.AddMonthsClamped(1, false).AddDays(-1)

	rows, err := s.Summary(ctx, ledgerID, start.String(), lastDay.String(), "month")
	if err != nil {
		return nil, err
	}
	byMonth := make(map[string]SummaryBucket, len(rows))
	for _, row := range rows {
		byMonth[row.Bucket] = row
	}
	out := make([]SummaryBucket, 0, months)
	for i := 0; i < months; i++ {
		key := start.AddMonthsClamped(i, false).String()[:7]
		if row, ok := byMonth[key]; ok {
			out = append(out, row)
			continue
		}
		out = append(out, SummaryBucket{Bucket: key})
	}
	return out, nil
}

// CategoryCompare is one category in the year-over-year report.
type CategoryCompare struct {
	CategoryID    string `json:"category_id"`
	Name          string `json:"name"`
	CurrentMinor  int64  `json:"current_minor"`
	PreviousMinor int64  `json:"previous_minor"`
	DeltaMinor    int64  `json:"delta_minor"`
	ChangeRatio   string `json:"change_ratio"`
	IsNew         bool   `json:"is_new"`
}

// CategoryComparison compares expenses with the same range one year earlier.
func (s *Store) CategoryComparison(ctx context.Context, ledgerID, from, to string) ([]CategoryCompare, error) {
	current, err := s.categorySums(ctx, ledgerID, from, to)
	if err != nil {
		return nil, err
	}
	prevFrom, ok := shiftYear(from, -1)
	if !ok {
		return nil, &domain.ValidationError{Field: "from", Code: "invalid_date"}
	}
	prevTo, ok := shiftYear(to, -1)
	if !ok {
		return nil, &domain.ValidationError{Field: "to", Code: "invalid_date"}
	}
	previous, err := s.categorySums(ctx, ledgerID, prevFrom, prevTo)
	if err != nil {
		return nil, err
	}

	byID := make(map[string]CategoryCompare, len(current))
	for _, c := range current {
		byID[c.CategoryID] = CategoryCompare{
			CategoryID: c.CategoryID, Name: c.Name, CurrentMinor: c.AmountMinor,
		}
	}
	for _, prev := range previous {
		item, exists := byID[prev.CategoryID]
		if !exists {
			item = CategoryCompare{CategoryID: prev.CategoryID, Name: prev.Name}
		}
		item.PreviousMinor = prev.AmountMinor
		byID[prev.CategoryID] = item
	}
	out := make([]CategoryCompare, 0, len(byID))
	for _, item := range byID {
		item.DeltaMinor = item.CurrentMinor - item.PreviousMinor
		switch {
		case item.PreviousMinor == 0 && item.CurrentMinor > 0:
			item.IsNew = true
			item.ChangeRatio = ""
		case item.PreviousMinor == 0:
			item.ChangeRatio = "0.0000"
		default:
			item.ChangeRatio = strconv.FormatFloat(
				float64(item.DeltaMinor)/float64(item.PreviousMinor), 'f', 4, 64)
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CurrentMinor != out[j].CurrentMinor {
			return out[i].CurrentMinor > out[j].CurrentMinor
		}
		return out[i].PreviousMinor > out[j].PreviousMinor
	})
	return out, nil
}

type categorySum struct {
	CategoryID  string
	Name        string
	AmountMinor int64
}

func (s *Store) categorySums(ctx context.Context, ledgerID, from, to string) ([]categorySum, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT COALESCE(c.id, ''), COALESCE(c.name, '未分类'), SUM(t.base_amount_minor)
		 FROM transactions t LEFT JOIN categories c ON c.id = t.category_id
		 WHERE t.ledger_id = ? AND t.status = 'posted' AND t.deleted_at IS NULL
		   AND t.fx_pending = 0 AND t.kind = 'expense' AND t.occurred_on BETWEEN ? AND ?
		 GROUP BY c.id, c.name`, ledgerID, from, to)
	if err != nil {
		return nil, fmt.Errorf("category sums: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]categorySum, 0, 12)
	for rows.Next() {
		var c categorySum
		if err := rows.Scan(&c.CategoryID, &c.Name, &c.AmountMinor); err != nil {
			return nil, fmt.Errorf("scan category sum: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate category sums: %w", err)
	}
	return out, nil
}

func shiftYear(date string, delta int) (string, bool) {
	t, err := time.Parse("2006-01-02", date)
	if err != nil {
		return "", false
	}
	return t.AddDate(delta, 0, 0).Format("2006-01-02"), true
}

// SubscriptionCostItem is one subscription annualised into the base currency.
type SubscriptionCostItem struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Currency        string `json:"currency_code"`
	AmountMinor     int64  `json:"amount_minor"`
	CycleUnit       string `json:"cycle_unit"`
	CycleInterval   int    `json:"cycle_interval"`
	AnnualMinor     int64  `json:"annual_minor"`
	AnnualBaseMinor int64  `json:"annual_base_minor"`
}

// SubscriptionCostReport lists annualised subscription costs.
type SubscriptionCostReport struct {
	Currency               string                 `json:"currency"`
	TotalAnnualBaseMinor   int64                  `json:"total_annual_base_minor"`
	MonthlyEquivalentMinor int64                  `json:"monthly_equivalent_minor"`
	Items                  []SubscriptionCostItem `json:"items"`
}

// SubscriptionCosts computes per-subscription annual cost in original and base currency.
func (s *Store) SubscriptionCosts(ctx context.Context, ledgerID string) (SubscriptionCostReport, error) {
	ledger, err := s.GetLedgerByID(ctx, ledgerID)
	if err != nil {
		return SubscriptionCostReport{}, err
	}
	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return SubscriptionCostReport{}, err
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, currency_code, amount_minor, cycle_unit, cycle_interval
		 FROM subscriptions WHERE ledger_id = ? AND deleted_at IS NULL
		   AND status IN ('active','trial') AND auto_renew = 1 ORDER BY name`, ledgerID)
	if err != nil {
		return SubscriptionCostReport{}, fmt.Errorf("subscription costs: %w", err)
	}
	items := make([]SubscriptionCostItem, 0, 16)
	for rows.Next() {
		var item SubscriptionCostItem
		if err := rows.Scan(&item.ID, &item.Name, &item.Currency, &item.AmountMinor,
			&item.CycleUnit, &item.CycleInterval); err != nil {
			_ = rows.Close()
			return SubscriptionCostReport{}, fmt.Errorf("scan subscription cost: %w", err)
		}
		item.AnnualMinor = monthlyAmount(item.AmountMinor, item.CycleUnit, item.CycleInterval) * 12
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return SubscriptionCostReport{}, fmt.Errorf("iterate subscription costs: %w", err)
	}
	_ = rows.Close()

	report := SubscriptionCostReport{Currency: ledger.BaseCurrency, Items: items}
	baseExp, err := currencyExponentQ(ctx, s.db, ledger.BaseCurrency)
	if err != nil {
		return SubscriptionCostReport{}, err
	}
	// Resolve exponent and rate once per currency instead of re-issuing the
	// same metadata/fx queries for every subscription sharing a currency.
	type fx struct {
		exp  int
		rate string
	}
	fxByCurrency := make(map[string]fx, len(report.Items))
	for i := range report.Items {
		it := &report.Items[i]
		if it.Currency == ledger.BaseCurrency {
			it.AnnualBaseMinor = it.AnnualMinor
			report.TotalAnnualBaseMinor += it.AnnualMinor
			continue
		}
		got, ok := fxByCurrency[it.Currency]
		if !ok {
			exp, err := currencyExponentQ(ctx, s.db, it.Currency)
			if err != nil {
				return SubscriptionCostReport{}, err
			}
			rate, _, err := fxRateQ(ctx, s.db, ledger.BaseCurrency, it.Currency, today, false)
			if err != nil {
				return SubscriptionCostReport{}, err
			}
			got = fx{exp: exp, rate: rate}
			fxByCurrency[it.Currency] = got
		}
		base, err := money.Convert(it.AnnualMinor, got.exp, baseExp, got.rate)
		if err != nil {
			return SubscriptionCostReport{}, &domain.ValidationError{Field: "amount_minor", Code: "fx_conversion_failed", Detail: err.Error()}
		}
		it.AnnualBaseMinor = base
		report.TotalAnnualBaseMinor += base
	}
	report.MonthlyEquivalentMinor = report.TotalAnnualBaseMinor / 12
	return report, nil
}

// CashflowPoint is one month of actual or forecast cash flow.
type CashflowPoint struct {
	Month             string `json:"month"`
	Phase             string `json:"phase"`
	IncomeMinor       int64  `json:"income_minor"`
	ExpenseMinor      int64  `json:"expense_minor"`
	SubscriptionMinor int64  `json:"subscription_minor"`
}

// CashflowReport aligns six months of actuals with twelve months of forecast.
type CashflowReport struct {
	Currency            string          `json:"currency"`
	Points              []CashflowPoint `json:"points"`
	BaselineIncomeMinor int64           `json:"baseline_income_minor"`
	BaselineOtherMinor  int64           `json:"baseline_other_minor"`
	Assumption          string          `json:"assumption"`
}

// CashflowAlignment builds one series with actual and forecast phases.
func (s *Store) CashflowAlignment(ctx context.Context, ledgerID string, months int) (CashflowReport, error) {
	if months <= 0 || months > 24 {
		months = 12
	}
	ledger, err := s.GetLedgerByID(ctx, ledgerID)
	if err != nil {
		return CashflowReport{}, err
	}
	trend, err := s.Trend(ctx, ledgerID, 6)
	if err != nil {
		return CashflowReport{}, err
	}
	incomeBaseline, otherBaseline, err := s.baselines(ctx, ledgerID)
	if err != nil {
		return CashflowReport{}, err
	}
	forecast, err := s.ForecastSubscriptions(ctx, ledgerID, months)
	if err != nil {
		return CashflowReport{}, err
	}

	report := CashflowReport{
		Currency: ledger.BaseCurrency, BaselineIncomeMinor: incomeBaseline,
		BaselineOtherMinor: otherBaseline,
		Assumption:         "actual 6 months + subscriptions + 3-month average of other income/expense",
	}
	for _, row := range trend {
		report.Points = append(report.Points, CashflowPoint{
			Month: row.Bucket, Phase: "actual",
			IncomeMinor: row.IncomeMinor, ExpenseMinor: row.ExpenseMinor,
		})
	}
	// Skip the current month in the forecast to avoid overlapping the actual point.
	for i, m := range forecast.Months {
		if i == 0 {
			continue
		}
		report.Points = append(report.Points, CashflowPoint{
			Month: m.Month, Phase: "forecast",
			IncomeMinor:       incomeBaseline,
			ExpenseMinor:      m.CommittedMinor + otherBaseline,
			SubscriptionMinor: m.CommittedMinor,
		})
	}
	return report, nil
}

func (s *Store) baselines(ctx context.Context, ledgerID string) (int64, int64, error) {
	today, err := s.TodayFor(ctx, ledgerID)
	if err != nil {
		return 0, 0, err
	}
	end, err := cycle.Parse(today[:7] + "-01")
	if err != nil {
		return 0, 0, err
	}
	start := end.AddMonthsClamped(-2, false)
	last := end.AddMonthsClamped(1, false).AddDays(-1)
	rows, err := s.db.QueryContext(ctx,
		`SELECT kind, SUM(base_amount_minor), COUNT(DISTINCT substr(occurred_on,1,7))
		 FROM transactions WHERE ledger_id = ? AND status = 'posted' AND deleted_at IS NULL
		   AND fx_pending = 0 AND created_by <> 'subscription'
		   AND kind IN ('income','expense') AND occurred_on BETWEEN ? AND ?
		 GROUP BY kind`, ledgerID, start.String(), last.String())
	if err != nil {
		return 0, 0, fmt.Errorf("cashflow baselines: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var income, expense int64
	for rows.Next() {
		var kind string
		var total int64
		var monthCount int
		if err := rows.Scan(&kind, &total, &monthCount); err != nil {
			return 0, 0, fmt.Errorf("scan baseline: %w", err)
		}
		if monthCount < 1 {
			monthCount = 1
		}
		if kind == "income" {
			income = total / int64(monthCount)
		} else {
			expense = total / int64(monthCount)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, fmt.Errorf("iterate baselines: %w", err)
	}
	return income, expense, nil
}

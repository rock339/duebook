package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"

	"finance-suite/internal/cycle"
	"finance-suite/internal/domain"
)

// ListCurrencyCodes returns all configured currency codes.
func (s *Store) ListCurrencyCodes(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT code FROM currencies ORDER BY code")
	if err != nil {
		return nil, fmt.Errorf("list currency codes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]string, 0, 8)
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("scan currency code: %w", err)
		}
		out = append(out, code)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate currency codes: %w", err)
	}
	return out, nil
}

// SaveFXRates stores auto-fetched rates, never overwriting a manual override.
func (s *Store) SaveFXRates(ctx context.Context, base, date string, rates map[string]string, source string) error {
	if _, err := cycle.Parse(date); err != nil {
		return &domain.ValidationError{Field: "rate_date", Code: "invalid_date"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin fx save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := domain.Now()
	for quote, rate := range rates {
		if quote == base {
			continue
		}
		if !validRate(rate) {
			return &domain.ValidationError{Field: "rate", Code: "invalid_rate", Detail: quote}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO fx_rates(base_currency, quote_currency, rate_date, rate, source, fetched_at)
			 VALUES (?, ?, ?, ?, ?, ?)
			 ON CONFLICT(base_currency, quote_currency, rate_date) DO UPDATE SET
				rate = excluded.rate,
				source = excluded.source,
				fetched_at = excluded.fetched_at
			 WHERE fx_rates.source <> 'manual'`,
			base, quote, date, rate, source, now); err != nil {
			return fmt.Errorf("save fx rate %s/%s: %w", base, quote, err)
		}
	}
	return tx.Commit()
}

// SetManualRate writes a user override that auto refresh will not replace.
func (s *Store) SetManualRate(ctx context.Context, base, quote, date, rate string) error {
	if _, err := cycle.Parse(date); err != nil {
		return &domain.ValidationError{Field: "rate_date", Code: "invalid_date"}
	}
	if !validRate(rate) {
		return &domain.ValidationError{Field: "rate", Code: "invalid_rate"}
	}
	if _, err := s.CurrencyExponent(ctx, base); err != nil {
		return err
	}
	if _, err := s.CurrencyExponent(ctx, quote); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO fx_rates(base_currency, quote_currency, rate_date, rate, source, fetched_at)
		 VALUES (?, ?, ?, ?, 'manual', ?)
		 ON CONFLICT(base_currency, quote_currency, rate_date) DO UPDATE SET
			rate = excluded.rate, source = 'manual', fetched_at = excluded.fetched_at`,
		base, quote, date, rate, domain.Now())
	if err != nil {
		return fmt.Errorf("set manual rate: %w", err)
	}
	return nil
}

// RateRow is the latest cached rate for one quote currency.
type RateRow struct {
	Base      string `json:"base_currency"`
	Quote     string `json:"quote_currency"`
	Date      string `json:"rate_date"`
	Rate      string `json:"rate"`
	Source    string `json:"source"`
	FetchedAt string `json:"fetched_at"`
}

// LatestRates returns the newest cached rate per quote currency.
func (s *Store) LatestRates(ctx context.Context, base string) ([]RateRow, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT f.base_currency, f.quote_currency, f.rate_date, f.rate, f.source, f.fetched_at
		 FROM fx_rates f
		 JOIN (SELECT quote_currency, MAX(rate_date) AS d FROM fx_rates
		       WHERE base_currency = ? GROUP BY quote_currency) m
		   ON m.quote_currency = f.quote_currency AND m.d = f.rate_date
		 WHERE f.base_currency = ? ORDER BY f.quote_currency`, base, base)
	if err != nil {
		return nil, fmt.Errorf("latest rates: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]RateRow, 0, 8)
	for rows.Next() {
		var r RateRow
		if err := rows.Scan(&r.Base, &r.Quote, &r.Date, &r.Rate, &r.Source, &r.FetchedAt); err != nil {
			return nil, fmt.Errorf("scan rate: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rates: %w", err)
	}
	return out, nil
}

// RateOn returns the newest rate on or before date, if any.
func (s *Store) RateOn(ctx context.Context, base, quote, date string) (RateRow, error) {
	var r RateRow
	err := s.db.QueryRowContext(ctx,
		`SELECT base_currency, quote_currency, rate_date, rate, source, fetched_at
		 FROM fx_rates WHERE base_currency = ? AND quote_currency = ? AND rate_date <= ?
		 ORDER BY rate_date DESC LIMIT 1`, base, quote, date).
		Scan(&r.Base, &r.Quote, &r.Date, &r.Rate, &r.Source, &r.FetchedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, &domain.NotFoundError{Entity: "fx_rate", ID: base + "/" + quote}
	}
	if err != nil {
		return r, fmt.Errorf("rate on date: %w", err)
	}
	return r, nil
}

func validRate(rate string) bool {
	v, ok := new(big.Rat).SetString(rate)
	return ok && v.Sign() > 0
}

// Package fx fetches reference rates and caches them in the ledger database.
package fx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"finance-suite/internal/domain"
	"finance-suite/internal/store"
)

// DefaultBaseURL is the Frankfurter v1 endpoint (ECB reference rates).
const DefaultBaseURL = "https://api.frankfurter.dev/v1"

// FetchError marks an upstream failure; callers should keep previous rates.
type FetchError struct {
	Op  string
	Err error
}

func (e *FetchError) Error() string { return "fx fetch failed: " + e.Op + ": " + e.Err.Error() }
func (e *FetchError) Unwrap() error { return e.Err }

// Client talks to the Frankfurter API.
type Client struct {
	baseURL string
	http    *http.Client
}

// NewClient builds a client. An empty baseURL uses DefaultBaseURL.
func NewClient(baseURL string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 8 * time.Second},
	}
}

type latestResponse struct {
	Base  string                     `json:"base"`
	Date  string                     `json:"date"`
	Rates map[string]json.RawMessage `json:"rates"`
}

// Latest returns all rates published for base. Rates are quoted per one base unit.
func (c *Client) Latest(ctx context.Context, base string) (map[string]string, string, error) {
	endpoint := c.baseURL + "/latest?base=" + url.QueryEscape(base)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", &FetchError{Op: "build request", Err: err}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "finance-suite/0.2")

	res, err := c.http.Do(req)
	if err != nil {
		return nil, "", &FetchError{Op: "request", Err: err}
	}
	defer func() { _ = res.Body.Close() }()

	if res.StatusCode != http.StatusOK {
		return nil, "", &FetchError{Op: "status", Err: fmt.Errorf("upstream returned %d", res.StatusCode)}
	}
	var body latestResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, "", &FetchError{Op: "decode", Err: err}
	}
	if _, err := time.Parse("2006-01-02", body.Date); err != nil {
		return nil, "", &FetchError{Op: "date", Err: err}
	}
	rates := make(map[string]string, len(body.Rates))
	for code, raw := range body.Rates {
		value := strings.Trim(string(raw), `"`)
		if _, ok := new(big.Rat).SetString(value); !ok {
			continue
		}
		rates[code] = value
	}
	if len(rates) == 0 {
		return nil, "", &FetchError{Op: "empty", Err: errors.New("no rates in response")}
	}
	return rates, body.Date, nil
}

// Result describes one refresh attempt.
type Result struct {
	Base      string `json:"base"`
	Date      string `json:"date"`
	Count     int    `json:"count"`
	FetchedAt string `json:"fetched_at"`
	Cached    bool   `json:"cached"`
}

// Refresher coordinates the client, the database cache and a short TTL.
type Refresher struct {
	st     *store.Store
	client *Client
	ttl    time.Duration

	mu     sync.Mutex
	cached map[string]cachedResult
}

type cachedResult struct {
	result Result
	at     time.Time
}

// NewRefresher creates a refresher. ttl <= 0 defaults to 6 hours.
func NewRefresher(st *store.Store, client *Client, ttl time.Duration) *Refresher {
	if ttl <= 0 {
		ttl = 6 * time.Hour
	}
	return &Refresher{st: st, client: client, ttl: ttl, cached: make(map[string]cachedResult)}
}

// Refresh fetches rates for every ledger's base currency. One failure does not
// prevent other bases from updating; the first error is returned for logging.
func (r *Refresher) Refresh(ctx context.Context, force bool) (Result, error) {
	ledgers, err := r.st.ListLedgers(ctx)
	if err != nil {
		return Result{}, err
	}
	bases := make([]string, 0, len(ledgers))
	seen := make(map[string]bool, len(ledgers))
	for _, ledger := range ledgers {
		if ledger.BaseCurrency == "" || seen[ledger.BaseCurrency] {
			continue
		}
		seen[ledger.BaseCurrency] = true
		bases = append(bases, ledger.BaseCurrency)
	}
	var first Result
	var firstErr error
	for i, base := range bases {
		res, err := r.refreshBase(ctx, base, force)
		if i == 0 {
			first = res
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return first, firstErr
}

func (r *Refresher) refreshBase(ctx context.Context, base string, force bool) (Result, error) {
	r.mu.Lock()
	if entry, ok := r.cached[base]; ok && !force && time.Since(entry.at) < r.ttl {
		cached := entry.result
		cached.Cached = true
		r.mu.Unlock()
		return cached, nil
	}
	r.mu.Unlock()

	raw, date, err := r.client.Latest(ctx, base)
	if err != nil {
		return Result{}, err
	}
	codes, err := r.st.ListCurrencyCodes(ctx)
	if err != nil {
		return Result{}, err
	}

	converted := make(map[string]string, len(codes))
	for _, code := range codes {
		if code == base {
			continue
		}
		quoted, ok := raw[code]
		if !ok {
			continue
		}
		rate, err := InverseRate(quoted)
		if err != nil {
			continue
		}
		converted[code] = rate
	}
	if len(converted) == 0 {
		return Result{}, &FetchError{Op: "filter", Err: errors.New("no supported currencies in response")}
	}
	if err := r.st.SaveFXRates(ctx, base, date, converted, "frankfurter"); err != nil {
		return Result{}, err
	}

	result := Result{
		Base:      base,
		Date:      date,
		Count:     len(converted),
		FetchedAt: domain.Now(),
	}
	r.mu.Lock()
	r.cached[base] = cachedResult{result: result, at: time.Now()}
	r.mu.Unlock()
	return result, nil
}

// InverseRate converts "quote per base" into "base per quote" with 8 decimals.
func InverseRate(quoted string) (string, error) {
	v, ok := new(big.Rat).SetString(quoted)
	if !ok || v.Sign() <= 0 {
		return "", fmt.Errorf("invalid rate %q", quoted)
	}
	inv := new(big.Rat).Inv(v)
	return inv.FloatString(8), nil
}

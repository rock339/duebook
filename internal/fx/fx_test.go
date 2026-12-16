package fx

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"finance-suite/internal/store"
)

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "fx.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.Seed(context.Background()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return st
}

func TestRefreshStoresInverseRatesAndCaches(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("base") != "CNY" {
			t.Errorf("unexpected base %s", r.URL.Query().Get("base"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"base":"CNY","date":"2026-12-15","rates":{"USD":0.5,"JPY":0.02,"XXX":1}}`))
	}))
	defer upstream.Close()

	st := newTestStore(t)
	refresher := NewRefresher(st, NewClient(upstream.URL), time.Hour)

	res, err := refresher.Refresh(context.Background(), true)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if res.Date != "2026-12-15" || res.Count != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
	usd, err := st.RateOn(context.Background(), "CNY", "USD", "2026-12-15")
	if err != nil {
		t.Fatalf("rate on: %v", err)
	}
	if usd.Rate != "2.00000000" {
		t.Fatalf("usd rate = %s, want 2.00000000", usd.Rate)
	}
	jpy, err := st.RateOn(context.Background(), "CNY", "JPY", "2026-12-15")
	if err != nil {
		t.Fatalf("jpy rate: %v", err)
	}
	if jpy.Rate != "50.00000000" {
		t.Fatalf("jpy rate = %s, want 50.00000000", jpy.Rate)
	}

	before := calls.Load()
	cached, err := refresher.Refresh(context.Background(), false)
	if err != nil {
		t.Fatalf("cached refresh: %v", err)
	}
	if !cached.Cached {
		t.Fatal("second refresh should be served from the in-memory cache")
	}
	if calls.Load() != before {
		t.Fatalf("cache miss: upstream called %d times", calls.Load()-before)
	}
}

func TestRefreshFailureKeepsOldRates(t *testing.T) {
	var fail atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"base":"CNY","date":"2026-12-15","rates":{"USD":0.5}}`))
	}))
	defer upstream.Close()

	st := newTestStore(t)
	refresher := NewRefresher(st, NewClient(upstream.URL), time.Hour)
	if _, err := refresher.Refresh(context.Background(), true); err != nil {
		t.Fatalf("first refresh: %v", err)
	}

	fail.Store(true)
	if _, err := refresher.Refresh(context.Background(), true); err == nil {
		t.Fatal("expected upstream failure")
	}
	rate, err := st.RateOn(context.Background(), "CNY", "USD", "2026-12-15")
	if err != nil {
		t.Fatalf("old rate must survive: %v", err)
	}
	if rate.Rate != "2.00000000" {
		t.Fatalf("rate changed to %s", rate.Rate)
	}
}

func TestRefreshDoesNotOverwriteManualRate(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"base":"CNY","date":"2026-12-15","rates":{"USD":0.5}}`))
	}))
	defer upstream.Close()

	st := newTestStore(t)
	ctx := context.Background()
	if err := st.SetManualRate(ctx, "CNY", "USD", "2026-12-15", "7.00000000"); err != nil {
		t.Fatalf("manual rate: %v", err)
	}
	refresher := NewRefresher(st, NewClient(upstream.URL), time.Hour)
	if _, err := refresher.Refresh(ctx, true); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	row, err := st.RateOn(ctx, "CNY", "USD", "2026-12-15")
	if err != nil {
		t.Fatalf("rate: %v", err)
	}
	if row.Rate != "7.00000000" || row.Source != "manual" {
		t.Fatalf("manual rate overwritten: %+v", row)
	}
}

func TestInverseRate(t *testing.T) {
	got, err := InverseRate("0.5")
	if err != nil {
		t.Fatalf("inverse: %v", err)
	}
	if got != "2.00000000" {
		t.Fatalf("got %s", got)
	}
	if _, err := InverseRate("0"); err == nil {
		t.Fatal("zero rate must fail")
	}
	if _, err := InverseRate("abc"); err == nil {
		t.Fatal("bad rate must fail")
	}
}

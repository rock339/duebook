package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"duebook/internal/store"
)

const testToken = "test-token"

type sentMail struct {
	To      string
	Subject string
	Body    string
}

type captureMailer struct {
	mu   sync.Mutex
	sent []sentMail
}

func (m *captureMailer) Send(_ context.Context, to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, sentMail{To: to, Subject: subject, Body: body})
	return nil
}

func (m *captureMailer) messages() []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]sentMail(nil), m.sent...)
}

type harness struct {
	t    *testing.T
	st   *store.Store
	api  *Server
	srv  *httptest.Server
	mail *captureMailer
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWithToken(t, testToken, false)
}

func newHarnessWithToken(t *testing.T, token string, exposeReset bool) *harness {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	ctx := context.Background()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := st.Seed(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	apiServer := New(st, token, t.TempDir(), nil)
	apiServer.SetExposeResetToken(exposeReset)
	mail := &captureMailer{}
	apiServer.SetMailer(mail)
	srv := httptest.NewServer(apiServer.Handler())
	t.Cleanup(func() {
		srv.Close()
		if cerr := st.Close(); cerr != nil {
			t.Logf("close store: %v", cerr)
		}
	})
	return &harness{t: t, st: st, api: apiServer, srv: srv, mail: mail}
}

type apiResponse struct {
	status int
	header http.Header
	body   []byte
}

func (r apiResponse) decode(t *testing.T, dst any) {
	t.Helper()
	if len(r.body) == 0 {
		t.Fatalf("empty response body (status %d)", r.status)
	}
	if err := json.Unmarshal(r.body, dst); err != nil {
		t.Fatalf("decode response %d %s: %v", r.status, r.body, err)
	}
}

func (r apiResponse) problem(t *testing.T) problem {
	t.Helper()
	var p problem
	r.decode(t, &p)
	return p
}

func (h *harness) request(method, path string, payload any, headers map[string]string) apiResponse {
	h.t.Helper()
	return h.requestAs(testToken, method, path, payload, headers)
}

func (h *harness) requestAs(token, method, path string, payload any, headers map[string]string) apiResponse {
	h.t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			h.t.Fatalf("marshal payload: %v", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, h.srv.URL+path, body)
	if err != nil {
		h.t.Fatalf("new request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("read response: %v", err)
	}
	return apiResponse{status: resp.StatusCode, header: resp.Header.Clone(), body: raw}
}

func (h *harness) do(method, path string, payload any) apiResponse {
	h.t.Helper()
	return h.request(method, path, payload, nil)
}

func (h *harness) withVersion(version string) map[string]string {
	return map[string]string{"If-Match": version}
}

func (h *harness) expectStatus(r apiResponse, want int, label string) {
	h.t.Helper()
	if r.status != want {
		h.t.Fatalf("%s: status = %d, want %d, body = %s", label, r.status, want, r.body)
	}
}

func (h *harness) count(query string, args ...any) int {
	h.t.Helper()
	var n int
	if err := h.st.DB().QueryRow(query, args...).Scan(&n); err != nil {
		h.t.Fatalf("count rows: %v", err)
	}
	return n
}

func (h *harness) today() string {
	h.t.Helper()
	day, err := h.st.Today(context.Background())
	if err != nil {
		h.t.Fatalf("today: %v", err)
	}
	return day
}

type accountPayload struct {
	ID                  string `json:"id"`
	Name                string `json:"name"`
	Type                string `json:"type"`
	CurrencyCode        string `json:"currency_code"`
	OpeningBalanceMinor int64  `json:"opening_balance_minor"`
	Version             int64  `json:"version"`
}

type txPayload struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	AccountID    string `json:"account_id"`
	AmountMinor  int64  `json:"amount_minor"`
	Currency     string `json:"currency_code"`
	CategoryID   string `json:"category_id,omitempty"`
	BaseAmount   int64  `json:"base_amount_minor"`
	Payee        string `json:"payee"`
	Note         string `json:"note"`
	OccurredOn   string `json:"occurred_on"`
	Status       string `json:"status"`
	FxPending    bool   `json:"fx_pending"`
	OccurrenceID string `json:"occurrence_id"`
	Version      int64  `json:"version"`
}

type listEnvelope[T any] struct {
	Data []T `json:"data"`
	Meta struct {
		NextCursor string `json:"next_cursor"`
		HasMore    bool   `json:"has_more"`
	} `json:"meta"`
}

package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"finance-suite/internal/auth"
	"finance-suite/internal/domain"
)

type ctxKey string

const (
	requestIDKey ctxKey = "request_id"
	principalKey ctxKey = "principal"
)

type principal struct {
	ID        string
	UserID    string
	Role      string
	Admin     bool
	LedgerID  string
	SessionID string
}

type problem struct {
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Status    int          `json:"status"`
	Code      string       `json:"code"`
	Detail    string       `json:"detail,omitempty"`
	Errors    []fieldError `json:"errors,omitempty"`
	RequestID string       `json:"request_id,omitempty"`
}

type fieldError struct {
	Field  string `json:"field"`
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

func requestID(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var v *domain.ValidationError
	var nf *domain.NotFoundError
	var cf *domain.ConflictError

	switch {
	case errors.As(err, &v):
		status := http.StatusUnprocessableEntity
		code := "validation_failed"
		if v.Field == "body" {
			status = http.StatusBadRequest
			code = "invalid_json"
		}
		writeProblem(w, r, status, code, v.Error(),
			[]fieldError{{Field: v.Field, Code: v.Code, Detail: v.Detail}})
	case errors.As(err, &nf):
		writeProblem(w, r, http.StatusNotFound, "not_found", nf.Error(), nil)
	case errors.As(err, &cf):
		writeProblem(w, r, http.StatusConflict, cf.Code, cf.Message, nil)
	default:
		log.Printf("request_id=%s internal error: %v", requestID(r.Context()), err)
		writeProblem(w, r, http.StatusInternalServerError, "internal_error", "internal error", nil)
	}
}

func writeProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string, fields []fieldError) {
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(status)
	body := problem{
		Type:      "https://ledger.local/errors/" + code,
		Title:     http.StatusText(status),
		Status:    status,
		Code:      code,
		Detail:    detail,
		Errors:    fields,
		RequestID: requestID(r.Context()),
	}
	_ = json.NewEncoder(w).Encode(body)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("encode response: %v", err)
	}
}

func writeList(w http.ResponseWriter, data any, next string) {
	writeJSON(w, http.StatusOK, map[string]any{
		"data": data,
		"meta": map[string]any{
			"next_cursor": next,
			"has_more":    next != "",
		},
	})
}

const (
	// defaultJSONBodyLimit keeps ordinary JSON endpoints small; the only
	// exception is a full backup restore.
	defaultJSONBodyLimit = 1 << 20
	restoreJSONBodyLimit = 128 << 20
)

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return decodeJSONLimit(w, r, dst, defaultJSONBodyLimit)
}

func decodeJSONLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) error {
	defer func() { _ = r.Body.Close() }()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	if err := dec.Decode(dst); err != nil {
		return &domain.ValidationError{Field: "body", Code: "invalid_json", Detail: err.Error()}
	}
	return nil
}

// parseIfMatch reads a quoted ETag-style version header.
func parseIfMatch(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.Header.Get("If-Match"))
	if raw == "" {
		return 0, &domain.ValidationError{Field: "If-Match", Code: "precondition_required"}
	}
	raw = strings.TrimPrefix(raw, "W/")
	raw = strings.Trim(raw, `"`)
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 1 {
		return 0, &domain.ValidationError{Field: "If-Match", Code: "invalid_version"}
	}
	return v, nil
}

func setVersionHeader(w http.ResponseWriter, version int64) {
	w.Header().Set("ETag", fmt.Sprintf(`"%d"`, version))
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1") || isPublicAPI(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		header := r.Header.Get("Authorization")
		token := strings.TrimPrefix(header, "Bearer ")
		if token == "" {
			writeProblem(w, r, http.StatusUnauthorized, "unauthorized", "missing bearer token", nil)
			return
		}
		// API_TOKEN is a legacy bootstrap credential for scripts and migrations.
		// It is disabled when the environment variable is empty.
		if s.token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.token)) == 1 {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey,
				principal{
					ID: "bootstrap", UserID: "", Role: "admin", Admin: true,
					LedgerID: "ledger_default",
				})))
			return
		}
		user, sessionID, err := s.store.ValidateSession(r.Context(), auth.HashToken(token), time.Now().UTC())
		if err != nil {
			// Automation tokens created in API token management remain valid.
			if tokenID, ledgerID, scope, tokenErr := s.store.ResolveAPIToken(r.Context(), token); tokenErr == nil {
				next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey,
					principal{
						ID: tokenID, Role: "user", Admin: scope == "admin",
						LedgerID: ledgerID,
					})))
				return
			}
			var conflict *domain.ConflictError
			if errors.As(err, &conflict) && conflict.Code == "account_disabled" {
				writeProblem(w, r, http.StatusForbidden, "account_disabled",
					"account is disabled", nil)
				return
			}
			writeProblem(w, r, http.StatusUnauthorized, "unauthorized",
				"invalid or expired session", nil)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey,
			principal{
				ID: user.ID, UserID: user.ID, Role: user.Role,
				Admin: user.Role == "admin", LedgerID: user.LedgerID,
				SessionID: sessionID,
			})))
	})
}

// isPublicAPI lists the only endpoints reachable without a bearer credential.
func isPublicAPI(path string) bool {
	switch path {
	case "/api/v1/healthz",
		"/api/v1/setup/status",
		"/api/v1/setup",
		"/api/v1/auth/login",
		"/api/v1/auth/register",
		"/api/v1/auth/forgot",
		"/api/v1/auth/reset":
		return true
	default:
		return false
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func principalOf(ctx context.Context) principal {
	if p, ok := ctx.Value(principalKey).(principal); ok {
		return p
	}
	return principal{}
}

func (s *Server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.limiter == nil || r.URL.Path == "/api/v1/healthz" ||
			!strings.HasPrefix(r.URL.Path, "/api/v1") {
			next.ServeHTTP(w, r)
			return
		}
		key := principalOf(r.Context()).ID
		if key == "" {
			key = r.RemoteAddr
		}
		ok, remaining, reset := s.limiter.Allow(key, time.Now())
		w.Header().Set("RateLimit-Limit", strconv.Itoa(s.rateLimitValue))
		w.Header().Set("RateLimit-Remaining", strconv.Itoa(remaining))
		w.Header().Set("RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(time.Until(reset).Seconds())+1))
			writeProblem(w, r, http.StatusTooManyRequests, "rate_limited", "too many requests", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) common(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := newRequestID()
		ctx := context.WithValue(r.Context(), requestIDKey, rid)
		w.Header().Set("X-Request-Id", rid)
		start := time.Now()

		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("request_id=%s panic: %v", rid, rec)
				writeProblem(w, r.WithContext(ctx),
					http.StatusInternalServerError, "internal_error", "internal error", nil)
			}
			log.Printf("request_id=%s %s %s %s", rid, r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

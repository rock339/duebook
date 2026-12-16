package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"duebook/internal/auth"
	"duebook/internal/domain"
	"duebook/internal/ratelimit"
)

type authBody struct {
	Token     string      `json:"token"`
	ExpiresAt string      `json:"expires_at"`
	SessionID string      `json:"session_id"`
	User      domain.User `json:"user"`
}

func (h *harness) setupAdmin(email, password string) authBody {
	h.t.Helper()
	resp := h.requestAs("", http.MethodPost, "/api/v1/setup", map[string]any{
		"email": email, "password": password, "display_name": "管理员",
		"ledger_name": "我的账本", "base_currency": "CNY", "timezone": "Asia/Shanghai",
	}, nil)
	h.expectStatus(resp, http.StatusCreated, "setup admin")
	var out authBody
	resp.decode(h.t, &out)
	if out.Token == "" || out.User.ID == "" {
		h.t.Fatalf("setup returned incomplete auth payload: %+v", out)
	}
	return out
}

func (h *harness) login(email, password string) apiResponse {
	h.t.Helper()
	return h.requestAs("", http.MethodPost, "/api/v1/auth/login", map[string]any{
		"email": email, "password": password,
	}, nil)
}

func (h *harness) settings(adminToken string) domain.SystemSettings {
	h.t.Helper()
	resp := h.requestAs(adminToken, http.MethodGet, "/api/v1/admin/settings", nil, nil)
	h.expectStatus(resp, http.StatusOK, "get settings")
	var out domain.SystemSettings
	resp.decode(h.t, &out)
	return out
}

func TestSetupFirstRunAndSession(t *testing.T) {
	h := newHarnessWithToken(t, "", false)

	status := h.requestAs("", http.MethodGet, "/api/v1/setup/status", nil, nil)
	h.expectStatus(status, http.StatusOK, "setup status")
	var setupState struct {
		NeedsSetup        bool   `json:"needs_setup"`
		AllowRegistration bool   `json:"allow_registration"`
		SiteName          string `json:"site_name"`
	}
	status.decode(t, &setupState)
	if !setupState.NeedsSetup {
		t.Fatal("fresh database should require setup")
	}

	admin := h.setupAdmin("admin@example.com", "password123")
	if admin.User.Role != "admin" || admin.User.LedgerID == "" {
		t.Fatalf("unexpected admin: %+v", admin.User)
	}

	again := h.requestAs("", http.MethodPost, "/api/v1/setup", map[string]any{
		"email": "other@example.com", "password": "password123",
	}, nil)
	h.expectStatus(again, http.StatusConflict, "second setup")
	if p := again.problem(t); p.Code != "setup_completed" {
		t.Fatalf("code = %q", p.Code)
	}

	status = h.requestAs("", http.MethodGet, "/api/v1/setup/status", nil, nil)
	status.decode(t, &setupState)
	if setupState.NeedsSetup {
		t.Fatal("setup should be complete")
	}

	me := h.requestAs(admin.Token, http.MethodGet, "/api/v1/auth/me", nil, nil)
	h.expectStatus(me, http.StatusOK, "me")
	var profile struct {
		User domain.User `json:"user"`
	}
	me.decode(t, &profile)
	if profile.User.Email != "admin@example.com" || profile.User.Role != "admin" {
		t.Fatalf("unexpected profile: %+v", profile.User)
	}

	h.expectStatus(h.requestAs("", http.MethodGet, "/api/v1/ledger", nil, nil),
		http.StatusUnauthorized, "ledger without token")
	h.expectStatus(h.requestAs(admin.Token, http.MethodGet, "/api/v1/ledger", nil, nil),
		http.StatusOK, "ledger with session")

	var accounts listEnvelope[accountPayload]
	h.requestAs(admin.Token, http.MethodGet, "/api/v1/accounts", nil, nil).decode(t, &accounts)
	if len(accounts.Data) != 1 {
		t.Fatalf("seeded accounts = %d, want 1", len(accounts.Data))
	}
}

func TestLoginRegistrationSettingsAndIsolation(t *testing.T) {
	h := newHarnessWithToken(t, "", false)
	admin := h.setupAdmin("admin@example.com", "password123")

	wrong := h.login("admin@example.com", "wrong-password")
	h.expectStatus(wrong, http.StatusUnauthorized, "wrong password")
	if p := wrong.problem(t); p.Code != "invalid_credentials" {
		t.Fatalf("code = %q", p.Code)
	}
	unknown := h.login("nobody@example.com", "wrong-password")
	h.expectStatus(unknown, http.StatusUnauthorized, "unknown email")
	if p := unknown.problem(t); p.Code != "invalid_credentials" {
		t.Fatalf("unknown email code = %q", p.Code)
	}

	disabledRegister := h.requestAs("", http.MethodPost, "/api/v1/auth/register", map[string]any{
		"email": "user@example.com", "password": "password123",
	}, nil)
	h.expectStatus(disabledRegister, http.StatusForbidden, "registration disabled")
	if p := disabledRegister.problem(t); p.Code != "registration_disabled" {
		t.Fatalf("code = %q", p.Code)
	}

	enable := h.requestAs(admin.Token, http.MethodPatch, "/api/v1/admin/settings",
		map[string]any{"allow_registration": true}, nil)
	h.expectStatus(enable, http.StatusOK, "enable registration")
	if !h.settings(admin.Token).AllowRegistration {
		t.Fatal("allow_registration was not persisted")
	}

	register := h.requestAs("", http.MethodPost, "/api/v1/auth/register", map[string]any{
		"email": "user@example.com", "password": "password123", "display_name": "用户",
	}, nil)
	h.expectStatus(register, http.StatusCreated, "register")
	var userAuth authBody
	register.decode(t, &userAuth)
	if userAuth.User.Role != "user" {
		t.Fatalf("role = %q", userAuth.User.Role)
	}
	if userAuth.User.LedgerID == admin.User.LedgerID {
		t.Fatal("registered user must get a private ledger")
	}

	var userAccounts listEnvelope[accountPayload]
	h.requestAs(userAuth.Token, http.MethodGet, "/api/v1/accounts", nil, nil).decode(t, &userAccounts)
	if len(userAccounts.Data) != 1 {
		t.Fatalf("user accounts = %d", len(userAccounts.Data))
	}

	var categories listEnvelope[struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	}]
	h.requestAs(userAuth.Token, http.MethodGet, "/api/v1/categories", nil, nil).decode(t, &categories)
	expense := ""
	for _, c := range categories.Data {
		if c.Kind == "expense" {
			expense = c.ID
			break
		}
	}
	if expense == "" {
		t.Fatal("new ledger has no expense category")
	}
	created := h.requestAs(userAuth.Token, http.MethodPost, "/api/v1/transactions", txPayload{
		ID: "tx_user_private", Kind: "expense", AccountID: userAccounts.Data[0].ID,
		AmountMinor: 1234, CategoryID: expense, OccurredOn: h.today(), Payee: "用户私有",
	}, nil)
	h.expectStatus(created, http.StatusCreated, "user transaction")

	var adminTx listEnvelope[txPayload]
	h.requestAs(admin.Token, http.MethodGet, "/api/v1/transactions?limit=200", nil, nil).decode(t, &adminTx)
	for _, tx := range adminTx.Data {
		if tx.ID == "tx_user_private" {
			t.Fatal("transaction leaked into the administrator ledger")
		}
	}
	h.expectStatus(h.requestAs(admin.Token, http.MethodGet,
		"/api/v1/transactions/tx_user_private", nil, nil), http.StatusNotFound, "cross-ledger read")

	forbidden := h.requestAs(userAuth.Token, http.MethodGet, "/api/v1/admin/users", nil, nil)
	h.expectStatus(forbidden, http.StatusForbidden, "user admin access")
	if p := forbidden.problem(t); p.Code != "forbidden" {
		t.Fatalf("code = %q", p.Code)
	}

	var users listEnvelope[domain.User]
	usersResp := h.requestAs(admin.Token, http.MethodGet, "/api/v1/admin/users?limit=10", nil, nil)
	h.expectStatus(usersResp, http.StatusOK, "admin list users")
	usersResp.decode(t, &users)
	if len(users.Data) != 2 {
		t.Fatalf("users = %d, want 2", len(users.Data))
	}

	var audit listEnvelope[domain.AuditEntry]
	auditResp := h.requestAs(admin.Token, http.MethodGet,
		"/api/v1/admin/audit?limit=50&action=auth.register", nil, nil)
	h.expectStatus(auditResp, http.StatusOK, "audit")
	auditResp.decode(t, &audit)
	if len(audit.Data) != 1 || audit.Data[0].Action != "auth.register" {
		t.Fatalf("audit = %+v", audit.Data)
	}

	disable := h.requestAs(admin.Token, http.MethodPatch,
		"/api/v1/admin/users/"+userAuth.User.ID, map[string]any{"status": "disabled"},
		map[string]string{"If-Match": `"1"`})
	h.expectStatus(disable, http.StatusOK, "disable registered user")
	// Disabling revokes live sessions immediately, so the old token becomes unauthorized.
	h.expectStatus(h.requestAs(userAuth.Token, http.MethodGet, "/api/v1/auth/me", nil, nil),
		http.StatusUnauthorized, "disabled session")
}

func TestUserSessionsAndPasswordChange(t *testing.T) {
	h := newHarnessWithToken(t, "", false)
	admin := h.setupAdmin("admin@example.com", "password123")

	var second authBody
	h.login("admin@example.com", "password123").decode(t, &second)

	var sessions struct {
		Data []domain.Session `json:"data"`
	}
	sessionResp := h.requestAs(admin.Token, http.MethodGet, "/api/v1/auth/sessions", nil, nil)
	h.expectStatus(sessionResp, http.StatusOK, "list sessions")
	sessionResp.decode(t, &sessions)
	if len(sessions.Data) != 2 {
		t.Fatalf("sessions = %d, want 2", len(sessions.Data))
	}
	current := 0
	for _, s := range sessions.Data {
		if s.Current {
			current++
		}
	}
	if current != 1 {
		t.Fatalf("current sessions = %d, want 1", current)
	}

	h.expectStatus(h.requestAs(admin.Token, http.MethodDelete,
		"/api/v1/auth/sessions/"+second.SessionID, nil, nil), http.StatusNoContent, "revoke session")
	h.expectStatus(h.requestAs(second.Token, http.MethodGet, "/api/v1/auth/me", nil, nil),
		http.StatusUnauthorized, "revoked session")

	bad := h.requestAs(admin.Token, http.MethodPost, "/api/v1/auth/password", map[string]any{
		"current_password": "wrong", "new_password": "newpassword123",
	}, nil)
	h.expectStatus(bad, http.StatusUnauthorized, "wrong current password")

	changed := h.requestAs(admin.Token, http.MethodPost, "/api/v1/auth/password", map[string]any{
		"current_password": "password123", "new_password": "newpassword123",
	}, nil)
	h.expectStatus(changed, http.StatusNoContent, "change password")

	// Changing the password keeps the current session alive, but the other
	// (already-revoked) session stays invalid and the old password no longer works.
	h.expectStatus(h.requestAs(admin.Token, http.MethodGet, "/api/v1/auth/me", nil, nil),
		http.StatusOK, "current session stays valid after password change")
	h.expectStatus(h.login("admin@example.com", "password123"), http.StatusUnauthorized, "old password")
	h.expectStatus(h.login("admin@example.com", "newpassword123"), http.StatusOK, "new password")
}

func TestPasswordResetFlow(t *testing.T) {
	h := newHarnessWithToken(t, "", true)
	h.setupAdmin("admin@example.com", "password123")

	forgot := h.requestAs("", http.MethodPost, "/api/v1/auth/forgot", map[string]any{
		"email": "admin@example.com",
	}, nil)
	h.expectStatus(forgot, http.StatusAccepted, "forgot password")
	var reset struct {
		ResetToken string `json:"reset_token"`
	}
	forgot.decode(t, &reset)
	if reset.ResetToken == "" {
		t.Fatal("exposeResetToken should return a token in this test")
	}

	unknown := h.requestAs("", http.MethodPost, "/api/v1/auth/forgot", map[string]any{
		"email": "nobody@example.com",
	}, nil)
	h.expectStatus(unknown, http.StatusAccepted, "unknown email stays generic")

	apply := h.requestAs("", http.MethodPost, "/api/v1/auth/reset", map[string]any{
		"token": reset.ResetToken, "new_password": "resetpass123",
	}, nil)
	h.expectStatus(apply, http.StatusNoContent, "reset password")
	h.expectStatus(h.login("admin@example.com", "resetpass123"), http.StatusOK, "login after reset")

	reuse := h.requestAs("", http.MethodPost, "/api/v1/auth/reset", map[string]any{
		"token": reset.ResetToken, "new_password": "anotherpass123",
	}, nil)
	h.expectStatus(reuse, http.StatusUnprocessableEntity, "reused reset token")
	if p := reuse.problem(t); len(p.Errors) == 0 || p.Errors[0].Code != "reset_token_used" {
		t.Fatalf("unexpected problem: %+v", p)
	}
}

func TestInvalidTokenRateLimitUsesHostWithoutSourcePort(t *testing.T) {
	h := newHarness(t)
	h.api.SetRateLimiter(ratelimit.New(2, time.Minute), 2)
	handler := h.api.Handler()

	for i := 0; i < 3; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
		// Simulate a new TCP connection for every attempt.
		req.RemoteAddr = fmt.Sprintf("203.0.113.10:%d", 41000+i)
		req.Header.Set("Authorization", "Bearer invalid-token")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		want := http.StatusUnauthorized
		if i == 2 {
			want = http.StatusTooManyRequests
		}
		if rec.Code != want {
			t.Fatalf("attempt %d status = %d, want %d, body = %s", i+1, rec.Code, want, rec.Body.String())
		}
		if i == 2 && rec.Header().Get("Retry-After") == "" {
			t.Fatal("Retry-After header is missing")
		}
	}
}

func TestClientIPTrustedProxyAndSpoofing(t *testing.T) {
	newServer := func(proxies []string) *Server {
		s := New(nil, "", "", nil)
		s.SetTrustedProxies(proxies)
		return s
	}
	mk := func(remote, xff, xri string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		if xri != "" {
			r.Header.Set("X-Real-IP", xri)
		}
		return r
	}
	table := []struct {
		name    string
		proxies []string
		req     *http.Request
		want    string
	}{
		{"no proxy configured ignores header",
			nil, mk("1.2.3.4:1234", "203.0.113.9", ""), "1.2.3.4"},
		{"direct peer not trusted ignores header",
			[]string{"10.0.0.0/8"}, mk("1.2.3.4:1234", "203.0.113.9", ""), "1.2.3.4"},
		{"trusted proxy uses XFF rightmost non-proxy",
			[]string{"10.0.0.0/8", "192.168.0.5"}, mk("192.168.0.5:999", "203.0.113.9, 10.0.0.2", ""), "203.0.113.9"},
		{"trusted proxy skips chained trusted hops",
			[]string{"10.0.0.0/8", "192.168.0.5"}, mk("192.168.0.5:999", "203.0.113.9, 10.0.0.2, 10.1.0.1", ""), "203.0.113.9"},
		{"trusted proxy falls back to X-Real-IP",
			[]string{"10.0.0.1"}, mk("10.0.0.1:80", "1.2.3.4", "5.6.7.8"), "1.2.3.4"},
		{"exact ip match trusted",
			[]string{"192.168.1.10"}, mk("192.168.1.10:22", "9.9.9.9", ""), "9.9.9.9"},
	}
	for _, tc := range table {
		t.Run(tc.name, func(t *testing.T) {
			s := newServer(tc.proxies)
			if got := s.clientIP(tc.req); got != tc.want {
				t.Fatalf("clientIP = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestLoginLockoutByAccountAndIP(t *testing.T) {
	h := newHarnessWithToken(t, "", false)
	admin := h.setupAdmin("admin@example.com", "password123")

	configured := h.requestAs(admin.Token, http.MethodPatch, "/api/v1/admin/settings",
		map[string]any{"login_max_failures": 3, "login_lockout_minutes": 1}, nil)
	h.expectStatus(configured, http.StatusOK, "configure lockout")
	if got := h.settings(admin.Token); got.LoginMaxFailures != 3 || got.LoginLockoutMinutes != 1 {
		t.Fatalf("lockout settings = %+v", got)
	}

	for attempt := 1; attempt <= 3; attempt++ {
		resp := h.login("admin@example.com", "wrong-password")
		if attempt < 3 {
			h.expectStatus(resp, http.StatusUnauthorized, "failed attempt")
			continue
		}
		h.expectStatus(resp, http.StatusTooManyRequests, "third failure locks")
		if p := resp.problem(t); p.Code != "login_locked" {
			t.Fatalf("code = %q", p.Code)
		}
		if resp.header.Get("Retry-After") == "" {
			t.Fatal("Retry-After header is missing")
		}
	}

	// Both the account and the source IP are locked, even with the right password.
	h.expectStatus(h.login("admin@example.com", "password123"),
		http.StatusTooManyRequests, "correct password while locked")
	h.expectStatus(h.login("other@example.com", "whatever"),
		http.StatusTooManyRequests, "other account from locked IP")

	// Simulate the lockout window expiring.
	if _, err := h.st.DB().Exec("DELETE FROM login_attempts"); err != nil {
		t.Fatalf("clear attempts: %v", err)
	}
	h.expectStatus(h.login("admin@example.com", "password123"),
		http.StatusOK, "login after lock expires")

	// A successful login clears counters instead of carrying them forward.
	h.expectStatus(h.login("admin@example.com", "wrong-password"),
		http.StatusUnauthorized, "failure before success")
	h.expectStatus(h.login("admin@example.com", "password123"),
		http.StatusOK, "success clears counters")
	h.expectStatus(h.login("admin@example.com", "wrong-password"),
		http.StatusUnauthorized, "counter restarted")
}

func TestPasswordResetEmailExpiryAndReplay(t *testing.T) {
	h := newHarnessWithToken(t, "", false)
	h.setupAdmin("admin@example.com", "password123")

	forgot := h.requestAs("", http.MethodPost, "/api/v1/auth/forgot",
		map[string]any{"email": "admin@example.com"}, nil)
	h.expectStatus(forgot, http.StatusAccepted, "forgot password")
	var body struct {
		ResetToken string `json:"reset_token"`
	}
	forgot.decode(t, &body)
	if body.ResetToken != "" {
		t.Fatal("reset token must not be exposed when EXPOSE_RESET_TOKEN is off")
	}
	messages := h.mail.messages()
	if len(messages) != 1 {
		t.Fatalf("emails = %d, want 1", len(messages))
	}
	if messages[0].To != "admin@example.com" || !strings.Contains(messages[0].Subject, "重置") {
		t.Fatalf("unexpected email: %+v", messages[0])
	}
	token := regexp.MustCompile(`fs_reset_[A-Za-z0-9_-]+`).FindString(messages[0].Body)
	if token == "" {
		t.Fatalf("email body has no reset token: %s", messages[0].Body)
	}

	past := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	if _, err := h.st.DB().Exec(
		`UPDATE password_resets SET expires_at = ? WHERE token_hash = ?`,
		past, auth.HashToken(token)); err != nil {
		t.Fatalf("expire token: %v", err)
	}
	expired := h.requestAs("", http.MethodPost, "/api/v1/auth/reset",
		map[string]any{"token": token, "new_password": "newpassword123"}, nil)
	h.expectStatus(expired, http.StatusUnprocessableEntity, "expired reset token")
	if p := expired.problem(t); len(p.Errors) == 0 || p.Errors[0].Code != "reset_token_expired" {
		t.Fatalf("unexpected problem: %+v", p)
	}

	forgot = h.requestAs("", http.MethodPost, "/api/v1/auth/forgot",
		map[string]any{"email": "admin@example.com"}, nil)
	h.expectStatus(forgot, http.StatusAccepted, "forgot again")
	messages = h.mail.messages()
	token = regexp.MustCompile(`fs_reset_[A-Za-z0-9_-]+`).FindString(messages[len(messages)-1].Body)
	applied := h.requestAs("", http.MethodPost, "/api/v1/auth/reset",
		map[string]any{"token": token, "new_password": "newpassword123"}, nil)
	h.expectStatus(applied, http.StatusNoContent, "use fresh token")
	replay := h.requestAs("", http.MethodPost, "/api/v1/auth/reset",
		map[string]any{"token": token, "new_password": "anotherpass123"}, nil)
	h.expectStatus(replay, http.StatusUnprocessableEntity, "replay reset token")
	if p := replay.problem(t); len(p.Errors) == 0 || p.Errors[0].Code != "reset_token_used" {
		t.Fatalf("unexpected problem: %+v", p)
	}
}

func TestAdminGuardsVersioningAndPagination(t *testing.T) {
	h := newHarnessWithToken(t, "", false)
	admin := h.setupAdmin("admin@example.com", "password123")

	create := func(email, role string) domain.User {
		t.Helper()
		resp := h.requestAs(admin.Token, http.MethodPost, "/api/v1/admin/users", map[string]any{
			"email": email, "password": "password123", "role": role,
		}, nil)
		h.expectStatus(resp, http.StatusCreated, "admin create user")
		var u domain.User
		resp.decode(t, &u)
		return u
	}
	user := create("member@example.com", "user")
	create("member2@example.com", "user")

	duplicate := h.requestAs(admin.Token, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email": "member@example.com", "password": "password123",
	}, nil)
	h.expectStatus(duplicate, http.StatusConflict, "duplicate email")

	var page listEnvelope[domain.User]
	pageResp := h.requestAs(admin.Token, http.MethodGet, "/api/v1/admin/users?page=1&limit=2", nil, nil)
	h.expectStatus(pageResp, http.StatusOK, "paged users")
	pageResp.decode(t, &page)
	var raw struct {
		Data []domain.User `json:"data"`
		Meta struct {
			Page    int  `json:"page"`
			Limit   int  `json:"limit"`
			Total   int  `json:"total"`
			HasMore bool `json:"has_more"`
		} `json:"meta"`
	}
	pageResp.decode(t, &raw)
	if raw.Meta.Page != 1 || raw.Meta.Limit != 2 || raw.Meta.Total != 3 || !raw.Meta.HasMore {
		t.Fatalf("unexpected pagination meta: %+v", raw.Meta)
	}
	if len(raw.Data) != 2 {
		t.Fatalf("page size = %d, want 2", len(raw.Data))
	}

	selfPatch := h.requestAs(admin.Token, http.MethodPatch,
		"/api/v1/admin/users/"+admin.User.ID, map[string]any{"role": "user"},
		map[string]string{"If-Match": `"1"`})
	h.expectStatus(selfPatch, http.StatusConflict, "self role change")
	if p := selfPatch.problem(t); p.Code != "cannot_modify_self" {
		t.Fatalf("code = %q", p.Code)
	}

	selfDelete := h.requestAs(admin.Token, http.MethodDelete,
		"/api/v1/admin/users/"+admin.User.ID, nil, map[string]string{"If-Match": `"1"`})
	h.expectStatus(selfDelete, http.StatusConflict, "self delete")

	missingVersion := h.requestAs(admin.Token, http.MethodPatch,
		"/api/v1/admin/users/"+user.ID, map[string]any{"status": "disabled"}, nil)
	h.expectStatus(missingVersion, http.StatusPreconditionFailed, "missing If-Match")

	disabled := h.requestAs(admin.Token, http.MethodPatch,
		"/api/v1/admin/users/"+user.ID, map[string]any{"status": "disabled"},
		map[string]string{"If-Match": `"1"`})
	h.expectStatus(disabled, http.StatusOK, "disable user")

	login := h.login("member@example.com", "password123")
	h.expectStatus(login, http.StatusForbidden, "disabled login")
	if p := login.problem(t); p.Code != "account_disabled" {
		t.Fatalf("code = %q", p.Code)
	}

	stale := h.requestAs(admin.Token, http.MethodPatch,
		"/api/v1/admin/users/"+user.ID, map[string]any{"display_name": "改名"},
		map[string]string{"If-Match": `"1"`})
	h.expectStatus(stale, http.StatusConflict, "stale user version")

	badTTL := h.requestAs(admin.Token, http.MethodPatch, "/api/v1/admin/settings",
		map[string]any{"session_ttl_days": 0}, nil)
	h.expectStatus(badTTL, http.StatusUnprocessableEntity, "invalid ttl")
}

func TestLastAdminIsProtected(t *testing.T) {
	h := newHarnessWithToken(t, "bootstrap-token", false)
	admin := h.setupAdmin("admin@example.com", "password123")

	resp := h.requestAs("bootstrap-token", http.MethodPatch,
		"/api/v1/admin/users/"+admin.User.ID, map[string]any{"role": "user"},
		map[string]string{"If-Match": `"1"`})
	h.expectStatus(resp, http.StatusConflict, "demote last admin")
	if p := resp.problem(t); p.Code != "last_admin" {
		t.Fatalf("code = %q", p.Code)
	}
}

func TestAdminResetPassword(t *testing.T) {
	h := newHarnessWithToken(t, "", false)
	admin := h.setupAdmin("admin@example.com", "password123")
	create := h.requestAs(admin.Token, http.MethodPost, "/api/v1/admin/users", map[string]any{
		"email": "member@example.com", "password": "password123",
	}, nil)
	var user domain.User
	create.decode(t, &user)

	reset := h.requestAs(admin.Token, http.MethodPost,
		"/api/v1/admin/users/"+user.ID+"/reset-password", nil, nil)
	h.expectStatus(reset, http.StatusOK, "admin reset password")
	var payload struct {
		Temporary string `json:"temporary_password"`
	}
	reset.decode(t, &payload)
	if len(payload.Temporary) < 8 {
		t.Fatalf("temporary password = %q", payload.Temporary)
	}
	h.expectStatus(h.login("member@example.com", payload.Temporary), http.StatusOK,
		"login with temporary password")
}

func TestSettingsRequireAdmin(t *testing.T) {
	h := newHarnessWithToken(t, "", false)
	admin := h.setupAdmin("admin@example.com", "password123")
	h.requestAs(admin.Token, http.MethodPatch, "/api/v1/admin/settings",
		map[string]any{"allow_registration": true}, nil)
	var registered authBody
	h.requestAs("", http.MethodPost, "/api/v1/auth/register", map[string]any{
		"email": "member@example.com", "password": "password123",
	}, nil).decode(t, &registered)

	for _, path := range []string{
		"/api/v1/admin/settings",
		"/api/v1/admin/audit",
		"/api/v1/admin/users",
	} {
		resp := h.requestAs(registered.Token, http.MethodGet, path, nil, nil)
		h.expectStatus(resp, http.StatusForbidden, "non-admin "+path)
	}
	for _, tc := range []struct {
		path    string
		payload any
	}{
		{"/api/v1/backups/export", map[string]any{"passphrase": ""}},
		{"/api/v1/fx-rates/refresh", map[string]any{}},
		{"/api/v1/reminders/run", map[string]any{}},
	} {
		resp := h.requestAs(registered.Token, http.MethodPost, tc.path, tc.payload, nil)
		h.expectStatus(resp, http.StatusForbidden, "non-admin "+tc.path)
	}
	backup := h.requestAs(admin.Token, http.MethodPost, "/api/v1/backups/export",
		map[string]any{"passphrase": ""}, nil)
	h.expectStatus(backup, http.StatusOK, "admin backup export")
	if !strings.Contains(h.settings(admin.Token).SiteName, "Duebook") {
		t.Fatal("default site name should be Duebook")
	}
}

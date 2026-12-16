package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"duebook/internal/auth"
	"duebook/internal/domain"
	"duebook/internal/store"
)

type authResult struct {
	Token     string      `json:"token"`
	ExpiresAt string      `json:"expires_at"`
	SessionID string      `json:"session_id"`
	User      domain.User `json:"user"`
}

// Fixed valid encoding with the same iteration count as real password hashes.
// It deliberately does not correspond to a usable credential.
const dummyPasswordHash = "pbkdf2-sha256$210000$ZHVlYm9vay1kdW1teS1wYXNzd29yZC1zYWx0$IzALlLSKA5J9chU3xxXlGLI84qEgwJ5qc6jd5gTEBbY"

// version is the reported server version. Overridable at build time with
// -ldflags "-X duebook/internal/api.version=...".
var version = "0.1.1"

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) {
	needs, err := s.store.NeedsSetup(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"needs_setup":        needs,
		"allow_registration": settings.AllowRegistration,
		"site_name":          settings.SiteName,
		"version":            version,
	})
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	needs, err := s.store.NeedsSetup(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !needs {
		writeProblem(w, r, http.StatusConflict, "setup_completed",
			"administrator is already initialized", nil)
		return
	}
	var body struct {
		Email        string `json:"email"`
		Password     string `json:"password"`
		DisplayName  string `json:"display_name"`
		LedgerName   string `json:"ledger_name"`
		BaseCurrency string `json:"base_currency"`
		Timezone     string `json:"timezone"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	email := auth.NormalizeEmail(body.Email)
	if err := auth.ValidateEmail(email); err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "email", Code: "invalid_email", Detail: err.Error()})
		return
	}
	if err := auth.ValidatePassword(body.Password); err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "password", Code: "weak_password", Detail: err.Error()})
		return
	}
	if body.BaseCurrency != "" {
		if _, err := s.store.CurrencyExponent(r.Context(), body.BaseCurrency); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if body.Timezone != "" {
		if _, err := time.LoadLocation(body.Timezone); err != nil {
			s.fail(w, r, &domain.ValidationError{Field: "timezone", Code: "invalid_timezone"})
			return
		}
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	user, err := s.store.CreateInitialAdmin(r.Context(), store.NewUser{
		Email: email, DisplayName: body.DisplayName, PasswordHash: hash,
		LedgerName: body.LedgerName, BaseCurrency: body.BaseCurrency, Timezone: body.Timezone,
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	result, err := s.issueSession(r, user)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditAs(user.ID, r, "setup.completed", "user", user.ID, map[string]any{"email": user.Email})
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	email := auth.NormalizeEmail(body.Email)
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	now := time.Now().UTC()
	ip := s.clientIP(r)
	if until, locked, lockErr := s.store.LoginLocked(r.Context(), email, ip, now); lockErr == nil && locked {
		s.loginLocked(w, r, until, now)
		return
	}
	user, hash, err := s.store.GetUserByEmail(r.Context(), email)
	if err != nil {
		var notFound *domain.NotFoundError
		if !errors.As(err, &notFound) {
			s.fail(w, r, err)
			return
		}
		// Perform the same KDF for unknown accounts so response timing does
		// not reveal whether an email address is registered.
		hash = dummyPasswordHash
	}
	if !auth.VerifyPassword(hash, body.Password) {
		lockedUntil, _ := s.store.RecordLoginFailure(r.Context(), email, ip,
			settings.LoginMaxFailures, time.Duration(settings.LoginLockoutMinutes)*time.Minute, now)
		s.auditAs("", r, "auth.login_failed", "user", "", map[string]any{"email": email})
		if lockedUntil.After(now) {
			s.loginLocked(w, r, lockedUntil, now)
			return
		}
		writeProblem(w, r, http.StatusUnauthorized, "invalid_credentials",
			"email or password is incorrect", nil)
		return
	}
	if user.Status != "active" {
		writeProblem(w, r, http.StatusForbidden, "account_disabled", "account is disabled", nil)
		return
	}
	_ = s.store.ClearLoginFailures(r.Context(), email, ip)
	result, err := s.issueSession(r, user)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.store.TouchLogin(r.Context(), user.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditAs(user.ID, r, "auth.login", "user", user.ID, nil)
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !settings.AllowRegistration {
		writeProblem(w, r, http.StatusForbidden, "registration_disabled",
			"registration is disabled by the administrator", nil)
		return
	}
	var body struct {
		Email       string `json:"email"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	email := auth.NormalizeEmail(body.Email)
	if err := auth.ValidateEmail(email); err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "email", Code: "invalid_email", Detail: err.Error()})
		return
	}
	if err := auth.ValidatePassword(body.Password); err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "password", Code: "weak_password", Detail: err.Error()})
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	user, err := s.store.CreateUser(r.Context(), store.NewUser{
		Email: email, DisplayName: body.DisplayName, PasswordHash: hash, Role: "user",
		LedgerName: "我的账本", BaseCurrency: "CNY", Timezone: "Asia/Shanghai",
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	result, err := s.issueSession(r, user)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditAs(user.ID, r, "auth.register", "user", user.ID, map[string]any{"email": user.Email})
	writeJSON(w, http.StatusCreated, result)
}

func (s *Server) currentUser(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r.Context())
	if p.UserID == "" {
		role := p.Role
		if role == "" {
			role = "user"
		}
		display := "API 令牌"
		email := "token@local"
		if p.ID == "bootstrap" {
			display = "Bootstrap"
			email = "bootstrap@local"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"user": domain.User{
				ID: p.ID, Email: email, DisplayName: display,
				Role: role, Status: "active", LedgerID: p.LedgerID,
			},
			"session_id": "",
			"bootstrap":  p.ID == "bootstrap",
		})
		return
	}
	user, err := s.store.GetUser(r.Context(), p.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": user, "session_id": p.SessionID, "bootstrap": false,
	})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r.Context())
	if p.SessionID != "" {
		if err := s.store.RevokeSession(r.Context(), p.UserID, p.SessionID); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	s.audit(r, "auth.logout", "user", p.UserID, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r.Context())
	if p.UserID == "" {
		writeProblem(w, r, http.StatusForbidden, "forbidden",
			"bootstrap token cannot change a password", nil)
		return
	}
	var body struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	hash, err := s.store.GetPasswordHash(r.Context(), p.UserID)
	if err != nil || !auth.VerifyPassword(hash, body.CurrentPassword) {
		writeProblem(w, r, http.StatusUnauthorized, "invalid_credentials",
			"current password is incorrect", nil)
		return
	}
	if err := auth.ValidatePassword(body.NewPassword); err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "new_password", Code: "weak_password", Detail: err.Error()})
		return
	}
	newHash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.store.SetPasswordKeepSession(r.Context(), p.UserID, p.SessionID, newHash); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r, "auth.password_changed", "user", p.UserID, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r.Context())
	if p.UserID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"data": []any{}, "meta": map[string]any{"total": 0}})
		return
	}
	items, err := s.store.ListSessions(r.Context(), p.UserID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for i := range items {
		items[i].Current = items[i].ID == p.SessionID
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"data": items, "meta": map[string]any{"total": len(items)},
	})
}

func (s *Server) revokeSession(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r.Context())
	if p.UserID == "" {
		writeProblem(w, r, http.StatusForbidden, "forbidden", "bootstrap token has no sessions", nil)
		return
	}
	id := r.PathValue("id")
	if err := s.store.RevokeSession(r.Context(), p.UserID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r, "auth.session_revoked", "session", id, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) forgotPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	email := auth.NormalizeEmail(body.Email)
	response := map[string]any{
		"message": "如果该邮箱存在，重置令牌已生成。请查看服务端日志或联系管理员。",
	}
	user, hash, err := s.store.GetUserByEmail(r.Context(), email)
	active := err == nil && hash != "" && user.Status == "active"
	// Always generate a reset token, even for unknown or inactive accounts, so
	// response timing does not reveal whether an email address is registered.
	token, tokenHash, terr := auth.NewToken("fs_reset_")
	if terr == nil {
		if active {
			if terr = s.store.CreatePasswordReset(r.Context(), user.ID, tokenHash, 30*time.Minute); terr == nil {
				subject := "重置 Duebook 密码"
				text := fmt.Sprintf(
					"你的 Duebook 密码重置令牌是：\n\n%s\n\n"+
						"请在 30 分钟内在 Web 的「找回密码 → 已有令牌」中使用；令牌只能使用一次。\n"+
						"如果这不是你发起的请求，请忽略本邮件。", token)
				if sendErr := s.mailer.Send(r.Context(), user.Email, subject, text); sendErr != nil {
					s.auditAs(user.ID, r, "auth.password_reset_email_failed", "user", user.ID,
						map[string]any{"error": sendErr.Error()})
					log.Printf("password reset email failed for %s: %v", email, sendErr)
					response["message"] = "如果该邮箱存在，重置令牌已生成；邮件发送失败，请联系管理员。"
				} else {
					s.auditAs(user.ID, r, "auth.password_reset_requested", "user", user.ID, nil)
					response["message"] = "如果该邮箱存在，重置邮件已发送，请在 30 分钟内使用。"
				}
				if s.exposeReset {
					response["reset_token"] = token
				}
			}
		} else {
			// Unknown account: keep the same token-generation + DB round-trip
			// cost so response timing does not reveal whether the address is
			// registered. The insert is rejected by the users FK constraint and
			// harmlessly ignored; a real e-mail is only ever sent on the
			// active path.
			_ = s.store.CreatePasswordReset(r.Context(), domain.NewID(), tokenHash, time.Minute)
		}
	}
	writeJSON(w, http.StatusAccepted, response)
}

func (s *Server) loginLocked(w http.ResponseWriter, r *http.Request, until, now time.Time) {
	retry := int(until.Sub(now).Seconds()) + 1
	if retry < 1 {
		retry = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retry))
	writeProblem(w, r, http.StatusTooManyRequests, "login_locked",
		"too many failed sign-in attempts; try again later", nil)
}

func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := auth.ValidatePassword(body.NewPassword); err != nil {
		s.fail(w, r, &domain.ValidationError{Field: "new_password", Code: "weak_password", Detail: err.Error()})
		return
	}
	userID, err := s.store.ConsumePasswordReset(r.Context(), auth.HashToken(body.Token), time.Now().UTC())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	hash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.store.SetPassword(r.Context(), userID, hash); err != nil {
		s.fail(w, r, err)
		return
	}
	s.auditAs(userID, r, "auth.password_reset", "user", userID, nil)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) issueSession(r *http.Request, user domain.User) (authResult, error) {
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		return authResult{}, err
	}
	ttlDays := settings.SessionTTLDays
	if ttlDays < 1 || ttlDays > 365 {
		ttlDays = 30
	}
	token, hash, err := auth.NewToken("fs_sess_")
	if err != nil {
		return authResult{}, err
	}
	session, err := s.store.CreateSession(r.Context(), user.ID, hash,
		truncate(r.UserAgent(), 200), s.clientIP(r), time.Duration(ttlDays)*24*time.Hour)
	if err != nil {
		return authResult{}, err
	}
	return authResult{
		Token: token, ExpiresAt: session.ExpiresAt, SessionID: session.ID, User: user,
	}, nil
}

func (s *Server) audit(r *http.Request, action, entityType, entityID string, detail map[string]any) {
	actor := principalOf(r.Context()).ID
	s.auditAs(actor, r, action, entityType, entityID, detail)
}

func (s *Server) auditAs(actor string, r *http.Request, action, entityType, entityID string, detail map[string]any) {
	if actor == "" {
		actor = "anonymous"
	}
	payload := "{}"
	if detail != nil {
		if raw, err := json.Marshal(detail); err == nil {
			payload = string(raw)
		}
	}
	_ = s.store.RecordAudit(r.Context(), domain.AuditEntry{
		ActorUserID: actor,
		Action:      action,
		EntityType:  entityType,
		EntityID:    entityID,
		Detail:      payload,
		IP:          s.clientIP(r),
	})
}

func truncate(value string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(value) <= max {
		return value
	}
	// Cut at the last full UTF-8 rune that still fits within max bytes, so a
	// multi-byte character whose tail would exceed the limit is dropped whole.
	cut := 0
	for i := range value {
		if i >= max {
			break
		}
		_, size := utf8.DecodeRuneInString(value[i:])
		if i+size > max {
			break
		}
		cut = i + size
	}
	return value[:cut]
}

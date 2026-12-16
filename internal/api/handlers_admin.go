package api

import (
	"net/http"
	"strconv"
	"strings"

	"finance-suite/internal/auth"
	"finance-suite/internal/domain"
	"finance-suite/internal/store"
)

func (s *Server) adminListUsers(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	page, limit := pageParams(r)
	items, total, err := s.store.ListUsers(r.Context(), page, limit, r.URL.Query().Get("q"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writePage(w, items, total, page, limit)
}

func (s *Server) adminCreateUser(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Email       string `json:"email"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
		Role        string `json:"role"`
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
	role := body.Role
	if role == "" {
		role = "user"
	}
	if role != "admin" && role != "user" {
		s.fail(w, r, &domain.ValidationError{Field: "role", Code: "invalid_role"})
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	user, err := s.store.CreateUser(r.Context(), store.NewUser{
		Email: email, DisplayName: body.DisplayName, PasswordHash: hash, Role: role,
		LedgerName: "我的账本", BaseCurrency: "CNY", Timezone: "Asia/Shanghai",
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r, "admin.user_created", "user", user.ID,
		map[string]any{"email": user.Email, "role": user.Role})
	writeJSON(w, http.StatusCreated, user)
}

func (s *Server) adminUpdateUser(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	target, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var body struct {
		DisplayName string `json:"display_name"`
		Role        string `json:"role"`
		Status      string `json:"status"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	displayName := body.DisplayName
	if strings.TrimSpace(displayName) == "" {
		displayName = target.DisplayName
	}
	role := body.Role
	if role == "" {
		role = target.Role
	}
	status := body.Status
	if status == "" {
		status = target.Status
	}
	if role != "admin" && role != "user" {
		s.fail(w, r, &domain.ValidationError{Field: "role", Code: "invalid_role"})
		return
	}
	if status != "active" && status != "disabled" {
		s.fail(w, r, &domain.ValidationError{Field: "status", Code: "invalid_status"})
		return
	}
	if principalOf(r.Context()).UserID == id && (role != target.Role || status != target.Status) {
		writeProblem(w, r, http.StatusConflict, "cannot_modify_self",
			"you cannot change your own role or status", nil)
		return
	}
	if target.Role == "admin" && target.Status == "active" &&
		(role != "admin" || status != "active") {
		if err := s.guardLastAdmin(r); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	updated, err := s.store.UpdateUserAdmin(r.Context(), id, displayName, role, status, version)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setVersionHeader(w, updated.Version)
	s.audit(r, "admin.user_updated", "user", id,
		map[string]any{"role": updated.Role, "status": updated.Status})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) adminDeleteUser(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	version, ok := s.ifMatch(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	target, err := s.store.GetUser(r.Context(), id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if principalOf(r.Context()).UserID == id {
		writeProblem(w, r, http.StatusConflict, "cannot_delete_self",
			"you cannot delete your own account", nil)
		return
	}
	if target.Role == "admin" && target.Status == "active" {
		if err := s.guardLastAdmin(r); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if err := s.store.DeleteUser(r.Context(), id, version); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r, "admin.user_deleted", "user", id, map[string]any{"email": target.Email})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) adminResetPassword(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id := r.PathValue("id")
	if _, err := s.store.GetUser(r.Context(), id); err != nil {
		s.fail(w, r, err)
		return
	}
	password, err := auth.TemporaryPassword()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.store.SetPassword(r.Context(), id, hash); err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r, "admin.password_reset", "user", id, nil)
	writeJSON(w, http.StatusOK, map[string]any{
		"temporary_password": password,
		"message":            "请把临时密码交给用户，并要求其登录后立即修改。",
	})
}

func (s *Server) adminGetSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	settings, err := s.store.GetSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) adminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		SiteName            *string `json:"site_name"`
		AllowRegistration   *bool   `json:"allow_registration"`
		SessionTTLDays      *int    `json:"session_ttl_days"`
		LoginMaxFailures    *int    `json:"login_max_failures"`
		LoginLockoutMinutes *int    `json:"login_lockout_minutes"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		s.fail(w, r, err)
		return
	}
	current, err := s.store.GetSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if body.SiteName != nil {
		current.SiteName = strings.TrimSpace(*body.SiteName)
	}
	if body.AllowRegistration != nil {
		current.AllowRegistration = *body.AllowRegistration
	}
	if body.SessionTTLDays != nil {
		current.SessionTTLDays = *body.SessionTTLDays
	}
	if body.LoginMaxFailures != nil {
		current.LoginMaxFailures = *body.LoginMaxFailures
	}
	if body.LoginLockoutMinutes != nil {
		current.LoginLockoutMinutes = *body.LoginLockoutMinutes
	}
	if err := s.store.UpdateSettings(r.Context(), current, principalOf(r.Context()).ID); err != nil {
		s.fail(w, r, err)
		return
	}
	updated, err := s.store.GetSettings(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.audit(r, "admin.settings_updated", "settings", "system", map[string]any{
		"site_name":             updated.SiteName,
		"allow_registration":    updated.AllowRegistration,
		"session_ttl_days":      updated.SessionTTLDays,
		"login_max_failures":    updated.LoginMaxFailures,
		"login_lockout_minutes": updated.LoginLockoutMinutes,
	})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) adminListAudit(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	page, limit := pageParams(r)
	items, total, err := s.store.ListAudit(r.Context(), page, limit,
		r.URL.Query().Get("action"), r.URL.Query().Get("q"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writePage(w, items, total, page, limit)
}

func (s *Server) guardLastAdmin(r *http.Request) error {
	count, err := s.store.CountActiveAdmins(r.Context())
	if err != nil {
		return err
	}
	if count <= 1 {
		return &domain.ConflictError{Code: "last_admin",
			Message: "at least one active administrator is required"}
	}
	return nil
}

func pageParams(r *http.Request) (int, int) {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	limit, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}

func writePage(w http.ResponseWriter, data any, total, page, limit int) {
	writeJSON(w, http.StatusOK, map[string]any{
		"data": data,
		"meta": map[string]any{
			"page":     page,
			"limit":    limit,
			"total":    total,
			"has_more": page*limit < total,
		},
	})
}

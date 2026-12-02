package opensubsonic

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"soncore/internal/auth"
	"soncore/internal/db"
)

// apiUser is the admin view of an account. Credential material is never
// serialized: the UI only needs identity and flags.
type apiUser struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Admin     bool   `json:"admin"`
	Enabled   bool   `json:"enabled"`
	CreatedAt int64  `json:"createdAt"`
}

func adminUserView(u db.User) apiUser {
	return apiUser{
		ID:        u.ID,
		Username:  u.Username,
		Admin:     u.IsAdmin,
		Enabled:   u.Enabled,
		CreatedAt: u.CreatedAt,
	}
}

// requireAdmin rejects non-admin sessions. Every handler in this file is an
// account-management endpoint, so the check is not optional.
func (h *Handler) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	claims, ok := auth.ClaimsFrom(r.Context())
	if !ok || !claims.Admin {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin only"})
		return false
	}
	return true
}

type createUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Admin    bool   `json:"admin"`
}

type updateUserRequest struct {
	Enabled  *bool   `json:"enabled"`
	Admin    *bool   `json:"admin"`
	Password *string `json:"password"`
}

// validateUsername enforces a shape that survives Subsonic query strings and
// URL paths: no spaces, no control characters, 1-64 characters.
func validateUsername(raw string) (string, string) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", "username is required"
	}
	if len(name) > 64 {
		return "", "username is too long (max 64)"
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", "username must not contain spaces or control characters"
		}
	}
	return name, ""
}

// validatePassword is deliberately simple: length is the only property that
// reliably matters, and a generated password is the recommended path.
func validatePassword(pw string) string {
	if len(pw) < 8 {
		return "password must be at least 8 characters"
	}
	if len(pw) > 512 {
		return "password is too long (max 512)"
	}
	return ""
}

func writeUserError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "user not found"})
	case strings.Contains(err.Error(), "UNIQUE"):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "username already taken"})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
	}
}

// apiListUsers returns every account.
func (h *Handler) apiListUsers(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdmin(w, r) {
		return
	}
	users, err := h.DB.ListUsers(r.Context())
	if err != nil {
		writeUserError(w, err)
		return
	}
	out := make([]apiUser, len(users))
	for i, u := range users {
		out[i] = adminUserView(u)
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

// apiCreateUser creates an account with both credential forms: the Argon2id
// hash for the Web UI and the sealed plaintext for Subsonic token auth.
func (h *Handler) apiCreateUser(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdmin(w, r) {
		return
	}
	if h.Auth.Vault == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "credential vault unavailable"})
		return
	}

	var req createUserRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	username, msg := validateUsername(req.Username)
	if msg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}
	if msg := validatePassword(req.Password); msg != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}

	ctx := r.Context()
	if _, err := h.DB.FindUserByUsername(ctx, username); err == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "username already taken"})
		return
	} else if !errors.Is(err, db.ErrNotFound) {
		writeUserError(w, err)
		return
	}

	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeUserError(w, err)
		return
	}
	sealed, err := h.Auth.Vault.Seal(req.Password)
	if err != nil {
		writeUserError(w, err)
		return
	}

	user := db.User{
		ID:           uuid.NewString(),
		Username:     username,
		PasswordEnc:  sealed,
		PasswordHash: hash,
		IsAdmin:      req.Admin,
		Enabled:      true,
	}
	if err := h.DB.CreateUser(ctx, user); err != nil {
		writeUserError(w, err)
		return
	}
	created, err := h.DB.FindUserByUsername(ctx, username)
	if err != nil {
		writeUserError(w, err)
		return
	}

	h.Log.Info("user created", "by", userID(ctx), "username", username, "admin", req.Admin)

	// Give the new account something in its playlist drawer immediately; the
	// scheduler would otherwise only pick it up on its next pass.
	go func(id string) {
		genCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := h.generateRecommendations(genCtx, id); err != nil {
			h.Log.Warn("recommendations: bootstrap new user", "user", id, "err", err)
		}
	}(created.ID)

	writeJSON(w, http.StatusCreated, map[string]any{"user": adminUserView(*created)})
}

// apiUpdateUser toggles flags and/or resets the password.
func (h *Handler) apiUpdateUser(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdmin(w, r) {
		return
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")

	var req updateUserRequest
	if !decodeJSONBody(w, r, &req) {
		return
	}
	target, err := h.DB.GetUserByID(ctx, id)
	if err != nil {
		writeUserError(w, err)
		return
	}

	self := userID(ctx) == target.ID
	if self {
		if req.Enabled != nil && !*req.Enabled {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "you cannot disable your own account"})
			return
		}
		if req.Admin != nil && !*req.Admin {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "you cannot remove your own admin rights"})
			return
		}
	}

	enabled := target.Enabled
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	admin := target.IsAdmin
	if req.Admin != nil {
		admin = *req.Admin
	}

	// Losing the last enabled admin locks everyone out of this page.
	if target.IsAdmin && target.Enabled && (!admin || !enabled) {
		n, err := h.DB.CountEnabledAdmins(ctx)
		if err != nil {
			writeUserError(w, err)
			return
		}
		if n <= 1 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "that would remove the last enabled admin"})
			return
		}
	}

	if req.Password != nil {
		if msg := validatePassword(*req.Password); msg != "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
			return
		}
		if h.Auth.Vault == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "credential vault unavailable"})
			return
		}
		hash, err := auth.HashPassword(*req.Password)
		if err != nil {
			writeUserError(w, err)
			return
		}
		sealed, err := h.Auth.Vault.Seal(*req.Password)
		if err != nil {
			writeUserError(w, err)
			return
		}
		if err := h.DB.UpdateUserPasswords(ctx, target.ID, sealed, hash); err != nil {
			writeUserError(w, err)
			return
		}
	}

	if enabled != target.Enabled || admin != target.IsAdmin {
		if err := h.DB.SetUserFlags(ctx, target.ID, enabled, admin); err != nil {
			writeUserError(w, err)
			return
		}
	}

	updated, err := h.DB.GetUserByID(ctx, target.ID)
	if err != nil {
		writeUserError(w, err)
		return
	}
	h.Log.Info("user updated", "by", userID(ctx), "username", updated.Username,
		"enabled", updated.Enabled, "admin", updated.IsAdmin, "password_reset", req.Password != nil)
	writeJSON(w, http.StatusOK, map[string]any{"user": adminUserView(*updated)})
}

// apiDeleteUser removes an account and everything it owns (cascades).
func (h *Handler) apiDeleteUser(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdmin(w, r) {
		return
	}
	ctx := r.Context()
	id := chi.URLParam(r, "id")

	if id == userID(ctx) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "you cannot delete your own account"})
		return
	}
	target, err := h.DB.GetUserByID(ctx, id)
	if err != nil {
		writeUserError(w, err)
		return
	}
	if target.IsAdmin && target.Enabled {
		n, err := h.DB.CountEnabledAdmins(ctx)
		if err != nil {
			writeUserError(w, err)
			return
		}
		if n <= 1 {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "that would remove the last enabled admin"})
			return
		}
	}
	if err := h.DB.DeleteUser(ctx, id); err != nil {
		writeUserError(w, err)
		return
	}
	h.Log.Info("user deleted", "by", userID(ctx), "username", target.Username)
	w.WriteHeader(http.StatusNoContent)
}

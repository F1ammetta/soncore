package opensubsonic

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"soncore/internal/auth"
	"soncore/internal/db"
)

// Subsonic user management and chat. The Web UI uses /api/users; these are the
// equivalent /rest methods so a stock Subsonic client can manage accounts too.
// All of them share the same invariants: admin role required, passwords stored
// as Argon2id plus the sealed plaintext token auth needs, and never remove the
// last enabled admin.

func (h *Handler) createUser(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	if !p.User.IsAdmin {
		WriteError(w, r, ErrNotAuthorized, "Admin role required", h.Cfg.DefaultFormat)
		return
	}
	if h.Auth.Vault == nil {
		WriteError(w, r, ErrGeneric, "Credential vault unavailable", h.Cfg.DefaultFormat)
		return
	}
	username, msg := validateUsername(q.str("username", ""))
	if msg != "" {
		WriteError(w, r, ErrGeneric, msg, h.Cfg.DefaultFormat)
		return
	}
	password := q.str("password", "")
	if msg := validatePassword(password); msg != "" {
		WriteError(w, r, ErrGeneric, msg, h.Cfg.DefaultFormat)
		return
	}

	ctx := r.Context()
	if _, err := h.DB.FindUserByUsername(ctx, username); err == nil {
		WriteError(w, r, ErrGeneric, "Username already taken", h.Cfg.DefaultFormat)
		return
	} else if !errors.Is(err, db.ErrNotFound) {
		h.fail(w, r, err)
		return
	}

	hash, sealed, err := h.credentials(password)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	user := db.User{
		ID:           uuid.NewString(),
		Username:     username,
		PasswordEnc:  sealed,
		PasswordHash: hash,
		IsAdmin:      q.bool("adminRole", false),
		Enabled:      true,
	}
	if err := h.DB.CreateUser(ctx, user); err != nil {
		h.fail(w, r, err)
		return
	}
	h.Log.Info("user created", "by", p.User.Username, "username", username, "admin", user.IsAdmin)

	// Materialise the new account's playlists immediately, like /api/users.
	h.bg.Add(1)
	go func(id string) {
		defer h.bg.Done()
		genCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if err := h.generateRecommendations(genCtx, id); err != nil {
			h.Log.Warn("recommendations: bootstrap new user", "user", id, "err", err)
		}
	}(user.ID)

	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) updateUser(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	if !p.User.IsAdmin {
		WriteError(w, r, ErrNotAuthorized, "Admin role required", h.Cfg.DefaultFormat)
		return
	}
	username := q.str("username", "")
	if username == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: username", h.Cfg.DefaultFormat)
		return
	}
	ctx := r.Context()
	target, err := h.DB.FindUserByUsername(ctx, username)
	if err != nil {
		h.fail(w, r, err)
		return
	}

	self := strings.EqualFold(target.Username, p.User.Username)
	enabled := target.Enabled
	admin := target.IsAdmin
	if q.str("enabled", "") != "" {
		enabled = q.bool("enabled", enabled)
	}
	if q.str("adminRole", "") != "" {
		admin = q.bool("adminRole", admin)
	}

	if self && (!enabled || !admin) {
		WriteError(w, r, ErrGeneric, "You cannot disable or demote your own account", h.Cfg.DefaultFormat)
		return
	}
	if target.IsAdmin && target.Enabled && (!enabled || !admin) {
		n, err := h.DB.CountEnabledAdmins(ctx)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if n <= 1 {
			WriteError(w, r, ErrGeneric, "That would remove the last enabled admin", h.Cfg.DefaultFormat)
			return
		}
	}

	if password := q.str("password", ""); password != "" {
		if msg := validatePassword(password); msg != "" {
			WriteError(w, r, ErrGeneric, msg, h.Cfg.DefaultFormat)
			return
		}
		hash, sealed, err := h.credentials(password)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if err := h.DB.UpdateUserPasswords(ctx, target.ID, sealed, hash); err != nil {
			h.fail(w, r, err)
			return
		}
	}

	if enabled != target.Enabled || admin != target.IsAdmin {
		if err := h.DB.SetUserFlags(ctx, target.ID, enabled, admin); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	h.Log.Info("user updated", "by", p.User.Username, "username", target.Username,
		"enabled", enabled, "admin", admin)
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) deleteUser(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	if !p.User.IsAdmin {
		WriteError(w, r, ErrNotAuthorized, "Admin role required", h.Cfg.DefaultFormat)
		return
	}
	username := q.str("username", "")
	if username == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: username", h.Cfg.DefaultFormat)
		return
	}
	ctx := r.Context()
	target, err := h.DB.FindUserByUsername(ctx, username)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if target.ID == p.User.ID {
		WriteError(w, r, ErrGeneric, "You cannot delete your own account", h.Cfg.DefaultFormat)
		return
	}
	if target.IsAdmin && target.Enabled {
		n, err := h.DB.CountEnabledAdmins(ctx)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		if n <= 1 {
			WriteError(w, r, ErrGeneric, "That would remove the last enabled admin", h.Cfg.DefaultFormat)
			return
		}
	}
	if err := h.DB.DeleteUser(ctx, target.ID); err != nil {
		h.fail(w, r, err)
		return
	}
	h.Log.Info("user deleted", "by", p.User.Username, "username", target.Username)
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	if h.Auth.Vault == nil {
		WriteError(w, r, ErrGeneric, "Credential vault unavailable", h.Cfg.DefaultFormat)
		return
	}
	username := q.str("username", p.User.Username)
	if !p.User.IsAdmin && !strings.EqualFold(username, p.User.Username) {
		WriteError(w, r, ErrNotAuthorized, "You may only change your own password", h.Cfg.DefaultFormat)
		return
	}
	password := q.str("password", "")
	if msg := validatePassword(password); msg != "" {
		WriteError(w, r, ErrGeneric, msg, h.Cfg.DefaultFormat)
		return
	}
	ctx := r.Context()
	target, err := h.DB.FindUserByUsername(ctx, username)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	hash, sealed, err := h.credentials(password)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.DB.UpdateUserPasswords(ctx, target.ID, sealed, hash); err != nil {
		h.fail(w, r, err)
		return
	}
	h.Log.Info("password changed", "by", p.User.Username, "username", target.Username)
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

// credentials builds both stored forms of a password.
func (h *Handler) credentials(password string) (hash string, sealed []byte, err error) {
	hash, err = auth.HashPassword(password)
	if err != nil {
		return "", nil, err
	}
	sealed, err = h.Auth.Vault.Seal(password)
	if err != nil {
		return "", nil, err
	}
	return hash, sealed, nil
}

// --- Chat ------------------------------------------------------------------

func (h *Handler) addChatMessage(w http.ResponseWriter, r *http.Request, p *auth.Principal, q params) {
	message := strings.TrimSpace(q.str("message", ""))
	if message == "" {
		WriteError(w, r, ErrMissingParameter, "Required parameter is missing: message", h.Cfg.DefaultFormat)
		return
	}
	if len(message) > 4000 {
		message = message[:4000]
	}
	err := h.DB.AddChatMessage(r.Context(), db.ChatMessage{
		ID:        db.NewID("c"),
		UserID:    p.User.ID,
		Message:   message,
		CreatedAt: time.Now().Unix(),
	})
	if err != nil {
		h.fail(w, r, err)
		return
	}
	Write(w, r, NewEnvelope(), h.Cfg.DefaultFormat)
}

func (h *Handler) getChatMessages(w http.ResponseWriter, r *http.Request, _ *auth.Principal, q params) {
	since := q.int64("since", 0)
	if since <= 0 {
		since = time.Now().Add(-5 * time.Minute).Unix()
	}
	messages, err := h.DB.ListChatMessages(r.Context(), since, clampLimit(q.int("count", 20), 200))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := &ChatMessages{Items: make([]ChatMessage, 0, len(messages))}
	for _, m := range messages {
		out.Items = append(out.Items, ChatMessage{
			Username: m.Username,
			Time:     m.CreatedAt * 1000,
			Message:  m.Message,
		})
	}
	env := NewEnvelope()
	env.ChatMessages = out
	Write(w, r, env, h.Cfg.DefaultFormat)
}

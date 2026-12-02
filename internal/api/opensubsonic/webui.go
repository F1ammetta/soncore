package opensubsonic

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"soncore/internal/auth"
)

const sessionCookie = "soncore_session"

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type userView struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Admin    bool   `json:"admin"`
}

// webLogin issues an HttpOnly JWT cookie after verifying an Argon2id password.
func (h *Handler) webLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "application/json") {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid form body"})
			return
		}
		req.Username = r.PostForm.Get("username")
		req.Password = r.PostForm.Get("password")
	}

	if req.Username == "" || req.Password == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "username and password are required"})
		return
	}

	user, err := h.Auth.AuthenticateWeb(r.Context(), req.Username, req.Password)
	if err != nil {
		h.Log.Warn("web login failed", "user", req.Username, "ip", clientIP(r, h.Cfg.TrustProxy))
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}

	token, err := auth.SignJWT(h.Cfg.SecretKey, auth.Claims{
		Sub:   user.ID,
		Name:  user.Username,
		Admin: user.IsAdmin,
	}, h.Cfg.SessionTTL)
	if err != nil {
		h.Log.Error("sign session", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "cannot create session"})
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsSecure(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(h.Cfg.SessionTTL / time.Second),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"user": userView{ID: user.ID, Username: user.Username, Admin: user.IsAdmin},
	})
}

func (h *Handler) webLogout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) webMe(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "not signed in"})
		return
	}
	claims, err := auth.ParseJWT(h.Cfg.SecretKey, cookie.Value)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "session expired"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": userView{ID: claims.Sub, Username: claims.Name, Admin: claims.Admin},
	})
}

func requestIsSecure(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

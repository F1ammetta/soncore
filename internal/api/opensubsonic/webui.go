package opensubsonic

import (
	"encoding/json"
	"net/http"
	"strconv"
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

	// Bound the cost before touching Argon2id. The limiter never reveals
	// whether the username exists: both the lockout and the credential error
	// are generic.
	ip := clientIP(r, h.Cfg.TrustProxy)
	limiter := h.loginLimits()
	key := loginKey(ip, req.Username)
	if wait, ok := limiter.allow(key); !ok {
		seconds := int(wait.Seconds()) + 1
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many attempts; try again later"})
		return
	}
	if !limiter.acquire(r.Context()) {
		w.Header().Set("Retry-After", "5")
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "server busy; try again shortly"})
		return
	}
	defer limiter.release()

	user, err := h.Auth.AuthenticateWeb(r.Context(), req.Username, req.Password)
	if err != nil {
		limiter.fail(key)
		h.Log.Warn("web login failed", "user", req.Username, "ip", ip)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid credentials"})
		return
	}
	limiter.reset(key)

	token, err := auth.SignJWT(h.Cfg.SecretKey, auth.Claims{
		Sub:   user.ID,
		Name:  user.Username,
		Admin: user.IsAdmin,
		Ver:   user.SessionVersion,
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
		Secure:   requestIsSecure(r, h.Cfg.TrustProxy),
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
	// /api/webui/me is mounted outside requireSession for compatibility, so it
	// must repeat the account re-check instead of trusting the token payload.
	user, err := h.DB.GetUserByID(r.Context(), claims.Sub)
	if err != nil || !user.Enabled || user.SessionVersion != claims.Ver {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "session expired"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": userView{ID: user.ID, Username: user.Username, Admin: user.IsAdmin},
	})
}

func requestIsSecure(r *http.Request, trustProxy bool) bool {
	if r.TLS != nil {
		return true
	}
	return trustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

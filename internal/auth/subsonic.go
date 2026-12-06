package auth

import (
	"context"
	"crypto/md5" //nolint:gosec // required by the Subsonic token scheme
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"soncore/internal/db"
)

// Authentication method labels recorded on a Principal (useful for audit logs
// and for the future per-client scoped-key work).
const (
	MethodToken   = "subsonic-token"
	MethodLegacy  = "subsonic-legacy"
	MethodAPIKey  = "api-key"
	MethodBasic   = "basic"
	MethodSession = "session"
)

var (
	// ErrNoCredentials means the request carried no recognizable auth material.
	ErrNoCredentials = errors.New("no credentials supplied")
	// ErrInvalidCredentials means the credentials were present but wrong.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrAccountDisabled is returned for disabled accounts.
	ErrAccountDisabled = errors.New("account disabled")
)

// Principal is an authenticated caller.
type Principal struct {
	User       *db.User
	Method     string
	APIKeyHash string // set for MethodAPIKey, so last_used_at can be touched
}

// Authenticator implements the OpenSubsonic auth surface. It deliberately
// hides the verification mechanics behind one method so future backends
// (OIDC forward-auth, device-scoped keys) can be added without touching
// handlers.
type Authenticator struct {
	DB *db.DB
	// Vault decrypts Subsonic passwords. May be nil in tests that only use
	// API keys or Argon2 hashes.
	Vault *Vault
	// AllowInsecureLegacy permits the plaintext `p=` parameter over cleartext
	// HTTP. Subsonic's `p=` is a plaintext password (hex or raw), so it is
	// only safe behind TLS.
	AllowInsecureLegacy bool
	// TrustProxy makes X-Forwarded-Proto trustworthy. It must stay false when
	// the process is exposed directly, or a client can spoof the header to
	// unlock the legacy p= gate.
	TrustProxy bool
	// Now is injectable for tests.
	Now func() time.Time
}

// requestValues merges the query string with an urlencoded body, because the
// OpenSubsonic formPost extension lets clients POST credentials instead of
// putting them in the URL. ParseForm is idempotent and errors are left for the
// handler to report; a malformed body simply yields the query values.
func requestValues(r *http.Request) url.Values {
	if r.Form == nil {
		_ = r.ParseForm()
	}
	if r.Form != nil {
		return r.Form
	}
	return r.URL.Query()
}

func (a *Authenticator) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Authenticate resolves the caller from (in order): API key, HTTP Basic,
// Subsonic token (`t`+`s`), then legacy `p=`.
func (a *Authenticator) Authenticate(r *http.Request) (*Principal, error) {
	q := requestValues(r)

	// 1. API keys: query param, X-ND-Authorization, or Authorization: Bearer.
	if key := apiKeyFromRequest(r, q); key != "" {
		hash := sha256.Sum256([]byte(key))
		sum := hex.EncodeToString(hash[:])
		user, err := a.DB.FindUserByAPIKeyHash(r.Context(), sum)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return nil, ErrInvalidCredentials
			}
			return nil, err
		}
		if !user.Enabled {
			return nil, ErrAccountDisabled
		}
		_ = a.DB.TouchAPIKey(context.WithoutCancel(r.Context()), sum)
		return &Principal{User: user, Method: MethodAPIKey, APIKeyHash: sum}, nil
	}

	// 2. HTTP Basic (used by some clients and by the Web UI bootstrap).
	if username, password, ok := r.BasicAuth(); ok {
		user, err := a.DB.FindUserByUsername(r.Context(), username)
		if err != nil {
			if errors.Is(err, db.ErrNotFound) {
				return nil, ErrInvalidCredentials
			}
			return nil, err
		}
		if !user.Enabled {
			return nil, ErrAccountDisabled
		}
		okPassword, err := a.checkPassword(user, password)
		if err != nil {
			return nil, err
		}
		if !okPassword {
			return nil, ErrInvalidCredentials
		}
		return &Principal{User: user, Method: MethodBasic}, nil
	}

	// 3. Subsonic credentials.
	username := q.Get("u")
	if username == "" {
		return nil, ErrNoCredentials
	}
	user, err := a.DB.FindUserByUsername(r.Context(), username)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			// Still burn a comparison so user enumeration timing is flat.
			_, _ = md5Hex("x", "xxxxxxxx")
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if !user.Enabled {
		return nil, ErrAccountDisabled
	}

	token, salt := q.Get("t"), q.Get("s")
	if token != "" && salt != "" {
		if len(salt) < 6 || len(salt) > 64 {
			return nil, ErrInvalidCredentials
		}
		plain, err := a.plaintextPassword(user)
		if err != nil {
			return nil, err
		}
		want, err := md5Hex(plain, salt)
		if err != nil {
			return nil, err
		}
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(token)), []byte(want)) != 1 {
			return nil, ErrInvalidCredentials
		}
		return &Principal{User: user, Method: MethodToken}, nil
	}

	if legacy := q.Get("p"); legacy != "" {
		if !a.AllowInsecureLegacy && !requestIsHTTPS(r, a.TrustProxy) {
			return nil, fmt.Errorf("%w: legacy p= requires HTTPS (set SONCORE_ALLOW_INSECURE_LEGACY=true to override)", ErrInvalidCredentials)
		}
		// OpenSubsonic clients send p=enc:<hex>; older ones send bare hex,
		// some send plaintext. Strip the prefix before decoding, otherwise
		// hex.DecodeString fails on the colon and every such login is rejected.
		raw := strings.TrimPrefix(legacy, "enc:")
		candidates := []string{raw, legacy}
		// Subsonic says p= is hex-encoded; try the decoded form as well.
		if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) > 0 {
			candidates = []string{string(decoded), raw, legacy}
		}
		for _, candidate := range candidates {
			ok, err := a.checkPassword(user, candidate)
			if err != nil {
				return nil, err
			}
			if ok {
				return &Principal{User: user, Method: MethodLegacy}, nil
			}
		}
		return nil, ErrInvalidCredentials
	}

	return nil, ErrNoCredentials
}

// AuthenticateWeb verifies a Web UI password (Argon2id only) and returns the
// user. Subsonic-only accounts have no Argon2 hash and cannot log in here.
func (a *Authenticator) AuthenticateWeb(ctx context.Context, username, password string) (*db.User, error) {
	user, err := a.DB.FindUserByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, db.ErrNotFound) {
			// Constant-ish work for unknown users.
			_, _ = VerifyPassword("$argon2id$v=19$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", password)
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	if !user.Enabled {
		return nil, ErrAccountDisabled
	}
	if user.PasswordHash == "" {
		return nil, ErrInvalidCredentials
	}
	ok, err := VerifyPassword(user.PasswordHash, password)
	if err != nil {
		return nil, ErrInvalidCredentials
	}
	if !ok {
		return nil, ErrInvalidCredentials
	}
	return user, nil
}

// checkPassword accepts either an Argon2id hash (preferred) or a sealed
// Subsonic password.
func (a *Authenticator) checkPassword(user *db.User, password string) (bool, error) {
	if user.PasswordHash != "" {
		ok, err := VerifyPassword(user.PasswordHash, password)
		if err == nil {
			return ok, nil
		}
	}
	plain, err := a.plaintextPassword(user)
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare([]byte(plain), []byte(password)) == 1, nil
}

func (a *Authenticator) plaintextPassword(user *db.User) (string, error) {
	if len(user.PasswordEnc) == 0 {
		return "", fmt.Errorf("%w: account has no Subsonic password set", ErrInvalidCredentials)
	}
	if a.Vault == nil {
		return "", errors.New("auth: vault not configured")
	}
	plain, err := a.Vault.Open(user.PasswordEnc)
	if err != nil {
		return "", fmt.Errorf("%w: cannot decrypt stored password", ErrInvalidCredentials)
	}
	return plain, nil
}

func apiKeyFromRequest(r *http.Request, q map[string][]string) string {
	if v := first(q, "apiKey"); v != "" {
		return v
	}
	if v := r.Header.Get("X-ND-Authorization"); v != "" {
		return strings.TrimSpace(strings.TrimPrefix(v, "Bearer "))
	}
	if v := r.Header.Get("Authorization"); v != "" {
		if strings.HasPrefix(strings.ToLower(v), "bearer ") {
			return strings.TrimSpace(v[7:])
		}
	}
	return ""
}

func first(q map[string][]string, key string) string {
	if v, ok := q[key]; ok && len(v) > 0 {
		return v[0]
	}
	return ""
}

func requestIsHTTPS(r *http.Request, trustProxy bool) bool {
	if r.TLS != nil {
		return true
	}
	return trustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func md5Hex(password, salt string) (string, error) {
	h := md5.New() //nolint:gosec // protocol requirement
	if _, err := h.Write([]byte(password + salt)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// APIKeyHash returns the storage digest for a plaintext API key.
func APIKeyHash(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

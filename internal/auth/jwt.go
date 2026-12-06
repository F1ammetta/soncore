package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Claims is the Web UI session payload. It is a real HS256 JWT (header.payload.
// signature) implemented with the standard library so we do not pull a JWT
// dependency for three fields.
type Claims struct {
	Sub   string `json:"sub"`   // user id
	Name  string `json:"name"`  // username
	Admin bool   `json:"admin"` // is_admin
	// Ver is the user's session_version at issue time. A password change (or
	// any credential update) bumps it, which revokes outstanding tokens.
	Ver int64 `json:"ver"`
	Iat int64 `json:"iat"`
	Exp int64 `json:"exp"`
}

var (
	errJWTMalformed = errors.New("malformed token")
	errJWTSignature = errors.New("bad token signature")
	errJWTExpired   = errors.New("token expired")
)

// SignJWT issues an HS256 token valid for ttl.
func SignJWT(secret []byte, c Claims, ttl time.Duration) (string, error) {
	if len(secret) == 0 {
		return "", errors.New("empty signing secret")
	}
	now := time.Now()
	c.Iat = now.Unix()
	c.Exp = now.Add(ttl).Unix()

	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(body)
	signingInput := header + "." + payload

	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(signingInput))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + sig, nil
}

// ParseJWT validates signature and expiry and returns the claims.
func ParseJWT(secret []byte, token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errJWTMalformed
	}

	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	want := mac.Sum(nil)
	got, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || !hmac.Equal(got, want) {
		return nil, errJWTSignature
	}

	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, errJWTMalformed
	}
	var c Claims
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("%w: %v", errJWTMalformed, err)
	}
	if c.Exp == 0 || time.Now().Unix() >= c.Exp {
		return nil, errJWTExpired
	}
	return &c, nil
}

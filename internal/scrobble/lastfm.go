// Package scrobble forwards plays to external services (currently Last.fm).
package scrobble

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Track is the metadata a scrobbler needs.
type Track struct {
	Artist      string
	Title       string
	Album       string
	DurationSec int
	StartedAt   int64
}

// APIError is a Last.fm error response.
type APIError struct {
	Code    int    `json:"error"`
	Message string `json:"message"`
}

func (e *APIError) Error() string { return fmt.Sprintf("last.fm %d: %s", e.Code, e.Message) }

// Permanent reports whether retrying cannot succeed (bad key, dead session).
func (e *APIError) Permanent() bool {
	switch e.Code {
	// 33 is "the owner of this API key must have an active Pro subscription";
	// retrying cannot fix it, and treating it as transient would spin.
	case 4, 6, 9, 10, 13, 26, 33:
		return true
	}
	return false
}

// Client is a minimal Last.fm API client.
type Client struct {
	BaseURL string
	APIKey  string
	Secret  string
	HTTP    *http.Client
}

// NewClient builds a client. The caller is expected to check that key and
// secret are non-empty.
func NewClient(baseURL, apiKey, secret string) *Client {
	if baseURL == "" {
		baseURL = "https://ws.audioscrobbler.com/2.0/"
	}
	return &Client{
		BaseURL: baseURL,
		APIKey:  apiKey,
		Secret:  secret,
		HTTP:    &http.Client{Timeout: 10 * time.Second},
	}
}

// Sign returns the api_sig for a parameter set. Last.fm signs every parameter
// except format/callback, in alphabetical order, as key+value concatenation
// followed by the shared secret.
func (c *Client) Sign(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k == "format" || k == "callback" || k == "api_sig" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteString(params[k])
	}
	b.WriteString(c.Secret)
	sum := md5.Sum([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// Call invokes a method and returns the decoded JSON object.
func (c *Client) Call(ctx context.Context, method string, params map[string]string) (map[string]any, error) {
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	form.Set("method", method)
	form.Set("api_key", c.APIKey)
	form.Set("format", "json")

	// Read-only methods (artist.getinfo, album.getinfo) accept an unsigned
	// call, so an installation that only sets an API key still gets bios.
	// Signed calls would be rejected as invalid without the shared secret.
	if c.Secret != "" {
		signed := map[string]string{}
		for k, v := range params {
			signed[k] = v
		}
		signed["method"] = method
		signed["api_key"] = c.APIKey
		form.Set("api_sig", c.Sign(signed))
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "soncore/0.1 (+https://soncore.net)")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	var envelope map[string]any
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, fmt.Errorf("last.fm response: %w", err)
	}
	if code, ok := envelope["error"].(float64); ok {
		msg, _ := envelope["message"].(string)
		return nil, &APIError{Code: int(code), Message: msg}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("last.fm status %d", resp.StatusCode)
	}
	return envelope, nil
}

// GetToken starts the desktop/web auth flow.
func (c *Client) GetToken(ctx context.Context) (string, error) {
	env, err := c.Call(ctx, "auth.getToken", nil)
	if err != nil {
		return "", err
	}
	token, _ := env["token"].(string)
	if token == "" {
		return "", errors.New("last.fm: no token returned")
	}
	return token, nil
}

// AuthURL is the page the user must visit to approve the token. callback is
// optional; Last.fm otherwise uses the callback registered on the API account.
func AuthURL(apiKey, token, callback string) string {
	u := "https://www.last.fm/api/auth/?api_key=" + url.QueryEscape(apiKey) +
		"&token=" + url.QueryEscape(token)
	if callback != "" {
		u += "&cb=" + url.QueryEscape(callback)
	}
	return u
}

// GetSession exchanges an approved token for a session key and username.
func (c *Client) GetSession(ctx context.Context, token string) (username, sessionKey string, err error) {
	env, err := c.Call(ctx, "auth.getSession", map[string]string{"token": token})
	if err != nil {
		return "", "", err
	}
	session, _ := env["session"].(map[string]any)
	username, _ = session["name"].(string)
	sessionKey, _ = session["key"].(string)
	if username == "" || sessionKey == "" {
		return "", "", errors.New("last.fm: empty session")
	}
	return username, sessionKey, nil
}

// UpdateNowPlaying sets the "scrobbling now" line.
func (c *Client) UpdateNowPlaying(ctx context.Context, sessionKey string, t Track) error {
	_, err := c.Call(ctx, "track.updateNowPlaying", trackParams(sessionKey, t))
	return err
}

// Scrobble submits a completed play.
func (c *Client) Scrobble(ctx context.Context, sessionKey string, t Track) error {
	params := trackParams(sessionKey, t)
	params["timestamp"] = strconv.FormatInt(t.StartedAt, 10)
	_, err := c.Call(ctx, "track.scrobble", params)
	return err
}

func trackParams(sessionKey string, t Track) map[string]string {
	params := map[string]string{
		"sk":     sessionKey,
		"artist": t.Artist,
		"track":  t.Title,
	}
	if t.Album != "" {
		params["album"] = t.Album
	}
	if t.DurationSec > 0 {
		params["duration"] = strconv.Itoa(t.DurationSec)
	}
	return params
}

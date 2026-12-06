package opensubsonic

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"soncore/internal/scrobble"
)

// fakeLastFM is a minimal Last.fm endpoint for the auth flow and scrobbles.
func fakeLastFM(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch r.PostForm.Get("method") {
		case "auth.getToken":
			fmt.Fprint(w, `{"token":"tok-abc"}`)
		case "auth.getSession":
			fmt.Fprint(w, `{"session":{"name":"listener","key":"sess-abc"}}`)
		case "track.scrobble", "track.updateNowPlaying":
			fmt.Fprint(w, `{"ok":1}`)
		default:
			fmt.Fprintf(w, `{"error":3,"message":"unknown %s"}`, r.PostForm.Get("method"))
		}
	}))
}

func (e *testEnv) enableScrobbler(t *testing.T) *httptest.Server {
	t.Helper()
	srv := fakeLastFM(t)
	e.handler.Scrobbler = &scrobble.Service{
		DB:     e.db,
		Vault:  e.handler.Auth.Vault,
		Client: scrobble.NewClient(srv.URL, "key", "secret"),
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return srv
}

func TestScrobblerLinkFlow(t *testing.T) {
	e := newTestEnv(t)
	srv := e.enableScrobbler(t)
	defer srv.Close()
	cookie := e.login(t)

	status, raw := e.apiDo(t, http.MethodGet, "/api/scrobblers", cookie, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"configured":true`) {
		t.Fatalf("status %d: %s", status, raw)
	}
	if !strings.Contains(string(raw), `"connected":false`) {
		t.Fatalf("expected not connected: %s", raw)
	}

	status, raw = e.apiDo(t, http.MethodPost, "/api/scrobblers/lastfm/connect", cookie, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("connect status %d: %s", status, raw)
	}
	body := decodeMap(t, raw)
	link, _ := body["url"].(string)
	if !strings.Contains(link, "token=tok-abc") {
		t.Fatalf("auth url = %q", link)
	}
	if !strings.Contains(link, "cb=") {
		t.Fatalf("auth url does not carry a callback: %q", link)
	}

	// The callback comes from last.fm without our session cookie. Do not
	// follow the redirect: we assert on the Location itself.
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := noRedirect.Get(e.server.URL + "/api/scrobblers/lastfm/callback?token=tok-abc")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("callback status %d", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "lastfm=connected") {
		t.Errorf("callback location = %q", loc)
	}

	_, raw = e.apiDo(t, http.MethodGet, "/api/scrobblers", cookie, nil)
	if !strings.Contains(string(raw), `"connected":true`) || !strings.Contains(string(raw), "listener") {
		t.Fatalf("after callback: %s", raw)
	}

	if status, _ := e.apiDo(t, http.MethodDelete, "/api/scrobblers/lastfm", cookie, nil); status != http.StatusNoContent {
		t.Fatalf("disconnect status %d", status)
	}
	_, raw = e.apiDo(t, http.MethodGet, "/api/scrobblers", cookie, nil)
	if !strings.Contains(string(raw), `"connected":false`) {
		t.Fatalf("after disconnect: %s", raw)
	}
}

// TestScrobbleIsForwardedOnce is the idempotency contract: clients send
// scrobble + reportPlayback for the same listen, but Last.fm must see it once.
func TestScrobbleIsForwardedOnce(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	srv := e.enableScrobbler(t)
	defer srv.Close()
	cookie := e.login(t)

	// Link the account directly (the flow is covered above).
	ctx := context.Background()
	if _, err := e.handler.Scrobbler.ConnectURL(ctx, "user-1", "https://example.test/api/scrobblers/lastfm/callback"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.handler.Scrobbler.CompleteConnect(ctx, "tok-abc"); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 3; i++ {
		if status, raw := e.apiDo(t, http.MethodGet, "/rest/scrobble?submission=true&id=track-0&"+authQuery(), cookie, nil); status != http.StatusOK {
			t.Fatalf("scrobble status %d: %s", status, raw)
		}
	}

	due, err := e.db.DueScrobbles(ctx, time.Now().Unix()+3600, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) != 1 {
		t.Fatalf("queued %d scrobbles, want 1", len(due))
	}
	if due[0].Artist != "Alpha" || due[0].Title != "A1" {
		t.Errorf("scrobble payload = %+v", due[0])
	}
}

func TestSkippedPlayIsNotScrobbled(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	srv := e.enableScrobbler(t)
	defer srv.Close()
	cookie := e.login(t)
	ctx := context.Background()
	if _, err := e.handler.Scrobbler.ConnectURL(ctx, "user-1", "https://example.test/api/scrobblers/lastfm/callback"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.handler.Scrobbler.CompleteConnect(ctx, "tok-abc"); err != nil {
		t.Fatal(err)
	}

	// 10 % of a 180 s track: counted as a play, but not scrobble-worthy.
	e.apiDo(t, http.MethodGet,
		"/rest/reportPlayback?mediaId=track-0&positionMs=18000&state=stopped&"+authQuery(), cookie, nil)
	if due, _ := e.db.DueScrobbles(ctx, time.Now().Unix()+3600, 10); len(due) != 0 {
		t.Fatalf("scrobbled a skipped play: %+v", due)
	}

	// 95 %: a real listen.
	e.apiDo(t, http.MethodGet,
		"/rest/reportPlayback?mediaId=track-1&positionMs=171000&state=stopped&"+authQuery(), cookie, nil)
	due, _ := e.db.DueScrobbles(ctx, time.Now().Unix()+3600, 10)
	if len(due) != 1 || due[0].Title != "A2" {
		t.Fatalf("expected one scrobble for A2, got %+v", due)
	}
}

// TestScrobblerManualToken covers the fallback for apps whose registered
// callback points at another server: the user pastes the redirect URL/token.
func TestScrobblerManualToken(t *testing.T) {
	e := newTestEnv(t)
	srv := e.enableScrobbler(t)
	defer srv.Close()
	cookie := e.login(t)

	if status, raw := e.apiDo(t, http.MethodPost, "/api/scrobblers/lastfm/connect", cookie, map[string]any{}); status != http.StatusOK {
		t.Fatalf("connect status %d: %s", status, raw)
	}

	// The whole redirect URL is accepted, not just the token.
	status, raw := e.apiDo(t, http.MethodPost, "/api/scrobblers/lastfm/complete", cookie, map[string]any{
		"token": "https://old.example/api/scrobblers/lastfm/callback?token=tok-abc",
	})
	if status != http.StatusOK {
		t.Fatalf("complete status %d: %s", status, raw)
	}
	if !strings.Contains(string(raw), "listener") {
		t.Fatalf("complete response: %s", raw)
	}

	_, raw = e.apiDo(t, http.MethodGet, "/api/scrobblers", cookie, nil)
	if !strings.Contains(string(raw), `"connected":true`) {
		t.Fatalf("not connected after manual token: %s", raw)
	}

	// A token that was never issued is rejected.
	status, _ = e.apiDo(t, http.MethodPost, "/api/scrobblers/lastfm/complete", cookie, map[string]any{
		"token": "not-a-real-token",
	})
	if status != http.StatusBadRequest {
		t.Fatalf("invalid token status %d, want 400", status)
	}
}

func TestLastFMCallbackUsesPublicURL(t *testing.T) {
	e := newTestEnv(t)
	srv := e.enableScrobbler(t)
	defer srv.Close()
	cookie := e.login(t)
	e.handler.Cfg.PublicURL = "https://music.example/"

	status, raw := e.apiDo(t, http.MethodPost, "/api/scrobblers/lastfm/connect", cookie, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("connect status %d: %s", status, raw)
	}
	body := decodeMap(t, raw)
	link, _ := body["url"].(string)
	want := "cb=https%3A%2F%2Fmusic.example%2Fapi%2Fscrobblers%2Flastfm%2Fcallback"
	if !strings.Contains(link, want) {
		t.Fatalf("auth url = %q, want %q", link, want)
	}
}

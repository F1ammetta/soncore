package scrobble

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"soncore/internal/auth"
	"soncore/internal/db"
)

func TestAPIErrorPermanent(t *testing.T) {
	cases := []struct {
		code int
		want bool
	}{
		{4, true},   // authentication failed
		{6, true},   // unknown artist
		{9, true},   // invalid session key
		{11, false}, // service offline: worth retrying
		{29, false}, // rate limit: worth retrying
		{33, true},  // API key owner has no Pro subscription
	}
	for _, tc := range cases {
		err := &APIError{Code: tc.code}
		if got := err.Permanent(); got != tc.want {
			t.Errorf("code %d: Permanent = %v, want %v", tc.code, got, tc.want)
		}
	}
}

func TestSign(t *testing.T) {
	c := &Client{APIKey: "KEY", Secret: "SECRET"}
	got := c.Sign(map[string]string{
		"method":  "auth.getToken",
		"api_key": "KEY",
		"format":  "json", // must not be signed
	})
	sum := md5.Sum([]byte("api_keyKEY" + "methodauth.getToken" + "SECRET"))
	want := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("signature = %s, want %s", got, want)
	}
}

func fakeLastFM(t *testing.T, failScrobble bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		method := r.PostForm.Get("method")
		if r.PostForm.Get("api_sig") == "" {
			t.Errorf("%s called without api_sig", method)
		}
		w.Header().Set("Content-Type", "application/json")
		switch method {
		case "auth.getToken":
			fmt.Fprint(w, `{"token":"tok-123"}`)
		case "auth.getSession":
			if r.PostForm.Get("token") != "tok-123" {
				fmt.Fprint(w, `{"error":4,"message":"bad token"}`)
				return
			}
			fmt.Fprint(w, `{"session":{"name":"listener","key":"sess-456","subscriber":0}}`)
		case "track.updateNowPlaying":
			fmt.Fprint(w, `{"nowplaying":{}}`)
		case "track.scrobble":
			if failScrobble {
				fmt.Fprint(w, `{"error":11,"message":"temporarily unavailable"}`)
				return
			}
			if r.PostForm.Get("sk") != "sess-456" {
				fmt.Fprint(w, `{"error":9,"message":"invalid session"}`)
				return
			}
			if r.PostForm.Get("timestamp") == "" {
				t.Error("scrobble without timestamp")
			}
			fmt.Fprint(w, `{"scrobbles":{"@attr":{"accepted":1}}}`)
		default:
			t.Errorf("unexpected method %s", method)
			fmt.Fprint(w, `{"error":3,"message":"unknown"}`)
		}
	}))
}

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newTestService(t *testing.T, baseURL string) (*Service, *db.DB, *auth.Vault) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "scrobble.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	ctx := context.Background()
	if err := d.CreateUser(ctx, db.User{ID: "u1", Username: "alice", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	vault, err := auth.NewVault(key)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{
		DB:     d,
		Vault:  vault,
		Client: NewClient(baseURL, "KEY", "SECRET"),
		Log:    testLogger(),
	}
	return svc, d, vault
}

func TestConnectAndScrobble(t *testing.T) {
	srv := fakeLastFM(t, false)
	defer srv.Close()
	svc, d, _ := newTestService(t, srv.URL)
	ctx := context.Background()

	link, err := svc.ConnectURL(ctx, "u1", "https://example.test/api/scrobblers/lastfm/callback")
	if err != nil {
		t.Fatal(err)
	}
	if link == "" {
		t.Fatal("empty auth url")
	}
	username, err := svc.CompleteConnect(ctx, "tok-123")
	if err != nil {
		t.Fatal(err)
	}
	if username != "listener" {
		t.Errorf("username = %q", username)
	}
	connected, name, err := svc.Status(ctx, "u1")
	if err != nil || !connected || name != "listener" {
		t.Fatalf("status = %v %q %v", connected, name, err)
	}

	if err := svc.Enqueue(ctx, "u1", Track{
		Artist: "Artist", Title: "Song", Album: "Album", DurationSec: 180, StartedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	svc.DrainOnce(ctx)
	due, _ := d.DueScrobbles(ctx, time.Now().Unix()+3600, 10)
	if len(due) != 0 {
		t.Fatalf("queue not drained: %+v", due)
	}
}

func TestScrobbleRetriesOnTransientError(t *testing.T) {
	srv := fakeLastFM(t, true)
	defer srv.Close()
	svc, d, _ := newTestService(t, srv.URL)
	ctx := context.Background()

	if _, err := svc.ConnectURL(ctx, "u1", "https://example.test/api/scrobblers/lastfm/callback"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompleteConnect(ctx, "tok-123"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Enqueue(ctx, "u1", Track{Artist: "A", Title: "T", StartedAt: time.Now().Unix()}); err != nil {
		t.Fatal(err)
	}

	svc.DrainOnce(ctx)
	if due, _ := d.DueScrobbles(ctx, time.Now().Unix(), 10); len(due) != 0 {
		t.Fatal("failed item is still immediately due (no backoff)")
	}
	later, _ := d.DueScrobbles(ctx, time.Now().Add(time.Hour).Unix(), 10)
	if len(later) != 1 || later[0].Attempts != 1 {
		t.Fatalf("expected one item on attempt 1, got %+v", later)
	}
}

func TestCallbackTokenIsSingleUse(t *testing.T) {
	srv := fakeLastFM(t, false)
	defer srv.Close()
	svc, _, _ := newTestService(t, srv.URL)
	ctx := context.Background()

	if _, err := svc.ConnectURL(ctx, "u1", "https://example.test/api/scrobblers/lastfm/callback"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompleteConnect(ctx, "tok-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompleteConnect(ctx, "tok-123"); err == nil {
		t.Fatal("reused callback token was accepted")
	}
}

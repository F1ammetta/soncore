package opensubsonic

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"soncore/internal/artwork"
	"soncore/internal/auth"
	"soncore/internal/config"
	"soncore/internal/db"
)

const testPassword = "secret"

type testEnv struct {
	server  *httptest.Server
	db      *db.DB
	cfg     *config.Config
	dir     string
	handler *Handler
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()

	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	vault, err := auth.NewVault(key)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := vault.Seal(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.CreateUser(context.Background(), db.User{
		ID: "user-1", Username: "alice", PasswordEnc: sealed,
		PasswordHash: hash, IsAdmin: true, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		DefaultFormat: "json",
		SecretKey:     key,
		MusicDir:      dir,
		DataDir:       dir,
		CacheDir:      dir,
		FFmpegPath:    "ffmpeg",
		FFprobePath:   "ffprobe",
		// A non-zero TTL is required for the Web UI session tests; the real
		// default is 720h.
		SessionTTL: time.Hour,
	}
	art, err := artwork.New(filepath.Join(dir, "artwork"), "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	authenticator := &auth.Authenticator{DB: database, Vault: vault}
	h := New(database, cfg, authenticator, art, slog.New(slog.NewTextHandler(io.Discard, nil)))

	srv := httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)
	return &testEnv{server: srv, db: database, cfg: cfg, dir: dir, handler: h}
}

// authQuery builds a valid Subsonic token-auth query string.
func authQuery() string {
	salt := "abcdef"
	sum := md5.Sum([]byte(testPassword + salt))
	return "u=alice&s=" + salt + "&t=" + hex.EncodeToString(sum[:])
}

func (e *testEnv) get(t *testing.T, path string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(e.server.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, body
}

func decodeEnvelope(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var wrapper map[string]map[string]any
	if err := json.Unmarshal(body, &wrapper); err != nil {
		t.Fatalf("decode envelope: %v (%s)", err, body)
	}
	env, ok := wrapper["subsonic-response"]
	if !ok {
		t.Fatalf("missing subsonic-response key: %s", body)
	}
	return env
}

func TestPingTokenAuth(t *testing.T) {
	e := newTestEnv(t)
	resp, body := e.get(t, "/rest/ping.view?f=json&"+authQuery())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("status: %v (%s)", env["status"], body)
	}
	if env["version"] != config.APIVersion || env["type"] != config.ServerType {
		t.Fatalf("bad identity: %v", env)
	}
	if env["openSubsonic"] != true {
		t.Fatalf("openSubsonic missing: %v", env)
	}
}

func TestPingRejectsBadToken(t *testing.T) {
	e := newTestEnv(t)
	_, body := e.get(t, "/rest/ping?f=json&u=alice&s=abcdef&t=deadbeef")
	env := decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("expected failure, got %v", env)
	}
	errObj, _ := env["error"].(map[string]any)
	if int(errObj["code"].(float64)) != ErrWrongCredentials {
		t.Fatalf("expected code 40, got %v", errObj)
	}
}

func TestPingRequiresAuth(t *testing.T) {
	e := newTestEnv(t)
	_, body := e.get(t, "/rest/ping?f=json")
	env := decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("expected failure, got %v", env)
	}
}

func TestOpenSubsonicExtensionsWithoutAuth(t *testing.T) {
	e := newTestEnv(t)
	resp, body := e.get(t, "/rest/getOpenSubsonicExtensions?f=json")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("status: %v (%s)", env["status"], body)
	}
	exts, ok := env["openSubsonicExtensions"].([]any)
	if !ok || len(exts) < 5 {
		t.Fatalf("extensions missing: %v", env)
	}
	// Never advertise an extension whose endpoints do not exist: a client that
	// trusts it can end up with no usable credentials.
	for _, raw := range exts {
		if ext, ok := raw.(map[string]any); ok && ext["name"] == "apiKeyAuthentication" {
			t.Fatal("apiKeyAuthentication advertised without key management endpoints")
		}
	}
}

// TestLegacyPasswordAuth covers the three spellings of the Subsonic `p=`
// password. OpenSubsonic clients send p=enc:<hex>; if that is rejected, the
// first connection test fails and the client can mark the server unusable.
func TestLegacyPasswordAuth(t *testing.T) {
	e := newTestEnv(t)
	e.handler.Auth.AllowInsecureLegacy = true // httptest serves plain HTTP

	hexPw := hex.EncodeToString([]byte(testPassword))
	for _, p := range []string{"enc:" + hexPw, hexPw, testPassword} {
		resp, body := e.get(t, "/rest/ping?f=json&u=alice&p="+url.QueryEscape(p))
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) {
			t.Errorf("p=%s rejected: %s", p, body)
		}
	}

	// A wrong password must still fail in every spelling.
	for _, p := range []string{"enc:" + hex.EncodeToString([]byte("nope")), "nope"} {
		_, body := e.get(t, "/rest/ping?f=json&u=alice&p="+url.QueryEscape(p))
		if strings.Contains(string(body), `"status":"ok"`) {
			t.Errorf("p=%s accepted", p)
		}
	}
}

func TestXMLEnvelope(t *testing.T) {
	e := newTestEnv(t)
	_, body := e.get(t, "/rest/ping?f=xml&"+authQuery())
	s := string(body)
	if !strings.Contains(s, "<subsonic-response") ||
		!strings.Contains(s, `status="ok"`) ||
		!strings.Contains(s, `xmlns="http://subsonic.org/restapi"`) {
		t.Fatalf("unexpected XML: %s", s)
	}
	// Empty payloads must not leak empty wrapper elements.
	if strings.Contains(s, "<openSubsonicExtensions") {
		t.Fatalf("empty extension list serialized: %s", s)
	}
}

func TestBrowseAndStream(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()

	audio := filepath.Join(e.dir, "song.flac")
	payload := make([]byte, 256)
	for i := range payload {
		payload[i] = byte('a' + i%26)
	}
	if err := os.WriteFile(audio, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := e.db.UpsertArtist(ctx, "artist-1", "Dou Dou", "Dou Dou"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertAlbum(ctx, "album-1", "artist-1", "Forest", "Forest", 2023, "Folk", ""); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(audio)
	if err := e.db.UpsertTrack(ctx, db.Track{
		ID: "track-1", AlbumID: "album-1", ArtistID: "artist-1",
		Title: "Ethereal", SortTitle: "Ethereal", TrackNumber: 1, DiscNumber: 1,
		Year: 2023, Genre: "Folk", DurationMS: 200_000, Bitrate: 900,
		SampleRate: 44100, Channels: 2, BitDepth: 16, Format: "flac",
		FilePath: audio, FileMTime: st.ModTime().Unix(), FileSize: st.Size(),
	}); err != nil {
		t.Fatal(err)
	}

	// getArtists
	_, body := e.get(t, "/rest/getArtists?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	artists := env["artists"].(map[string]any)
	index := artists["index"].([]any)
	if len(index) != 1 {
		t.Fatalf("expected one index bucket, got %v", index)
	}

	// search3 with an empty query (Symfonium full sync)
	_, body = e.get(t, "/rest/search3?f=json&query=&artistCount=10&albumCount=10&songCount=10&"+authQuery())
	env = decodeEnvelope(t, body)
	songs := env["searchResult3"].(map[string]any)["song"].([]any)
	if len(songs) != 1 {
		t.Fatalf("expected one song, got %v", songs)
	}

	// getAlbum
	_, body = e.get(t, "/rest/getAlbum?f=json&id=album-1&"+authQuery())
	env = decodeEnvelope(t, body)
	album := env["album"].(map[string]any)
	if album["name"] != "Forest" || len(album["song"].([]any)) != 1 {
		t.Fatalf("unexpected album: %v", album)
	}
	song := album["song"].([]any)[0].(map[string]any)
	if song["bitRate"].(float64) >= 10000 {
		t.Fatalf("bitRate should be kbps, got %v", song["bitRate"])
	}

	// XML must not emit empty convenience wrappers around optional arrays, but
	// a populated wrapper is part of the OpenSubsonic song payload.
	_, xbody := e.get(t, "/rest/getAlbum?f=xml&id=album-1&"+authQuery())
	xs := string(xbody)
	for _, empty := range []string{"<genres></genres>", "<artists></artists>", "<albumArtists></albumArtists>"} {
		if strings.Contains(xs, empty) {
			t.Fatalf("empty XML wrapper leaked (%s): %s", empty, xs)
		}
	}
	if !strings.Contains(xs, "<artists>") {
		t.Fatalf("song payload lost its artists element: %s", xs)
	}

	// Range stream: bytes 10-19
	req, _ := http.NewRequest(http.MethodGet, e.server.URL+"/rest/stream?id=track-1&"+authQuery(), nil)
	req.Header.Set("Range", "bytes=10-19")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206, got %d", resp.StatusCode)
	}
	got, _ := io.ReadAll(resp.Body)
	if string(got) != string(payload[10:20]) {
		t.Fatalf("range body mismatch: %q", got)
	}
	if resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Fatalf("Accept-Ranges missing: %v", resp.Header)
	}
	if resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("X-Accel-Buffering missing: %v", resp.Header)
	}
}

func TestStarAndScrobble(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()

	if err := e.db.UpsertArtist(ctx, "artist-1", "NMIXX", "NMIXX"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertAlbum(ctx, "album-1", "artist-1", "Fe3O4", "Fe3O4", 2024, "K-Pop", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertTrack(ctx, db.Track{
		ID: "track-1", AlbumID: "album-1", ArtistID: "artist-1",
		Title: "DASH", SortTitle: "DASH", TrackNumber: 1, DiscNumber: 1,
		DurationMS: 180_000, Format: "flac", FilePath: "/nonexistent.flac",
	}); err != nil {
		t.Fatal(err)
	}

	_, body := e.get(t, "/rest/star?f=json&id=track-1&"+authQuery())
	if env := decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("star failed: %v", env)
	}

	_, body = e.get(t, "/rest/getStarred2?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	starred := env["starred2"].(map[string]any)
	if len(starred["song"].([]any)) != 1 {
		t.Fatalf("expected starred song: %v", starred)
	}

	_, body = e.get(t, "/rest/scrobble?f=json&id=track-1&submission=true&"+authQuery())
	if env := decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("scrobble failed: %v", env)
	}

	track, err := e.db.GetTrack(ctx, "track-1")
	if err != nil {
		t.Fatal(err)
	}
	if track.PlayCount != 1 {
		t.Fatalf("play count = %d, want 1", track.PlayCount)
	}
}

func TestUnknownMethod(t *testing.T) {
	e := newTestEnv(t)
	_, body := e.get(t, "/rest/doesNotExist?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("expected failure: %v", env)
	}
}

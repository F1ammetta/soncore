package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"soncore/internal/db"
)

func newTestDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "lyrics.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func seedTrack(t *testing.T, d *db.DB, id, path, artist, title string) *db.Track {
	t.Helper()
	ctx := context.Background()
	tr := db.Track{
		ID: id, Title: title, ArtistName: artist, FilePath: path,
		FileMTime: 1, FileSize: 1, DurationMS: 200_000,
	}
	if err := d.UpsertTrack(ctx, tr); err != nil {
		t.Fatalf("seed: %v", err)
	}
	got, err := d.GetTrack(ctx, id)
	if err != nil {
		t.Fatalf("get track: %v", err)
	}
	return got
}

func TestLRCLIBPrefersExactMatch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/get", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("track_name") == "" {
			t.Error("track_name missing")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"trackName":    "Song",
			"artistName":   "Artist",
			"syncedLyrics": "[00:01.00]first\n[00:02.50]second\n",
			"plainLyrics":  "first\nsecond",
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &LRCLIB{BaseURL: srv.URL, UserAgent: "test"}
	res, err := p.Fetch(context.Background(), srv.Client(), Query{Artist: "Artist", Title: "Song"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !res.Synced || len(res.Lines) != 2 {
		t.Fatalf("lines = %+v synced=%v", res.Lines, res.Synced)
	}
	if res.Lines[1].StartMS != 2500 {
		t.Errorf("start = %d, want 2500", res.Lines[1].StartMS)
	}
	if res.Plain != "first\nsecond" {
		t.Errorf("plain = %q", res.Plain)
	}
}

func TestLRCLIBFallsBackToSearch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/get", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	})
	mux.HandleFunc("/api/search", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"trackName": "Song (Live)", "artistName": "Other", "plainLyrics": "wrong"},
			{"trackName": "Song", "artistName": "Artist", "plainLyrics": "right"},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &LRCLIB{BaseURL: srv.URL}
	res, err := p.Fetch(context.Background(), srv.Client(), Query{Artist: "Artist", Title: "Song"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if res.Plain != "right" {
		t.Errorf("plain = %q, want the exact title match", res.Plain)
	}
	if res.Synced {
		t.Error("expected unsynced result")
	}
}

func TestLRCLIBEmptyBodyIsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	}))
	defer srv.Close()

	p := &LRCLIB{BaseURL: srv.URL}
	if _, err := p.Fetch(context.Background(), srv.Client(), Query{Title: "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestNetEaseParsesSyncedLyrics(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/search/get/web", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result": map[string]any{
				"songs": []map[string]any{
					{"id": 11, "name": "Cover", "artists": []map[string]any{{"name": "X"}}},
					{"id": 42, "name": "Song", "artists": []map[string]any{{"name": "Artist"}}},
				},
			},
		})
	})
	mux.HandleFunc("/api/song/lyric", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("id") != "42" {
			t.Errorf("id = %q, want 42 (exact title match)", r.URL.Query().Get("id"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"lrc":    map[string]any{"lyric": "[00:03.00]hello\n"},
			"tlyric": map[string]any{"lyric": "[00:03.00]bonjour\n"},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &NetEase{BaseURL: srv.URL}
	res, err := p.Fetch(context.Background(), srv.Client(), Query{Artist: "Artist", Title: "Song"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !res.Synced || len(res.Lines) != 1 || res.Lines[0].StartMS != 3000 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestQQUnescapesHTMLLyrics(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/soso/fcgi-bin/client_search_cp", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{"song": map[string]any{"list": []map[string]any{
				{"songmid": "abc", "songname": "Song", "singer": []map[string]any{{"name": "Artist"}}},
			}}},
		})
	})
	mux.HandleFunc("/lyric/fcgi-bin/fcg_query_lyric_new.fcg", func(w http.ResponseWriter, _ *http.Request) {
		// JSONP wrapper plus HTML-escaped LRC, as QQ actually returns it.
		fmt.Fprint(w, `MusicJsonCallback({"retcode":0,"lyric":"[00:01.00]It&apos;s fine&#10;[00:02.00]ok"});`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &QQ{BaseURL: srv.URL}
	res, err := p.Fetch(context.Background(), srv.Client(), Query{Artist: "Artist", Title: "Song"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(res.Lines) != 2 {
		t.Fatalf("lines = %+v", res.Lines)
	}
	if res.Lines[0].Text != "It's fine" {
		t.Errorf("text = %q", res.Lines[0].Text)
	}
}

func TestServicePrefersSidecarAndCachesProviders(t *testing.T) {
	d := newTestDB(t)
	dir := t.TempDir()
	audio := filepath.Join(dir, "song.flac")
	if err := writeFile(audio, "not real audio"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(dir, "song.lrc"), "[00:01.00]sidecar line\n"); err != nil {
		t.Fatal(err)
	}
	track := seedTrack(t, d, "t1", audio, "Artist", "Song")

	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		_ = json.NewEncoder(w).Encode(map[string]any{"syncedLyrics": "[00:09.00]remote\n"})
	}))
	defer srv.Close()

	svc := NewService(d, quiet(), srv.Client(),
		[]Provider{&LRCLIB{BaseURL: srv.URL}}, time.Hour)

	res, err := svc.Get(context.Background(), track)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if res.Source != SourceSidecar || res.Lines[0].Text != "sidecar line" {
		t.Fatalf("res = %+v", res)
	}
	if hits != 0 {
		t.Errorf("provider called %d times; sidecar should win", hits)
	}
}

func TestServiceCachesPositiveResult(t *testing.T) {
	d := newTestDB(t)
	track := seedTrack(t, d, "t1", filepath.Join(t.TempDir(), "missing.flac"), "Artist", "Song")

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_ = json.NewEncoder(w).Encode(map[string]any{"plainLyrics": "remote words"})
	}))
	defer srv.Close()

	svc := NewService(d, quiet(), srv.Client(),
		[]Provider{&LRCLIB{BaseURL: srv.URL}}, time.Hour)

	for i := 0; i < 3; i++ {
		res, err := svc.Get(context.Background(), track)
		if err != nil {
			t.Fatalf("get %d: %v", i, err)
		}
		if res.Plain != "remote words" {
			t.Fatalf("plain = %q", res.Plain)
		}
	}
	// One /api/get call, then the cached row. Search is not reached.
	if calls != 1 {
		t.Errorf("provider calls = %d, want 1", calls)
	}
}

func TestServiceNegativeCacheExpires(t *testing.T) {
	d := newTestDB(t)
	track := seedTrack(t, d, "t1", filepath.Join(t.TempDir(), "missing.flac"), "Artist", "Song")

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	now := time.Unix(1_700_000_000, 0)
	svc := NewService(d, quiet(), srv.Client(),
		[]Provider{&LRCLIB{BaseURL: srv.URL}}, 14*24*time.Hour)
	svc.Now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		if _, err := svc.Get(context.Background(), track); !errors.Is(err, ErrNotFound) {
			t.Fatalf("get %d: err = %v", i, err)
		}
	}
	firstCalls := calls
	if firstCalls == 0 {
		t.Fatal("provider never called")
	}

	// Still inside the negative window: no new provider calls.
	now = now.Add(13 * 24 * time.Hour)
	if _, err := svc.Get(context.Background(), track); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cached miss: %v", err)
	}
	if calls != firstCalls {
		t.Errorf("provider called again inside the negative window (%d -> %d)", firstCalls, calls)
	}

	// After the TTL it retries.
	now = now.Add(2 * 24 * time.Hour)
	if _, err := svc.Get(context.Background(), track); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired miss: %v", err)
	}
	if calls == firstCalls {
		t.Error("provider was not retried after the negative TTL")
	}
}

func TestPlainSidecarBecomesLines(t *testing.T) {
	d := newTestDB(t)
	dir := t.TempDir()
	audio := filepath.Join(dir, "song.flac")
	if err := writeFile(audio, "not real audio"); err != nil {
		t.Fatal(err)
	}
	// A sidecar without timestamps is plain, unsynced lyrics.
	if err := writeFile(filepath.Join(dir, "song.lrc"), "line one\nline two\n\nline three\n"); err != nil {
		t.Fatal(err)
	}
	track := seedTrack(t, d, "t1", audio, "Artist", "Song")

	svc := NewService(d, quiet(), nil, nil, time.Hour)
	res, err := svc.Get(context.Background(), track)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if res.Synced {
		t.Error("expected unsynced")
	}
	if len(res.Lines) != 4 {
		t.Fatalf("lines = %d (%+v), want 4 including a blank stanza break", len(res.Lines), res.Lines)
	}
	if res.Lines[0].Text != "line one" || res.Lines[0].StartMS != 0 {
		t.Errorf("first line = %+v", res.Lines[0])
	}
}

func TestNormalizeFillsMissingHalf(t *testing.T) {
	plainOnly := normalize(&Result{Plain: "a\r\nb\r\n"})
	if len(plainOnly.Lines) != 2 || plainOnly.Lines[1].Text != "b" {
		t.Fatalf("plain -> lines: %+v", plainOnly.Lines)
	}

	linesOnly := normalize(&Result{Lines: []Line{{StartMS: 10, Text: "x"}, {StartMS: 20, Text: "y"}}})
	if linesOnly.Plain != "x\ny" {
		t.Errorf("lines -> plain = %q", linesOnly.Plain)
	}

	if got := normalize(&Result{}); len(got.Lines) != 0 || got.Plain != "" {
		t.Errorf("empty result = %+v", got)
	}
}

func TestTitleVariants(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"Balada Boa (Tcherere Tchê, Tchê)", []string{"Balada Boa (Tcherere Tchê, Tchê)", "Balada Boa"}},
		{"Song - Remastered 2011", []string{"Song - Remastered 2011", "Song"}},
		{"Song feat. Someone", []string{"Song feat. Someone", "Song"}},
		{"Song [Live at Wembley]", []string{"Song [Live at Wembley]", "Song"}},
		{"Plain Title", []string{"Plain Title"}},
		{"", nil},
	}
	for _, c := range cases {
		got := titleVariants(c.in)
		if len(got) != len(c.want) {
			t.Errorf("titleVariants(%q) = %q, want %q", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("titleVariants(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

func TestLRCLIBRetriesWithCleanTitle(t *testing.T) {
	var exact, cleaned bool
	mux := http.NewServeMux()
	mux.HandleFunc("/api/get", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("track_name") {
		case "Balada Boa (Tcherere Tchê, Tchê)":
			exact = true
			http.Error(w, "not found", http.StatusNotFound)
		case "Balada Boa":
			cleaned = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"syncedLyrics": "[00:05.00]tcherere tche\n",
			})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	p := &LRCLIB{BaseURL: srv.URL}
	res, err := p.Fetch(context.Background(), srv.Client(), Query{
		Artist: "Gustavo Lima",
		Title:  "Balada Boa (Tcherere Tchê, Tchê)",
	})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if !exact || !cleaned {
		t.Errorf("exact=%v cleaned=%v; both variants should be tried", exact, cleaned)
	}
	if len(res.Lines) != 1 {
		t.Fatalf("lines = %+v", res.Lines)
	}
}

func TestProvidersFromNames(t *testing.T) {
	got := ProvidersFromNames([]string{"lrclib", "LRCLIB", "none", "bogus", "qq", ""})
	if len(got) != 2 {
		t.Fatalf("providers = %d, want 2 (lrclib, qq)", len(got))
	}
	if got[0].Name() != SourceLRCLIB || got[1].Name() != SourceQQ {
		t.Errorf("order = %s, %s", got[0].Name(), got[1].Name())
	}
	if len(ProvidersFromNames([]string{"none"})) != 0 {
		t.Error("none should produce no providers")
	}
}

func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o644)
}

// fakeProvider is a scripted provider for the waterfall tests.
type fakeProvider struct {
	name  string
	res   *Result
	err   error
	calls *int
}

func (f *fakeProvider) Name() string { return f.name }
func (f *fakeProvider) Fetch(context.Context, *http.Client, Query) (*Result, error) {
	if f.calls != nil {
		*f.calls++
	}
	return f.res, f.err
}

func syncedResult(source string) *Result {
	return &Result{
		Source: source,
		Synced: true,
		Lines:  []Line{{StartMS: 1000, Text: "one"}, {StartMS: 2000, Text: "two"}},
	}
}

// A plain local tag must not shadow a synced provider result.
func TestPlainLocalDoesNotShadowSyncedProvider(t *testing.T) {
	d := newTestDB(t)
	dir := t.TempDir()
	audio := filepath.Join(dir, "song.flac")
	if err := os.WriteFile(audio, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "song.lrc"), []byte("just plain words\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	track := seedTrack(t, d, "t1", audio, "Artist", "Song")

	calls := 0
	svc := NewService(d, quiet(), nil, []Provider{
		&fakeProvider{name: "fake", res: syncedResult("fake"), calls: &calls},
	}, time.Hour)

	res, err := svc.Get(context.Background(), track)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !res.Synced || res.Source != "fake" {
		t.Fatalf("res = %+v, want the synced provider result", res)
	}
	if calls != 1 {
		t.Errorf("provider calls = %d, want 1", calls)
	}
}

// A plain provider answer must not stop the waterfall before a synced one.
func TestSyncedProviderWinsOverPlainProvider(t *testing.T) {
	d := newTestDB(t)
	track := seedTrack(t, d, "t1", filepath.Join(t.TempDir(), "missing.flac"), "Artist", "Song")

	svc := NewService(d, quiet(), nil, []Provider{
		&fakeProvider{name: "plain", res: &Result{Source: "plain", Plain: "words"}},
		&fakeProvider{name: "synced", res: syncedResult("synced")},
	}, time.Hour)

	res, err := svc.Get(context.Background(), track)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !res.Synced || res.Source != "synced" {
		t.Fatalf("res = %+v, want the synced provider", res)
	}
}

// A timeout must not be cached as "no lyrics": the next play retries.
func TestTransientFailureIsNotCached(t *testing.T) {
	d := newTestDB(t)
	track := seedTrack(t, d, "t1", filepath.Join(t.TempDir(), "missing.flac"), "Artist", "Song")

	prov := &fakeProvider{name: "flaky", err: errors.New("timeout")}
	svc := NewService(d, quiet(), nil, []Provider{prov}, time.Hour)

	if _, err := svc.Get(context.Background(), track); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if st, err := d.GetStoredLyrics(context.Background(), "t1"); err == nil && st.NegativeUntil > time.Now().Unix() {
		t.Fatalf("transient failure cached a negative row: %+v", st)
	}

	prov.err, prov.res = nil, syncedResult("flaky")
	res, err := svc.Get(context.Background(), track)
	if err != nil || !res.Synced {
		t.Fatalf("retry = %+v, %v", res, err)
	}
}

// A genuine miss is cached, and Refresh is the way out of it.
func TestRefreshClearsNegativeCache(t *testing.T) {
	d := newTestDB(t)
	track := seedTrack(t, d, "t1", filepath.Join(t.TempDir(), "missing.flac"), "Artist", "Song")

	prov := &fakeProvider{name: "p", err: ErrNotFound}
	svc := NewService(d, quiet(), nil, []Provider{prov}, time.Hour)

	if _, err := svc.Get(context.Background(), track); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if st, err := d.GetStoredLyrics(context.Background(), "t1"); err != nil || st.NegativeUntil == 0 {
		t.Fatalf("miss was not cached: %+v, %v", st, err)
	}

	prov.err, prov.res = nil, syncedResult("p")
	res, err := svc.Refresh(context.Background(), track)
	if err != nil || !res.Synced {
		t.Fatalf("refresh = %+v, %v", res, err)
	}
}

// The document offset survives the cache.
func TestOffsetSurvivesPersistence(t *testing.T) {
	d := newTestDB(t)
	track := seedTrack(t, d, "t1", filepath.Join(t.TempDir(), "missing.flac"), "Artist", "Song")

	res := syncedResult("p")
	res.OffsetMS = 750
	svc := NewService(d, quiet(), nil, []Provider{&fakeProvider{name: "p", res: res}}, time.Hour)
	if _, err := svc.Get(context.Background(), track); err != nil {
		t.Fatal(err)
	}

	// Second call is served from the stored row.
	svc2 := NewService(d, quiet(), nil, nil, time.Hour)
	got, err := svc2.Get(context.Background(), track)
	if err != nil {
		t.Fatalf("cached Get: %v", err)
	}
	if got.OffsetMS != 750 {
		t.Errorf("offset = %d, want 750", got.OffsetMS)
	}
}

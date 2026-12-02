package opensubsonic

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"soncore/internal/db"
)

func seedLyricsTrack(t *testing.T, e *testEnv, lrc string) string {
	t.Helper()
	dir := t.TempDir()
	audio := filepath.Join(dir, "song.flac")
	if err := os.WriteFile(audio, []byte("not really audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	if lrc != "" {
		if err := os.WriteFile(filepath.Join(dir, "song.lrc"), []byte(lrc), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.db.UpsertTrack(context.Background(), db.Track{
		ID: "tlyrics", Title: "Song", ArtistName: "Artist", FilePath: audio,
		FileMTime: 1, FileSize: 1, DurationMS: 200_000, Format: "flac",
	}); err != nil {
		t.Fatal(err)
	}
	return audio
}

// The first-party lyrics surface returns the parsed document, including a 0 ms
// line (which the OpenSubsonic payload used to drop via omitempty).
func TestAPILyrics(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)
	seedLyricsTrack(t, e, "[00:00.00]first\n[00:12,34]second\n")

	code, raw := e.apiDo(t, http.MethodGet, "/api/tracks/tlyrics/lyrics", cookie, nil)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, raw)
	}
	out := decodeMap(t, raw)
	if out["found"] != true || out["synced"] != true {
		t.Fatalf("response = %s", raw)
	}
	if out["source"] != "sidecar" {
		t.Errorf("source = %v", out["source"])
	}
	if off, _ := out["offsetMs"].(float64); off != 0 {
		t.Errorf("offsetMs = %v", out["offsetMs"])
	}
	lines, _ := out["lines"].([]any)
	if len(lines) != 2 {
		t.Fatalf("lines = %v", lines)
	}
	first, _ := lines[0].(map[string]any)
	// A 0 ms line must be present with start 0, not omitted.
	if start, ok := first["start"].(float64); !ok || start != 0 {
		t.Errorf("first line start = %v (present=%v)", first["start"], ok)
	}
	second, _ := lines[1].(map[string]any)
	if start, _ := second["start"].(float64); start != 12340 {
		t.Errorf("second line start = %v, want 12340", second["start"])
	}
}

// A file-level offset is applied to the lines and reported so the client can
// start its nudge control from it.
func TestAPILyricsOffset(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)
	seedLyricsTrack(t, e, "[offset:250]\n[00:00.00]first\n[00:12.34]second\n")

	_, raw := e.apiDo(t, http.MethodGet, "/api/tracks/tlyrics/lyrics", cookie, nil)
	out := decodeMap(t, raw)
	if off, _ := out["offsetMs"].(float64); off != 250 {
		t.Fatalf("offsetMs = %v", out["offsetMs"])
	}
	lines, _ := out["lines"].([]any)
	first, _ := lines[0].(map[string]any)
	second, _ := lines[1].(map[string]any)
	if start, _ := first["start"].(float64); start != 250 {
		t.Errorf("first line start = %v, want 250", first["start"])
	}
	if start, _ := second["start"].(float64); start != 12590 {
		t.Errorf("second line start = %v, want 12590", second["start"])
	}
}

func TestAPILyricsRefresh(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)
	seedLyricsTrack(t, e, "[00:01.00]one\n")

	// First read caches the document locally; refresh must keep answering.
	if code, raw := e.apiDo(t, http.MethodGet, "/api/tracks/tlyrics/lyrics", cookie, nil); code != http.StatusOK {
		t.Fatalf("get: %d %s", code, raw)
	}
	code, raw := e.apiDo(t, http.MethodPost, "/api/tracks/tlyrics/lyrics/refresh", cookie, map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("refresh: %d %s", code, raw)
	}
	if out := decodeMap(t, raw); out["found"] != true {
		t.Fatalf("refresh response = %s", raw)
	}
}

func TestAPILyricsMissing(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)
	seedLyricsTrack(t, e, "")

	code, raw := e.apiDo(t, http.MethodGet, "/api/tracks/tlyrics/lyrics", cookie, nil)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, raw)
	}
	if out := decodeMap(t, raw); out["found"] != false {
		t.Fatalf("response = %s", raw)
	}
}

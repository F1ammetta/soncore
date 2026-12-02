package opensubsonic

import (
	"context"
	"net/http"
	"testing"

	"soncore/internal/db"
)

// The mix editor sends only the fields it edits; a PATCH that omits promptText
// must keep the stored prompt, or every save silently converts a prompt mix
// into a prompt-less one that regenerates from scratch.
func TestUpdateMixPreservesPrompt(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)

	code, raw := e.apiDo(t, http.MethodPost, "/api/mixes", cookie, map[string]any{
		"name":            "Ethereal forest folk",
		"promptText":      "ethereal forest folk",
		"diversityFactor": 0.6,
	})
	if code != http.StatusCreated {
		t.Fatalf("create mix: %d %s", code, raw)
	}
	created := decodeMap(t, raw)["mix"].(map[string]any)
	id := created["id"].(string)

	// The editor's save: name and filters only, no promptText.
	code, raw = e.apiDo(t, http.MethodPatch, "/api/mixes/"+id, cookie, map[string]any{
		"name":            "Renamed",
		"diversityFactor": 0.4,
	})
	if code != http.StatusOK {
		t.Fatalf("patch mix: %d %s", code, raw)
	}
	patched := decodeMap(t, raw)["mix"].(map[string]any)
	if patched["promptText"] != "ethereal forest folk" {
		t.Fatalf("promptText = %v after a patch that omitted it", patched["promptText"])
	}
	if patched["name"] != "Renamed" {
		t.Errorf("name = %v", patched["name"])
	}

	// An explicit empty prompt is still a deliberate clear.
	code, raw = e.apiDo(t, http.MethodPatch, "/api/mixes/"+id, cookie, map[string]any{
		"promptText": "",
	})
	if code != http.StatusOK {
		t.Fatalf("clear prompt: %d %s", code, raw)
	}
	patched = decodeMap(t, raw)["mix"].(map[string]any)
	// Empty is omitted from the JSON (omitempty), so nil means "no prompt".
	if v, present := patched["promptText"]; present && v != "" {
		t.Errorf("promptText = %v after an explicit clear", v)
	}
}

func TestLibraryTracksBrowse(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)
	ctx := context.Background()
	seed := []struct {
		id, artist, album, title, genre string
		plays                           int64
		created                         int64
	}{
		{"t1", "a1", "al1", "Alpha", "Ambient", 3, 100},
		{"t2", "a1", "al1", "Bravo", "Ambient", 0, 300},
		{"t3", "a2", "al2", "Charlie", "Jazz", 9, 200},
	}
	for _, s := range seed {
		if err := e.db.UpsertArtist(ctx, s.artist, s.artist, s.artist); err != nil {
			t.Fatal(err)
		}
		if err := e.db.UpsertAlbum(ctx, s.album, s.artist, s.album, s.album, 2024, s.genre, ""); err != nil {
			t.Fatal(err)
		}
		if err := e.db.UpsertTrack(ctx, db.Track{
			ID: s.id, AlbumID: s.album, ArtistID: s.artist, Title: s.title,
			SortTitle: s.title, Genre: s.genre, FilePath: s.id + ".flac", Format: "flac",
			DurationMS: 60000, FileSize: 1000, Bitrate: 320,
		}); err != nil {
			t.Fatal(err)
		}
		// The scanner's upsert owns play_count/created_at; set them directly so
		// the sort orders are exercised.
		if _, err := e.db.ExecContext(ctx,
			`UPDATE tracks SET play_count = ?, created_at = ? WHERE id = ?`,
			s.plays, s.created, s.id); err != nil {
			t.Fatal(err)
		}
	}

	ids := func(path string) []string {
		code, body := e.apiDo(t, http.MethodGet, path, cookie, nil)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, code, body)
		}
		out := make([]string, 0)
		for _, raw := range decodeMap(t, body)["tracks"].([]any) {
			tr, _ := raw.(map[string]any)
			out = append(out, tr["id"].(string))
		}
		return out
	}

	if got := ids("/api/library/tracks?sort=title"); len(got) != 3 || got[0] != "t1" {
		t.Errorf("sort=title = %v", got)
	}
	if got := ids("/api/library/tracks?sort=plays"); got[0] != "t3" {
		t.Errorf("sort=plays = %v", got)
	}
	if got := ids("/api/library/tracks?sort=newest"); got[0] != "t2" {
		t.Errorf("sort=newest = %v", got)
	}
	if got := ids("/api/library/tracks?genre=Jazz"); len(got) != 1 || got[0] != "t3" {
		t.Errorf("genre filter = %v", got)
	}
	if got := ids("/api/library/tracks?q=brav"); len(got) != 1 || got[0] != "t2" {
		t.Errorf("query filter = %v", got)
	}
	if got := ids("/api/library/tracks?artistId=a1"); len(got) != 2 {
		t.Errorf("artist filter = %v", got)
	}
	// Paging keeps the total, not the page size.
	code, body := e.apiDo(t, http.MethodGet, "/api/library/tracks?limit=2&offset=0", cookie, nil)
	if code != http.StatusOK {
		t.Fatalf("page: %d %s", code, body)
	}
	out := decodeMap(t, body)
	if total, _ := out["total"].(float64); total != 3 {
		t.Errorf("total = %v, want 3", out["total"])
	}
	if page, _ := out["tracks"].([]any); len(page) != 2 {
		t.Errorf("page size = %d", len(page))
	}
}

func TestScanEndpoint(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)

	code, raw := e.apiDo(t, http.MethodGet, "/api/scan", cookie, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/scan: %d %s", code, raw)
	}
	status := decodeMap(t, raw)
	if _, ok := status["scanning"].(bool); !ok {
		t.Errorf("scanning missing: %s", raw)
	}
	if n, _ := status["folderCount"].(float64); n < 1 {
		t.Errorf("folderCount = %v", status["folderCount"])
	}

	// POST asks the scanner to start; the test installs no trigger, so this
	// only has to answer with the current status.
	code, raw = e.apiDo(t, http.MethodPost, "/api/scan", cookie, map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("POST /api/scan: %d %s", code, raw)
	}
}

// Library cards ask getCoverArt for whatever id the payload carries. Both the
// album and the artist row must publish something resolvable, or every card
// renders as an empty tile.
func TestLibraryPayloadsCarryCoverIDs(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)
	ctx := context.Background()

	if err := e.db.UpsertArtist(ctx, "rcover", "Ado", "Ado"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertAlbum(ctx, "acover", "rcover", "Kyougen", "Kyougen", 2024, "Pop", ""); err != nil {
		t.Fatal(err)
	}

	code, raw := e.apiDo(t, http.MethodGet, "/api/library/albums", cookie, nil)
	if code != http.StatusOK {
		t.Fatalf("albums: %d %s", code, raw)
	}
	albums, _ := decodeMap(t, raw)["albums"].([]any)
	if len(albums) != 1 {
		t.Fatalf("albums = %v", albums)
	}
	album, _ := albums[0].(map[string]any)
	if album["coverArt"] != "acover" {
		t.Errorf("album coverArt = %v, want the album id", album["coverArt"])
	}

	code, raw = e.apiDo(t, http.MethodGet, "/api/library/artists", cookie, nil)
	if code != http.StatusOK {
		t.Fatalf("artists: %d %s", code, raw)
	}
	artists, _ := decodeMap(t, raw)["artists"].([]any)
	artist, _ := artists[0].(map[string]any)
	if artist["coverArt"] != "rcover" {
		t.Errorf("artist coverArt = %v, want the artist id", artist["coverArt"])
	}
}

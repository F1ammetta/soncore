package opensubsonic

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"soncore/internal/db"
)

func TestNormalizeSearchQuery(t *testing.T) {
	cases := []struct{ in, want string }{
		{``, ``},
		{`""`, ``},
		{`''`, ``},
		{`*`, ``},
		{` " " `, ``},
		{`"moon"`, `moon`},
		{`'moon'`, `moon`},
		{` "moon light" `, `moon light`},
		{`moon`, `moon`},
		{`"`, `"`}, // a single quote is a real search term
		{`**`, `**`},
	}
	for _, tc := range cases {
		if got := normalizeSearchQuery(tc.in); got != tc.want {
			t.Errorf("normalizeSearchQuery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestSearchQuotedEmptyEnumerates is the Symfonium sync path: it asks for the
// whole library with query="" (two literal quotes). Returning nothing there is
// why a client reports "0 tracks" after a successful login.
func TestSearchQuotedEmptyEnumerates(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e) // 3 artists, 3 albums, 6 tracks

	counts := func(query string) (int, int, int) {
		path := "/rest/search3?f=json&artistCount=50&albumCount=50&songCount=50&query=" +
			url.QueryEscape(query) + "&" + authQuery()
		resp, body := e.get(t, path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("query %q: status %d", query, resp.StatusCode)
		}
		env := decodeEnvelope(t, body)
		res, _ := env["searchResult3"].(map[string]any)
		asList := func(key string) int {
			if v, ok := res[key].([]any); ok {
				return len(v)
			}
			return 0
		}
		return asList("artist"), asList("album"), asList("song")
	}

	wantA, wantAl, wantS := counts("")
	if wantA == 0 || wantAl == 0 || wantS == 0 {
		t.Fatalf("truly empty query returned %d/%d/%d", wantA, wantAl, wantS)
	}

	for _, sentinel := range []string{`""`, `''`, `*`, ` " " `} {
		a, al, s := counts(sentinel)
		if a != wantA || al != wantAl || s != wantS {
			t.Errorf("query %q returned %d/%d/%d, want %d/%d/%d (the whole library)",
				sentinel, a, al, s, wantA, wantAl, wantS)
		}
	}
}

// Feishin pages search3 in blocks of 500 and treats a shorter page as the end
// of the list, so the server must honour a 500-row request instead of clamping
// it to 200 and reporting a 2,000-track library as 200 tracks.
func TestSearch3HonoursFeishinPageSize(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	ctx := context.Background()
	const extra = 210 // enough to exceed the old 200 cap
	if err := e.db.UpsertArtist(ctx, "artist-many", "Many", "Many"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertAlbum(ctx, "album-many", "artist-many", "Many", "Many", 2024, "Test", ""); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < extra; i++ {
		id := fmt.Sprintf("many-%03d", i)
		if err := e.db.UpsertTrack(ctx, db.Track{
			ID: id, AlbumID: "album-many", ArtistID: "artist-many",
			Title: id, SortTitle: id, TrackNumber: i + 1, DiscNumber: 1,
			Year: 2024, Genre: "Test", DurationMS: 180_000, Bitrate: 900,
			SampleRate: 44100, Channels: 2, BitDepth: 16, Format: "flac",
			FilePath: "/music/" + id + ".flac", FileMTime: 1, FileSize: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}

	path := "/rest/search3?f=json&query=&artistCount=500&albumCount=500&songCount=500&" + authQuery()
	resp, body := e.get(t, path)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	res, _ := decodeEnvelope(t, body)["searchResult3"].(map[string]any)
	songs, _ := res["song"].([]any)
	if len(songs) != extra+6 {
		t.Errorf("songs = %d, want %d (a 500-row page must not be clamped to 200)", len(songs), extra+6)
	}

	// The single-row probe Feishin uses to find the end of the library must
	// still see rows past the first page.
	_, body = e.get(t, "/rest/search3?f=json&query=&artistCount=0&albumCount=0&songCount=1&songOffset=200&"+authQuery())
	res, _ = decodeEnvelope(t, body)["searchResult3"].(map[string]any)
	if songs, _ := res["song"].([]any); len(songs) != 1 {
		t.Errorf("offset probe at 200 returned %d songs, want 1", len(songs))
	}
}

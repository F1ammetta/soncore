package opensubsonic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"soncore/internal/db"
	"soncore/internal/scrobble"
)

// seedInfoLibrary takes the two artists an info request needs.
func seedInfoLibrary(t *testing.T, e *testEnv) {
	t.Helper()
	ctx := context.Background()
	for _, a := range []struct{ id, name string }{
		{"artist-ado", "Ado"},
		{"artist-sullyoon", "SULLYOON"},
	} {
		if err := e.db.UpsertArtist(ctx, a.id, a.name, a.name); err != nil {
			t.Fatal(err)
		}
		if err := e.db.UpsertAlbum(ctx, "album-"+a.id, a.id, "Album "+a.name, "Album "+a.name, 2024, "Pop", ""); err != nil {
			t.Fatal(err)
		}
	}
}

func fakeLastFMInfo(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		switch r.PostForm.Get("method") {
		case "artist.getinfo":
			fmt.Fprint(w, `{"artist":{"name":"Ado","mbid":"mbid-ado","url":"https://last.fm/music/Ado",
				"image":[{"#text":"https://img/ado.jpg","size":"mega"}],
				"similar":{"artist":[{"name":"SULLYOON","image":[]},{"name":"Unknown Act","image":[]}]},
				"bio":{"summary":"A <a href=\"x\">Japanese</a> singer."}}}`)
		case "album.getinfo":
			fmt.Fprint(w, `{"album":{"name":"Kyougen","mbid":"mbid-album","url":"https://last.fm/music/Ado/Kyougen",
				"image":[{"#text":"https://img/album.jpg","size":"mega"}],"wiki":{"summary":"Debut <b>album</b>."}}}`)
		default:
			t.Errorf("unexpected last.fm method %s", r.PostForm.Get("method"))
			fmt.Fprint(w, `{"error":3,"message":"unknown"}`)
		}
	}))
}

func TestArtistInfo2WithLastFM(t *testing.T) {
	e := newTestEnv(t)
	seedInfoLibrary(t, e)
	srv := fakeLastFMInfo(t)
	defer srv.Close()
	e.handler.Scrobbler = &scrobble.Service{Client: scrobble.NewClient(srv.URL, "KEY", "SECRET")}

	_, body := e.get(t, "/rest/getArtistInfo2?f=json&id=artist-ado&"+authQuery())
	env := decodeEnvelope(t, body)
	info, ok := env["artistInfo2"].(map[string]any)
	if !ok || env["status"] != "ok" {
		t.Fatalf("response: %s", body)
	}
	if info["biography"] != "A Japanese singer." {
		t.Errorf("biography = %v", info["biography"])
	}
	if info["musicBrainzId"] != "mbid-ado" || info["largeImageUrl"] != "https://img/ado.jpg" {
		t.Errorf("info = %v", info)
	}
	similar, _ := info["similarArtist"].([]any)
	if len(similar) != 1 {
		t.Fatalf("similarArtist = %v (only local artists should be listed)", similar)
	}
	first, _ := similar[0].(map[string]any)
	if first["id"] != "artist-sullyoon" || first["name"] != "SULLYOON" {
		t.Errorf("similar artist = %v", first)
	}
}

// Without Last.fm credentials the endpoint must still answer, not error.
func TestArtistInfo2WithoutLastFM(t *testing.T) {
	e := newTestEnv(t)
	seedInfoLibrary(t, e)

	_, body := e.get(t, "/rest/getArtistInfo2?f=json&id=artist-ado&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("response: %s", body)
	}
	info, ok := env["artistInfo2"].(map[string]any)
	if !ok {
		t.Fatalf("missing artistInfo2: %s", body)
	}
	if _, has := info["biography"]; has {
		t.Errorf("biography should be omitted when empty: %s", body)
	}

	// The v1 method uses its own envelope key.
	_, body = e.get(t, "/rest/getArtistInfo?f=json&id=artist-ado&"+authQuery())
	env = decodeEnvelope(t, body)
	if _, ok := env["artistInfo"].(map[string]any); !ok {
		t.Fatalf("missing artistInfo: %s", body)
	}

	// A missing id is a protocol error, not a crash.
	_, body = e.get(t, "/rest/getArtistInfo2?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("missing id accepted: %s", body)
	}
}

func TestAlbumInfo2(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	if err := e.db.UpsertArtist(ctx, "artist-ado", "Ado", "Ado"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertAlbum(ctx, "album-1", "artist-ado", "Kyougen", "Kyougen", 2024, "Pop", "cover-1"); err != nil {
		t.Fatal(err)
	}
	srv := fakeLastFMInfo(t)
	defer srv.Close()
	e.handler.Scrobbler = &scrobble.Service{Client: scrobble.NewClient(srv.URL, "KEY", "SECRET")}

	_, body := e.get(t, "/rest/getAlbumInfo2?f=json&id=album-1&"+authQuery())
	env := decodeEnvelope(t, body)
	info, ok := env["albumInfo2"].(map[string]any)
	if !ok || env["status"] != "ok" {
		t.Fatalf("response: %s", body)
	}
	if info["notes"] != "Debut album." || info["musicBrainzId"] != "mbid-album" {
		t.Errorf("info = %v", info)
	}
}

// Album info without Last.fm should still offer the local cover.
func TestAlbumInfo2FallsBackToLocalCover(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	if err := e.db.UpsertArtist(ctx, "artist-ado", "Ado", "Ado"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertAlbum(ctx, "album-1", "artist-ado", "Kyougen", "Kyougen", 2024, "Pop", "cover-1"); err != nil {
		t.Fatal(err)
	}

	_, body := e.get(t, "/rest/getAlbumInfo?f=json&id=album-1&"+authQuery())
	env := decodeEnvelope(t, body)
	info, ok := env["albumInfo"].(map[string]any)
	if !ok {
		t.Fatalf("missing albumInfo: %s", body)
	}
	img, _ := info["largeImageUrl"].(string)
	if !strings.Contains(img, "/rest/getCoverArt?id=cover-1") {
		t.Errorf("image = %q", img)
	}
	if !strings.HasPrefix(img, "http://") {
		t.Errorf("image is not absolute: %q", img)
	}
}

func TestGetBookmarksEmpty(t *testing.T) {
	e := newTestEnv(t)

	_, body := e.get(t, "/rest/getBookmarks?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("response: %s", body)
	}
	bookmarks, ok := env["bookmarks"].(map[string]any)
	if !ok {
		t.Fatalf("missing bookmarks element: %s", body)
	}
	if list, ok := bookmarks["bookmark"].([]any); ok && len(list) != 0 {
		t.Errorf("bookmarks = %v", list)
	}
}

// Legacy `search` predates search2 and has its own envelope key.
func TestLegacySearch(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	if err := e.db.UpsertArtist(ctx, "artist-1", "Ado", "Ado"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertAlbum(ctx, "album-1", "artist-1", "Kyougen", "Kyougen", 2024, "Pop", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertTrack(ctx, db.Track{
		ID: "track-1", AlbumID: "album-1", ArtistID: "artist-1", Title: "Usseewa",
		FilePath: "ado/01.flac", Format: "flac", DurationMS: 200000, FileSize: 10, Bitrate: 320,
		CreatedAt: 1700000000, UpdatedAt: 1700000000,
	}); err != nil {
		t.Fatal(err)
	}

	_, body := e.get(t, "/rest/search?f=json&query=Ado&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("response: %s", body)
	}
	result, ok := env["searchResult"].(map[string]any)
	if !ok {
		t.Fatalf("missing searchResult key: %s", body)
	}
	artists, _ := result["artist"].([]any)
	if len(artists) == 0 {
		t.Fatalf("no artists in legacy search: %s", body)
	}

	// search2 keeps its own key.
	_, body = e.get(t, "/rest/search2?f=json&query=Ado&"+authQuery())
	env = decodeEnvelope(t, body)
	if _, ok := env["searchResult2"].(map[string]any); !ok {
		t.Fatalf("missing searchResult2: %s", body)
	}
}

func TestGetAvatarServesPNG(t *testing.T) {
	e := newTestEnv(t)

	resp, body := e.get(t, "/rest/getAvatar?f=json&username=alice&"+authQuery())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Errorf("content-type = %q", ct)
	}
	if len(body) < 8 || string(body[1:4]) != "PNG" {
		t.Errorf("not a PNG: %d bytes", len(body))
	}
}

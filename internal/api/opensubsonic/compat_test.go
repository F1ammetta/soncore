package opensubsonic

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"soncore/internal/db"
)

// postForm exercises the OpenSubsonic formPost extension: the same parameters
// in an urlencoded body, no query string at all.
func (e *testEnv) postForm(t *testing.T, path string, form url.Values) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Post(e.server.URL+path, "application/x-www-form-urlencoded",
		strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatalf("POST %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return resp, body
}

func formAuth() url.Values {
	salt := "abcdef"
	sum := md5.Sum([]byte(testPassword + salt))
	return url.Values{
		"u": {"alice"},
		"s": {salt},
		"t": {hex.EncodeToString(sum[:])},
		"f": {"json"},
		"v": {"1.16.1"},
		"c": {"Feishin"},
	}
}

// Feishin switches to POST as soon as a server advertises formPost, so auth,
// `f`, and every parameter have to arrive from the body.
func TestFormPostAuthenticates(t *testing.T) {
	e := newTestEnv(t)

	_, body := e.postForm(t, "/rest/getPlaylists.view", formAuth())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("formPost login failed: %s", body)
	}
	if _, ok := env["playlists"].(map[string]any); !ok {
		t.Fatalf("missing playlists element: %s", body)
	}

	// Parameters, not just credentials, must travel in the body.
	form := formAuth()
	form.Set("query", "Dou")
	_, body = e.postForm(t, "/rest/search3.view", form)
	env = decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("search3 over formPost: %s", body)
	}
	if _, ok := env["searchResult3"].(map[string]any); !ok {
		t.Fatalf("missing searchResult3: %s", body)
	}
}

func TestFormPostRejectsOtherContentTypes(t *testing.T) {
	e := newTestEnv(t)

	resp, err := http.Post(e.server.URL+"/rest/ping.view", "application/json",
		strings.NewReader(`{"u":"alice"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	// Subsonic errors are envelopes on HTTP 200, never a bare 4xx.
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	env := decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("json body accepted: %s", body)
	}
}

// folderCount is part of the scanStatus payload and clients validate it.
func TestScanStatusFolderCount(t *testing.T) {
	e := newTestEnv(t)

	_, body := e.get(t, "/rest/getScanStatus?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	status, ok := env["scanStatus"].(map[string]any)
	if !ok {
		t.Fatalf("missing scanStatus: %s", body)
	}
	if n, _ := status["folderCount"].(float64); n < 1 {
		t.Errorf("folderCount = %v, want at least 1", status["folderCount"])
	}
}

func TestJukeboxStatus(t *testing.T) {
	e := newTestEnv(t)

	_, body := e.get(t, "/rest/jukeboxControl?f=json&action=status&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("response: %s", body)
	}
	status, ok := env["jukeboxStatus"].(map[string]any)
	if !ok {
		t.Fatalf("missing jukeboxStatus: %s", body)
	}
	if status["playing"] != false || status["gain"].(float64) != 1 {
		t.Errorf("status = %v", status)
	}

	// Queue control is refused, but as a protocol error rather than a crash.
	_, body = e.get(t, "/rest/jukeboxControl?f=json&action=start&"+authQuery())
	env = decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("start accepted: %s", body)
	}
}

func TestInternetRadioCRUD(t *testing.T) {
	e := newTestEnv(t)

	_, body := e.get(t, "/rest/getInternetRadioStations?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("empty list: %s", body)
	}

	_, body = e.get(t, "/rest/createInternetRadioStation?f=json&name=Radio+Garden"+
		"&streamUrl=https%3A%2F%2Fexample.com%2Fradio&homePageUrl=https%3A%2F%2Fexample.com&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("create: %s", body)
	}

	_, body = e.get(t, "/rest/getInternetRadioStations?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	stations, _ := env["internetRadioStations"].(map[string]any)
	list, _ := stations["internetRadioStation"].([]any)
	if len(list) != 1 {
		t.Fatalf("stations = %v", stations)
	}
	first, _ := list[0].(map[string]any)
	if first["name"] != "Radio Garden" || first["streamUrl"] != "https://example.com/radio" {
		t.Errorf("station = %v", first)
	}
	id, _ := first["id"].(string)

	_, body = e.get(t, "/rest/updateInternetRadioStation?f=json&id="+id+
		"&name=Renamed&streamUrl=https%3A%2F%2Fexample.com%2Fnew&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("update: %s", body)
	}
	_, body = e.get(t, "/rest/getInternetRadioStations?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	stations, _ = env["internetRadioStations"].(map[string]any)
	list, _ = stations["internetRadioStation"].([]any)
	first, _ = list[0].(map[string]any)
	if first["name"] != "Renamed" || first["streamUrl"] != "https://example.com/new" {
		t.Errorf("after update = %v", first)
	}

	// Another user's station is invisible and cannot be touched.
	if err := e.db.CreateUser(context.Background(), db.User{ID: "user-2", Username: "bob", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	_, body = e.get(t, "/rest/deleteInternetRadioStation?f=json&id="+id+"&u=bob&s=x&t=y")
	env = decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("bob deleted alice's station: %s", body)
	}

	_, body = e.get(t, "/rest/deleteInternetRadioStation?f=json&id="+id+"&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("delete: %s", body)
	}
	_, body = e.get(t, "/rest/getInternetRadioStations?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	stations, _ = env["internetRadioStations"].(map[string]any)
	if list, ok := stations["internetRadioStation"].([]any); ok && len(list) != 0 {
		t.Errorf("station survived deletion: %v", list)
	}
}

func TestBookmarksRoundTrip(t *testing.T) {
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

	_, body := e.get(t, "/rest/getBookmarks?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	bookmarks, _ := env["bookmarks"].(map[string]any)
	if list, ok := bookmarks["bookmark"].([]any); ok && len(list) != 0 {
		t.Fatalf("expected none: %v", list)
	}

	_, body = e.get(t, "/rest/createBookmark?f=json&id=track-1&position=61000&comment=Chapter+2&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("create bookmark: %s", body)
	}

	_, body = e.get(t, "/rest/getBookmarks?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	bookmarks, _ = env["bookmarks"].(map[string]any)
	list, _ := bookmarks["bookmark"].([]any)
	if len(list) != 1 {
		t.Fatalf("bookmarks = %v", bookmarks)
	}
	bm, _ := list[0].(map[string]any)
	entry, _ := bm["entry"].(map[string]any)
	if entry["id"] != "track-1" || entry["title"] != "Usseewa" {
		t.Errorf("entry = %v", entry)
	}
	if bm["position"].(float64) != 61000 || bm["comment"] != "Chapter 2" || bm["username"] != "alice" {
		t.Errorf("bookmark = %v", bm)
	}

	// Creating again moves the position instead of duplicating the row.
	_, body = e.get(t, "/rest/createBookmark?f=json&id=track-1&position=90000&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("move bookmark: %s", body)
	}
	_, body = e.get(t, "/rest/getBookmarks?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	bookmarks, _ = env["bookmarks"].(map[string]any)
	list, _ = bookmarks["bookmark"].([]any)
	if len(list) != 1 {
		t.Fatalf("duplicate bookmark: %v", list)
	}
	if moved, _ := list[0].(map[string]any); moved["position"].(float64) != 90000 {
		t.Errorf("position = %v", moved["position"])
	}

	_, body = e.get(t, "/rest/deleteBookmark?f=json&id=track-1&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("delete bookmark: %s", body)
	}
	_, body = e.get(t, "/rest/getBookmarks?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	bookmarks, _ = env["bookmarks"].(map[string]any)
	if list, ok := bookmarks["bookmark"].([]any); ok && len(list) != 0 {
		t.Errorf("bookmark survived deletion: %v", list)
	}
}

// Features the server does not implement must answer cleanly: empty lists for
// the read side, a protocol error for the mutating side.
func TestUnsupportedFeaturesAnswerCleanly(t *testing.T) {
	e := newTestEnv(t)

	for _, tc := range []struct{ method, key string }{
		{"getShares", "shares"},
		{"getPodcasts", "podcasts"},
		{"getNewestPodcasts", "newestPodcasts"},
		{"getVideos", "videos"},
	} {
		_, body := e.get(t, "/rest/"+tc.method+"?f=json&"+authQuery())
		env := decodeEnvelope(t, body)
		if env["status"] != "ok" {
			t.Errorf("%s: %s", tc.method, body)
			continue
		}
		if _, ok := env[tc.key]; !ok {
			t.Errorf("%s: missing %s element: %s", tc.method, tc.key, body)
		}
	}

	for _, method := range []string{
		"createShare", "updateShare", "deleteShare",
		"refreshPodcasts", "createPodcastChannel",
		"getVideoInfo", "hls",
	} {
		_, body := e.get(t, "/rest/"+method+"?f=json&"+authQuery())
		env := decodeEnvelope(t, body)
		if env["status"] != "failed" {
			t.Errorf("%s accepted: %s", method, body)
		}
		if errObj, ok := env["error"].(map[string]any); ok {
			if msg, _ := errObj["message"].(string); msg == "" {
				t.Errorf("%s: empty error message", method)
			}
		}
	}
}

package opensubsonic

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"soncore/internal/db"
)

func ptr(v float64) *float64 { return &v }

// seedWebLibrary creates a small library with features and acoustic vectors so
// the mix engine has real candidates.
func seedWebLibrary(t *testing.T, e *testEnv) {
	t.Helper()
	ctx := context.Background()

	artists := []struct{ id, name string }{
		{"artist-a", "Alpha"},
		{"artist-b", "Beta"},
		{"artist-c", "Gamma"},
	}
	for _, a := range artists {
		if err := e.db.UpsertArtist(ctx, a.id, a.name, a.name); err != nil {
			t.Fatal(err)
		}
		if err := e.db.UpsertAlbum(ctx, "album-"+a.id, a.id, "Album "+a.name, "Album "+a.name, 2024, "Test", ""); err != nil {
			t.Fatal(err)
		}
	}

	type spec struct {
		artist          string
		title           string
		bpm, energy     float64
		key             string
		primaryVectorAt int
	}
	specs := []spec{
		{"artist-a", "A1", 120, 0.5, "8A", 0},
		{"artist-a", "A2", 122, 0.55, "9A", 0},
		{"artist-b", "B1", 126, 0.8, "3B", 5},
		{"artist-b", "B2", 175, 0.9, "2B", 9},
		{"artist-c", "C1", 90, 0.2, "11A", 14},
		{"artist-c", "C2", 92, 0.25, "10A", 14},
	}
	for i, s := range specs {
		id := fmt.Sprintf("track-%d", i)
		if err := e.db.UpsertTrack(ctx, db.Track{
			ID: id, AlbumID: "album-" + s.artist, ArtistID: s.artist,
			Title: s.title, SortTitle: s.title, TrackNumber: i + 1, DiscNumber: 1,
			Year: 2024, Genre: "Test", DurationMS: 180_000, Bitrate: 900,
			SampleRate: 44100, Channels: 2, BitDepth: 16, Format: "flac",
			FilePath: "/music/" + id + ".flac", FileMTime: 1, FileSize: 1,
		}); err != nil {
			t.Fatal(err)
		}
		if err := e.db.UpsertAudioFeatures(ctx, db.AudioFeatures{
			TrackID:    id,
			BPM:        ptr(s.bpm),
			Energy:     ptr(s.energy),
			Brightness: ptr(0.5),
			MusicalKey: s.key,
			Analyzer:   db.AnalyzerName,
		}); err != nil {
			t.Fatal(err)
		}
		v := make([]float32, db.VectorDim)
		v[s.primaryVectorAt] = 1
		if err := e.db.UpsertTrackVector(ctx, id, v); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *testEnv) login(t *testing.T) *http.Cookie {
	t.Helper()
	body := strings.NewReader(`{"username":"alice","password":"` + testPassword + `"}`)
	resp, err := http.Post(e.server.URL+"/api/login", "application/json", body)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("login status %d: %s", resp.StatusCode, raw)
	}
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatal("no session cookie")
	return nil
}

func (e *testEnv) apiDo(t *testing.T, method, path string, cookie *http.Cookie, payload any) (int, []byte) {
	t.Helper()
	var body io.Reader
	contentType := ""
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(raw)
		contentType = "application/json"
	}
	req, err := http.NewRequest(method, e.server.URL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, raw
}

func decodeMap(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode: %v (%s)", err, raw)
	}
	return out
}

func TestSPADoesNotShadowAPI(t *testing.T) {
	e := newTestEnv(t)

	// The OpenSubsonic API must still answer, not index.html.
	resp, body := e.get(t, "/rest/ping?f=json&"+authQuery())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if !strings.Contains(string(body), "subsonic-response") {
		t.Fatalf("API shadowed by SPA: %s", body)
	}

	// The root serves the app shell.
	resp, body = e.get(t, "/")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "<!doctype html>") {
		t.Fatalf("root: %d %s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("root content-type %q", ct)
	}
	if cache := resp.Header.Get("Cache-Control"); cache != "no-cache" {
		t.Errorf("index cache-control %q, want no-cache", cache)
	}

	// Unknown routes fall back to the shell (client-side routing).
	resp, body = e.get(t, "/explore/whatever")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "<!doctype html>") {
		t.Fatalf("spa fallback: %d %s", resp.StatusCode, body)
	}
}

func TestAPIRequiresSession(t *testing.T) {
	e := newTestEnv(t)
	status, _ := e.apiDo(t, http.MethodGet, "/api/library/tracks", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401", status)
	}
}

func TestAPIMutationsRequireJSON(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)

	// Form-encoded POST is exactly what a cross-site form could send.
	req, _ := http.NewRequest(http.MethodPost, e.server.URL+"/api/mixes",
		strings.NewReader(`name=evil`))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("status %d, want 415", resp.StatusCode)
	}
}

func TestAPILibraryTracksIncludesTelemetry(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)

	status, raw := e.apiDo(t, http.MethodGet, "/api/library/tracks?limit=10", cookie, nil)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	body := decodeMap(t, raw)
	if total := body["total"].(float64); total != 6 {
		t.Errorf("total = %v, want 6", total)
	}
	tracks, _ := body["tracks"].([]any)
	if len(tracks) != 6 {
		t.Fatalf("tracks = %d", len(tracks))
	}
	first := tracks[0].(map[string]any)
	if first["bpm"] == nil || first["key"] == nil {
		t.Errorf("telemetry missing: %v", first)
	}
	if first["analysed"] != true {
		t.Errorf("analysed = %v", first["analysed"])
	}
}

func TestAPIMixCRUDAndGeneration(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)

	status, raw := e.apiDo(t, http.MethodPost, "/api/mixes", cookie, map[string]any{
		"name":            "Alpha night",
		"seedArtistIds":   []string{"artist-a"},
		"diversityFactor": 0.2,
	})
	if status != http.StatusCreated {
		t.Fatalf("create status %d: %s", status, raw)
	}
	id := decodeMap(t, raw)["mix"].(map[string]any)["id"].(string)

	status, raw = e.apiDo(t, http.MethodGet, "/api/mixes/"+id+"?count=4", cookie, nil)
	if status != http.StatusOK {
		t.Fatalf("get status %d: %s", status, raw)
	}
	body := decodeMap(t, raw)
	tracks, _ := body["tracks"].([]any)
	if len(tracks) != 4 {
		t.Fatalf("generated %d tracks: %s", len(tracks), raw)
	}
	first := tracks[0].(map[string]any)
	if first["track"] == nil || first["relevance"] == nil {
		t.Errorf("step shape: %v", first)
	}
	// A1/A2 are the seeds and must lead.
	title := first["track"].(map[string]any)["title"]
	if title != "A1" && title != "A2" {
		t.Errorf("first track = %v, want a seed track", title)
	}
	if body["space"] != "acoustic" {
		t.Errorf("space = %v, want acoustic", body["space"])
	}

	status, raw = e.apiDo(t, http.MethodPatch, "/api/mixes/"+id, cookie, map[string]any{
		"name":            "Alpha night v2",
		"diversityFactor": 0.6,
	})
	if status != http.StatusOK {
		t.Fatalf("patch status %d: %s", status, raw)
	}
	if got := decodeMap(t, raw)["mix"].(map[string]any)["name"]; got != "Alpha night v2" {
		t.Errorf("name = %v", got)
	}

	status, _ = e.apiDo(t, http.MethodDelete, "/api/mixes/"+id, cookie, nil)
	if status != http.StatusOK {
		t.Fatalf("delete status %d", status)
	}
	status, _ = e.apiDo(t, http.MethodGet, "/api/mixes/"+id, cookie, nil)
	if status != http.StatusNotFound {
		t.Fatalf("get after delete = %d, want 404", status)
	}
}

func TestAPIVibeQuery(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)

	status, raw := e.apiDo(t, http.MethodPost, "/api/vibe/query", cookie, map[string]any{
		"prompt": "chill late night with Alpha",
		"count":  4,
	})
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	body := decodeMap(t, raw)

	matched, _ := body["matchedArtists"].([]any)
	if len(matched) != 1 || matched[0].(map[string]any)["name"] != "Alpha" {
		t.Errorf("matchedArtists = %v", body["matchedArtists"])
	}
	applied, _ := body["applied"].([]any)
	foundArtist := false
	for _, a := range applied {
		if a == "artist: Alpha" {
			foundArtist = true
		}
		if a == "low energy" {
			t.Error("numeric keyword rules must not come back")
		}
	}
	if !foundArtist {
		t.Errorf("applied = %v, want artist: Alpha", applied)
	}
	if body["unmatched"] != false {
		t.Errorf("unmatched = %v", body["unmatched"])
	}
	if body["diversity"] == nil {
		t.Error("diversity missing from preview")
	}
	tracks, _ := body["tracks"].([]any)
	if len(tracks) == 0 {
		t.Error("no preview tracks")
	}
	if body["space"] == nil {
		t.Error("space missing")
	}
}

func TestAPIVibeQueryUnmatched(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)

	status, raw := e.apiDo(t, http.MethodPost, "/api/vibe/query", cookie, map[string]any{
		"prompt": "something completely unrelated",
	})
	if status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if decodeMap(t, raw)["unmatched"] != true {
		t.Errorf("expected unmatched=true: %s", raw)
	}
}

func TestAPIStats(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)

	status, raw := e.apiDo(t, http.MethodGet, "/api/stats", cookie, nil)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	body := decodeMap(t, raw)
	lib := body["library"].(map[string]any)
	if lib["tracks"].(float64) != 6 {
		t.Errorf("tracks = %v", lib["tracks"])
	}
	if lib["analysed"].(float64) != 6 {
		t.Errorf("analysed = %v", lib["analysed"])
	}
	if _, ok := body["playback"]; !ok {
		t.Error("playback missing")
	}
}

func TestRESTAcceptsSessionCookie(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)

	// The UI streams through /rest/stream with the session cookie only.
	status, raw := e.apiDo(t, http.MethodGet, "/rest/ping?f=json", cookie, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"status":"ok"`) {
		t.Fatalf("cookie auth failed: %d %s", status, raw)
	}

	// A supplied-but-wrong Subsonic credential must never fall back to the
	// cookie, or the fallback would mask auth failures for real clients.
	status, raw = e.apiDo(t, http.MethodGet, "/rest/ping?f=json&u=alice&s=x&t=deadbeef", cookie, nil)
	if status != http.StatusOK || !strings.Contains(string(raw), `"status":"failed"`) {
		t.Fatalf("bad subsonic auth should fail even with a cookie: %d %s", status, raw)
	}
}

func TestAPITrackAnalysis(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)

	status, raw := e.apiDo(t, http.MethodGet, "/api/tracks/track-0/analysis", cookie, nil)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	body := decodeMap(t, raw)

	features, ok := body["features"].(map[string]any)
	if !ok {
		t.Fatalf("features missing: %v", body)
	}
	if features["bpm"].(float64) != 120 {
		t.Errorf("bpm = %v, want 120", features["bpm"])
	}

	comps, ok := body["components"].([]any)
	if !ok || len(comps) != 22 {
		t.Fatalf("components = %v", body["components"])
	}
	first := comps[0].(map[string]any)
	if first["name"] != "tempo" {
		t.Errorf("first component = %v, want tempo", first["name"])
	}
	// 120 BPM against a 120 reference is tempo = 0.
	if v := first["value"].(float64); v < -0.01 || v > 0.01 {
		t.Errorf("tempo component = %v, want ~0", v)
	}

	neighbours, ok := body["neighbours"].([]any)
	if !ok || len(neighbours) == 0 {
		t.Fatalf("neighbours = %v", body["neighbours"])
	}
	if body["space"] != "acoustic" {
		t.Errorf("space = %v", body["space"])
	}
	for _, n := range neighbours {
		if n.(map[string]any)["track"].(map[string]any)["id"] == "track-0" {
			t.Error("track appears in its own neighbour list")
		}
	}
}

func TestAPIReanalyze(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)

	var called string
	e.handler.Reanalyze = func(trackID, path string) { called = trackID }

	status, raw := e.apiDo(t, http.MethodPost, "/api/tracks/track-1/reanalyze", cookie, map[string]any{})
	if status != http.StatusAccepted {
		t.Fatalf("status %d: %s", status, raw)
	}
	if called != "track-1" {
		t.Errorf("hook called with %q", called)
	}

	// Without a hook the endpoint reports unavailability rather than lying.
	e.handler.Reanalyze = nil
	status, _ = e.apiDo(t, http.MethodPost, "/api/tracks/track-1/reanalyze", cookie, map[string]any{})
	if status != http.StatusServiceUnavailable {
		t.Errorf("status %d, want 503", status)
	}
}

// TestSavedPromptMixMatchesPreview is the regression for "the songs changed
// when I saved the mix": a prompt mix must regenerate through the same hybrid
// retriever as the preview.
func TestSavedPromptMixMatchesPreview(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)

	const count = 4

	// "test" matches the genre shared by all six seeded tracks, so the pool is
	// larger than the requested count.
	status, raw := e.apiDo(t, http.MethodPost, "/api/vibe/query", cookie, map[string]any{
		"prompt": "test",
		"count":  count,
	})
	if status != http.StatusOK {
		t.Fatalf("vibe status %d: %s", status, raw)
	}
	preview := decodeMap(t, raw)
	diversity := preview["diversity"].(float64)

	previewIDs := make([]string, 0, count)
	for _, s := range preview["tracks"].([]any) {
		previewIDs = append(previewIDs, s.(map[string]any)["track"].(map[string]any)["id"].(string))
	}
	if len(previewIDs) != count {
		t.Fatalf("preview returned %d tracks", len(previewIDs))
	}

	status, raw = e.apiDo(t, http.MethodPost, "/api/mixes", cookie, map[string]any{
		"name":            "Test mix",
		"promptText":      "test",
		"diversityFactor": diversity,
	})
	if status != http.StatusCreated {
		t.Fatalf("create status %d: %s", status, raw)
	}
	mixID := decodeMap(t, raw)["mix"].(map[string]any)["id"].(string)

	status, raw = e.apiDo(t, http.MethodGet, "/api/mixes/"+mixID+"?count="+strconv.Itoa(count), cookie, nil)
	if status != http.StatusOK {
		t.Fatalf("get status %d: %s", status, raw)
	}
	body := decodeMap(t, raw)
	savedIDs := make([]string, 0, count)
	for _, s := range body["tracks"].([]any) {
		savedIDs = append(savedIDs, s.(map[string]any)["track"].(map[string]any)["id"].(string))
	}

	if strings.Join(previewIDs, ",") != strings.Join(savedIDs, ",") {
		t.Fatalf("saved mix differs from preview:\n preview %v\n saved   %v", previewIDs, savedIDs)
	}
	if body["space"] == nil {
		t.Error("space missing from saved mix")
	}
}

func TestPublishMixAsPlaylist(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)

	status, raw := e.apiDo(t, http.MethodPost, "/api/mixes", cookie, map[string]any{
		"name":            "Published mix",
		"promptText":      "test",
		"diversityFactor": 0.35,
	})
	if status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, raw)
	}
	mixID := decodeMap(t, raw)["mix"].(map[string]any)["id"].(string)

	status, raw = e.apiDo(t, http.MethodPost, "/api/mixes/"+mixID+"/publish", cookie, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("publish: %d %s", status, raw)
	}
	pub := decodeMap(t, raw)
	playlistID := pub["playlistId"].(string)
	if pub["trackCount"].(float64) == 0 {
		t.Fatal("published an empty playlist")
	}

	// The playlist must be visible through the Subsonic API that Symfonium
	// uses, not just through /api.
	_, body := e.apiDo(t, http.MethodGet, "/rest/getPlaylists?f=json", cookie, nil)
	plays := decodeEnvelope(t, body)
	list, _ := plays["playlists"].(map[string]any)["playlist"].([]any)
	found := false
	for _, p := range list {
		if p.(map[string]any)["id"] == playlistID {
			found = true
			if p.(map[string]any)["songCount"].(float64) == 0 {
				t.Error("playlist has no songs")
			}
		}
	}
	if !found {
		t.Fatalf("published playlist not in getPlaylists: %s", body)
	}

	// And getPlaylist returns the tracks in mix order.
	_, body = e.apiDo(t, http.MethodGet, "/rest/getPlaylist?f=json&id="+playlistID, cookie, nil)
	got := decodeEnvelope(t, body)
	entries, _ := got["playlist"].(map[string]any)["entry"].([]any)
	if len(entries) == 0 {
		t.Fatalf("getPlaylist returned no entries: %s", body)
	}

	// Publishing again updates the same playlist instead of duplicating it.
	status, raw = e.apiDo(t, http.MethodPost, "/api/mixes/"+mixID+"/publish", cookie, map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("republish: %d %s", status, raw)
	}
	if again := decodeMap(t, raw)["playlistId"].(string); again != playlistID {
		t.Errorf("republish created a new playlist: %s vs %s", again, playlistID)
	}
	n, err := e.db.CountTracks(context.Background())
	if err != nil || n != 6 {
		t.Fatalf("library changed: %d (%v)", n, err)
	}

	// The mix response reports the link.
	_, raw = e.apiDo(t, http.MethodGet, "/api/mixes/"+mixID, cookie, nil)
	if got := decodeMap(t, raw)["playlistId"]; got != playlistID {
		t.Errorf("playlistId in mix = %v, want %s", got, playlistID)
	}

	// Unpublish removes it.
	status, _ = e.apiDo(t, http.MethodDelete, "/api/mixes/"+mixID+"/publish", cookie, nil)
	if status != http.StatusOK {
		t.Fatalf("unpublish status %d", status)
	}
	if _, err := e.db.MixPlaylistID(context.Background(), mixID); err == nil {
		t.Error("playlist still linked after unpublish")
	}
}

func TestRefreshDueMixes(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)
	ctx := context.Background()

	status, raw := e.apiDo(t, http.MethodPost, "/api/mixes", cookie, map[string]any{
		"name":                "Auto mix",
		"promptText":          "test",
		"diversityFactor":     0.35,
		"refreshIntervalMins": 60,
	})
	if status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, raw)
	}
	mixID := decodeMap(t, raw)["mix"].(map[string]any)["id"].(string)
	if status, _ := e.apiDo(t, http.MethodPost, "/api/mixes/"+mixID+"/publish", cookie, map[string]any{}); status != http.StatusOK {
		t.Fatalf("publish status %d", status)
	}

	// Not due yet.
	if n, err := e.handler.RefreshDueMixes(ctx); err != nil || n != 0 {
		t.Fatalf("refreshed %d (%v) before it was due", n, err)
	}

	// Backdate the playlist so it becomes due.
	if _, err := e.db.ExecContext(ctx,
		`UPDATE playlists SET updated_at = updated_at - 7200 WHERE smart_mix_id = ?`, mixID); err != nil {
		t.Fatal(err)
	}
	if n, err := e.handler.RefreshDueMixes(ctx); err != nil || n != 1 {
		t.Fatalf("refreshed %d (%v), want 1", n, err)
	}
	// Interval 0 means manual only.
	if _, err := e.db.ExecContext(ctx,
		`UPDATE smart_mixes SET refresh_interval_mins = 0 WHERE id = ?`, mixID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.ExecContext(ctx,
		`UPDATE playlists SET updated_at = updated_at - 7200 WHERE smart_mix_id = ?`, mixID); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.handler.RefreshDueMixes(ctx); n != 0 {
		t.Errorf("manual-only mix was refreshed automatically")
	}
}

// A single and the album cut can sit at distance ~0; the neighbour list must
// not show the same song twice.
func TestAPITrackAnalysisDeduplicatesEditions(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	cookie := e.login(t)
	ctx := context.Background()

	if err := e.db.UpsertTrack(ctx, db.Track{
		ID: "track-dup", AlbumID: "album-artist-a", ArtistID: "artist-a",
		Title: "A1 (Single)", SortTitle: "A1 (Single)", TrackNumber: 9, DiscNumber: 1,
		Year: 2024, Genre: "Test", DurationMS: 180_000, Bitrate: 900,
		SampleRate: 44100, Channels: 2, BitDepth: 16, Format: "flac",
		FilePath: "/music/track-dup.flac", FileMTime: 1, FileSize: 1,
	}); err != nil {
		t.Fatal(err)
	}
	v := make([]float32, db.VectorDim)
	v[0] = 1
	if err := e.db.UpsertTrackVector(ctx, "track-dup", v); err != nil {
		t.Fatal(err)
	}

	status, raw := e.apiDo(t, http.MethodGet, "/api/tracks/track-0/analysis", cookie, nil)
	if status != http.StatusOK {
		t.Fatalf("status %d: %s", status, raw)
	}
	body := decodeMap(t, raw)
	neighbours, _ := body["neighbours"].([]any)
	if len(neighbours) == 0 {
		t.Fatal("no neighbours")
	}
	for _, n := range neighbours {
		title, _ := n.(map[string]any)["track"].(map[string]any)["title"].(string)
		if title == "A1 (Single)" {
			t.Errorf("alternate edition leaked into neighbours: %v", title)
		}
	}
}

package opensubsonic

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"soncore/internal/db"
)

// seedSonicLibrary creates tracks with hand-built vectors so ordering is
// deterministic and independent of the feature projection.
func seedSonicLibrary(t *testing.T, e *testEnv) {
	t.Helper()
	ctx := context.Background()

	if err := e.db.UpsertArtist(ctx, "artist-1", "Sonic Artist", "Sonic Artist"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertAlbum(ctx, "album-1", "artist-1", "Sonic Album", "Sonic Album", 2024, "Electronic", ""); err != nil {
		t.Fatal(err)
	}

	for i, id := range []string{"seed", "near", "far", "other"} {
		if err := e.db.UpsertTrack(ctx, db.Track{
			ID: id, AlbumID: "album-1", ArtistID: "artist-1",
			Title: id, SortTitle: id, TrackNumber: i + 1, DiscNumber: 1,
			Year: 2024, Genre: "Electronic", DurationMS: 180_000, Bitrate: 900,
			SampleRate: 44100, Channels: 2, BitDepth: 16, Format: "flac",
			FilePath: fmt.Sprintf("/music/%s.flac", id), FileMTime: 1, FileSize: 1,
		}); err != nil {
			t.Fatal(err)
		}
	}

	unit := func(primary int) []float32 {
		v := make([]float32, db.VectorDim)
		v[primary] = 1
		return v
	}
	seed := unit(0)
	near := unit(0)
	near[1] = 0.2
	for id, v := range map[string][]float32{
		"seed":  seed,
		"near":  near,
		"far":   unit(7),
		"other": unit(11),
	} {
		if err := e.db.UpsertTrackVector(ctx, id, v); err != nil {
			t.Fatalf("vector %s: %v", id, err)
		}
	}
}

func TestSonicSimilarTracks(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)

	_, body := e.get(t, "/rest/getSonicSimilarTracks?f=json&id=seed&count=2&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("status: %v (%s)", env["status"], body)
	}

	matches, ok := env["sonicMatch"].([]any)
	if !ok || len(matches) != 2 {
		t.Fatalf("sonicMatch = %v", env["sonicMatch"])
	}
	first := matches[0].(map[string]any)
	entry := first["entry"].(map[string]any)
	if entry["id"] != "near" {
		t.Errorf("first match = %v, want near", entry["id"])
	}
	if entry["title"] == nil || entry["album"] == nil {
		t.Errorf("entry is not a full Child: %v", entry)
	}

	sim0 := first["similarity"].(float64)
	sim1 := matches[1].(map[string]any)["similarity"].(float64)
	if !(sim0 > sim1 && sim1 >= 0 && sim0 <= 1) {
		t.Errorf("similarities not normalised/descending: %f, %f", sim0, sim1)
	}

	// The seed must never be returned as its own neighbour.
	for _, m := range matches {
		if m.(map[string]any)["entry"].(map[string]any)["id"] == "seed" {
			t.Error("seed returned as its own match")
		}
	}
}

func TestSonicSimilarTracksUnanalyzedIsEmpty(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)
	if err := e.db.DeleteTrackVector(context.Background(), "far"); err != nil {
		t.Fatal(err)
	}

	_, body := e.get(t, "/rest/getSonicSimilarTracks?f=json&id=far&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("status: %v (%s)", env["status"], body)
	}
	if _, present := env["sonicMatch"]; present {
		t.Errorf("expected no sonicMatch for an unanalyzed track, got %v", env["sonicMatch"])
	}
}

func TestSonicPrefersEmbeddings(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)
	ctx := context.Background()

	// Acoustic space says "near" is closest (see seedSonicLibrary). Build an
	// embedding space where "far" is closest instead: if the handler prefers
	// embeddings, "far" must win.
	unit := func(primary int, tail float32) []float32 {
		v := make([]float32, db.EmbeddingDim)
		v[primary] = 1
		if primary+1 < len(v) && tail != 0 {
			v[primary+1] = tail
		}
		return v
	}
	for id, v := range map[string][]float32{
		"seed":  unit(100, 0),
		"far":   unit(100, 0.05),
		"near":  unit(300, 0),
		"other": unit(400, 0),
	} {
		if err := e.db.UpsertTrackEmbedding(ctx, id, "test-model", v); err != nil {
			t.Fatalf("embedding %s: %v", id, err)
		}
	}

	_, body := e.get(t, "/rest/getSonicSimilarTracks?f=json&id=seed&count=1&"+authQuery())
	env := decodeEnvelope(t, body)
	matches, ok := env["sonicMatch"].([]any)
	if !ok || len(matches) != 1 {
		t.Fatalf("sonicMatch = %v", env["sonicMatch"])
	}
	got := matches[0].(map[string]any)["entry"].(map[string]any)["id"]
	if got != "far" {
		t.Errorf("first match = %v, want far from the embedding space", got)
	}
	if n, err := e.db.CountTrackEmbeddings(ctx); err != nil || n != 4 {
		t.Errorf("embeddings = %d (%v), want 4", n, err)
	}
}

func TestSonicEmbeddingOnlyTrack(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)
	ctx := context.Background()

	// Drop the acoustic vector and give the track an embedding: the endpoint
	// must still work rather than reporting "not analysed".
	if err := e.db.DeleteTrackVector(ctx, "seed"); err != nil {
		t.Fatal(err)
	}
	v := make([]float32, db.EmbeddingDim)
	v[7] = 1
	if err := e.db.UpsertTrackEmbedding(ctx, "seed", "test-model", v); err != nil {
		t.Fatal(err)
	}
	other := make([]float32, db.EmbeddingDim)
	other[7] = 0.9
	other[8] = 0.1
	if err := e.db.UpsertTrackEmbedding(ctx, "other", "test-model", other); err != nil {
		t.Fatal(err)
	}

	_, body := e.get(t, "/rest/getSonicSimilarTracks?f=json&id=seed&count=1&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("status: %v (%s)", env["status"], body)
	}
	matches, _ := env["sonicMatch"].([]any)
	if len(matches) != 1 {
		t.Fatalf("sonicMatch = %v", env["sonicMatch"])
	}
	if got := matches[0].(map[string]any)["entry"].(map[string]any)["id"]; got != "other" {
		t.Errorf("match = %v, want other", got)
	}
}

func TestSonicSimilarTracksValidation(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)

	_, body := e.get(t, "/rest/getSonicSimilarTracks?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	errObj, _ := env["error"].(map[string]any)
	if int(errObj["code"].(float64)) != ErrMissingParameter {
		t.Errorf("missing id: %v", env)
	}

	_, body = e.get(t, "/rest/getSonicSimilarTracks?f=json&id=nope&"+authQuery())
	env = decodeEnvelope(t, body)
	errObj, _ = env["error"].(map[string]any)
	if int(errObj["code"].(float64)) != ErrNotFound {
		t.Errorf("unknown id: %v", env)
	}
}

func TestFindSonicPath(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)

	_, body := e.get(t, "/rest/findSonicPath?f=json&startSongId=seed&endSongId=far&count=5&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("status: %v (%s)", env["status"], body)
	}
	matches, ok := env["sonicMatch"].([]any)
	if !ok || len(matches) < 2 {
		t.Fatalf("sonicMatch = %v", env["sonicMatch"])
	}
	if len(matches) > 5 {
		t.Errorf("path longer than count: %d", len(matches))
	}
	firstID := matches[0].(map[string]any)["entry"].(map[string]any)["id"]
	lastID := matches[len(matches)-1].(map[string]any)["entry"].(map[string]any)["id"]
	if firstID != "seed" || lastID != "far" {
		t.Errorf("path endpoints = %v..%v, want seed..far", firstID, lastID)
	}
	if sim := matches[0].(map[string]any)["similarity"].(float64); sim != 1 {
		t.Errorf("first similarity = %v, want 1", sim)
	}
}

func TestFindSonicPathSameTrack(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)

	_, body := e.get(t, "/rest/findSonicPath?f=json&startSongId=seed&endSongId=seed&"+authQuery())
	env := decodeEnvelope(t, body)
	matches, _ := env["sonicMatch"].([]any)
	if len(matches) != 1 {
		t.Fatalf("same-track path = %v", env["sonicMatch"])
	}
	if sim := matches[0].(map[string]any)["similarity"].(float64); sim != 1 {
		t.Errorf("similarity = %v", sim)
	}
}

func TestGetSimilarSongs2(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)

	_, body := e.get(t, "/rest/getSimilarSongs2?f=json&id=seed&count=2&"+authQuery())
	env := decodeEnvelope(t, body)
	payload, ok := env["similarSongs2"].(map[string]any)
	if !ok {
		t.Fatalf("similarSongs2 missing: %s", body)
	}
	songs, _ := payload["song"].([]any)
	if len(songs) != 2 {
		t.Fatalf("songs = %v", songs)
	}
	if songs[0].(map[string]any)["id"] != "near" {
		t.Errorf("first song = %v, want near", songs[0].(map[string]any)["id"])
	}

	// The legacy endpoint uses the old envelope key.
	_, body = e.get(t, "/rest/getSimilarSongs?f=json&id=seed&count=1&"+authQuery())
	env = decodeEnvelope(t, body)
	if _, ok := env["similarSongs"].(map[string]any); !ok {
		t.Fatalf("similarSongs missing: %s", body)
	}
}

func TestGetSimilarSongs2FallsBackWithoutVector(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)
	if err := e.db.DeleteTrackVector(context.Background(), "far"); err != nil {
		t.Fatal(err)
	}

	_, body := e.get(t, "/rest/getSimilarSongs2?f=json&id=far&count=3&"+authQuery())
	env := decodeEnvelope(t, body)
	payload, ok := env["similarSongs2"].(map[string]any)
	if !ok {
		t.Fatalf("similarSongs2 missing: %s", body)
	}
	// Fallback is same album, so the other three tracks come back.
	songs, _ := payload["song"].([]any)
	if len(songs) == 0 {
		t.Error("expected album fallback results")
	}
	for _, s := range songs {
		if s.(map[string]any)["id"] == "far" {
			t.Error("seed included in fallback results")
		}
	}
}

func TestSonicSimilarTracksXML(t *testing.T) {
	e := newTestEnv(t)
	seedSonicLibrary(t, e)

	_, body := e.get(t, "/rest/getSonicSimilarTracks?f=xml&id=seed&count=1&"+authQuery())
	s := string(body)
	for _, want := range []string{"<sonicMatch>", "<entry ", "<similarity>", "</sonicMatch>"} {
		if !strings.Contains(s, want) {
			t.Errorf("XML missing %q: %s", want, s)
		}
	}
}

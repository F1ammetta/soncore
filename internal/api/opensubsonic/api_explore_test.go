package opensubsonic

import (
	"context"
	"net/http"
	"testing"

	"soncore/internal/db"
)

// The acoustic map is a cached projection of every analysed track.
func TestExploreProjection(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)
	ctx := context.Background()

	// Two clearly separated groups so the projection has something to show.
	seed := []struct {
		id    string
		vec   []float32
		title string
	}{
		{"t1", vecWith(0, 1), "Quiet one"},
		{"t2", vecWith(0, 0.9), "Quiet two"},
		{"t3", vecWith(21, 1), "Loud one"},
	}
	for _, s := range seed {
		if err := e.db.UpsertTrack(ctx, db.Track{
			ID: s.id, Title: s.title, SortTitle: s.title, FilePath: s.id + ".flac",
			Format: "flac", DurationMS: 60000, FileSize: 1000, Bitrate: 320,
		}); err != nil {
			t.Fatal(err)
		}
		bpm := 90.0
		energy := 0.2
		if s.id == "t3" {
			bpm, energy = 160, 0.9
		}
		if err := e.db.UpsertAudioFeatures(ctx, db.AudioFeatures{
			TrackID: s.id, BPM: &bpm, Energy: &energy, MusicalKey: "8A",
		}); err != nil {
			t.Fatal(err)
		}
		if err := e.db.UpsertTrackVector(ctx, s.id, s.vec); err != nil {
			t.Fatal(err)
		}
	}

	code, raw := e.apiDo(t, http.MethodGet, "/api/explore?space=acoustic", cookie, nil)
	if code != http.StatusOK {
		t.Fatalf("explore: %d %s", code, raw)
	}
	out := decodeMap(t, raw)
	if out["space"] != "acoustic" {
		t.Errorf("space = %v", out["space"])
	}
	points, _ := out["points"].([]any)
	if len(points) != 3 {
		t.Fatalf("points = %d (%s)", len(points), raw)
	}
	byID := map[string]map[string]any{}
	for _, row := range points {
		p, _ := row.(map[string]any)
		byID[p["id"].(string)] = p
	}
	if byID["t1"] == nil || byID["t3"] == nil {
		t.Fatalf("missing points: %s", raw)
	}
	for _, p := range byID {
		x, _ := p["x"].(float64)
		y, _ := p["y"].(float64)
		if x < -1 || x > 1 || y < -1 || y > 1 {
			t.Errorf("coordinate out of range: %v", p)
		}
		if p["title"] == "" {
			t.Errorf("point lost its title: %v", p)
		}
	}
	// Quiet and loud tracks must not land on the same spot.
	if byID["t1"]["x"] == byID["t3"]["x"] && byID["t1"]["y"] == byID["t3"]["y"] {
		t.Errorf("separated tracks overlap: %v vs %v", byID["t1"], byID["t3"])
	}

	// Second call is served from the cache; refresh=1 recomputes.
	_, raw = e.apiDo(t, http.MethodGet, "/api/explore?space=acoustic", cookie, nil)
	if cached := decodeMap(t, raw)["cached"]; cached != true {
		t.Errorf("second call not cached: %v", cached)
	}
	_, raw = e.apiDo(t, http.MethodGet, "/api/explore?space=acoustic&refresh=1", cookie, nil)
	if cached := decodeMap(t, raw)["cached"]; cached != false {
		t.Errorf("refresh did not recompute: %v", cached)
	}
}

// The map requires a session like the rest of /api.
func TestExploreRequiresSession(t *testing.T) {
	e := newTestEnv(t)
	resp, body := e.get(t, "/api/explore")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
}

// vecWith builds a db.VectorDim vector with a single hot dimension.
func vecWith(dim int, value float32) []float32 {
	v := make([]float32, db.VectorDim)
	v[dim] = value
	return v
}

// The map's neighbour endpoint must use the space the map is showing, not the
// OpenSubsonic default (which prefers embeddings whenever they exist).
func TestExploreNeighboursUseRequestedSpace(t *testing.T) {
	e := newTestEnv(t)
	cookie := e.login(t)
	ctx := context.Background()

	for _, s := range []struct {
		id  string
		vec []float32
	}{
		{"n1", vecWith(0, 1)},
		{"n2", vecWith(1, 1)},
		{"n3", vecWith(2, 1)},
	} {
		if err := e.db.UpsertTrack(ctx, db.Track{
			ID: s.id, Title: s.id, SortTitle: s.id, FilePath: s.id + ".flac",
			Format: "flac", DurationMS: 60000, FileSize: 1000, Bitrate: 320,
		}); err != nil {
			t.Fatal(err)
		}
		if err := e.db.UpsertTrackVector(ctx, s.id, s.vec); err != nil {
			t.Fatal(err)
		}
	}

	code, raw := e.apiDo(t, http.MethodGet, "/api/explore/neighbours?id=n1&space=acoustic&count=2", cookie, nil)
	if code != http.StatusOK {
		t.Fatalf("neighbours: %d %s", code, raw)
	}
	out := decodeMap(t, raw)
	ids, _ := out["ids"].([]any)
	if len(ids) != 2 {
		t.Fatalf("ids = %v (%s)", ids, raw)
	}
	for _, id := range ids {
		if id == "n1" {
			t.Errorf("seed leaked into neighbours: %v", ids)
		}
	}
}

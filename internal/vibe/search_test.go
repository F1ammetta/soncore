package vibe

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"soncore/internal/db"
)

func openDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "vibe.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func unit(primary int) []float32 {
	v := make([]float32, db.EmbeddingDim)
	v[primary] = 1
	return v
}

func f(v float64) *float64 { return &v }

// seed builds two clusters: three "Folk" tracks and three "Metal" ones, with
// embeddings in separate regions so centroid and kNN behaviour is checkable.
func seed(t *testing.T, d *db.DB) {
	t.Helper()
	ctx := context.Background()

	for _, a := range []struct{ id, name string }{
		{"artist-folk", "Forest Folk"},
		{"artist-metal", "Iron Metal"},
	} {
		if err := d.UpsertArtist(ctx, a.id, a.name, a.name); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.UpsertAlbum(ctx, "album-folk", "artist-folk", "Tales of Moss", "Tales of Moss", 2024, "Folk", ""); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertAlbum(ctx, "album-metal", "artist-metal", "Furnace", "Furnace", 2024, "Metal", ""); err != nil {
		t.Fatal(err)
	}

	type spec struct {
		id, artist, album, title, genre string
		bpm, energy                     float64
		vector                          int
	}
	specs := []spec{
		{"f1", "artist-folk", "album-folk", "Moss Lantern", "Folk", 90, 0.25, 0},
		{"f2", "artist-folk", "album-folk", "Willow Hymn", "Folk", 92, 0.30, 0},
		{"f3", "artist-folk", "album-folk", "Riverbed", "Folk", 88, 0.20, 1},
		{"m1", "artist-metal", "album-metal", "Furnace Door", "Metal", 170, 0.92, 300},
		{"m2", "artist-metal", "album-metal", "Ash Crown", "Metal", 175, 0.95, 300},
		{"m3", "artist-metal", "album-metal", "Iron Throat", "Metal", 165, 0.90, 301},
	}
	for _, s := range specs {
		if err := d.UpsertTrack(ctx, db.Track{
			ID: s.id, ArtistID: s.artist, AlbumID: s.album,
			Title: s.title, SortTitle: s.title, TrackNumber: 1, DiscNumber: 1,
			Genre: s.genre, DurationMS: 180_000, Bitrate: 900, SampleRate: 44_100,
			Channels: 2, BitDepth: 16, Format: "flac",
			FilePath: "/music/" + s.id + ".flac", FileMTime: 1, FileSize: 1,
		}); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertAudioFeatures(ctx, db.AudioFeatures{
			TrackID: s.id, BPM: f(s.bpm), Energy: f(s.energy),
			Brightness: f(0.5), MusicalKey: "8A", Analyzer: db.AnalyzerName,
		}); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertTrackEmbedding(ctx, s.id, "test", unit(s.vector)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGenrePromptPicksTheCluster(t *testing.T) {
	d := openDB(t)
	seed(t, d)

	res, err := (&Searcher{DB: d}).Search(context.Background(), "folk", Options{Count: 3})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Matched {
		t.Fatal("expected a match")
	}
	if len(res.Steps) != 3 {
		t.Fatalf("got %d steps", len(res.Steps))
	}
	for _, step := range res.Steps {
		if !strings.HasPrefix(step.TrackID, "f") {
			t.Errorf("non-folk track %s in genre mix: %v", step.TrackID, trackIDs(res))
		}
	}
	if !containsSignal(res.Applied, "genre: folk") {
		t.Errorf("applied = %v", res.Applied)
	}
}

func TestArtistPromptPicksTheArtist(t *testing.T) {
	d := openDB(t)
	seed(t, d)

	res, err := (&Searcher{DB: d}).Search(context.Background(), "iron", Options{Count: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Artists) == 0 || res.Artists[0].Name != "Iron Metal" {
		t.Errorf("artists = %v", res.Artists)
	}
	for _, step := range res.Steps {
		if !strings.HasPrefix(step.TrackID, "m") {
			t.Errorf("non-metal track %s: %v", step.TrackID, trackIDs(res))
		}
	}
}

func TestUnmatchedPromptIsHonest(t *testing.T) {
	d := openDB(t)
	seed(t, d)

	res, err := (&Searcher{DB: d}).Search(context.Background(), "zzzz qqqq", Options{Count: 4})
	if err != nil {
		t.Fatal(err)
	}
	if res.Matched {
		t.Errorf("expected unmatched, got applied %v", res.Applied)
	}
	if len(res.Steps) == 0 {
		t.Error("unmatched prompt should still return a generic mix")
	}
}

func TestSemanticLayer(t *testing.T) {
	d := openDB(t)
	seed(t, d)

	s := &Searcher{
		DB: d,
		EmbedText: func(context.Context, string) ([]float32, error) {
			return unit(300), nil
		},
	}
	res, err := s.Search(context.Background(), "whatever", Options{Count: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Matched || !containsSignal(res.Applied, "semantic prompt") {
		t.Fatalf("applied = %v", res.Applied)
	}
	for _, step := range res.Steps {
		if !strings.HasPrefix(step.TrackID, "m") {
			t.Errorf("semantic query returned %s; want the metal cluster: %v", step.TrackID, trackIDs(res))
		}
	}
}

func TestEmbedTextFailureIsNotFatal(t *testing.T) {
	d := openDB(t)
	seed(t, d)

	s := &Searcher{
		DB: d,
		EmbedText: func(context.Context, string) ([]float32, error) {
			return nil, errors.New("model unavailable")
		},
	}
	res, err := s.Search(context.Background(), "folk", Options{Count: 2})
	if err != nil {
		t.Fatalf("search failed: %v", err)
	}
	if len(res.Steps) != 2 {
		t.Fatalf("got %d steps", len(res.Steps))
	}
}

func TestTokenizeAndGenreSplit(t *testing.T) {
	got := tokenize("Ethereal Forest-Folk, late night!")
	want := []string{"ethereal", "forest", "folk", "late", "night"}
	if len(got) != len(want) {
		t.Fatalf("tokenize = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("token %d = %q, want %q", i, got[i], want[i])
		}
	}

	genres := splitGenres("Rock; Pop/Fusion")
	if len(genres) != 3 || genres[0] != "rock" || genres[2] != "fusion" {
		t.Errorf("splitGenres = %v", genres)
	}
}

func TestNameMatchesIsConservative(t *testing.T) {
	if !nameMatches("iron metal", "iron") {
		t.Error("word match failed")
	}
	if nameMatches("iron metal", "in") {
		t.Error("two-letter tokens must only match exactly")
	}
	if !nameMatches("folk", "folk") {
		t.Error("exact match failed")
	}
	// The regression: "night" must not match "nightcore".
	if nameMatches("nightcore reality", "night") {
		t.Error("partial word matched; word boundaries are required")
	}
	if !nameMatches("black night", "night") {
		t.Error("whole-word match failed")
	}
	if nameMatches("live at tokyo dome", "live") {
		t.Error("metadata stopword seeded a lexical match")
	}
	if metadataMatch("black night", "night") {
		t.Error("mood word seeded a metadata match")
	}
	if !nameMatches("dark ambient", "dark") {
		t.Error("mood words must still match genre tags")
	}
	// CJK has no spaces, so substring matching is correct there.
	if !nameMatches("最终观测", "观测") {
		t.Error("CJK substring match failed")
	}
}

func trackIDs(res *Result) []string {
	out := make([]string, len(res.Steps))
	for i, s := range res.Steps {
		out[i] = s.TrackID
	}
	return out
}

func containsSignal(signals []string, want string) bool {
	for _, s := range signals {
		if s == want {
			return true
		}
	}
	return false
}

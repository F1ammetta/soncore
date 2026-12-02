package db

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func openEmbedTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "embed.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func unitEmbedding(primary int) []float32 {
	v := make([]float32, EmbeddingDim)
	v[primary] = 1
	return v
}

func TestEmbeddingRoundTripAndKNN(t *testing.T) {
	d := openEmbedTestDB(t)
	ctx := context.Background()

	for _, id := range []string{"a", "b", "c"} {
		if err := d.UpsertTrack(ctx, Track{ID: id, Title: id, FilePath: "/m/" + id + ".flac", FileMTime: 1, FileSize: 1}); err != nil {
			t.Fatal(err)
		}
	}

	if err := d.UpsertTrackEmbedding(ctx, "a", "clap-v1", unitEmbedding(0)); err != nil {
		t.Fatal(err)
	}
	b := unitEmbedding(0)
	b[1] = 0.1
	if err := d.UpsertTrackEmbedding(ctx, "b", "clap-v1", b); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertTrackEmbedding(ctx, "c", "clap-v1", unitEmbedding(9)); err != nil {
		t.Fatal(err)
	}

	blob, err := d.TrackEmbedding(ctx, "a")
	if err != nil {
		t.Fatalf("track embedding: %v", err)
	}
	hits, err := d.SimilarTracksByEmbedding(ctx, blob, 3)
	if err != nil {
		t.Fatalf("knn: %v", err)
	}
	if len(hits) != 3 || hits[0].TrackID != "a" || hits[1].TrackID != "b" {
		t.Fatalf("hits = %+v", hits)
	}
	if n, err := d.CountTrackEmbeddings(ctx); err != nil || n != 3 {
		t.Fatalf("count = %d (%v)", n, err)
	}

	// Replacing must not duplicate.
	if err := d.UpsertTrackEmbedding(ctx, "c", "clap-v1", unitEmbedding(8)); err != nil {
		t.Fatal(err)
	}
	if n, _ := d.CountTrackEmbeddings(ctx); n != 3 {
		t.Errorf("count after replace = %d", n)
	}

	// Track deletion removes the vector through the trigger.
	if err := d.DeleteTrack(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.TrackEmbedding(ctx, "a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("embedding survived track delete: %v", err)
	}
}

func TestDeleteStaleEmbeddings(t *testing.T) {
	d := openEmbedTestDB(t)
	ctx := context.Background()

	for _, id := range []string{"old", "new"} {
		if err := d.UpsertTrack(ctx, Track{ID: id, Title: id, FilePath: "/m/" + id + ".flac", FileMTime: 1, FileSize: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.UpsertTrackEmbedding(ctx, "old", "clap-old", unitEmbedding(0)); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertTrackEmbedding(ctx, "new", "clap-new", unitEmbedding(1)); err != nil {
		t.Fatal(err)
	}

	n, err := d.DeleteStaleEmbeddings(ctx, "clap-new")
	if err != nil {
		t.Fatalf("delete stale: %v", err)
	}
	if n != 1 {
		t.Errorf("dropped %d, want 1", n)
	}
	if _, err := d.TrackEmbedding(ctx, "old"); !errors.Is(err, ErrNotFound) {
		t.Error("stale embedding survived")
	}
	if _, err := d.TrackEmbedding(ctx, "new"); err != nil {
		t.Errorf("current embedding removed: %v", err)
	}
}

func TestTracksNeedingEmbeddings(t *testing.T) {
	d := openEmbedTestDB(t)
	ctx := context.Background()

	// "analysed" has features; "raw" does not (must be skipped).
	if err := d.UpsertTrack(ctx, Track{ID: "analysed", Title: "a", FilePath: "/m/a.flac", FileMTime: 1, FileSize: 1}); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertTrack(ctx, Track{ID: "raw", Title: "r", FilePath: "/m/r.flac", FileMTime: 1, FileSize: 1}); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertAudioFeatures(ctx, AudioFeatures{TrackID: "analysed", Analyzer: AnalyzerName, BPM: ptrFloat(120)}); err != nil {
		t.Fatal(err)
	}

	refs, err := d.TracksNeedingEmbeddings(ctx, "clap-v1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "analysed" {
		t.Fatalf("refs = %+v, want [analysed]", refs)
	}
	if refs[0].Path != "/m/a.flac" {
		t.Errorf("path = %q", refs[0].Path)
	}

	if err := d.UpsertTrackEmbedding(ctx, "analysed", "clap-v1", unitEmbedding(0)); err != nil {
		t.Fatal(err)
	}
	if refs, _ := d.TracksNeedingEmbeddings(ctx, "clap-v1", 10); len(refs) != 0 {
		t.Fatalf("pending after embed = %+v", refs)
	}

	// A different model invalidates the row.
	if refs, _ := d.TracksNeedingEmbeddings(ctx, "clap-v2", 10); len(refs) != 1 {
		t.Fatalf("pending for new model = %+v", refs)
	}
}

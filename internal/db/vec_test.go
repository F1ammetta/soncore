package db

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"
)

func openVecTestDB(t *testing.T) *DB {
	t.Helper()
	d, err := Open(filepath.Join(t.TempDir(), "vec.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func seedVecTrack(t *testing.T, d *DB, id string) {
	t.Helper()
	ctx := context.Background()
	if err := d.UpsertTrack(ctx, Track{ID: id, Title: id, FilePath: "/m/" + id + ".flac", FileMTime: 1, FileSize: 1}); err != nil {
		t.Fatalf("seed track: %v", err)
	}
	if err := d.UpsertAudioFeatures(ctx, AudioFeatures{TrackID: id, Analyzer: AnalyzerName}); err != nil {
		t.Fatalf("seed features: %v", err)
	}
}

func unitVec(primary int) []float32 {
	v := make([]float32, VectorDim)
	v[primary] = 1
	return v
}

func TestVectorUpsertAndKNNAndTriggers(t *testing.T) {
	d := openVecTestDB(t)
	ctx := context.Background()

	seedVecTrack(t, d, "far")
	seedVecTrack(t, d, "near")
	seedVecTrack(t, d, "seed")

	if err := d.UpsertTrackVector(ctx, "seed", unitVec(0)); err != nil {
		t.Fatalf("upsert seed: %v", err)
	}
	near := unitVec(0)
	near[1] = 0.2
	if err := d.UpsertTrackVector(ctx, "near", near); err != nil {
		t.Fatalf("upsert near: %v", err)
	}
	if err := d.UpsertTrackVector(ctx, "far", unitVec(7)); err != nil {
		t.Fatalf("upsert far: %v", err)
	}

	blob, err := d.TrackVector(ctx, "seed")
	if err != nil {
		t.Fatalf("track vector: %v", err)
	}
	hits, err := d.SimilarTracks(ctx, blob, 3)
	if err != nil {
		t.Fatalf("knn: %v", err)
	}
	if len(hits) != 3 {
		t.Fatalf("hits = %d, want 3", len(hits))
	}
	if hits[0].TrackID != "seed" || math.Abs(hits[0].Similarity-1) > 1e-6 {
		t.Errorf("first hit = %+v, want seed at similarity 1", hits[0])
	}
	if hits[1].TrackID != "near" {
		t.Errorf("second hit = %q, want near", hits[1].TrackID)
	}
	if !(hits[0].Similarity > hits[1].Similarity && hits[1].Similarity > hits[2].Similarity) {
		t.Errorf("similarities not descending: %+v", hits)
	}

	// Replacing a vector must not create a duplicate row.
	if err := d.UpsertTrackVector(ctx, "far", unitVec(8)); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if n, err := d.CountTrackVectors(ctx); err != nil || n != 3 {
		t.Fatalf("count after replace = %d (%v), want 3", n, err)
	}

	// Deleting the track must drop the vector through the trigger.
	if err := d.DeleteTrack(ctx, "far"); err != nil {
		t.Fatalf("delete track: %v", err)
	}
	if _, err := d.TrackVector(ctx, "far"); !errors.Is(err, ErrNotFound) {
		t.Errorf("vector survived track delete: %v", err)
	}

	// Deleting features (staleness) must drop it too.
	if err := d.DeleteAudioFeatures(ctx, "near"); err != nil {
		t.Fatalf("delete features: %v", err)
	}
	if _, err := d.TrackVector(ctx, "near"); !errors.Is(err, ErrNotFound) {
		t.Errorf("vector survived feature delete: %v", err)
	}
}

func TestTracksNeedingVectors(t *testing.T) {
	d := openVecTestDB(t)
	ctx := context.Background()

	seedVecTrack(t, d, "analyzed")
	if err := d.UpsertAudioFeatures(ctx, AudioFeatures{
		TrackID: "analyzed", Analyzer: AnalyzerName, BPM: ptrFloat(120),
	}); err != nil {
		t.Fatal(err)
	}
	// A skip row has no numeric signal and must not be backfilled.
	if err := d.UpsertTrack(ctx, Track{ID: "skipped", Title: "skipped", FilePath: "/m/s.opus", FileMTime: 1, FileSize: 1}); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertAudioFeatures(ctx, AudioFeatures{
		TrackID: "skipped", Analyzer: "unsupported:opus",
	}); err != nil {
		t.Fatal(err)
	}

	ids, err := d.TracksNeedingVectors(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "analyzed" {
		t.Fatalf("pending = %v, want [analyzed]", ids)
	}

	if err := d.UpsertTrackVector(ctx, "analyzed", unitVec(0)); err != nil {
		t.Fatal(err)
	}
	if ids, _ := d.TracksNeedingVectors(ctx, 10); len(ids) != 0 {
		t.Fatalf("pending after insert = %v, want none", ids)
	}
}

func TestDistanceToSimilarity(t *testing.T) {
	if got := DistanceToSimilarity(0); math.Abs(got-1) > 1e-9 {
		t.Errorf("d=0 -> %f, want 1", got)
	}
	if got := DistanceToSimilarity(math.Sqrt2); got < 0.49 || got > 0.51 {
		t.Errorf("orthogonal d=sqrt2 -> %f, want ~0.5", got)
	}
	if got := DistanceToSimilarity(2); got != 0 {
		t.Errorf("d=2 -> %f, want 0", got)
	}
}

func ptrFloat(v float64) *float64 { return &v }

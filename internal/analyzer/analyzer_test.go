package analyzer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"soncore/internal/db"
	"soncore/internal/dsp"
)

func newTestDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "soncore.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func seedTrack(t *testing.T, d *db.DB, id, path string) {
	t.Helper()
	ctx := context.Background()
	if err := d.UpsertTrack(ctx, db.Track{
		ID: id, Title: id, FilePath: path, FileMTime: 1, FileSize: 1,
	}); err != nil {
		t.Fatalf("seed track: %v", err)
	}
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestBackfillFindsUnanalyzedTracks(t *testing.T) {
	d := newTestDB(t)
	seedTrack(t, d, "t1", "/music/one.flac")
	seedTrack(t, d, "t2", "/music/two.flac")

	ctx := context.Background()
	refs, err := d.TracksNeedingAnalysis(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 2 {
		t.Fatalf("pending = %d, want 2", len(refs))
	}

	// A stored row removes the track from the backlog.
	if err := d.UpsertAudioFeatures(ctx, db.AudioFeatures{TrackID: "t1", Analyzer: db.AnalyzerName}); err != nil {
		t.Fatal(err)
	}
	n, err := d.CountTracksNeedingAnalysis(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("pending = %d, want 1", n)
	}
}

func TestToRowDropsZeroValues(t *testing.T) {
	row := toRow("t1", dsp.Features{
		Camelot:  "8A",
		BPM:      128,
		Energy:   0.5,
		KeyIndex: 0, // valid: C
	})
	if row.MusicalKey != "8A" {
		t.Errorf("key = %q", row.MusicalKey)
	}
	if row.BPM == nil || *row.BPM != 128 {
		t.Errorf("bpm = %v", row.BPM)
	}
	if row.Energy == nil || *row.Energy != 0.5 {
		t.Errorf("energy = %v", row.Energy)
	}
	if row.Brightness != nil {
		t.Errorf("brightness should be nil for 0, got %v", *row.Brightness)
	}
	if row.KeyIndex == nil || *row.KeyIndex != 0 {
		t.Errorf("key_index = %v, want pointer to 0", row.KeyIndex)
	}
}

func TestProcessPersistsFeatures(t *testing.T) {
	d := newTestDB(t)
	seedTrack(t, d, "t1", "/music/one.flac")

	a := New(d, quietLogger(), 1)
	a.Analyze = func(path string) (dsp.Features, error) {
		return dsp.Features{
			DurationMS: 180000, SampleRate: 44100, Channels: 2,
			BPM: 120, BPMConfidence: 0.8, KeyIndex: 9, KeyIsMinor: true,
			KeyConfidence: 0.7, Camelot: "8A", LUFS: -12.5,
			DynamicRange: 9, Energy: 0.6, Brightness: 0.5,
			Acousticness: 0.3, VocalPresence: 0.4,
		}, nil
	}

	ctx := context.Background()
	a.process(ctx, job{TrackID: "t1", Path: "/music/one.flac"})

	got, err := d.GetAudioFeatures(ctx, "t1")
	if err != nil {
		t.Fatalf("get features: %v", err)
	}
	if got.MusicalKey != "8A" || got.BPM == nil || *got.BPM != 120 {
		t.Errorf("unexpected row: %+v", got)
	}
	if got.KeyIsMinor == nil || !*got.KeyIsMinor {
		t.Errorf("key_is_minor = %v", got.KeyIsMinor)
	}
	if got.Analyzer != db.AnalyzerName {
		t.Errorf("analyzer = %q", got.Analyzer)
	}
	if s := a.Stats(ctx); s.Analyzed != 1 {
		t.Errorf("analyzed = %d, want 1", s.Analyzed)
	}
}

func TestProcessMarksUnsupportedFormat(t *testing.T) {
	d := newTestDB(t)
	seedTrack(t, d, "t1", "/music/one.opus")

	a := New(d, quietLogger(), 1)
	a.Analyze = func(string) (dsp.Features, error) {
		return dsp.Features{}, errors.Join(dsp.ErrUnsupported, errors.New("codec: opus"))
	}

	ctx := context.Background()
	a.process(ctx, job{TrackID: "t1", Path: "/music/one.opus"})

	got, err := d.GetAudioFeatures(ctx, "t1")
	if err != nil {
		t.Fatalf("skip row not written: %v", err)
	}
	if got.Analyzer != "unsupported:opus" {
		t.Errorf("analyzer = %q, want unsupported:opus", got.Analyzer)
	}
	// Skips count as handled, and the track leaves the backlog.
	if n, _ := d.CountTracksNeedingAnalysis(ctx); n != 0 {
		t.Errorf("pending = %d, want 0", n)
	}
	if s := a.Stats(ctx); s.Skipped != 1 {
		t.Errorf("skipped = %d, want 1", s.Skipped)
	}
}

func TestProcessFailureStaysPending(t *testing.T) {
	d := newTestDB(t)
	seedTrack(t, d, "t1", "/music/one.flac")

	a := New(d, quietLogger(), 1)
	a.Analyze = func(string) (dsp.Features, error) {
		return dsp.Features{}, errors.New("decode exploded")
	}

	ctx := context.Background()
	a.process(ctx, job{TrackID: "t1", Path: "/music/one.flac"})

	if n, _ := d.CountTracksNeedingAnalysis(ctx); n != 1 {
		t.Fatalf("pending = %d, want 1 (transient failure must retry)", n)
	}
	if s := a.Stats(ctx); s.Failed != 1 || s.LastErrMsg == "" {
		t.Errorf("failed = %d lastErr = %q", s.Failed, s.LastErrMsg)
	}
}

func TestStartStopIsIdempotent(t *testing.T) {
	d := newTestDB(t)
	a := New(d, quietLogger(), 2)
	a.Analyze = func(string) (dsp.Features, error) {
		return dsp.Features{DurationMS: 1000, Camelot: "1A"}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	a.Start(ctx)
	a.Start(ctx)
	a.Stop()
	a.Stop()
	cancel()
}

func TestBackfillDoesNotDuplicateInFlightJobs(t *testing.T) {
	d := newTestDB(t)
	for i := 0; i < 10; i++ {
		seedTrack(t, d, fmt.Sprintf("t%d", i), fmt.Sprintf("/music/%d.flac", i))
	}

	// Block the workers so every job stays "not yet written" while Backfill
	// keeps querying — the exact shape that used to re-enqueue duplicates.
	release := make(chan struct{})
	a := New(d, quietLogger(), 1)
	a.Analyze = func(string) (dsp.Features, error) {
		<-release
		return dsp.Features{DurationMS: 1000, Camelot: "1A"}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)

	n, err := a.Backfill(ctx)
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if n != 10 {
		t.Errorf("queued %d jobs for 10 tracks, want 10", n)
	}
	close(release)
	a.Stop()
}

func TestTriggerQueuesAndAnalyzes(t *testing.T) {
	d := newTestDB(t)
	seedTrack(t, d, "t1", "/music/one.flac")
	seedTrack(t, d, "t2", "/music/two.flac")

	a := New(d, quietLogger(), 1)
	done := make(chan struct{}, 2)
	a.Analyze = func(string) (dsp.Features, error) {
		done <- struct{}{}
		return dsp.Features{DurationMS: 5000, Camelot: "9B"}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	if _, err := a.Backfill(ctx); err != nil {
		t.Fatalf("backfill: %v", err)
	}

	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out waiting for analysis %d", i)
		}
	}
	a.Stop()

	if n, _ := d.CountTracksNeedingAnalysis(ctx); n != 0 {
		t.Errorf("pending = %d, want 0", n)
	}
}

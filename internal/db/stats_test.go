package db

import (
	"context"
	"path/filepath"
	"testing"
)

func insertPlayEvent(t *testing.T, d *DB, id, user, track string, playedMS int64, completion float64) {
	t.Helper()
	if _, err := d.Exec(`INSERT INTO playback_events
		(id, user_id, track_id, started_at, played_ms, track_duration_ms,
		 completion_ratio, was_skipped, session_id, counted)
		VALUES (?, ?, ?, 1700000000, ?, 200000, ?, 0, 'web', 1)`,
		id, user, track, playedMS, completion); err != nil {
		t.Fatal(err)
	}
}

// SQLite's AVG returns a float, and database/sql converts it through its text
// form. A whole average parsed as an int64 by luck; 100500.5 failed with
// "converting driver.Value type float64 to a int64: invalid syntax" and took
// down the telemetry page.
func TestTopCompletedHandlesFractionalAverages(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	if err := d.CreateUser(ctx, User{ID: "u1", Username: "alice", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertTrack(ctx, Track{
		ID: "t1", Title: "DASH", FilePath: "/music/t1.flac",
		FileMTime: 1, FileSize: 1, DurationMS: 200_000,
	}); err != nil {
		t.Fatal(err)
	}
	insertPlayEvent(t, d, "e1", "u1", "t1", 100_000, 0.5)
	insertPlayEvent(t, d, "e2", "u1", "t1", 101_001, 0.505)

	top, err := d.TopCompleted(ctx, "u1", 10)
	if err != nil {
		t.Fatalf("TopCompleted: %v", err)
	}
	if len(top) != 1 {
		t.Fatalf("rows = %d, want 1", len(top))
	}
	if top[0].AvgPlayedMS != 100_501 {
		t.Errorf("avg played = %d, want 100501 (rounded)", top[0].AvgPlayedMS)
	}
}

// The telemetry page shows the caller's listening, next to library-wide
// analysis counts. Aggregating playback across accounts leaked one listener's
// plays into another's "Most played" list.
func TestPlaybackStatsArePerUser(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	for _, u := range []string{"u1", "u2"} {
		if err := d.CreateUser(ctx, User{ID: u, Username: u, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	for _, track := range []string{"t1", "t2"} {
		if err := d.UpsertTrack(ctx, Track{
			ID: track, Title: track, FilePath: "/music/" + track + ".flac",
			FileMTime: 1, FileSize: 1, DurationMS: 200_000,
		}); err != nil {
			t.Fatal(err)
		}
	}
	insertPlayEvent(t, d, "e1", "u1", "t1", 200_000, 1)
	insertPlayEvent(t, d, "e2", "u2", "t2", 200_000, 1)
	insertPlayEvent(t, d, "e3", "u2", "t2", 200_000, 1)

	top, err := d.TopCompleted(ctx, "u1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(top) != 1 || top[0].TrackID != "t1" || top[0].Plays != 1 {
		t.Errorf("u1 top = %+v, want only t1 with one play", top)
	}

	sum, err := d.PlaybackStats(ctx, "u1")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Events != 1 {
		t.Errorf("u1 events = %d, want 1", sum.Events)
	}
	sum, err = d.PlaybackStats(ctx, "u2")
	if err != nil {
		t.Fatal(err)
	}
	if sum.Events != 2 {
		t.Errorf("u2 events = %d, want 2", sum.Events)
	}
}

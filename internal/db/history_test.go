package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestImportPlaybackEventsIsIdempotent(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	seedPlayTrack(t, d, "t1", 200_000)

	events := []HistoryEvent{
		{TrackID: "t1", StartedAt: 1_700_000_000},
		{TrackID: "t1", StartedAt: 1_700_000_600},
	}
	inserted, existing, err := d.ImportPlaybackEvents(ctx, "u1", events, 60)
	if err != nil {
		t.Fatal(err)
	}
	if inserted != 2 || existing != 0 {
		t.Fatalf("first import = %d inserted, %d existing; want 2/0", inserted, existing)
	}

	inserted, existing, err = d.ImportPlaybackEvents(ctx, "u1", events, 60)
	if err != nil {
		t.Fatal(err)
	}
	if inserted != 0 || existing != 2 {
		t.Fatalf("second import = %d inserted, %d existing; want 0/2", inserted, existing)
	}

	var rows, counted, positioned int
	var started int64
	if err := d.QueryRow(`SELECT COUNT(*), SUM(counted), SUM(played_ms > 0) FROM playback_events`).
		Scan(&rows, &counted, &positioned); err != nil {
		t.Fatal(err)
	}
	if rows != 2 || counted != 2 || positioned != 0 {
		t.Errorf("rows=%d counted=%d positioned=%d, want 2/2/0 (bare scrobbles)", rows, counted, positioned)
	}
	if err := d.QueryRow(`SELECT MIN(started_at) FROM playback_events`).Scan(&started); err != nil {
		t.Fatal(err)
	}
	if started != 1_700_000_000 {
		t.Errorf("started_at = %d, want the exported timestamp", started)
	}

	// The global counters are not per-user; history must not move them.
	var plays int64
	if err := d.QueryRow(`SELECT play_count FROM tracks WHERE id='t1'`).Scan(&plays); err != nil {
		t.Fatal(err)
	}
	if plays != 0 {
		t.Errorf("play_count = %d, want 0", plays)
	}
}

// Soncore's own plays are in the user's Last.fm export too, because the server
// scrobbles them there. Importing must not count the same listen twice.
func TestImportPlaybackEventsSkipsPlaysAlreadyRecorded(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	seedPlayTrack(t, d, "t1", 200_000)

	if _, err := d.Exec(`INSERT INTO playback_events
		(id, user_id, track_id, started_at, played_ms, track_duration_ms,
		 completion_ratio, was_skipped, session_id, counted)
		VALUES ('e1', 'u1', 't1', 1700000000, 200000, 200000, 1, 0, 'web', 1)`); err != nil {
		t.Fatal(err)
	}

	// The same listen: Soncore's timestamp is the play start, and the export
	// carries the same second.
	inserted, existing, err := d.ImportPlaybackEvents(ctx, "u1", []HistoryEvent{
		{TrackID: "t1", StartedAt: 1_700_000_000},
		{TrackID: "t1", StartedAt: 1_700_000_030}, // within the window
	}, 60)
	if err != nil {
		t.Fatal(err)
	}
	if inserted != 0 || existing != 2 {
		t.Fatalf("inserted=%d existing=%d, want 0/2", inserted, existing)
	}

	// Another listen ten minutes later is a real second play.
	inserted, existing, err = d.ImportPlaybackEvents(ctx, "u1", []HistoryEvent{
		{TrackID: "t1", StartedAt: 1_700_000_600},
	}, 60)
	if err != nil {
		t.Fatal(err)
	}
	if inserted != 1 || existing != 0 {
		t.Fatalf("inserted=%d existing=%d, want 1/0", inserted, existing)
	}

	var count int
	if err := d.QueryRow(`SELECT COUNT(*) FROM playback_events`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Errorf("events = %d, want 2", count)
	}
}

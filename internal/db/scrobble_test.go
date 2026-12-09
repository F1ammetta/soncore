package db

import (
	"context"
	"path/filepath"
	"testing"
)

func seedPlayTrack(t *testing.T, d *DB, id string, durationMS int64) {
	t.Helper()
	ctx := context.Background()
	if n, err := d.CountUsers(ctx); err != nil {
		t.Fatal(err)
	} else if n == 0 {
		if err := d.CreateUser(ctx, User{ID: "u1", Username: "alice", Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.UpsertTrack(ctx, Track{
		ID: id, Title: id, FilePath: "/music/" + id + ".flac",
		FileMTime: 1, FileSize: 1, DurationMS: durationMS,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestScrobbleMergesOnePlayIntoOneEvent(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "scrobble.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	seedPlayTrack(t, d, "t1", 200_000)

	// Now-playing ping.
	if err := d.RecordScrobble(ctx, "e1", "u1", "t1", "web", 0, false); err != nil {
		t.Fatal(err)
	}
	// Stopped report with a real position.
	if err := d.RecordScrobble(ctx, "e2", "u1", "t1", "web", 100_000, true); err != nil {
		t.Fatal(err)
	}
	// A redundant Subsonic scrobble for the same play.
	if err := d.RecordScrobble(ctx, "e3", "u1", "t1", "web", 0, true); err != nil {
		t.Fatal(err)
	}

	var events, plays, skips int
	var ratio float64
	if err := d.QueryRow(`SELECT COUNT(*) FROM playback_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT play_count, skip_count FROM tracks WHERE id='t1'`).Scan(&plays, &skips); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT completion_ratio FROM playback_events`).Scan(&ratio); err != nil {
		t.Fatal(err)
	}

	if events != 1 {
		t.Errorf("events = %d, want 1 (the play must be merged)", events)
	}
	if plays != 1 || skips != 0 {
		t.Errorf("play_count=%d skip_count=%d, want 1/0", plays, skips)
	}
	if ratio < 0.49 || ratio > 0.51 {
		t.Errorf("completion = %.3f, want ~0.5", ratio)
	}
}

func TestScrobbleDetectsSkip(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "skip.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	seedPlayTrack(t, d, "t1", 200_000)

	if err := d.RecordScrobble(ctx, "e1", "u1", "t1", "web", 0, false); err != nil {
		t.Fatal(err)
	}
	if err := d.RecordScrobble(ctx, "e2", "u1", "t1", "web", 20_000, true); err != nil {
		t.Fatal(err)
	}

	var plays, skips int
	var skipped int
	if err := d.QueryRow(`SELECT play_count, skip_count FROM tracks WHERE id='t1'`).Scan(&plays, &skips); err != nil {
		t.Fatal(err)
	}
	if err := d.QueryRow(`SELECT was_skipped FROM playback_events`).Scan(&skipped); err != nil {
		t.Fatal(err)
	}
	if plays != 0 || skips != 1 || skipped != 1 {
		t.Errorf("play=%d skip=%d event_skipped=%d, want 0/1/1", plays, skips, skipped)
	}
}

func TestScrobbleSeparatesDifferentTracks(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "two.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	seedPlayTrack(t, d, "t1", 100_000)
	seedPlayTrack(t, d, "t2", 100_000)

	_ = d.RecordScrobble(ctx, "e1", "u1", "t1", "web", 100_000, true)
	_ = d.RecordScrobble(ctx, "e2", "u1", "t2", "web", 100_000, true)

	var events int
	if err := d.QueryRow(`SELECT COUNT(*) FROM playback_events`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 2 {
		t.Errorf("events = %d, want 2", events)
	}
}

// A play reported without a position (bare scrobble) must not make the
// completion leaderboard fail to scan its NULL average.
func TestStatsToleratesPlaysWithoutPosition(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	seedPlayTrack(t, d, "t1", 100_000)

	if err := d.RecordScrobble(ctx, "e1", "u1", "t1", "client", 0, true); err != nil {
		t.Fatal(err)
	}
	top, err := d.TopCompleted(ctx, "u1", 10)
	if err != nil {
		t.Fatalf("TopCompleted: %v", err)
	}
	if len(top) != 1 || top[0].Plays != 1 {
		t.Fatalf("top = %+v", top)
	}
	if top[0].AvgCompletion != 0 {
		t.Errorf("avg completion = %v, want 0 for an unknown position", top[0].AvgCompletion)
	}
	sum, err := d.PlaybackStats(ctx, "u1")
	if err != nil {
		t.Fatalf("PlaybackStats: %v", err)
	}
	if sum.Events != 1 {
		t.Errorf("events = %d", sum.Events)
	}
}

func TestListeningSince(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "listening.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	seedPlayTrack(t, d, "t1", 200_000)
	seedPlayTrack(t, d, "t2", 200_000)

	insert := func(id, track string, at int64) {
		t.Helper()
		if _, err := d.ExecContext(ctx, `
			INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
				track_duration_ms, completion_ratio, was_skipped, session_id, counted)
			VALUES (?, 'u1', ?, ?, 180000, 200000, 0.9, 0, 's', 1)`, id, track, at); err != nil {
			t.Fatal(err)
		}
	}
	insert("e1", "t1", 100)
	insert("e2", "t1", 200)
	insert("e3", "t2", 300)
	insert("e4", "t1", 50) // before the window

	plays, tracks, err := d.ListeningSince(ctx, "u1", 50)
	if err != nil {
		t.Fatal(err)
	}
	if plays != 3 || tracks != 2 {
		t.Fatalf("plays=%d tracks=%d, want 3/2", plays, tracks)
	}

	// The boundary is exclusive: a play at exactly `since` is already counted.
	if plays, _, _ := d.ListeningSince(ctx, "u1", 100); plays != 2 {
		t.Fatalf("plays after t=100 = %d, want 2", plays)
	}
	// Another user's listening must not leak in.
	if _, err := d.ExecContext(ctx, `INSERT INTO users (id, username, is_admin, enabled, created_at, updated_at)
		VALUES ('u2', 'bob', 0, 1, 0, 0)`); err != nil {
		t.Fatal(err)
	}
	insert("e5", "t2", 400) // still u1
	if plays, _, _ := d.ListeningSince(ctx, "u2", 0); plays != 0 {
		t.Fatalf("u2 plays=%d, want 0", plays)
	}
}

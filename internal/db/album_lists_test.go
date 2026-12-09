package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// "Recently played" and "most played" are per-listener lists. They used to be
// derived from the global tracks.last_played_at / play_count columns, so one
// account's play put an album on every other account's shelf.
func TestRecentAndFrequentAlbumsArePerUser(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "albums.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()

	if err := d.UpsertArtist(ctx, "ar1", "NMIXX", "NMIXX"); err != nil {
		t.Fatal(err)
	}
	for _, a := range []struct{ album, track, title string }{
		{"al1", "t1", "DASH"},
		{"al2", "t2", "Kerosene"},
	} {
		if err := d.UpsertAlbum(ctx, a.album, "ar1", a.title, a.title, 2024, "K-Pop", ""); err != nil {
			t.Fatal(err)
		}
		if err := d.UpsertTrack(ctx, Track{
			ID: a.track, AlbumID: a.album, ArtistID: "ar1", Title: a.title,
			DurationMS: 180_000, Format: "flac", FilePath: "/x/" + a.track + ".flac",
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, u := range []string{"u1", "u2"} {
		if err := d.CreateUser(ctx, User{ID: u, Username: u, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}

	// u1 played album 1 this morning; u2 played album 2 a couple of days later.
	now := time.Now().Unix()
	insertEvent := func(id, user, track string, at int64) {
		t.Helper()
		if _, err := d.Exec(`INSERT INTO playback_events
			(id, user_id, track_id, started_at, played_ms, track_duration_ms,
			 completion_ratio, was_skipped, session_id, counted)
			VALUES (?, ?, ?, ?, 180000, 180000, 1, 0, 'web', 1)`,
			id, user, track, at); err != nil {
			t.Fatal(err)
		}
	}
	insertEvent("e1", "u1", "t1", now-6*3600)
	insertEvent("e2", "u2", "t2", now-3600)

	ids := func(kind AlbumListType, user string) []string {
		t.Helper()
		albums, err := d.ListAlbums(ctx, kind, 10, 0, 0, 0, "", user)
		if err != nil {
			t.Fatalf("%s %s: %v", kind, user, err)
		}
		out := make([]string, len(albums))
		for i, a := range albums {
			out[i] = a.ID
		}
		return out
	}

	for _, kind := range []AlbumListType{AlbumRecent, AlbumFrequent} {
		if got := ids(kind, "u1"); len(got) != 1 || got[0] != "al1" {
			t.Errorf("%s for u1 = %v, want [al1]", kind, got)
		}
		if got := ids(kind, "u2"); len(got) != 1 || got[0] != "al2" {
			t.Errorf("%s for u2 = %v, want [al2]", kind, got)
		}
	}

	// A new account sees no history at all, not somebody else's.
	if got := ids(AlbumRecent, "u3"); len(got) != 0 {
		t.Errorf("recent for a fresh user = %v, want none", got)
	}

	// Highest-rated is also the listener's own rating, not the legacy global
	// tracks.rating column (which stopped being written when annotations became
	// per user).
	if err := d.SetRating(ctx, "u1", "t1", 5); err != nil {
		t.Fatal(err)
	}
	if got := ids(AlbumHighest, "u1"); len(got) != 2 || got[0] != "al1" {
		t.Errorf("highest for u1 = %v, want al1 first", got)
	}
}

package db

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestMigrationsIdempotentAndWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "soncore.db")

	d, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}

	var mode string
	if err := d.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatalf("pragma: %v", err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}

	ctx := context.Background()
	if err := d.CreateUser(ctx, User{
		ID: "u1", Username: "Alice", PasswordHash: "x", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.FindUserByUsername(ctx, "alice"); err != nil {
		t.Fatalf("case-insensitive lookup: %v", err)
	}
	d.Close()

	// Re-opening must not re-run migrations or lose data.
	d2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer d2.Close()
	if _, err := d2.FindUserByUsername(ctx, "ALICE"); err != nil {
		t.Fatalf("user lost after reopen: %v", err)
	}
}

func TestLibraryRoundTrip(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "soncore.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()

	if err := d.EnsureMusicFolder(ctx, "Music", "/srv/music"); err != nil {
		t.Fatal(err)
	}
	if err := d.CreateUser(ctx, User{ID: "u1", Username: "alice", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertArtist(ctx, "ar1", "The Cure", "Cure"); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertAlbum(ctx, "al1", "ar1", "Disintegration", "Disintegration", 1989, "Post-Punk", ""); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertTrack(ctx, Track{
		ID: "t1", AlbumID: "al1", ArtistID: "ar1", Title: "Plainsong",
		SortTitle: "Plainsong", TrackNumber: 1, DiscNumber: 1, Year: 1989,
		Genre: "Post-Punk", DurationMS: 300_000, Format: "flac",
		FilePath: "/srv/music/cure/01.flac", FileSize: 1000, FileMTime: 123,
	}); err != nil {
		t.Fatal(err)
	}

	// Fast-pass lookup
	id, mtime, size, err := d.ExistingTrack(ctx, "/srv/music/cure/01.flac")
	if err != nil || id != "t1" || mtime != 123 || size != 1000 {
		t.Fatalf("existing track: id=%s mtime=%d size=%d err=%v", id, mtime, size, err)
	}

	// Empty-query search (Symfonium delta sync)
	res, err := d.Search3(ctx, "", 10, 0, 10, 0, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Artists) != 1 || len(res.Albums) != 1 || len(res.Tracks) != 1 {
		t.Fatalf("search results: %+v", res)
	}

	// Star + starred
	if err := d.SetStar(ctx, "u1", "track", "t1", true); err != nil {
		t.Fatal(err)
	}
	_, _, tracks, err := d.Starred(ctx, "u1")
	if err != nil || len(tracks) != 1 {
		t.Fatalf("starred: %d tracks, err=%v", len(tracks), err)
	}

	// Scrobble increments play count
	if err := d.RecordScrobble(ctx, "e1", "u1", "t1", "session", 0, true); err != nil {
		t.Fatal(err)
	}
	track, err := d.GetTrack(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if track.PlayCount != 1 || track.LastPlayedAt == nil {
		t.Fatalf("play count = %d, lastPlayed=%v", track.PlayCount, track.LastPlayedAt)
	}

	// Playlist CRUD
	if err := d.CreatePlaylist(ctx, "p1", "u1", "Night", "", []string{"t1"}); err != nil {
		t.Fatal(err)
	}
	pl, items, err := d.GetPlaylist(ctx, "p1")
	if err != nil || pl.Name != "Night" || len(items) != 1 {
		t.Fatalf("playlist: %+v items=%d err=%v", pl, len(items), err)
	}
	if err := d.UpdatePlaylist(ctx, "p1", "u1", false, "", "", []string{"t1"}, nil); err != nil {
		t.Fatal(err)
	}
	// Another user must not be able to mutate it, and the failure must look
	// like "not found" rather than leaking that the playlist exists.
	if err := d.UpdatePlaylist(ctx, "p1", "u2", false, "Hijacked", "", nil, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user update err = %v, want ErrNotFound", err)
	}
	if err := d.DeletePlaylist(ctx, "p1", "u2", false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user delete err = %v, want ErrNotFound", err)
	}
	if err := d.DeletePlaylist(ctx, "p1", "u1", false); err != nil {
		t.Fatal(err)
	}
}

func TestAlbumListModes(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "soncore.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()

	if err := d.UpsertArtist(ctx, "ar1", "NMIXX", "NMIXX"); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertAlbum(ctx, "al1", "ar1", "Fe3O4", "Fe3O4", 2024, "K-Pop", ""); err != nil {
		t.Fatal(err)
	}
	if err := d.UpsertTrack(ctx, Track{
		ID: "t1", AlbumID: "al1", ArtistID: "ar1", Title: "DASH",
		DurationMS: 180_000, Format: "flac", FilePath: "/x/1.flac",
	}); err != nil {
		t.Fatal(err)
	}
	if err := d.CreateUser(ctx, User{ID: "u1", Username: "alice", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := d.RecordScrobble(ctx, "e1", "u1", "t1", "s", 0, true); err != nil {
		t.Fatal(err)
	}

	for _, kind := range []AlbumListType{
		AlbumNewest, AlbumRecent, AlbumFrequent, AlbumHighest,
		AlbumAlphabeticalByName, AlbumAlphabeticalByArtist, AlbumRandom,
	} {
		albums, err := d.ListAlbums(ctx, kind, 10, 0, 0, 0, "", "u1")
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		if len(albums) != 1 {
			t.Fatalf("%s: got %d albums", kind, len(albums))
		}
	}

	// Year and genre filters.
	if albums, err := d.ListAlbums(ctx, AlbumByYear, 10, 0, 2000, 2030, "", "u1"); err != nil || len(albums) != 1 {
		t.Fatalf("byYear: %d albums, err=%v", len(albums), err)
	}
	if albums, err := d.ListAlbums(ctx, AlbumByGenre, 10, 0, 0, 0, "k-pop", "u1"); err != nil || len(albums) != 1 {
		t.Fatalf("byGenre: %d albums, err=%v", len(albums), err)
	}

	// Play queue cursor round-trip.
	if err := d.SavePlayQueue(ctx, "u1", []string{"t1"}, 0, 42_000); err != nil {
		t.Fatal(err)
	}
	queue, current, position, err := d.GetPlayQueue(ctx, "u1")
	if err != nil || len(queue) != 1 || current != 0 || position != 42_000 {
		t.Fatalf("queue: n=%d current=%d position=%d err=%v", len(queue), current, position, err)
	}

	if _, err := d.ListAlbums(ctx, "bogus", 10, 0, 0, 0, "", "u1"); err == nil {
		t.Fatal("expected error for unknown list type")
	}
}

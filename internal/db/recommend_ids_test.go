package db

import (
	"context"
	"path/filepath"
	"testing"
)

func TestRecommendationPlaylistIDSurvivesDeletion(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "recids.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	if err := d.CreateUser(ctx, User{ID: "u1", Username: "alice", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	rec := Recommendation{UserID: "u1", Kind: "cluster", Key: "cluster-1", Name: "For You · Mix 1"}
	first, err := d.SaveRecommendation(ctx, rec, nil)
	if err != nil {
		t.Fatal(err)
	}

	// A key that disappears (and takes its playlist with it) must come back
	// with the same id, or every client import becomes another copy.
	recs, err := d.ListRecommendations(ctx, "u1")
	if err != nil || len(recs) != 1 {
		t.Fatalf("recs = %d (%v)", len(recs), err)
	}
	if err := d.DeleteRecommendation(ctx, recs[0].ID); err != nil {
		t.Fatal(err)
	}
	second, err := d.SaveRecommendation(ctx, rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatalf("playlist id changed across delete/recreate: %s -> %s", first, second)
	}

	// A different key is a different playlist.
	other, err := d.SaveRecommendation(ctx, Recommendation{
		UserID: "u1", Kind: "cluster", Key: "cluster-2", Name: "For You · Mix 2",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if other == first {
		t.Fatal("two keys share a playlist id")
	}
}

func TestLegacyPlaylistIDIsRemembered(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "recids2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	ctx := context.Background()
	if err := d.CreateUser(ctx, User{ID: "u1", Username: "alice", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	// Rows created before this fix have random ids; deleting and recreating
	// must reuse them rather than minting a deterministic one.
	rec := Recommendation{
		UserID: "u1", Kind: "preset", Key: "preset:metal",
		Name: "For You · Metal", PlaylistID: "legacy-random-id",
	}
	if _, err := d.SaveRecommendation(ctx, rec, nil); err != nil {
		t.Fatal(err)
	}
	recs, _ := d.ListRecommendations(ctx, "u1")
	if err := d.DeleteRecommendation(ctx, recs[0].ID); err != nil {
		t.Fatal(err)
	}
	rec.PlaylistID = ""
	again, err := d.SaveRecommendation(ctx, rec, nil)
	if err != nil {
		t.Fatal(err)
	}
	if again != "legacy-random-id" {
		t.Fatalf("legacy id not reused: %s", again)
	}
}

func TestDeterministicPlaylistID(t *testing.T) {
	a := DeterministicPlaylistID("u1", "cluster", "cluster-1")
	if b := DeterministicPlaylistID("u1", "cluster", "cluster-1"); a != b {
		t.Fatal("not deterministic")
	}
	if c := DeterministicPlaylistID("u1", "cluster", "cluster-2"); a == c {
		t.Fatal("different keys share an id")
	}
	if c := DeterministicPlaylistID("u2", "cluster", "cluster-1"); a == c {
		t.Fatal("different users share an id")
	}
}

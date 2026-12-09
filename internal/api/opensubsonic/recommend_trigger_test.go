package opensubsonic

import (
	"context"
	"testing"
	"time"

	"soncore/internal/db"
)

// TestListeningTriggerRefreshesEarly covers the "I listened, where are the new
// playlists?" case: without this, a set generated before the account had any
// history stays library-shaped until the 24 h interval elapses.
func TestListeningTriggerRefreshesEarly(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()

	// A generated playlist exists, made an hour ago.
	oneHourAgo := time.Now().Add(-time.Hour).Unix()
	if _, err := e.db.SaveRecommendation(ctx, db.Recommendation{
		UserID: "user-1", Kind: "cluster", Key: "cluster-1", Name: "For You · Old", GeneratedAt: oneHourAgo,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.ExecContext(ctx,
		`UPDATE recommendation_playlists SET generated_at = ? WHERE user_id = 'user-1'`, oneHourAgo); err != nil {
		t.Fatal(err)
	}

	recs, err := e.db.ListRecommendations(ctx, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	if e.handler.listeningSinceRefresh(ctx, "user-1", recs) {
		t.Fatal("fresh playlists with no new listening should not be due")
	}

	addPlay := func(i int) {
		t.Helper()
		id := "trig-" + itoaSmall(i)
		if err := e.db.UpsertTrack(ctx, db.Track{
			ID: id, Title: id, FilePath: "/music/" + id + ".flac", FileMTime: 1, FileSize: 1,
			DurationMS: 180_000,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.db.ExecContext(ctx, `
			INSERT INTO playback_events (id, user_id, track_id, started_at, played_ms,
				track_duration_ms, completion_ratio, was_skipped, session_id, counted)
			VALUES (?, 'user-1', ?, ?, 180000, 180000, 1.0, 0, 's', 1)`,
			"ev-"+id, id, time.Now().Unix()-60); err != nil {
			t.Fatal(err)
		}
	}

	for i := 0; i < 4; i++ {
		addPlay(i)
	}
	if e.handler.listeningSinceRefresh(ctx, "user-1", recs) {
		t.Fatal("4 new tracks is below the threshold")
	}
	addPlay(4)
	if !e.handler.listeningSinceRefresh(ctx, "user-1", recs) {
		t.Fatal("5 new tracks should trigger a refresh")
	}

	// The scheduler runs, but this fixture has no CLAP embeddings, so
	// Generate returns nothing. That must be non-destructive: an empty
	// generation used to delete every existing recommendation playlist.
	e.handler.refreshRecommendations(ctx)
	recs, err = e.db.ListRecommendations(ctx, "user-1")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range recs {
		if r.Name == "For You · Old" {
			found = true
		}
	}
	if !found {
		t.Error("empty generation deleted an existing recommendation playlist")
	}
}

func itoaSmall(i int) string {
	return string(rune('a' + i))
}

func TestLegacyRecommendationsAreDue(t *testing.T) {
	cases := []struct {
		name string
		rec  db.Recommendation
		want bool
	}{
		{"current anchor", db.Recommendation{Kind: "cluster", Name: "For You · K-Pop", Comment: "Built around IVE and NMIXX."}, false},
		{"current fresh", db.Recommendation{Kind: "fresh", Name: "Fresh Finds"}, false},
		{"anchor with repeated title", db.Recommendation{Kind: "cluster", Name: "For You · K-Pop", Comment: "K-Pop. Built around IVE and NMIXX."}, true},
		{"numbered slot", db.Recommendation{Kind: "cluster", Name: "For You · Mix 1"}, true},
		{"bare slot", db.Recommendation{Kind: "cluster", Name: "For You · Mix"}, true},
		{"genre shelf", db.Recommendation{Kind: "genre", Name: "For You · Pop"}, true},
		{"preset shelf", db.Recommendation{Kind: "preset", Name: "For You · Hip-Hop"}, true},
	}
	for _, c := range cases {
		if got := legacyRecommendations([]db.Recommendation{c.rec}); got != c.want {
			t.Errorf("%s: legacyRecommendations = %v, want %v", c.name, got, c.want)
		}
	}
}

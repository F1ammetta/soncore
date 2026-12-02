package opensubsonic

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"soncore/internal/db"
)

// TestGeneratedPlaylistCoverAndFlags covers what a client needs to render a
// generated playlist as a record instead of an empty tile: a coverArt id that
// resolves to an image, readonly, and a validity deadline.
func TestGeneratedPlaylistCoverAndFlags(t *testing.T) {
	e := newTestEnv(t)
	seedWebLibrary(t, e)
	ctx := context.Background()

	_, err := e.db.SaveRecommendation(ctx, db.Recommendation{
		UserID:  "user-1",
		Kind:    "cluster",
		Key:     "cluster-1",
		Name:    "For You · Test",
		Comment: "Because you played Alpha.",
	}, []string{"track-0", "track-1", "track-2", "track-3"})
	if err != nil {
		t.Fatal(err)
	}

	_, body := e.get(t, "/rest/getPlaylists?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	list, _ := env["playlists"].(map[string]any)
	items, _ := list["playlist"].([]any)
	if len(items) != 1 {
		t.Fatalf("playlists = %v", env["playlists"])
	}
	pl, _ := items[0].(map[string]any)

	coverID, _ := pl["coverArt"].(string)
	if coverID == "" {
		t.Fatalf("playlist has no coverArt: %v", pl)
	}
	// pl-<playlist id>-<content hash>: the hash makes the id immutable, so a
	// client that cached the old image sees a different id after a change.
	playlistID, _ := pl["id"].(string)
	if !strings.HasPrefix(coverID, "pl-"+playlistID+"-") || len(coverID) <= len("pl-")+33+1 {
		t.Errorf("coverArt id = %q, want pl-<playlist id>-<hash>", coverID)
	}
	if pl["readonly"] != true {
		t.Errorf("generated playlist not readonly: %v", pl)
	}
	if until, _ := pl["validUntil"].(string); until == "" {
		t.Errorf("generated playlist has no validUntil: %v", pl)
	}
	if comment, _ := pl["comment"].(string); comment != "Because you played Alpha." {
		t.Errorf("comment = %q, want the reason", comment)
	}

	// The cover resolves to a real JPEG (gradient fallback: the test tracks
	// have no art on disk).
	resp, img := e.get(t, "/rest/getCoverArt?f=json&id="+url.QueryEscape(coverID)+"&size=400&"+authQuery())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cover status %d: %s", resp.StatusCode, img)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/jpeg") {
		t.Errorf("cover content-type %q", ct)
	}
	if len(img) < 1000 {
		t.Errorf("cover is only %d bytes", len(img))
	}
	// The id carries a content hash, so the image may be cached for a year.
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("hashed playlist cover cache-control = %q", cc)
	}

	// A stale hash must not be served: that is what makes the id immutable.
	stale := "pl-" + playlistID + "-deadbeef"
	resp, raw := e.get(t, "/rest/getCoverArt?f=json&id="+url.QueryEscape(stale)+"&"+authQuery())
	if !strings.Contains(string(raw), `"status":"failed"`) {
		t.Fatalf("wrong hash served %d bytes (status %d)", len(raw), resp.StatusCode)
	}

	// The bare id (what older clients build themselves) still resolves and
	// must revalidate instead of being cached.
	resp, raw = e.get(t, "/rest/getCoverArt?f=json&id=pl-"+playlistID+"&size=400&"+authQuery())
	if resp.StatusCode != http.StatusOK || len(raw) < 1000 {
		t.Fatalf("bare playlist cover status %d (%d bytes)", resp.StatusCode, len(raw))
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "must-revalidate") {
		t.Errorf("bare playlist cover cache-control = %q", cc)
	}
}

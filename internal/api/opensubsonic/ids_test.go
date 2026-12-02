package opensubsonic

import (
	"context"
	"strings"
	"testing"

	"soncore/internal/db"
)

// Feishin registers an MPRIS object per track with the song id in the path:
// `track/<id>`. D-Bus path elements may only contain [A-Za-z0-9_] and must not
// start with a digit; when they do, the broker disconnects the client and
// playback dies. Every id we publish must survive that transformation.
func TestPublishedIDsAreDBusSafe(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	if err := e.db.UpsertArtist(ctx, "r00cafe", "Ado", "Ado"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertAlbum(ctx, "a00cafe", "r00cafe", "Kyougen", "Kyougen", 2024, "Pop", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.db.UpsertTrack(ctx, db.Track{
		ID: "t00cafe", AlbumID: "a00cafe", ArtistID: "r00cafe", Title: "Usseewa",
		FilePath: "ado/01.flac", Format: "flac", DurationMS: 200000, FileSize: 10, Bitrate: 320,
		CreatedAt: 1700000000, UpdatedAt: 1700000000,
	}); err != nil {
		t.Fatal(err)
	}

	_, body := e.get(t, "/rest/getAlbum?f=json&id=a00cafe&"+authQuery())
	env := decodeEnvelope(t, body)
	album, _ := env["album"].(map[string]any)
	songs, _ := album["song"].([]any)
	if len(songs) != 1 {
		t.Fatalf("album songs = %v", album["song"])
	}
	song, _ := songs[0].(map[string]any)

	ids := map[string]any{
		"song.id":        song["id"],
		"song.albumId":   song["albumId"],
		"song.artistId":  song["artistId"],
		"song.coverArt":  song["coverArt"],
		"album.id":       album["id"],
		"album.artistId": album["artistId"],
	}
	for name, raw := range ids {
		id, _ := raw.(string)
		if !db.IsSafeID(id) {
			t.Errorf("%s = %q is not a valid D-Bus path element", name, id)
		}
		// This is exactly what Feishin does to build the MPRIS path.
		if element := strings.Replace(id, "-", "", 1); !db.IsSafeID(element) {
			t.Errorf("%s = %q breaks the MPRIS object path", name, id)
		}
	}
}

// The generator itself must never produce a hyphen or a leading digit.
func TestGeneratedIDsAreDBusSafe(t *testing.T) {
	e := newTestEnv(t)

	_, body := e.get(t, "/rest/createPlaylist?f=json&name=Safe&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("createPlaylist: %s", body)
	}
	_, body = e.get(t, "/rest/getPlaylists?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	list, _ := env["playlists"].(map[string]any)
	items, _ := list["playlist"].([]any)
	if len(items) == 0 {
		t.Fatalf("no playlist created: %s", body)
	}
	pl, _ := items[0].(map[string]any)
	id, _ := pl["id"].(string)
	if !strings.HasPrefix(id, "p") || !db.IsSafeID(id) {
		t.Fatalf("playlist id = %q", id)
	}
}

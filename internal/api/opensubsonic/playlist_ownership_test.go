package opensubsonic

import (
	"net/http"
	"testing"
)

// A playlist id is not a capability. Playlists (including generated ones,
// whose reasons name the artists the listener plays) are readable only by the
// account that owns them; anybody else gets the same "not found" as a bogus
// id. Admins are not special here: there is no admin playlist browser, and
// the friend account in a shared install is often an admin.
func TestPlaylistReadsAreScopedToTheOwner(t *testing.T) {
	e := newTestEnv(t)
	alice := e.login(t)

	status, raw := e.apiDo(t, http.MethodPost, "/rest/createPlaylist?f=json&name=Alice+private", alice, nil)
	if status != http.StatusOK {
		t.Fatalf("create playlist: %d %s", status, raw)
	}
	env := decodeEnvelope(t, raw)
	playlist, _ := env["playlist"].(map[string]any)
	id, _ := playlist["id"].(string)
	if id == "" {
		t.Fatalf("no playlist id: %s", raw)
	}

	e.seedUser(t, "user-2", "bob", "bob-password", false)
	e.seedUser(t, "user-3", "carol", "carol-password", true)

	for _, who := range []struct{ username, password string }{
		{"bob", "bob-password"},
		{"carol", "carol-password"},
	} {
		cookie := e.loginAs(t, who.username, who.password)

		_, raw = e.apiDo(t, http.MethodGet, "/rest/getPlaylist?f=json&id="+id, cookie, nil)
		got := decodeEnvelope(t, raw)
		if got["status"] != "failed" {
			t.Errorf("%s read alice's playlist: %s", who.username, raw)
			continue
		}
		errObj, _ := got["error"].(map[string]any)
		if code, _ := errObj["code"].(float64); int(code) != ErrNotFound {
			t.Errorf("%s got error %v, want %d (not found)", who.username, errObj, ErrNotFound)
		}

		_, raw = e.apiDo(t, http.MethodGet, "/rest/getPlaylists?f=json", cookie, nil)
		list, _ := decodeEnvelope(t, raw)["playlists"].(map[string]any)
		playlists, _ := list["playlist"].([]any)
		for _, item := range playlists {
			if p, _ := item.(map[string]any); p["id"] == id {
				t.Errorf("%s sees alice's playlist in getPlaylists", who.username)
			}
		}
	}

	_, raw = e.apiDo(t, http.MethodGet, "/rest/getPlaylist?f=json&id="+id, alice, nil)
	if got := decodeEnvelope(t, raw); got["status"] != "ok" {
		t.Fatalf("owner cannot read own playlist: %s", raw)
	}
}

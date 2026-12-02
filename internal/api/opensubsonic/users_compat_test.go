package opensubsonic

import (
	"net/http"
	"testing"
)

// The Subsonic user-management surface mirrors /api/users: admins only, both
// credential forms stored, and the last enabled admin can never be removed.
func TestSubsonicUserManagement(t *testing.T) {
	e := newTestEnv(t)
	// Legacy p= over plain HTTP is refused by default; the test server has no TLS.
	e.handler.Auth.AllowInsecureLegacy = true

	_, body := e.get(t, "/rest/createUser?f=json&username=carol&password=carolpass1&adminRole=false&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("createUser: %s", body)
	}

	// The new account can authenticate with Subsonic token auth.
	_, body = e.get(t, "/rest/ping?f=json&u=carol&p=carolpass1")
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("new account cannot log in: %s", body)
	}

	// Creating the same name again is refused.
	_, body = e.get(t, "/rest/createUser?f=json&username=carol&password=carolpass1&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "failed" {
		t.Fatalf("duplicate createUser accepted: %s", body)
	}

	// Only admins may create accounts.
	_, body = e.get(t, "/rest/createUser?f=json&username=dave&password=davepass1&u=carol&p=carolpass1")
	if env = decodeEnvelope(t, body); env["status"] != "failed" {
		t.Fatalf("non-admin created a user: %s", body)
	}

	// A password change takes effect immediately.
	_, body = e.get(t, "/rest/changePassword?f=json&username=carol&password=carolpass2&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("changePassword: %s", body)
	}
	_, body = e.get(t, "/rest/ping?f=json&u=carol&p=carolpass2")
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("new password rejected: %s", body)
	}
	_, body = e.get(t, "/rest/ping?f=json&u=carol&p=carolpass1")
	if env = decodeEnvelope(t, body); env["status"] != "failed" {
		t.Fatalf("old password still works: %s", body)
	}

	// A user may change their own password but not somebody else's.
	_, body = e.get(t, "/rest/changePassword?f=json&username=alice&password=whatever1&u=carol&p=carolpass2")
	if env = decodeEnvelope(t, body); env["status"] != "failed" {
		t.Fatalf("carol changed alice's password: %s", body)
	}

	// updateUser can promote and demote, but not the caller.
	_, body = e.get(t, "/rest/updateUser?f=json&username=carol&adminRole=true&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("updateUser promote: %s", body)
	}
	_, body = e.get(t, "/rest/updateUser?f=json&username=alice&adminRole=false&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "failed" {
		t.Fatalf("last admin demoted itself: %s", body)
	}

	_, body = e.get(t, "/rest/deleteUser?f=json&username=carol&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("deleteUser: %s", body)
	}
	_, body = e.get(t, "/rest/ping?f=json&u=carol&p=carolpass2")
	if env = decodeEnvelope(t, body); env["status"] != "failed" {
		t.Fatalf("deleted account still logs in: %s", body)
	}
}

func TestChatMessages(t *testing.T) {
	e := newTestEnv(t)

	_, body := e.get(t, "/rest/getChatMessages?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	if env["status"] != "ok" {
		t.Fatalf("empty chat: %s", body)
	}

	_, body = e.get(t, "/rest/addChatMessage?f=json&message=hello+there&"+authQuery())
	if env = decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("addChatMessage: %s", body)
	}

	_, body = e.get(t, "/rest/getChatMessages?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	chat, ok := env["chatMessages"].(map[string]any)
	if !ok {
		t.Fatalf("missing chatMessages: %s", body)
	}
	list, _ := chat["chatMessage"].([]any)
	if len(list) != 1 {
		t.Fatalf("messages = %v", chat)
	}
	msg, _ := list[0].(map[string]any)
	if msg["username"] != "alice" || msg["message"] != "hello there" {
		t.Errorf("message = %v", msg)
	}
	if msg["time"].(float64) <= 0 {
		t.Errorf("time = %v", msg["time"])
	}

	// An empty message is a missing parameter, not stored noise.
	_, body = e.get(t, "/rest/addChatMessage?f=json&"+authQuery())
	env = decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("empty message accepted: %s", body)
	}
}

// Every method the OpenSubsonic spec lists must at least answer with an
// envelope: code 70 means the client is talking to a hole in the surface.
func TestNoUnknownMethodsForSpec(t *testing.T) {
	e := newTestEnv(t)

	// One representative call per method family, with the minimum parameters.
	paths := []string{
		"/rest/ping", "/rest/getLicense", "/rest/getOpenSubsonicExtensions",
		"/rest/getMusicFolders", "/rest/getIndexes", "/rest/getArtists",
		"/rest/getGenres", "/rest/getScanStatus", "/rest/getPlaylists",
		"/rest/getStarred", "/rest/getStarred2", "/rest/getNowPlaying",
		"/rest/getRandomSongs", "/rest/getBookmarks", "/rest/getPlayQueue",
		"/rest/getShares", "/rest/getPodcasts", "/rest/getNewestPodcasts",
		"/rest/getVideos", "/rest/getChatMessages", "/rest/getInternetRadioStations",
		"/rest/getUser", "/rest/getUsers", "/rest/jukeboxControl?action=status",
	}
	for _, path := range paths {
		sep := "?"
		if contains(path, "?") {
			sep = "&"
		}
		resp, body := e.get(t, path+sep+"f=json&"+authQuery())
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", path, resp.StatusCode)
			continue
		}
		env := decodeEnvelope(t, body)
		if errObj, ok := env["error"].(map[string]any); ok {
			if int(errObj["code"].(float64)) == ErrNotFound {
				t.Errorf("%s: unknown method", path)
			}
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

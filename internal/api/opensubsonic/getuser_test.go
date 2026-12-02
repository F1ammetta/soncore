package opensubsonic

import (
	"net/http"
	"testing"
)

func TestGetUser(t *testing.T) {
	e := newTestEnv(t)
	resp, body := e.get(t, "/rest/getUser?f=json&username=alice&"+authQuery())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, body)
	}
	env := decodeEnvelope(t, body)
	user, ok := env["user"].(map[string]any)
	if !ok || env["status"] != "ok" {
		t.Fatalf("response: %s", body)
	}
	if user["username"] != "alice" {
		t.Errorf("username = %v", user["username"])
	}
	if user["adminRole"] != true || user["streamRole"] != true || user["playlistRole"] != true {
		t.Errorf("roles = %v", user)
	}
}

func TestGetUserOwnAndOther(t *testing.T) {
	e := newTestEnv(t)
	e.handler.Auth.AllowInsecureLegacy = true
	e.seedUser(t, "user-2", "bob", "bob-password", false)

	// No username: the authenticated account.
	_, body := e.get(t, "/rest/getUser?f=json&u=bob&p=bob-password")
	env := decodeEnvelope(t, body)
	user, _ := env["user"].(map[string]any)
	if env["status"] != "ok" || user["username"] != "bob" || user["adminRole"] != false {
		t.Fatalf("own user response: %s", body)
	}

	// Another account requires admin.
	_, body = e.get(t, "/rest/getUser?f=json&u=bob&p=bob-password&username=alice")
	env = decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("non-admin could query another user: %s", body)
	}
	errObj, _ := env["error"].(map[string]any)
	if int(errObj["code"].(float64)) != ErrNotAuthorized {
		t.Errorf("error = %v", errObj)
	}
}

func TestGetUsersAdminOnly(t *testing.T) {
	e := newTestEnv(t)
	e.handler.Auth.AllowInsecureLegacy = true
	e.seedUser(t, "user-2", "bob", "bob-password", false)

	_, body := e.get(t, "/rest/getUsers?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	users, _ := env["users"].(map[string]any)
	list, _ := users["user"].([]any)
	if env["status"] != "ok" || len(list) != 2 {
		t.Fatalf("getUsers response: %s", body)
	}

	_, body = e.get(t, "/rest/getUsers?f=json&u=bob&p=bob-password")
	env = decodeEnvelope(t, body)
	if env["status"] != "failed" {
		t.Fatalf("non-admin listed users: %s", body)
	}
}

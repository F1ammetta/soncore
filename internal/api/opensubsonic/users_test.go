package opensubsonic

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"soncore/internal/auth"
	"soncore/internal/db"
)

// loginAs signs in as an arbitrary account and returns its session cookie.
func (e *testEnv) loginAs(t *testing.T, username, password string) *http.Cookie {
	t.Helper()
	body := strings.NewReader(`{"username":"` + username + `","password":"` + password + `"}`)
	resp, err := http.Post(e.server.URL+"/api/login", "application/json", body)
	if err != nil {
		t.Fatalf("login %s: %v", username, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login %s: status %d", username, resp.StatusCode)
	}
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatalf("login %s: no session cookie", username)
	return nil
}

// seedUser creates an account directly, bypassing the API.
func (e *testEnv) seedUser(t *testing.T, id, username, password string, admin bool) {
	t.Helper()
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := e.handler.Auth.Vault.Seal(password)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.CreateUser(context.Background(), db.User{
		ID: id, Username: username, PasswordEnc: sealed,
		PasswordHash: hash, IsAdmin: admin, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
}

func userList(t *testing.T, raw []byte) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	body := decodeMap(t, raw)
	list, _ := body["users"].([]any)
	for _, item := range list {
		m, _ := item.(map[string]any)
		name, _ := m["username"].(string)
		out[name] = m
	}
	return out
}

func TestUsersCRUD(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login(t)

	status, raw := e.apiDo(t, http.MethodGet, "/api/users", admin, nil)
	if status != http.StatusOK {
		t.Fatalf("list status %d: %s", status, raw)
	}
	if got := userList(t, raw); len(got) != 1 || got["alice"] == nil {
		t.Fatalf("initial users = %v", got)
	}

	// Create a normal user.
	status, raw = e.apiDo(t, http.MethodPost, "/api/users", admin, map[string]any{
		"username": "bob", "password": "bob-password", "admin": false,
	})
	if status != http.StatusCreated {
		t.Fatalf("create status %d: %s", status, raw)
	}
	created := decodeMap(t, raw)["user"].(map[string]any)
	if created["id"] == "" || created["enabled"] != true || created["admin"] != false {
		t.Fatalf("created user = %v", created)
	}
	if _, leaked := created["password"]; leaked {
		t.Error("response leaked credential material")
	}
	bobID := created["id"].(string)

	// The new account can sign in and use the API, but not administer it.
	bob := e.loginAs(t, "bob", "bob-password")
	if status, _ := e.apiDo(t, http.MethodGet, "/api/library/tracks?limit=1", bob, nil); status != http.StatusOK {
		t.Fatalf("bob library status %d", status)
	}
	if status, _ := e.apiDo(t, http.MethodGet, "/api/users", bob, nil); status != http.StatusForbidden {
		t.Fatalf("bob list users status %d, want 403", status)
	}
	if status, _ := e.apiDo(t, http.MethodPost, "/api/users", bob, map[string]any{
		"username": "mallory", "password": "whatever-123",
	}); status != http.StatusForbidden {
		t.Fatalf("bob create user status %d, want 403", status)
	}

	// Subsonic auth uses the sealed plaintext, so a created user must work
	// there too, not just on the Web UI.
	salt := "abcdef"
	sum := md5.Sum([]byte("bob-password" + salt))
	q := url.Values{
		"u": {"bob"}, "s": {salt}, "t": {hex.EncodeToString(sum[:])}, "f": {"json"},
	}
	resp, body := e.get(t, "/rest/ping?"+q.Encode())
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("bob subsonic ping: %d %s", resp.StatusCode, body)
	}

	// Disabling must invalidate the live session immediately, not at JWT expiry.
	status, raw = e.apiDo(t, http.MethodPatch, "/api/users/"+bobID, admin, map[string]any{"enabled": false})
	if status != http.StatusOK {
		t.Fatalf("disable status %d: %s", status, raw)
	}
	if status, _ := e.apiDo(t, http.MethodGet, "/api/library/tracks?limit=1", bob, nil); status != http.StatusUnauthorized {
		t.Fatalf("disabled bob kept access: %d", status)
	}
	if resp, _ := http.Post(e.server.URL+"/api/login", "application/json",
		strings.NewReader(`{"username":"bob","password":"bob-password"}`)); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("disabled bob could log in: %d", resp.StatusCode)
	}

	// Re-enable and reset the password.
	if status, _ := e.apiDo(t, http.MethodPatch, "/api/users/"+bobID, admin, map[string]any{"enabled": true}); status != http.StatusOK {
		t.Fatalf("re-enable status %d", status)
	}
	if status, raw := e.apiDo(t, http.MethodPatch, "/api/users/"+bobID, admin, map[string]any{"password": "new-bob-pass"}); status != http.StatusOK {
		t.Fatalf("reset status %d: %s", status, raw)
	}
	if resp, _ := http.Post(e.server.URL+"/api/login", "application/json",
		strings.NewReader(`{"username":"bob","password":"bob-password"}`)); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("old password still works: %d", resp.StatusCode)
	}
	e.loginAs(t, "bob", "new-bob-pass")

	// Delete.
	if status, raw := e.apiDo(t, http.MethodDelete, "/api/users/"+bobID, admin, nil); status != http.StatusNoContent {
		t.Fatalf("delete status %d: %s", status, raw)
	}
	status, raw = e.apiDo(t, http.MethodGet, "/api/users", admin, nil)
	if got := userList(t, raw); status != http.StatusOK || len(got) != 1 {
		t.Fatalf("users after delete = %v", got)
	}
}

func TestUserValidation(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login(t)

	cases := []struct {
		name    string
		payload map[string]any
		want    int
	}{
		{"duplicate", map[string]any{"username": "alice", "password": "long-enough"}, http.StatusConflict},
		{"short password", map[string]any{"username": "carol", "password": "short"}, http.StatusBadRequest},
		{"blank username", map[string]any{"username": "   ", "password": "long-enough"}, http.StatusBadRequest},
		{"space in username", map[string]any{"username": "bad name", "password": "long-enough"}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := e.apiDo(t, http.MethodPost, "/api/users", admin, tc.payload)
			if status != tc.want {
				t.Fatalf("status %d, want %d (%s)", status, tc.want, raw)
			}
		})
	}

	// A body without the JSON content type is rejected by requireSession; a
	// malformed JSON body is a 400, not a panic.
	if status, _ := e.apiDo(t, http.MethodPost, "/api/users", admin, nil); status != http.StatusUnsupportedMediaType {
		t.Errorf("no content type status %d, want 415", status)
	}
	req, _ := http.NewRequest(http.MethodPost, e.server.URL+"/api/users", strings.NewReader(`{"username":`))
	req.AddCookie(admin)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("malformed JSON status %d, want 400", resp.StatusCode)
	}
}

func TestUserSelfProtection(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login(t)

	id := "user-1" // the seeded alice

	for _, tc := range []struct {
		method  string
		path    string
		payload map[string]any
	}{
		{http.MethodPatch, "/api/users/" + id, map[string]any{"admin": false}},
		{http.MethodPatch, "/api/users/" + id, map[string]any{"enabled": false}},
		{http.MethodDelete, "/api/users/" + id, nil},
	} {
		status, raw := e.apiDo(t, tc.method, tc.path, admin, tc.payload)
		if status != http.StatusBadRequest {
			t.Errorf("%s %s: status %d, want 400 (%s)", tc.method, tc.path, status, raw)
		}
	}
}

// TestAdminDemotionTakesEffectImmediately checks that the admin bit is read
// from the database, not from the JWT issued at login.
func TestAdminDemotionTakesEffectImmediately(t *testing.T) {
	e := newTestEnv(t)
	admin := e.login(t)

	e.apiDo(t, http.MethodPost, "/api/users", admin, map[string]any{
		"username": "carol", "password": "carol-pass", "admin": true,
	})
	carol := e.loginAs(t, "carol", "carol-pass")
	if status, _ := e.apiDo(t, http.MethodGet, "/api/users", carol, nil); status != http.StatusOK {
		t.Fatalf("admin carol status %d", status)
	}

	var carolID string
	_, raw := e.apiDo(t, http.MethodGet, "/api/users", admin, nil)
	for name, u := range userList(t, raw) {
		if name == "carol" {
			carolID = fmt.Sprint(u["id"])
		}
	}
	if carolID == "" {
		t.Fatal("carol not found")
	}

	// Alice demotes carol; carol's existing cookie must lose admin rights.
	if status, raw := e.apiDo(t, http.MethodPatch, "/api/users/"+carolID, admin, map[string]any{"admin": false}); status != http.StatusOK {
		t.Fatalf("demote status %d: %s", status, raw)
	}
	if status, _ := e.apiDo(t, http.MethodGet, "/api/users", carol, nil); status != http.StatusForbidden {
		t.Fatalf("demoted carol still admin: %d", status)
	}
	// ...but her normal access still works.
	if status, _ := e.apiDo(t, http.MethodGet, "/api/library/tracks?limit=1", carol, nil); status != http.StatusOK {
		t.Fatalf("demoted carol lost library access: %d", status)
	}
}

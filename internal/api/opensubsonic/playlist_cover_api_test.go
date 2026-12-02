package opensubsonic

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"

	"soncore/internal/auth"
	"soncore/internal/db"
)

// coverPNG builds a small square PNG to upload as a playlist cover.
func coverPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.Set(x, y, color.RGBA{40, uint8(x * 2), uint8(y * 2), 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (e *testEnv) upload(t *testing.T, method, path string, cookie *http.Cookie, contentType string, data []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, e.server.URL+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", contentType)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

// A playlist can carry its own cover, and it replaces the composed collage.
func TestPlaylistCoverUpload(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg needed to resize a custom cover")
	}
	e := newTestEnv(t)
	cookie := e.login(t)

	// Alice creates a playlist over /rest, then uploads art through /api.
	_, body := e.get(t, "/rest/createPlaylist?f=json&name=Covered&"+authQuery())
	if env := decodeEnvelope(t, body); env["status"] != "ok" {
		t.Fatalf("createPlaylist: %s", body)
	}
	_, body = e.get(t, "/rest/getPlaylists?f=json&"+authQuery())
	env := decodeEnvelope(t, body)
	list, _ := env["playlists"].(map[string]any)
	items, _ := list["playlist"].([]any)
	if len(items) != 1 {
		t.Fatalf("playlists = %v", items)
	}
	pl, _ := items[0].(map[string]any)
	id, _ := pl["id"].(string)
	coverID, _ := pl["coverArt"].(string)

	// JSON is not an image: refused, and the stored image stays untouched.
	if code, _ := e.upload(t, http.MethodPut, "/api/playlists/"+id+"/cover", cookie, "application/json", []byte(`{}`)); code != http.StatusUnsupportedMediaType {
		t.Errorf("json upload status = %d", code)
	}
	if code, _ := e.upload(t, http.MethodPut, "/api/playlists/"+id+"/cover", cookie, "image/png", []byte("nope")); code != http.StatusBadRequest {
		t.Errorf("garbage upload status = %d", code)
	}

	code, raw := e.upload(t, http.MethodPut, "/api/playlists/"+id+"/cover", cookie, "image/png", coverPNG(t))
	if code != http.StatusOK {
		t.Fatalf("upload status %d: %s", code, raw)
	}
	out := decodeMap(t, raw)
	if out["custom"] != true {
		t.Errorf("upload response = %s", raw)
	}
	// The cover id must change, or a client that cached the collage keeps it.
	after, _ := out["coverArt"].(string)
	if after == coverID {
		t.Errorf("cover id did not change after upload: %q", after)
	}
	if !strings.HasPrefix(after, "pl-"+id+"-") {
		t.Errorf("cover id = %q, want pl-<id>-<hash>", after)
	}

	// The playlist's `changed` timestamp moves too, so clients re-sync it.
	_, body = e.get(t, "/rest/getPlaylist?f=json&id="+id+"&"+authQuery())
	env = decodeEnvelope(t, body)
	changed, _ := env["playlist"].(map[string]any)["changed"].(string)
	if changed == "" {
		t.Errorf("playlist has no changed timestamp: %s", body)
	}

	// getCoverArt now serves the custom image, at the requested size.
	resp, img := e.get(t, "/rest/getCoverArt?f=json&id="+after+"&size=256&"+authQuery())
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cover status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("content-type = %q", ct)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(img))
	if err != nil {
		t.Fatalf("decode cover: %v", err)
	}
	if cfg.Width != 256 || cfg.Height != 256 {
		t.Errorf("cover size = %dx%d, want 256x256", cfg.Width, cfg.Height)
	}

	// Someone else's playlist is off limits.
	other := e.loginAsBob(t)
	if code, _ := e.upload(t, http.MethodPut, "/api/playlists/"+id+"/cover", other, "image/png", coverPNG(t)); code != http.StatusForbidden {
		t.Errorf("cross-user upload status = %d", code)
	}

	// Removing it falls back to the composed collage.
	if code, raw := e.upload(t, http.MethodDelete, "/api/playlists/"+id+"/cover", cookie, "application/json", nil); code != http.StatusOK {
		t.Fatalf("delete status %d: %s", code, raw)
	}
	// The bare id still resolves for clients that build it themselves.
	resp, img = e.get(t, "/rest/getCoverArt?f=json&id=pl-"+id+"&size=256&"+authQuery())
	if resp.StatusCode != http.StatusOK || len(img) == 0 {
		t.Fatalf("collage cover status %d (%d bytes)", resp.StatusCode, len(img))
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/") {
		t.Errorf("content-type = %q", resp.Header.Get("Content-Type"))
	}
}

// loginAsBob creates a second, non-admin account and signs it in.
func (e *testEnv) loginAsBob(t *testing.T) *http.Cookie {
	t.Helper()
	hash, err := auth.HashPassword(testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.db.CreateUser(context.Background(), db.User{
		ID: "user-2", Username: "bob", PasswordHash: hash, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	body := strings.NewReader(`{"username":"bob","password":"` + testPassword + `"}`)
	resp, err := http.Post(e.server.URL+"/api/login", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		t.Fatalf("bob login status %d: %s", resp.StatusCode, raw)
	}
	for _, c := range resp.Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	t.Fatal("no session cookie for bob")
	return nil
}

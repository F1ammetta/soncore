package artwork

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestFolderImageIsCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	track := filepath.Join(dir, "track.flac")
	if err := os.WriteFile(track, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"COVER.JPG", "Folder.PNG", "AlbumArt.jpeg"} {
		os.RemoveAll(dir)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(track, []byte("x"), 0o644)
		want := filepath.Join(dir, name)
		if err := os.WriteFile(want, []byte("img"), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := folderImage(track); got != want {
			t.Errorf("folderImage with %s = %q, want %q", name, got, want)
		}
	}
}

func TestTitleMatches(t *testing.T) {
	cases := []struct {
		want, got string
		ok        bool
	}{
		{"The Album", "The Album", true},
		{"The Album", "The Album (Deluxe Edition)", true},
		{"BE", "be", true},
		{"The Album", "Completely Different", false},
		{"", "Anything", false},
	}
	for _, tc := range cases {
		if got := titleMatches(tc.want, tc.got); got != tc.ok {
			t.Errorf("titleMatches(%q, %q) = %v, want %v", tc.want, tc.got, got, tc.ok)
		}
	}
}

func TestOnlineCoverFallback(t *testing.T) {
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/search/album", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"data":[{"title":"Correct Album","artist":{"name":"Correct Artist"},"cover_xl":"%s/cover.jpg"}]}`, srv.URL)
	})
	mux.HandleFunc("/cover.jpg", func(w http.ResponseWriter, _ *http.Request) {
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		for y := 0; y < 8; y++ {
			for x := 0; x < 8; x++ {
				img.Set(x, y, color.RGBA{20, 120, 200, 255})
			}
		}
		var buf bytes.Buffer
		_ = jpeg.Encode(&buf, img, nil)
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write(buf.Bytes())
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()

	c, err := New(t.TempDir(), "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	c.EnableOnline(srv.Client())
	c.deezerBase = srv.URL
	c.itunesBase = srv.URL

	dir := t.TempDir()
	track := filepath.Join(dir, "track.flac")
	if err := os.WriteFile(track, []byte("no art here"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := c.EnsureAlbum(context.Background(), "album-1", track, "Correct Artist", "Correct Album")
	if err != nil {
		t.Fatalf("online fallback: %v", err)
	}
	st, err := os.Stat(got)
	if err != nil || st.Size() < 100 {
		t.Fatalf("cached art: %v (size %d)", err, st.Size())
	}
}

func TestOnlineRejectsWrongAlbum(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"title":"Some Other Record","artist":{"name":"Nobody"},"cover_xl":"http://127.0.0.1:1/x.jpg"}]}`)
	}))
	defer srv.Close()

	c, _ := New(t.TempDir(), "ffmpeg")
	c.EnableOnline(srv.Client())
	c.deezerBase = srv.URL
	c.itunesBase = srv.URL

	dir := t.TempDir()
	track := filepath.Join(dir, "track.flac")
	os.WriteFile(track, []byte("x"), 0o644)

	if _, err := c.EnsureAlbum(context.Background(), "album-2", track, "Right Artist", "Right Album"); err == nil {
		t.Fatal("accepted artwork for an unrelated album")
	}
}

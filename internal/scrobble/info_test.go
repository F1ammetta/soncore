package scrobble

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeInfoServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.PostForm.Get("method") {
		case "artist.getinfo":
			if got := r.PostForm.Get("artist"); got != "Ado" {
				fmt.Fprintf(w, `{"error":6,"message":"unknown artist %s"}`, got)
				return
			}
			fmt.Fprint(w, `{"artist":{
				"name":"Ado","mbid":"mbid-ado","url":"https://last.fm/music/Ado",
				"image":[{"#text":"https://img/small.jpg","size":"small"},
				         {"#text":"https://img/mega.jpg","size":"mega"}],
				"similar":{"artist":[
					{"name":"SULLYOON","mbid":"","url":"https://last.fm/music/SULLYOON",
					 "image":[{"#text":"https://img/s.jpg","size":"medium"}]},
					{"name":"Not In Library","mbid":"","url":"","image":[]}]},
				"bio":{"summary":"Ado is a <a href=\"x\">Japanese</a> singer &amp; songwriter. <a href=\"y\">Read more on Last.fm</a>"}}}`)
		case "album.getinfo":
			if r.PostForm.Get("album") != "Kyougen" {
				fmt.Fprint(w, `{"error":6,"message":"unknown album"}`)
				return
			}
			fmt.Fprint(w, `{"album":{"name":"Kyougen","mbid":"mbid-album",
				"url":"https://last.fm/music/Ado/Kyougen",
				"image":[{"#text":"https://img/album.jpg","size":"extralarge"}],
				"wiki":{"summary":"Debut <b>album</b>."}}}`)
		default:
			t.Errorf("unexpected method %s", r.PostForm.Get("method"))
			fmt.Fprint(w, `{"error":3,"message":"unknown"}`)
		}
	}))
}

func TestArtistInfo(t *testing.T) {
	srv := fakeInfoServer(t)
	defer srv.Close()
	c := NewClient(srv.URL, "KEY", "SECRET")

	info, err := c.ArtistInfo(context.Background(), "Ado")
	if err != nil {
		t.Fatalf("ArtistInfo: %v", err)
	}
	if info.Name != "Ado" || info.MBID != "mbid-ado" || info.URL != "https://last.fm/music/Ado" {
		t.Errorf("identity = %+v", info)
	}
	if info.Biography != "Ado is a Japanese singer & songwriter." {
		t.Errorf("biography = %q", info.Biography)
	}
	if info.Image != "https://img/mega.jpg" {
		t.Errorf("image = %q (want the largest)", info.Image)
	}
	if len(info.Similar) != 2 || info.Similar[0].Name != "SULLYOON" {
		t.Fatalf("similar = %+v", info.Similar)
	}
	if info.Similar[0].Image != "https://img/s.jpg" {
		t.Errorf("similar image = %q", info.Similar[0].Image)
	}
}

func TestAlbumInfo(t *testing.T) {
	srv := fakeInfoServer(t)
	defer srv.Close()
	c := NewClient(srv.URL, "KEY", "SECRET")

	info, err := c.AlbumInfo(context.Background(), "Ado", "Kyougen")
	if err != nil {
		t.Fatalf("AlbumInfo: %v", err)
	}
	if info.Notes != "Debut album." {
		t.Errorf("notes = %q", info.Notes)
	}
	if info.MBID != "mbid-album" || info.Image != "https://img/album.jpg" {
		t.Errorf("album = %+v", info)
	}

	if _, err := c.AlbumInfo(context.Background(), "Ado", "Missing"); err == nil {
		t.Fatal("expected an error for an unknown album")
	}
}

func TestInfoWithoutAPIKey(t *testing.T) {
	c := NewClient("http://127.0.0.1:1", "", "")
	if _, err := c.ArtistInfo(context.Background(), "Ado"); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err = %v, want ErrNoCredentials", err)
	}
	if _, err := c.AlbumInfo(context.Background(), "Ado", "Kyougen"); !errors.Is(err, ErrNoCredentials) {
		t.Fatalf("err = %v, want ErrNoCredentials", err)
	}
}

// A key-only installation must still work: the read-only calls are unsigned.
func TestInfoUnsignedWithoutSecret(t *testing.T) {
	var signed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		signed = r.PostForm.Get("api_sig") != ""
		fmt.Fprint(w, `{"artist":{"name":"Ado","image":[],"bio":{"summary":""}}}`)
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "KEY", "")
	info, err := c.ArtistInfo(context.Background(), "Ado")
	if err != nil {
		t.Fatalf("ArtistInfo: %v", err)
	}
	if signed {
		t.Error("call was signed but no secret is configured")
	}
	if info.Name != "Ado" {
		t.Errorf("info = %+v", info)
	}
}

func TestLargestImageFallsBack(t *testing.T) {
	raw := []any{
		map[string]any{"#text": "", "size": "mega"},
		map[string]any{"#text": "https://img/one.jpg", "size": "small"},
	}
	if got := largestImage(raw); got != "https://img/one.jpg" {
		t.Errorf("largestImage = %q", got)
	}
	if got := largestImage("not a list"); got != "" {
		t.Errorf("largestImage(non-list) = %q", got)
	}
}

func TestCleanTextTrimsReadMore(t *testing.T) {
	got := cleanText("  A  <b>bold</b>\n claim. <a href=\"x\">Read more on Last.fm</a> ")
	if strings.Contains(got, "<") || strings.Contains(got, ">") {
		t.Fatalf("markup survived: %q", got)
	}
	if got != "A bold claim." {
		t.Errorf("cleanText = %q (the Read more link must be dropped)", got)
	}
}

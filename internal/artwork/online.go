package artwork

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// maxOnlineArtBytes bounds a provider response; album art above this is
// pathological and would poison the cache.
const maxOnlineArtBytes = 6 << 20

var errNoOnlineArt = errors.New("artwork: no online match")

// fetchOnline asks the providers in order. Deezer is keyless and returns a
// 1000px cover; iTunes is the fallback when Deezer has no match. Both are
// cached on disk by the caller, so a successful album costs one request ever.
func (c *Cache) fetchOnline(ctx context.Context, artist, album string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	if data, err := c.deezerCover(ctx, artist, album); err == nil {
		return data, nil
	}
	return c.itunesCover(ctx, artist, album)
}

func (c *Cache) deezerCover(ctx context.Context, artist, album string) ([]byte, error) {
	// A plain term search is what Deezer actually indexes; the `artist:"…"
	// album:"…" filter syntax returns an empty result set for many releases.
	q := strings.TrimSpace(artist + " " + album)
	endpoint := c.deezerBase + "/search/album?limit=8&q=" + url.QueryEscape(q)

	raw, err := c.get(ctx, endpoint, "application/json")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data []struct {
			Title    string `json:"title"`
			CoverXL  string `json:"cover_xl"`
			CoverBig string `json:"cover_big"`
			Artist   struct {
				Name string `json:"name"`
			} `json:"artist"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}

	for _, cand := range resp.Data {
		if !titleMatches(album, cand.Title) {
			continue
		}
		if artist != "" && cand.Artist.Name != "" && !titleMatches(artist, cand.Artist.Name) {
			continue
		}
		cover := cand.CoverXL
		if cover == "" {
			cover = cand.CoverBig
		}
		if cover == "" {
			continue
		}
		if data, err := c.download(ctx, cover); err == nil {
			return data, nil
		}
	}
	return nil, errNoOnlineArt
}

func (c *Cache) itunesCover(ctx context.Context, artist, album string) ([]byte, error) {
	term := strings.TrimSpace(artist + " " + album)
	if term == "" {
		return nil, errNoOnlineArt
	}
	endpoint := c.itunesBase + "/search?media=music&entity=album&limit=5&term=" + url.QueryEscape(term)

	raw, err := c.get(ctx, endpoint, "application/json")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Results []struct {
			CollectionName string `json:"collectionName"`
			ArtistName     string `json:"artistName"`
			ArtworkURL     string `json:"artworkUrl100"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}

	for _, cand := range resp.Results {
		if !titleMatches(album, cand.CollectionName) {
			continue
		}
		if artist != "" && cand.ArtistName != "" && !titleMatches(artist, cand.ArtistName) {
			continue
		}
		if cand.ArtworkURL == "" {
			continue
		}
		// iTunes exposes 100px by default; the same asset exists at 600px.
		cover := strings.Replace(cand.ArtworkURL, "100x100bb", "600x600bb", 1)
		if data, err := c.download(ctx, cover); err == nil {
			return data, nil
		}
	}
	return nil, errNoOnlineArt
}

func (c *Cache) get(ctx context.Context, endpoint, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "soncore/0.1 (cover art fallback)")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("artwork: provider status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
}

func (c *Cache) download(ctx context.Context, imageURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "soncore/0.1 (cover art fallback)")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("artwork: image status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "image/") {
		return nil, fmt.Errorf("artwork: provider returned %q", ct)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxOnlineArtBytes))
	if err != nil {
		return nil, err
	}
	if len(data) < 512 {
		return nil, errors.New("artwork: image too small")
	}
	return data, nil
}

// titleMatches tolerates "Album" vs "Album (Deluxe Edition)" and punctuation,
// while refusing unrelated titles.
func titleMatches(want, got string) bool {
	a, b := normalizeTitle(want), normalizeTitle(got)
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if len(a) >= 4 && len(b) >= 4 && (strings.Contains(a, b) || strings.Contains(b, a)) {
		return true
	}
	// "HOT" vs "HOT (Digital Ver.)": a short title is still a prefix match.
	if len(a) >= 3 && len(b) >= 3 && (strings.HasPrefix(b, a) || strings.HasPrefix(a, b)) {
		return true
	}
	return false
}

func normalizeTitle(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

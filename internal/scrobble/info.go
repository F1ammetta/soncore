package scrobble

import (
	"context"
	"errors"
	"html"
	"regexp"
	"strings"
)

// ErrNoCredentials is returned by the read-only info calls when no API key is
// configured. Callers treat it as "no enrichment available", not as a failure.
var ErrNoCredentials = errors.New("last.fm api key not configured")

// SimilarArtist is a lightweight neighbour from artist.getinfo.
type SimilarArtist struct {
	Name  string
	MBID  string
	URL   string
	Image string
}

// ArtistInfo is the subset of Last.fm artist.getinfo the API exposes.
type ArtistInfo struct {
	Name      string
	MBID      string
	URL       string
	Biography string
	Image     string // largest image available
	Similar   []SimilarArtist
}

// AlbumInfo is the subset of Last.fm album.getinfo the API exposes.
type AlbumInfo struct {
	Name  string
	MBID  string
	URL   string
	Notes string // wiki summary, HTML stripped
	Image string
}

// ArtistInfo fetches an artist biography. The call is read-only and needs only
// the API key; no session is involved.
func (c *Client) ArtistInfo(ctx context.Context, name string) (*ArtistInfo, error) {
	if c.APIKey == "" {
		return nil, ErrNoCredentials
	}
	env, err := c.Call(ctx, "artist.getinfo", map[string]string{
		"artist":      name,
		"autocorrect": "1",
	})
	if err != nil {
		return nil, err
	}
	artist, _ := env["artist"].(map[string]any)
	if artist == nil {
		return nil, errors.New("last.fm artist.getinfo: no artist")
	}

	info := &ArtistInfo{
		Name:      getString(artist, "name"),
		MBID:      getString(artist, "mbid"),
		URL:       getString(artist, "url"),
		Biography: cleanText(getStringNested(artist, "bio", "summary")),
		Image:     largestImage(artist["image"]),
	}
	similar, _ := artist["similar"].(map[string]any)
	if similar != nil {
		info.Similar = parseSimilar(similar["artist"])
	}
	return info, nil
}

// AlbumInfo fetches album notes. Same read-only contract as ArtistInfo.
func (c *Client) AlbumInfo(ctx context.Context, artist, album string) (*AlbumInfo, error) {
	if c.APIKey == "" {
		return nil, ErrNoCredentials
	}
	env, err := c.Call(ctx, "album.getinfo", map[string]string{
		"artist":      artist,
		"album":       album,
		"autocorrect": "1",
	})
	if err != nil {
		return nil, err
	}
	payload, _ := env["album"].(map[string]any)
	if payload == nil {
		return nil, errors.New("last.fm album.getinfo: no album")
	}

	return &AlbumInfo{
		Name:  getString(payload, "name"),
		MBID:  getString(payload, "mbid"),
		URL:   getString(payload, "url"),
		Notes: cleanText(getStringNested(payload, "wiki", "summary")),
		Image: largestImage(payload["image"]),
	}, nil
}

func parseSimilar(raw any) []SimilarArtist {
	list, ok := raw.([]any)
	if !ok {
		// Last.fm sends a single object when there is exactly one neighbour.
		if single, ok := raw.(map[string]any); ok {
			list = []any{single}
		}
	}
	out := make([]SimilarArtist, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := getString(m, "name")
		if name == "" {
			continue
		}
		out = append(out, SimilarArtist{
			Name:  name,
			MBID:  getString(m, "mbid"),
			URL:   getString(m, "url"),
			Image: largestImage(m["image"]),
		})
	}
	return out
}

// largestImage picks the biggest entry of a Last.fm image array.
func largestImage(raw any) string {
	list, ok := raw.([]any)
	if !ok {
		return ""
	}
	rank := map[string]int{"mega": 6, "extralarge": 5, "large": 4, "medium": 3, "small": 2, "extrasmall": 1}
	best, bestRank := "", 0
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		url := getString(m, "#text")
		if url == "" {
			continue
		}
		if r := rank[strings.ToLower(getString(m, "size"))]; r >= bestRank {
			best, bestRank = url, r
		}
	}
	// Last.fm also uses a "star" placeholder; any non-empty URL is better than
	// nothing, so fall back to the last usable one.
	if best == "" {
		for _, item := range list {
			if m, ok := item.(map[string]any); ok {
				if url := getString(m, "#text"); url != "" {
					best = url
				}
			}
		}
	}
	return best
}

func getString(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func getStringNested(m map[string]any, outer, inner string) string {
	child, _ := m[outer].(map[string]any)
	if child == nil {
		return ""
	}
	return getString(child, inner)
}

var (
	tagPattern = regexp.MustCompile(`<[^>]*>`)
	// Last.fm ends every wiki summary with a link back to itself; the phrase
	// survives tag stripping and reads as noise in a client.
	readMorePattern  = regexp.MustCompile(`(?i)\s*<a [^>]*>\s*read more on last\.fm\s*</a>`)
	spaceBeforePunct = regexp.MustCompile(`\s+([.,;:!?)\]])`)
)

// cleanText strips the HTML Last.fm embeds in wiki summaries (including the
// trailing "Read more on Last.fm" link) and unescapes entities.
func cleanText(s string) string {
	if s == "" {
		return ""
	}
	s = readMorePattern.ReplaceAllString(s, "")
	s = tagPattern.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.Join(strings.Fields(s), " ")
	s = spaceBeforePunct.ReplaceAllString(s, "$1")
	return strings.TrimSpace(s)
}

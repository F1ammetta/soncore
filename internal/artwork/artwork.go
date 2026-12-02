// Package artwork resolves and caches album cover art.
//
// Lookup order: cached file -> embedded picture (ID3/FLAC/M4A) -> folder image
// (cover/folder/front/album, case-insensitive) -> optional online provider.
// Resized variants are produced lazily with ffmpeg and cached under the same
// album key, which keeps getCoverArt cheap for Symfonium's persistent image
// cache.
package artwork

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhowden/tag"
)

// ErrNotFound means no embedded or folder artwork exists.
var ErrNotFound = errors.New("artwork not found")

var folderNames = []string{
	"cover", "folder", "front", "album", "albumart", "albumartsmall", "artwork", "artist", "back",
}

var folderExts = []string{".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp"}

// onlineArtNegativeTTL is how long a failed online lookup is remembered before
// asking again. Seven days keeps missing albums from being retried on every
// scroll while still picking up a provider that adds the release later.
const onlineArtNegativeTTL = 7 * 24 * time.Hour

// Cache owns the on-disk cover directory.
type Cache struct {
	dir    string
	ffmpeg string

	mu    sync.Mutex
	locks map[string]*sync.Mutex

	// Online fallback. Disabled by default so tests and offline installs never
	// touch the network; main enables it when SONCORE_ONLINE_ART is on.
	online     bool
	client     *http.Client
	now        func() time.Time
	deezerBase string
	itunesBase string
}

// New creates the cache directory if needed.
func New(dir, ffmpegPath string) (*Cache, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create artwork cache: %w", err)
	}
	return &Cache{
		dir:        dir,
		ffmpeg:     ffmpegPath,
		locks:      map[string]*sync.Mutex{},
		now:        time.Now,
		deezerBase: "https://api.deezer.com",
		itunesBase: "https://itunes.apple.com",
	}, nil
}

// EnableOnline turns on the external cover fallback (Deezer, then iTunes).
// Artwork is fetched once per album and cached on disk; failures are cached
// negatively for a week.
func (c *Cache) EnableOnline(client *http.Client) {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	c.online = true
	c.client = client
}

// Dir exposes the cache root (used by tests and admin tooling).
func (c *Cache) Dir() string { return c.dir }

func (c *Cache) lock(key string) func() {
	c.mu.Lock()
	m, ok := c.locks[key]
	if !ok {
		m = &sync.Mutex{}
		c.locks[key] = m
	}
	c.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// Ensure resolves artwork for an album, extracting embedded/folder images into
// the cache on first use. It returns the cached path.
func (c *Cache) Ensure(ctx context.Context, albumID, trackPath string) (string, error) {
	unlock := c.lock(albumID)
	defer unlock()

	if p := c.findBase(albumID); p != "" {
		return p, nil
	}
	if trackPath == "" {
		return "", ErrNotFound
	}

	if data, ext, err := embeddedPicture(trackPath); err == nil && len(data) > 0 {
		dst := filepath.Join(c.dir, albumID+ext)
		if err := os.WriteFile(dst, data, 0o640); err != nil {
			return "", fmt.Errorf("write embedded art: %w", err)
		}
		return dst, nil
	}

	if src := folderImage(trackPath); src != "" {
		dst := filepath.Join(c.dir, albumID+strings.ToLower(filepath.Ext(src)))
		if err := copyFile(src, dst); err != nil {
			return "", err
		}
		return dst, nil
	}

	return "", ErrNotFound
}

// EnsureAlbum is Ensure plus the optional online fallback. artist/album come
// from the library row; an empty album name skips the lookup.
func (c *Cache) EnsureAlbum(ctx context.Context, albumID, trackPath, artist, album string) (string, error) {
	if p, err := c.Ensure(ctx, albumID, trackPath); err == nil {
		return p, nil
	}
	if !c.online || c.client == nil || strings.TrimSpace(album) == "" {
		return "", ErrNotFound
	}

	marker := filepath.Join(c.dir, albumID+".noart")
	if st, err := os.Stat(marker); err == nil && c.now().Sub(st.ModTime()) < onlineArtNegativeTTL {
		return "", ErrNotFound
	}

	data, err := c.fetchOnline(ctx, artist, album)
	if err != nil || len(data) == 0 {
		_ = os.WriteFile(marker, []byte("no online art"), 0o640)
		return "", ErrNotFound
	}
	dst := filepath.Join(c.dir, albumID+".jpg")
	if err := os.WriteFile(dst, data, 0o640); err != nil {
		return "", fmt.Errorf("write online art: %w", err)
	}
	_ = os.Remove(marker)
	return dst, nil
}

// Resized returns a cover constrained to `size` pixels, generating and caching
// a JPEG variant when needed. size <= 0 returns the original.
func (c *Cache) Resized(ctx context.Context, albumID, trackPath string, size int) (string, error) {
	base, err := c.Ensure(ctx, albumID, trackPath)
	if err != nil {
		return "", err
	}
	return c.resizedBase(ctx, albumID, base, size)
}

// ResizedAlbum is Resized with the online fallback enabled.
func (c *Cache) ResizedAlbum(ctx context.Context, albumID, trackPath, artist, album string, size int) (string, error) {
	base, err := c.EnsureAlbum(ctx, albumID, trackPath, artist, album)
	if err != nil {
		return "", err
	}
	return c.resizedBase(ctx, albumID, base, size)
}

func (c *Cache) resizedBase(ctx context.Context, albumID, base string, size int) (string, error) {
	if size <= 0 || size > 1200 {
		return base, nil
	}
	if strings.HasSuffix(base, ".svg") {
		return base, nil
	}

	dst := filepath.Join(c.dir, fmt.Sprintf("%s_%d.jpg", albumID, size))
	if _, err := os.Stat(dst); err == nil {
		return dst, nil
	}

	cmd := exec.CommandContext(ctx, c.ffmpeg,
		"-y", "-v", "error", "-i", base,
		"-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", size, size),
		"-q:v", "3", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		return base, fmt.Errorf("resize cover: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return dst, nil
}

func (c *Cache) findBase(albumID string) string {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, albumID+".") {
			return filepath.Join(c.dir, name)
		}
	}
	return ""
}

func embeddedPicture(path string) ([]byte, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()

	m, err := tag.ReadFrom(f)
	if err != nil {
		return nil, "", err
	}
	pic := m.Picture()
	if pic == nil || len(pic.Data) == 0 {
		return nil, "", ErrNotFound
	}
	ext := strings.ToLower(pic.Ext)
	if ext == "" {
		switch strings.ToLower(pic.MIMEType) {
		case "image/png":
			ext = "png"
		case "image/webp":
			ext = "webp"
		default:
			ext = "jpg"
		}
	}
	return pic.Data, "." + ext, nil
}

// folderImage finds a cover image next to the track, comparing names and
// extensions case-insensitively. Libraries routinely ship COVER.JPG or
// Folder.PNG, and a case-sensitive match silently drops their artwork.
func folderImage(trackPath string) string {
	dirs := []string{filepath.Dir(trackPath), filepath.Dir(filepath.Dir(trackPath))}
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		type image struct {
			path string
			base string
			ext  string
		}
		var images []image
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if !contains(folderExts, ext) {
				continue
			}
			base := strings.ToLower(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
			images = append(images, image{filepath.Join(dir, e.Name()), base, ext})
		}
		for _, want := range folderNames {
			for _, ext := range folderExts {
				for _, im := range images {
					if im.base == want && im.ext == ext {
						return im.path
					}
				}
			}
		}
	}
	return ""
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if _, err := out.ReadFrom(in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// SizeFromParam validates a client-supplied size query parameter.
func SizeFromParam(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

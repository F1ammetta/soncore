package artwork

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// A playlist can carry its own cover image. When it does, it wins over the
// composed 2x2 collage: the collage is a convenience for playlists that have
// no art of their own, not a replacement for one the user chose.

// playlistCoverDir holds the original bytes of user-supplied covers.
func (c *Cache) playlistCoverDir() string { return filepath.Join(c.dir, "playlist-custom") }

func (c *Cache) playlistCoverSource(playlistID string) string {
	return filepath.Join(c.playlistCoverDir(), playlistID)
}

// SetPlaylistCover stores a user-supplied cover, replacing any previous one.
// The bytes are validated by decoding the header, so a truncated upload or a
// non-image never becomes a broken cover.
func (c *Cache) SetPlaylistCover(playlistID string, data []byte) error {
	if playlistID == "" {
		return errors.New("playlist id required")
	}
	if _, format, err := image.DecodeConfig(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("cover is not a readable image: %w", err)
	} else if format == "" {
		return errors.New("cover is not a readable image")
	}
	// 8 MB is plenty for a 3000x3000 JPEG and keeps a stray upload bounded.
	if len(data) > 8<<20 {
		return errors.New("cover image too large (8 MB max)")
	}

	dir := c.playlistCoverDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create cover dir: %w", err)
	}
	// A per-upload temp file: two concurrent uploads for the same playlist
	// used to share `<id>.tmp` and could rename each other's partial bytes.
	tmp, err := os.CreateTemp(dir, playlistID+"-*.tmp")
	if err != nil {
		return fmt.Errorf("write cover: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write cover: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write cover: %w", err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return fmt.Errorf("write cover: %w", err)
	}
	if err := os.Rename(tmpName, c.playlistCoverSource(playlistID)); err != nil {
		return fmt.Errorf("store cover: %w", err)
	}
	return nil
}

// PlaylistCoverHash returns a short content hash of the custom cover, so the
// cover URL can carry it and clients revalidate instead of showing a stale
// image. The bool is false when the playlist has no custom cover.
func (c *Cache) PlaylistCoverHash(playlistID string) (string, bool) {
	data, err := os.ReadFile(c.playlistCoverSource(playlistID))
	if err != nil || len(data) == 0 {
		return "", false
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8]), true
}

// PlaylistCoverFile returns a resized copy of the custom cover, or ok=false
// when the playlist has none. Resizing goes through the same ffmpeg path as
// album art, so one code path handles every cover in the cache.
func (c *Cache) PlaylistCoverFile(ctx context.Context, playlistID, hash string, size int) (string, bool, error) {
	src := c.playlistCoverSource(playlistID)
	if _, err := os.Stat(src); err != nil {
		return "", false, nil
	}
	if size <= 0 {
		size = 640
	}
	if size > 1200 {
		size = 1200
	}
	dst := filepath.Join(c.dir, fmt.Sprintf("plc_%s_%d.jpg", hash, size))
	unlock := c.lock(fmt.Sprintf("plc:%s:%d", hash, size))
	defer unlock()
	if st, err := os.Stat(dst); err == nil && st.Size() > 0 {
		return dst, true, nil
	}
	tmp, err := os.CreateTemp(c.dir, fmt.Sprintf("plc_%s_%d-*.jpg", hash, size))
	if err != nil {
		return "", true, err
	}
	tmpName := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpName)
	if err := c.resizeSquare(ctx, src, tmpName, size); err != nil {
		return "", true, err
	}
	if st, err := os.Stat(tmpName); err != nil || st.Size() == 0 {
		return "", true, fmt.Errorf("resize cover: ffmpeg produced no output")
	}
	if err := os.Rename(tmpName, dst); err != nil {
		return "", true, fmt.Errorf("commit cover: %w", err)
	}
	return dst, true, nil
}

// resizeSquare scales to cover the square and crops the overflow, so a
// rectangular upload still fills the tile instead of leaving bars.
func (c *Cache) resizeSquare(ctx context.Context, src, dst string, size int) error {
	if !c.acquireFFmpeg(ctx) {
		return ctx.Err()
	}
	defer c.releaseFFmpeg()
	cmd := exec.CommandContext(ctx, c.ffmpeg, "-threads", "1", "-filter_threads", "1",
		"-y", "-v", "error", "-i", src,
		"-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d",
			size, size, size, size),
		"-q:v", "3", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("resize cover: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ClearPlaylistCover removes a custom cover, returning the playlist to its
// composed collage.
func (c *Cache) ClearPlaylistCover(playlistID string) error {
	err := os.Remove(c.playlistCoverSource(playlistID))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

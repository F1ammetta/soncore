package artwork

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"testing"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 4), uint8(y * 4), 90, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPlaylistCoverStoreHashClear(t *testing.T) {
	c, err := New(t.TempDir(), "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	const id = "p0123456789abcdef"

	if _, ok := c.PlaylistCoverHash(id); ok {
		t.Fatal("a fresh playlist should not report a custom cover")
	}

	data := pngBytes(t)
	if err := c.SetPlaylistCover(id, data); err != nil {
		t.Fatalf("SetPlaylistCover: %v", err)
	}
	hash, ok := c.PlaylistCoverHash(id)
	if !ok || hash == "" {
		t.Fatal("custom cover not recorded")
	}
	if len(hash) != 16 {
		t.Fatalf("hash = %q, want 16 hex chars", hash)
	}

	// Replacing the image must change the hash, so clients revalidate.
	if err := c.SetPlaylistCover(id, append(data, 0)); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if next, _ := c.PlaylistCoverHash(id); next == hash {
		t.Error("hash did not change after replacing the cover")
	}

	// Garbage must be refused rather than stored as a broken cover.
	if err := c.SetPlaylistCover(id, []byte("not an image")); err == nil {
		t.Error("accepted a non-image")
	}
	if err := c.SetPlaylistCover("", data); err == nil {
		t.Error("accepted an empty playlist id")
	}

	if err := c.ClearPlaylistCover(id); err != nil {
		t.Fatalf("ClearPlaylistCover: %v", err)
	}
	if _, ok := c.PlaylistCoverHash(id); ok {
		t.Error("cover survived ClearPlaylistCover")
	}
	if err := c.ClearPlaylistCover(id); err != nil {
		t.Errorf("clearing twice should be a no-op, got %v", err)
	}
}

func TestPlaylistCoverFileResizes(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	c, err := New(t.TempDir(), "ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	const id = "p0123456789abcdef"
	if err := c.SetPlaylistCover(id, pngBytes(t)); err != nil {
		t.Fatal(err)
	}
	hash, _ := c.PlaylistCoverHash(id)

	path, ok, err := c.PlaylistCoverFile(context.Background(), id, hash, 300)
	if err != nil || !ok {
		t.Fatalf("PlaylistCoverFile: ok=%v err=%v", ok, err)
	}
	cfg, format, err := decodeConfig(path)
	if err != nil {
		t.Fatalf("decode resized cover: %v", err)
	}
	if format != "jpeg" {
		t.Errorf("format = %q, want jpeg", format)
	}
	if cfg.Width != 300 || cfg.Height != 300 {
		t.Errorf("size = %dx%d, want 300x300", cfg.Width, cfg.Height)
	}

	if _, ok, err := c.PlaylistCoverFile(context.Background(), "punknown", "0", 300); err != nil || ok {
		t.Errorf("unknown playlist: ok=%v err=%v", ok, err)
	}
}

// decodeConfig reports the dimensions and format of an image on disk.
func decodeConfig(path string) (image.Config, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return image.Config{}, "", err
	}
	defer f.Close()
	return image.DecodeConfig(f)
}

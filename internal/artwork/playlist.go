package artwork

import (
	"context"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // register decoders for whatever the scanner extracted
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"sync"
)

// CoverSource is one album image to feature in a playlist cover.
type CoverSource struct {
	AlbumID   string
	TrackPath string
	Artist    string
	Album     string
}

// PlaylistCover composes up to four album covers into one square image and
// caches it under `key`.
//
// Playlists have no art of their own; a 2x2 collage of their albums is what
// makes them look like records instead of empty tiles in a client. When no
// album art can be read (or the playlist is empty) it falls back to a
// deterministic gradient, so the result is never an error page.
func (c *Cache) PlaylistCover(ctx context.Context, key string, sources []CoverSource, size int) (string, error) {
	if size <= 0 || size > 1200 {
		size = 640
	}
	// v3: layouts no longer cycle covers into empty slots, so old collages
	// must be regenerated instead of served from the previous cache.
	dst := filepath.Join(c.dir, fmt.Sprintf("pl3_%s_%d.jpg", key, size))
	if st, err := os.Stat(dst); err == nil && st.Size() > 0 {
		return dst, nil
	}

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	from, to := paletteFor(key)
	fillGradient(img, from, to)

	tiles := c.loadTiles(ctx, sources, size)
	if len(tiles) > 0 {
		compose(img, tiles, size)
		// Unify the quadrants: album art from four records can clash.
		draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{0, 0, 0, 28}), image.Point{}, draw.Over)
	} else {
		decorateFallback(img, key, size)
	}

	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", fmt.Errorf("playlist cover: %w", err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 88}); err != nil {
		f.Close()
		os.Remove(tmp)
		return "", fmt.Errorf("playlist cover encode: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		return "", fmt.Errorf("playlist cover rename: %w", err)
	}
	return dst, nil
}

// loadTiles decodes at most four album covers at full cover size. The compose
// layouts centre-crop each one to its slot, so a full-size source is needed for
// the single-cover and split-cover layouts; four covers still use the same
// images as before.
//
// The four lookups run concurrently: with the online fallback enabled a cache
// miss costs a network round trip, and serialising four of them would make the
// first render of a playlist cover take seconds.
func (c *Cache) loadTiles(ctx context.Context, sources []CoverSource, size int) []image.Image {
	if len(sources) > 4 {
		sources = sources[:4]
	}
	type result struct {
		idx int
		img image.Image
	}
	ch := make(chan result, len(sources))
	var wg sync.WaitGroup
	seen := map[string]bool{}
	for i, src := range sources {
		if src.AlbumID != "" && seen[src.AlbumID] {
			continue
		}
		seen[src.AlbumID] = true
		wg.Add(1)
		go func(i int, src CoverSource) {
			defer wg.Done()
			path, err := c.ResizedAlbum(ctx, src.AlbumID, src.TrackPath, src.Artist, src.Album, size)
			if err != nil || filepath.Ext(path) == ".svg" {
				return
			}
			f, err := os.Open(path)
			if err != nil {
				return
			}
			img, _, err := image.Decode(f)
			f.Close()
			if err != nil {
				return
			}
			ch <- result{i, img}
		}(i, src)
	}
	wg.Wait()
	close(ch)

	byIdx := map[int]image.Image{}
	for r := range ch {
		byIdx[r.idx] = r.img
	}
	out := make([]image.Image, 0, len(byIdx))
	for i := range sources {
		if img, ok := byIdx[i]; ok {
			out = append(out, img)
		}
	}
	return out
}

// compose lays the decoded covers out without stretching them.
//
// One cover fills the square, two split it vertically, three put one cover on
// the left and two on the right, and four use the classic 2x2 grid. Earlier
// versions cycled covers to fill missing slots, which made a two-album
// playlist repeat the same pair diagonally; every decoded cover is now used
// once and the gradient only shows when no art exists at all.
func compose(dst *image.RGBA, tiles []image.Image, size int) {
	if len(tiles) == 0 {
		return
	}
	half := size / 2
	type slot struct{ x, y, w, h int }
	var slots []slot
	switch {
	case len(tiles) == 1:
		slots = []slot{{0, 0, size, size}}
	case len(tiles) == 2:
		slots = []slot{
			{0, 0, half, size},
			{half, 0, size - half, size},
		}
	case len(tiles) == 3:
		slots = []slot{
			{0, 0, half, size},
			{half, 0, size - half, half},
			{half, half, size - half, size - half},
		}
	default:
		slots = []slot{
			{0, 0, half, half},
			{half, 0, size - half, half},
			{0, half, half, size - half},
			{half, half, size - half, size - half},
		}
	}
	for i, s := range slots {
		if i >= len(tiles) {
			break
		}
		drawCover(dst, tiles[i], s.x, s.y, s.w, s.h)
	}
}

// drawCover centre-crops one image into a slot without squashing it.
func drawCover(dst *image.RGBA, img image.Image, x, y, w, h int) {
	src := img.Bounds()
	want := float64(w) / float64(h)
	have := float64(src.Dx()) / float64(src.Dy())
	if have > want {
		newW := int(float64(src.Dy()) * want)
		if newW > 0 && newW < src.Dx() {
			off := (src.Dx() - newW) / 2
			src.Min.X += off
			src.Max.X = src.Min.X + newW
		}
	} else if have < want {
		newH := int(float64(src.Dx()) / want)
		if newH > 0 && newH < src.Dy() {
			off := (src.Dy() - newH) / 2
			src.Min.Y += off
			src.Max.Y = src.Min.Y + newH
		}
	}
	draw.Draw(dst, image.Rect(x, y, x+w, y+h), img, src.Min, draw.Over)
}

// paletteFor derives a stable two-colour gradient from the cache key.
func paletteFor(key string) (color.RGBA, color.RGBA) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	v := h.Sum32()
	hue := float64(v % 360)
	return hsl(hue, 0.42, 0.30), hsl(math.Mod(hue+48, 360), 0.55, 0.10)
}

func hsl(h, s, l float64) color.RGBA {
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g, b = c, x, 0
	case h < 120:
		r, g, b = x, c, 0
	case h < 180:
		r, g, b = 0, c, x
	case h < 240:
		r, g, b = 0, x, c
	case h < 300:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	to := func(v float64) uint8 { return uint8(math.Round((v + m) * 255)) }
	return color.RGBA{R: to(r), G: to(g), B: to(b), A: 255}
}

func fillGradient(img *image.RGBA, from, to color.RGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		t := float64(y-b.Min.Y) / float64(b.Dy())
		lerp := func(a, c uint8) uint8 { return uint8(float64(a) + (float64(c)-float64(a))*t) }
		col := color.RGBA{lerp(from.R, to.R), lerp(from.G, to.G), lerp(from.B, to.B), 255}
		for x := b.Min.X; x < b.Max.X; x++ {
			img.SetRGBA(x, y, col)
		}
	}
}

// decorateFallback adds a few translucent circles so a coverless playlist still
// looks intentional rather than like a solid error colour.
func decorateFallback(img *image.RGBA, key string, size int) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key + "decor"))
	v := h.Sum32()
	for i := 0; i < 5; i++ {
		cx := int(v>>uint(i*3)) % size
		cy := int(v>>uint(i*5+2)) % size
		r := size/6 + int(v>>uint(i*2))%(size/3)
		alpha := uint8(18 + int(v>>uint(i))%26)
		drawCircle(img, cx, cy, r, color.RGBA{255, 255, 255, alpha})
	}
}

func drawCircle(img *image.RGBA, cx, cy, r int, col color.RGBA) {
	r2 := r * r
	for y := cy - r; y <= cy+r; y++ {
		if y < img.Bounds().Min.Y || y >= img.Bounds().Max.Y {
			continue
		}
		for x := cx - r; x <= cx+r; x++ {
			if x < img.Bounds().Min.X || x >= img.Bounds().Max.X {
				continue
			}
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= r2 {
				img.Set(x, y, blend(img.RGBAAt(x, y), col))
			}
		}
	}
}

func blend(dst, src color.RGBA) color.RGBA {
	a := float64(src.A) / 255
	return color.RGBA{
		R: uint8(float64(dst.R)*(1-a) + float64(src.R)*a),
		G: uint8(float64(dst.G)*(1-a) + float64(src.G)*a),
		B: uint8(float64(dst.B)*(1-a) + float64(src.B)*a),
		A: 255,
	}
}

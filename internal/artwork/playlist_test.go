package artwork

import (
	"image"
	"image/color"
	"image/draw"
	"testing"
)

func solid(c color.RGBA) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 200, 200))
	draw.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

func TestComposeFillsEverySlot(t *testing.T) {
	red := color.RGBA{220, 30, 30, 255}
	green := color.RGBA{30, 200, 30, 255}
	blue := color.RGBA{30, 30, 220, 255}

	cases := []struct {
		name  string
		tiles []image.Image
		want  [4]color.RGBA
	}{
		{
			name:  "four",
			tiles: []image.Image{solid(red), solid(green), solid(blue), solid(red)},
			want:  [4]color.RGBA{red, green, blue, red},
		},
		{
			name:  "three use distinct slots",
			tiles: []image.Image{solid(red), solid(green), solid(blue)},
			want:  [4]color.RGBA{red, green, red, blue},
		},
		{
			name:  "two split vertically",
			tiles: []image.Image{solid(red), solid(green)},
			want:  [4]color.RGBA{red, green, red, green},
		},
		{
			name:  "one fills the square",
			tiles: []image.Image{solid(red)},
			want:  [4]color.RGBA{red, red, red, red},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dst := image.NewRGBA(image.Rect(0, 0, 200, 200))
			compose(dst, tc.tiles, 200)
			points := [4]image.Point{{50, 50}, {150, 50}, {50, 150}, {150, 150}}
			for i, p := range points {
				got := dst.RGBAAt(p.X, p.Y)
				if got != tc.want[i] {
					t.Errorf("slot %d = %v, want %v", i, got, tc.want[i])
				}
			}
		})
	}
}

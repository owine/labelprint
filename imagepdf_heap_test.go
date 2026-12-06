//go:build !race

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"math"
	"runtime"
	"testing"
)

// Kept out of -race builds and never parallel. The race detector slows these
// decodes by about 20x (37 s against 1.7 s) and has nothing to find in one
// goroutine; runtime.MemStats is the whole process's, so another test running
// alongside would skew the reading. CI runs it on its own, without -race.

// The decode-memory estimate holds: decoding the largest image each class
// admits, with the decoded image and the gray still held, grows the live
// heap by no more than the estimate (1 MB of slack for the runtime's own).
func TestDecodeLiveHeap(t *testing.T) {
	side := func(bpp float64) int { return min(maxImageSide, int(math.Sqrt(maxDecodeBytes/(bpp+1)))) }
	gifOf := func(s int) []byte {
		return encodeGIF(t, &gif.GIF{Image: []*image.Paletted{image.NewPaletted(image.Rect(0, 0, s, s),
			color.Palette{color.White, color.Black})}, Delay: []int{0}})
	}
	for _, c := range []struct {
		name string
		kind docKind
		bpp  float64
		make func(s int) []byte
	}{
		{"jpeg gray", kindJPEG, 1, func(s int) []byte { return handJPEG(s, s, 1, false, false, nil) }},
		{"jpeg ycbcr", kindJPEG, 7, func(s int) []byte { return handJPEG(s, s, 3, false, false, nil) }},
		{"jpeg rgb", kindJPEG, 7, func(s int) []byte { return handJPEG(s, s, 3, false, true, nil) }},
		{"jpeg cmyk", kindJPEG, 8, func(s int) []byte { return handJPEG(s, s, 4, false, true, nil) }},
		{"jpeg progressive gray", kindJPEG, 5, func(s int) []byte { return handJPEG(s, s, 1, true, false, progScans(1, 1)) }},
		{"jpeg progressive ycbcr", kindJPEG, 19, func(s int) []byte { return handJPEG(s, s, 3, true, false, progScans(3, 1)) }},
		{"jpeg progressive cmyk", kindJPEG, 24, func(s int) []byte { return handJPEG(s, s, 4, true, true, progScans(4, 1)) }},
		{"png paletted", kindPNG, 1, func(s int) []byte { return bigPNG(t, s, s, 8, 3, 0, 0) }},
		{"png gray", kindPNG, 4, func(s int) []byte { return bigPNG(t, s, s, 8, 0, 0, 0xff) }},
		{"png rgba", kindPNG, 4, func(s int) []byte { return bigPNG(t, s, s, 8, 6, 0, 0xff) }},
		{"png 16-bit rgba", kindPNG, 8, func(s int) []byte { return bigPNG(t, s, s, 16, 6, 0, 0xff) }},
		{"png interlaced rgba", kindPNG, 8, func(s int) []byte { return bigPNG(t, s, s, 8, 6, 1, 0xff) }},
		{"gif", kindGIF, 5, gifOf},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := side(c.bpp)
			data := c.make(s)
			w, h, err := checkImage(data, c.kind)
			if err != nil {
				t.Fatalf("%d square isn't admitted: %v", s, err)
			}
			if over := s + 1; over <= maxImageSide {
				if _, _, err := checkImage(c.make(over), c.kind); err == nil {
					t.Fatalf("%d square is admitted: the estimate isn't %g B/px", over, c.bpp)
				}
			}
			estimate := float64(w) * float64(h) * (c.bpp + 1)
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			img, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			g := flatten(img, w, h)
			runtime.GC()
			runtime.ReadMemStats(&after)
			runtime.KeepAlive(img)
			runtime.KeepAlive(g)
			grew := float64(after.HeapAlloc) - float64(before.HeapAlloc)
			if grew > estimate+1<<20 {
				t.Errorf("%d square: live heap grew %.1f MB, over the %.1f MB estimate", s, grew/1e6, estimate/1e6)
			}
		})
	}
}

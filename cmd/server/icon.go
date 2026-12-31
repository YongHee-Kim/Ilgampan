package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
)

var (
	iconOnce  sync.Once
	iconBytes []byte
)

// appIconPNG returns a 64x64 PNG matching web/public/favicon.svg: the board's
// accent blue rounded square (#0860ca) with a white checkmark.
func appIconPNG() []byte {
	iconOnce.Do(func() {
		const size = 64
		const scale = size / 16.0
		const radius = 3.0 * scale
		const halfStroke = 1.2 * scale

		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		bg := color.NRGBA{R: 0x08, G: 0x60, B: 0xca, A: 0xff}

		// Two line segments of the checkmark from favicon.svg:
		// M3.5 8.5 l3 3 l6 -7  ->  (3.5, 8.5) -> (6.5, 11.5) -> (12.5, 4.5)
		ax, ay := 3.5*scale, 8.5*scale
		bx, by := 6.5*scale, 11.5*scale
		cx, cy := 12.5*scale, 4.5*scale

		for y := range size {
			py := float64(y) + 0.5
			for x := range size {
				px := float64(x) + 0.5
				boxAlpha := clamp01(0.5 - roundedBoxSDF(px-size/2.0, py-size/2.0, size/2.0, size/2.0, radius))
				if boxAlpha <= 0 {
					continue
				}
				d := math.Min(segmentDist(px, py, ax, ay, bx, by), segmentDist(px, py, bx, by, cx, cy))
				tickAlpha := clamp01(0.5 - (d - halfStroke))

				r := lerp(float64(bg.R), 255, tickAlpha)
				g := lerp(float64(bg.G), 255, tickAlpha)
				b := lerp(float64(bg.B), 255, tickAlpha)
				img.SetNRGBA(x, y, color.NRGBA{
					R: uint8(math.Round(r)),
					G: uint8(math.Round(g)),
					B: uint8(math.Round(b)),
					A: uint8(math.Round(boxAlpha * 255)),
				})
			}
		}

		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		iconBytes = buf.Bytes()
	})
	return iconBytes
}

func roundedBoxSDF(px, py, hx, hy, r float64) float64 {
	qx := math.Abs(px) - hx + r
	qy := math.Abs(py) - hy + r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func segmentDist(px, py, ax, ay, bx, by float64) float64 {
	abx, aby := bx-ax, by-ay
	apx, apy := px-ax, py-ay
	t := clamp01((apx*abx + apy*aby) / (abx*abx + aby*aby))
	return math.Hypot(px-(ax+t*abx), py-(ay+t*aby))
}

func clamp01(v float64) float64 {
	return math.Max(0, math.Min(1, v))
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

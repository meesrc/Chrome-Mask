//go:build ignore

package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
)

const (
	SS   = 4 // supersample factor
	SIZE = 256
)

var BIG = SIZE * SS

func main() {
	big := image.NewRGBA(image.Rect(0, 0, BIG, BIG))

	slate900 := color.NRGBA{15, 23, 42, 255}
	slate800 := color.NRGBA{30, 41, 59, 255}
	slate300 := color.NRGBA{203, 213, 225, 255}
	green := color.NRGBA{16, 185, 129, 255}

	cornerR := 52 * SS // 52px at 256 → 208 at 1024

	// ---------- Background: rounded rect with vertical gradient ----------
	for y := 0; y < BIG; y++ {
		for x := 0; x < BIG; x++ {
			if !inRoundedRect(x, y, 0, 0, BIG, BIG, cornerR) {
				continue
			}
			t := float64(y) / float64(BIG)
			big.Set(x, y, color.NRGBA{
				lerpU8(slate800.R, slate900.R, t),
				lerpU8(slate800.G, slate900.G, t),
				lerpU8(slate800.B, slate900.B, t),
				255,
			})
		}
	}

	// ---------- Mask strip across the middle ----------
	// Coords at BIG=1024 scale
	sx1, sy1, sx2, sy2 := 160, 400, 864, 624
	stripR := 56 * SS / 4 * 4 // stays 56*4=224? Simplify: 112
	stripR = 112
	for y := sy1; y < sy2; y++ {
		for x := sx1; x < sx2; x++ {
			if inRoundedRect(x, y, sx1, sy1, sx2, sy2, stripR) {
				big.Set(x, y, slate300)
			}
		}
	}

	// ---------- Eye holes (dark, punched through strip) ----------
	drawCircle(big, 380, 512, 88, slate900)
	drawCircle(big, 644, 512, 88, slate900)

	// Optional eye "highlight" — tiny white dot to give life
	white := color.NRGBA{255, 255, 255, 180}
	drawCircle(big, 404, 490, 14, white)
	drawCircle(big, 668, 490, 14, white)

	// ---------- Green online accent dot (top-right) ----------
	// First punch a small ring (bg color) to separate from strip if overlapping
	drawCircle(big, 880, 144, 68, slate900)
	drawCircle(big, 880, 144, 56, green)

	// ---------- Downsample to 256x256 via box filter ----------
	small := image.NewRGBA(image.Rect(0, 0, SIZE, SIZE))
	for y := 0; y < SIZE; y++ {
		for x := 0; x < SIZE; x++ {
			var r, g, b, a uint32
			for dy := 0; dy < SS; dy++ {
				for dx := 0; dx < SS; dx++ {
					c := big.RGBAAt(x*SS+dx, y*SS+dy)
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
					a += uint32(c.A)
				}
			}
			n := uint32(SS * SS)
			small.Set(x, y, color.NRGBA{
				uint8(r / n), uint8(g / n), uint8(b / n), uint8(a / n),
			})
		}
	}

	f, err := os.Create("build/appicon.png")
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, small); err != nil {
		panic(err)
	}
	println("wrote build/appicon.png (" + itoa(SIZE) + "x" + itoa(SIZE) + ")")
}

func lerpU8(a, b uint8, t float64) uint8 {
	return uint8(float64(a)*(1-t) + float64(b)*t)
}

func inRoundedRect(px, py, x1, y1, x2, y2, r int) bool {
	w, h := x2-x1, y2-y1
	lx, ly := px-x1, py-y1
	if lx < 0 || ly < 0 || lx >= w || ly >= h {
		return false
	}
	if r <= 0 {
		return true
	}
	// corners
	if lx < r && ly < r {
		dx, dy := r-lx, r-ly
		return dx*dx+dy*dy <= r*r
	}
	if lx >= w-r && ly < r {
		dx, dy := lx-(w-r-1), r-ly
		return dx*dx+dy*dy <= r*r
	}
	if lx < r && ly >= h-r {
		dx, dy := r-lx, ly-(h-r-1)
		return dx*dx+dy*dy <= r*r
	}
	if lx >= w-r && ly >= h-r {
		dx, dy := lx-(w-r-1), ly-(h-r-1)
		return dx*dx+dy*dy <= r*r
	}
	return true
}

func drawCircle(img *image.RGBA, cx, cy, r int, c color.NRGBA) {
	rsq := r * r
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			if x < 0 || y < 0 || x >= img.Bounds().Dx() || y >= img.Bounds().Dy() {
				continue
			}
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= rsq {
				img.Set(x, y, c)
			}
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var s []byte
	for n > 0 {
		s = append([]byte{byte(n%10) + '0'}, s...)
		n /= 10
	}
	return string(s)
}

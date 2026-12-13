// Build the app icon: a dark green rounded square with three points joined by
// lines, the same idea as the map. Writes app/second-brain.png and .ico.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
)

func main() {
	sizes := []int{256, 48, 32, 16}
	pngs := make([][]byte, len(sizes))
	for i, n := range sizes {
		var b bytes.Buffer
		if err := png.Encode(&b, draw(n)); err != nil {
			panic(err)
		}
		pngs[i] = b.Bytes()
	}
	// The full-size picture stays with the generator, not in the data folder.
	if err := os.WriteFile(".build/icon/second-brain.png", pngs[0], 0o644); err != nil {
		panic(err)
	}

	var ico bytes.Buffer
	ico.Write([]byte{0, 0, 1, 0, byte(len(sizes)), 0})
	offset := 6 + 16*len(sizes)
	for i, n := range sizes {
		w := byte(n)
		if n >= 256 {
			w = 0
		}
		ico.Write([]byte{w, w, 0, 0, 1, 0, 32, 0})
		_ = binary.Write(&ico, binary.LittleEndian, uint32(len(pngs[i])))
		_ = binary.Write(&ico, binary.LittleEndian, uint32(offset))
		offset += len(pngs[i])
	}
	for _, b := range pngs {
		ico.Write(b)
	}
	if err := os.WriteFile("app/second-brain.ico", ico.Bytes(), 0o644); err != nil {
		panic(err)
	}
}

func draw(n int) *image.NRGBA {
	const ss = 4
	w := n * ss
	img := image.NewNRGBA(image.Rect(0, 0, w, w))
	bg := color.NRGBA{0x2c, 0x4f, 0x3f, 255}
	rad := 0.24 * float64(w)
	for y := 0; y < w; y++ {
		for x := 0; x < w; x++ {
			if roundIn(float64(x)+0.5, float64(y)+0.5, float64(w), rad) {
				img.SetNRGBA(x, y, bg)
			}
		}
	}
	dots := [][2]float64{{0.33, 0.36}, {0.67, 0.36}, {0.50, 0.69}}
	linec := color.NRGBA{0xa9, 0xc7, 0xb7, 255}
	for i := 0; i < len(dots); i++ {
		for j := i + 1; j < len(dots); j++ {
			stroke(img, dots[i], dots[j], float64(w), linec, 0.045*float64(w))
		}
	}
	dotc := color.NRGBA{0xf5, 0xf3, 0xec, 255}
	for _, d := range dots {
		disc(img, d[0]*float64(w), d[1]*float64(w), 0.105*float64(w), dotc)
	}

	out := image.NewNRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, b, a uint32
			for dy := 0; dy < ss; dy++ {
				for dx := 0; dx < ss; dx++ {
					c := img.NRGBAAt(x*ss+dx, y*ss+dy)
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
					a += uint32(c.A)
				}
			}
			k := uint32(ss * ss)
			out.SetNRGBA(x, y, color.NRGBA{uint8(r / k), uint8(g / k), uint8(b / k), uint8(a / k)})
		}
	}
	return out
}

// roundIn says if a point is inside a rounded square of side size.
func roundIn(x, y, size, rad float64) bool {
	if x < 0 || y < 0 || x > size || y > size {
		return false
	}
	// Distance to the nearest corner circle, for the four corner boxes.
	for _, cx := range []float64{rad, size - rad} {
		for _, cy := range []float64{rad, size - rad} {
			inBoxX := (cx == rad && x < rad) || (cx != rad && x > size-rad)
			inBoxY := (cy == rad && y < rad) || (cy != rad && y > size-rad)
			if inBoxX && inBoxY {
				dx, dy := x-cx, y-cy
				return dx*dx+dy*dy <= rad*rad
			}
		}
	}
	return true
}

func disc(img *image.NRGBA, cx, cy, r float64, c color.NRGBA) {
	x0, x1 := int(cx-r)-1, int(cx+r)+1
	y0, y1 := int(cy-r)-1, int(cy+r)+1
	b := img.Bounds()
	for y := y0; y <= y1; y++ {
		for x := x0; x <= x1; x++ {
			if x < b.Min.X || y < b.Min.Y || x >= b.Max.X || y >= b.Max.Y {
				continue
			}
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			if dx*dx+dy*dy <= r*r {
				img.SetNRGBA(x, y, c)
			}
		}
	}
}

func stroke(img *image.NRGBA, a, b [2]float64, size float64, c color.NRGBA, width float64) {
	ax, ay := a[0]*size, a[1]*size
	bx, by := b[0]*size, b[1]*size
	minX, maxX := math.Min(ax, bx)-width, math.Max(ax, bx)+width
	minY, maxY := math.Min(ay, by)-width, math.Max(ay, by)+width
	lim := img.Bounds()
	for y := int(minY); y <= int(maxY); y++ {
		for x := int(minX); x <= int(maxX); x++ {
			if x < lim.Min.X || y < lim.Min.Y || x >= lim.Max.X || y >= lim.Max.Y {
				continue
			}
			if segDist(float64(x)+0.5, float64(y)+0.5, ax, ay, bx, by) <= width/2 {
				img.SetNRGBA(x, y, c)
			}
		}
	}
}

func segDist(px, py, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return math.Hypot(px-ax, py-ay)
	}
	t := ((px-ax)*dx + (py-ay)*dy) / l2
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return math.Hypot(px-(ax+t*dx), py-(ay+t*dy))
}

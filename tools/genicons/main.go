// Command genicons renders wohin's app icons (PNG) for home screens and the web app manifest:
// go run ./tools/genicons internal/server/web
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
)

// The mark: a 3×3 dot grid with a larger centre dot on near-black (same as icon.svg, viewBox 64).
func render(size int) *image.RGBA {
	const ss = 4 // supersampling for smooth edges
	n := size * ss
	big := image.NewRGBA(image.Rect(0, 0, n, n))
	bg := color.RGBA{0x0e, 0x0f, 0x11, 0xff}
	fg := color.RGBA{0xed, 0xed, 0xef, 0xff}
	draw.Draw(big, big.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	unit := float64(n) / 64
	for _, y := range []float64{20, 32, 44} {
		for _, x := range []float64{20, 32, 44} {
			r := 3.0
			if x == 32 && y == 32 {
				r = 5
			}
			cx, cy, rr := x*unit, y*unit, r*unit
			for py := int(cy - rr - 1); py <= int(cy+rr+1); py++ {
				for px := int(cx - rr - 1); px <= int(cx+rr+1); px++ {
					dx, dy := float64(px)+0.5-cx, float64(py)+0.5-cy
					if dx*dx+dy*dy <= rr*rr {
						big.SetRGBA(px, py, fg)
					}
				}
			}
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(out, out.Bounds(), big, big.Bounds(), draw.Src, nil)
	return out
}

func main() {
	dir := "."
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	// full-bleed squares: iOS and Android round the corners themselves; the dots sit inside the maskable safe zone
	for name, size := range map[string]int{"apple-touch-icon.png": 180, "icon-192.png": 192, "icon-512.png": 512} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			panic(err)
		}
		if err := png.Encode(f, render(size)); err != nil {
			panic(err)
		}
		f.Close()
		fmt.Println("wrote", name)
	}
}

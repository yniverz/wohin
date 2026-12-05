// Command genicons renders wohin's icon in the Stipple style – a quiet dot grid on near-black whose dots light up
// into a shape, the way Stipple's light patches do – as icon.svg and the PNGs for home screens and the web app
// manifest:
//
//	go run ./tools/genicons [-variant box|folder] internal/server/web
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
)

// dot of the icon in unit coordinates (0–1), radius in units, alpha 0–1.
type dot struct{ x, y, r, a float64 }

const (
	grid   = 13       // dots per row
	step   = 1.0 / 14 // grid spacing
	restA  = 0.14     // resting dots (Stipple: 0.13 on a full page; a little more so they read on small icons)
	restR  = 0.0075
	litR   = 0.0175
	glowR  = 0.5 // soft spotlight behind the shape
	bgHex  = "#0b0c0e"
	dotHex = "#ebecf0"
)

var bg = color.RGBA{0x0b, 0x0c, 0x0e, 0xff}

// part is a block of grid cells (inclusive, 1-based like the dots) lit with brightness a; later parts win, a = 0
// cuts a dark hole. Shapes follow the grid like everything in Stipple – dots never leave it, only light changes.
type part struct {
	x0, y0, x1, y1 int
	a              float64
}

// shapes of the variants. Box: a storage box seen from the front – bright lid, body in half light, a dark handle
// slot. Folder: tab and back in half light, bright front.
func shapes(variant string) (parts []part, glowY float64) {
	switch variant {
	case "folder":
		return []part{
			{3, 3, 6, 3, 0.55},   // tab
			{3, 4, 11, 5, 0.55},  // back
			{3, 6, 11, 10, 0.95}, // front
		}, 0.5
	default: // box
		return []part{
			{3, 3, 11, 4, 0.97}, // lid
			{4, 5, 10, 10, 0.6}, // body
			{6, 7, 8, 7, 0},     // handle slot
		}, 0.48
	}
}

func lit(i, j int, parts []part) (float64, bool) {
	a, ok := 0.0, false
	for _, p := range parts {
		if i >= p.x0 && i <= p.x1 && j >= p.y0 && j <= p.y1 {
			a, ok = p.a, p.a > 0
		}
	}
	return a, ok
}

func dots(variant string) []dot {
	parts, gy := shapes(variant)
	var out []dot
	for j := 1; j <= grid; j++ {
		for i := 1; i <= grid; i++ {
			x, y := float64(i)*step, float64(j)*step
			// vignette like the Stipple background: dots fade toward the edges
			edge := math.Min(math.Min(x, 1-x), math.Min(y, 1-y))
			vig := math.Min(1, 0.3+edge*4)
			// spotlight: dots near the shape glow a little and grow
			g := math.Max(0, 1-math.Hypot(x-0.5, y-gy)/glowR)
			g = g * g
			a, r := (restA+0.16*g)*vig, restR*(1+0.4*g)
			if la, ok := lit(i, j, parts); ok {
				a, r = la, litR*(0.78+0.22*la)
			}
			out = append(out, dot{x, y, r, a})
		}
	}
	return out
}

func svg(variant string) string {
	_, gy := shapes(variant)
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">` + "\n")
	fmt.Fprintf(&b, `<defs><radialGradient id="glow" cx="0.500" cy="%.3f" r="%.3f"><stop offset="0" stop-color="%s" stop-opacity=".1"/><stop offset="1" stop-color="%s" stop-opacity="0"/></radialGradient></defs>`+"\n",
		gy, glowR, dotHex, dotHex)
	fmt.Fprintf(&b, `<rect width="512" height="512" rx="112" fill="%s"/><rect width="512" height="512" rx="112" fill="url(#glow)"/>`+"\n", bgHex)
	fmt.Fprintf(&b, `<g fill="%s">`, dotHex)
	for _, d := range dots(variant) {
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="%.2f" fill-opacity="%.2f"/>`, d.x*512, d.y*512, d.r*512, d.a)
	}
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}

// raster draws the icon full-bleed (iOS/Android round the corners themselves), supersampled for smooth dots.
func raster(variant string, size int) *image.RGBA {
	_, gy := shapes(variant)
	const ss = 4
	n := size * ss
	big := image.NewRGBA(image.Rect(0, 0, n, n))
	fn := float64(n)
	for py := 0; py < n; py++ {
		for px := 0; px < n; px++ {
			x, y := (float64(px)+0.5)/fn, (float64(py)+0.5)/fn
			g := math.Max(0, 1-math.Hypot(x-0.5, y-gy)/glowR) * 0.1
			big.SetRGBA(px, py, blend(bg, g))
		}
	}
	for _, d := range dots(variant) {
		cx, cy, rr := d.x*fn, d.y*fn, d.r*fn
		for py := int(cy - rr - 2); py <= int(cy+rr+2); py++ {
			for px := int(cx - rr - 2); px <= int(cx+rr+2); px++ {
				if px < 0 || py < 0 || px >= n || py >= n {
					continue
				}
				dist := math.Hypot(float64(px)+0.5-cx, float64(py)+0.5-cy)
				cov := math.Max(0, math.Min(1, rr-dist+0.5))
				if cov > 0 {
					big.SetRGBA(px, py, blend(big.RGBAAt(px, py), d.a*cov))
				}
			}
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(out, out.Bounds(), big, big.Bounds(), draw.Src, nil)
	return out
}

// blend mixes the dot colour over c with alpha a.
func blend(c color.RGBA, a float64) color.RGBA {
	mix := func(b uint8, f float64) uint8 { return uint8(math.Round(float64(b)*(1-a) + f*a)) }
	return color.RGBA{mix(c.R, 0xeb), mix(c.G, 0xec), mix(c.B, 0xf0), 255}
}

func main() {
	variant := flag.String("variant", "box", "box or folder")
	flag.Parse()
	dir := "."
	if flag.NArg() > 0 {
		dir = flag.Arg(0)
	}
	if err := os.WriteFile(filepath.Join(dir, "icon.svg"), []byte(svg(*variant)), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("wrote icon.svg")
	for name, size := range map[string]int{"apple-touch-icon.png": 180, "icon-192.png": 192, "icon-512.png": 512} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			panic(err)
		}
		if err := png.Encode(f, raster(*variant, size)); err != nil {
			panic(err)
		}
		f.Close()
		fmt.Println("wrote", name)
	}
}

// Command genicons renders wohin's icon in the Stipple style – a quiet dot grid on near-black whose dots light up,
// like Stipple's spotlight, into a location pin with one bright dot where the thing is – as icon.svg and the PNGs for
// home screens and the web app manifest:
//
//	go run ./tools/genicons internal/server/web
package main

import (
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
	grid   = 13          // dots per row
	step   = 1.0 / 14    // grid spacing (grid+1 gaps)
	headX  = 7 * step    // pin head centre – on a grid point, so the "here" dot sits exactly in the hole
	headY  = 6 * step    // ≈ 0.43
	headR  = 3.45 * step // ≈ 0.246
	tipY   = 12.6 * step // pin tip ≈ 0.9
	holeR  = 1.45 * step // the hole in the pin head
	restA  = 0.15        // resting dots (Stipple: 0.13 on a full page; a little more so they read on small icons)
	restR  = 0.0072
	litA   = 0.9
	litR   = 0.0135
	glowR  = 0.46 // spotlight radius around the pin
	bgHex  = "#0b0c0e"
	dotHex = "#ebecf0"
)

var bg = color.RGBA{0x0b, 0x0c, 0x0e, 0xff}

func inPin(x, y float64) bool {
	dx, dy := x-headX, y-headY
	d := math.Hypot(dx, dy)
	if d <= holeR {
		return false
	}
	if d <= headR {
		return true
	}
	if y > headY && y <= tipY {
		// tangent lines from the tip to the head circle bound the lower part
		h := tipY - headY
		half := headR * math.Sqrt(1-(headR/h)*(headR/h)) * (tipY - y) / (h - headR*headR/h)
		return math.Abs(dx) <= half
	}
	return false
}

// coverage is how much of a dot's grid cell lies inside the pin (0–1): lit dots at the outline glow half,
// which gives the pin the soft edge of a Stipple light patch instead of a hard pixel shape.
func coverage(x, y float64) float64 {
	const k = 7
	in := 0
	for j := 0; j < k; j++ {
		for i := 0; i < k; i++ {
			sx := x + (float64(i)+0.5)/k*step - step/2
			sy := y + (float64(j)+0.5)/k*step - step/2
			if inPin(sx, sy) {
				in++
			}
		}
	}
	return float64(in) / (k * k)
}

func dots() []dot {
	var out []dot
	for j := 1; j <= grid; j++ {
		for i := 1; i <= grid; i++ {
			x, y := float64(i)*step, float64(j)*step
			// vignette like the Stipple background: dots fade toward the edges
			edge := math.Min(math.Min(x, 1-x), math.Min(y, 1-y))
			vig := math.Min(1, 0.3+edge*4)
			// spotlight: dots near the pin glow a little and grow
			g := math.Max(0, 1-math.Hypot(x-headX, y-(headY+0.1))/glowR)
			g = g * g
			a, r := (restA+0.2*g)*vig, restR*(1+0.5*g)
			// lit dots of the pin, brighter toward the head like a soft patch of light
			inHole := math.Hypot(x-headX, y-headY) < holeR+0.05*step // the hole stays dark, so "here" stands out
			if c := coverage(x, y); c > 0 && !inHole {
				c = math.Pow(c, 0.8)
				near := 1 - math.Min(1, math.Hypot(x-headX, y-headY)/0.55)
				la, lr := litA*(0.75+0.25*near), litR*(0.9+0.15*near)
				a, r = a+(la-a)*c, r+(lr-r)*c
			}
			if math.Abs(x-headX) < 1e-9 && math.Abs(y-headY) < 1e-9 {
				a, r = 1, litR*1.9 // here it is
			}
			out = append(out, dot{x, y, r, a})
		}
	}
	return out
}

func svg() string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">` + "\n")
	fmt.Fprintf(&b, `<defs><radialGradient id="glow" cx="%.3f" cy="%.3f" r="%.3f"><stop offset="0" stop-color="%s" stop-opacity=".11"/><stop offset="1" stop-color="%s" stop-opacity="0"/></radialGradient></defs>`+"\n",
		headX, headY+0.1, glowR, dotHex, dotHex)
	fmt.Fprintf(&b, `<rect width="512" height="512" rx="112" fill="%s"/><rect width="512" height="512" rx="112" fill="url(#glow)"/>`+"\n", bgHex)
	fmt.Fprintf(&b, `<g fill="%s">`, dotHex)
	for _, d := range dots() {
		fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="%.2f" fill-opacity="%.2f"/>`, d.x*512, d.y*512, d.r*512, d.a)
	}
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}

// raster draws the icon full-bleed (iOS/Android round the corners themselves), supersampled for smooth dots.
func raster(size int) *image.RGBA {
	const ss = 4
	n := size * ss
	big := image.NewRGBA(image.Rect(0, 0, n, n))
	fn := float64(n)
	for py := 0; py < n; py++ {
		for px := 0; px < n; px++ {
			x, y := (float64(px)+0.5)/fn, (float64(py)+0.5)/fn
			g := math.Max(0, 1-math.Hypot(x-headX, y-(headY+0.1))/glowR) * 0.11
			big.SetRGBA(px, py, blend(bg, g))
		}
	}
	for _, d := range dots() {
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
	dir := "."
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	if err := os.WriteFile(filepath.Join(dir, "icon.svg"), []byte(svg()), 0o644); err != nil {
		panic(err)
	}
	fmt.Println("wrote icon.svg")
	for name, size := range map[string]int{"apple-touch-icon.png": 180, "icon-192.png": 192, "icon-512.png": 512} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			panic(err)
		}
		if err := png.Encode(f, raster(size)); err != nil {
			panic(err)
		}
		f.Close()
		fmt.Println("wrote", name)
	}
}

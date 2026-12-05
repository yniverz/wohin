// Package label renders container labels for Brother P-touch tape printers: a 1-bit PNG (QR code left, code and
// name right) and a P-touch Editor .lbx file holding several labels on one strip of 24 mm tape.
package label

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"rsc.io/qr"
)

// Label is the content of one label.
type Label struct {
	URL  string // encoded in the QR code (the container's page)
	Code string // printed large
	Name string // printed below the code
	Note string // optional third line
}

// Geometry of the PNG: 600 px across the tape, scaled by P-touch Editor (or the .lbx) to the printable band.
const (
	height  = 600
	margin  = 24
	lineGap = 18
	dpi     = 360
	maxName = 34 // characters of the name line before it is shortened
)

var (
	fontOnce        sync.Once
	boldTT, regTT   *opentype.Font
	fontErr         error
	faceMu          sync.Mutex
	faceCache       = map[[2]int]font.Face{}
	white, black    = color.Gray{Y: 255}, color.Gray{Y: 0}
	bwPalette       = color.Palette{color.Black, color.White}
	defaultSizeCode = 150
	defaultSizeName = 96
	defaultSizeNote = 76
)

func face(bold bool, px int) (font.Face, error) {
	fontOnce.Do(func() {
		if boldTT, fontErr = opentype.Parse(gobold.TTF); fontErr != nil {
			return
		}
		regTT, fontErr = opentype.Parse(goregular.TTF)
	})
	if fontErr != nil {
		return nil, fontErr
	}
	key := [2]int{px, 0}
	if bold {
		key[1] = 1
	}
	faceMu.Lock()
	defer faceMu.Unlock()
	if f, ok := faceCache[key]; ok {
		return f, nil
	}
	tt := regTT
	if bold {
		tt = boldTT
	}
	f, err := opentype.NewFace(tt, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil, err
	}
	faceCache[key] = f
	return f, nil
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

type line struct {
	text string
	face font.Face
}

// Image renders a label as a black/white image, height 600 px, width as needed.
func Image(l Label) (*image.Paletted, error) {
	code, err := qr.Encode(l.URL, qr.M)
	if err != nil {
		return nil, err
	}
	const quiet = 2 // modules of white around the code
	n := code.Size + 2*quiet
	scale := height / n
	if scale < 1 {
		scale = 1
	}
	qrPx := n * scale

	var lines []line
	add := func(text string, bold bool, px int) error {
		if strings.TrimSpace(text) == "" {
			return nil
		}
		f, err := face(bold, px)
		if err != nil {
			return err
		}
		lines = append(lines, line{text, f})
		return nil
	}
	if err := add(l.Code, true, defaultSizeCode); err != nil {
		return nil, err
	}
	if err := add(shorten(l.Name, maxName), true, defaultSizeName); err != nil {
		return nil, err
	}
	if err := add(shorten(l.Note, maxName+6), false, defaultSizeNote); err != nil {
		return nil, err
	}
	textW, textH := 0, 0
	for i, ln := range lines {
		if w := font.MeasureString(ln.face, ln.text).Ceil(); w > textW {
			textW = w
		}
		m := ln.face.Metrics()
		textH += (m.Ascent + m.Descent).Ceil()
		if i > 0 {
			textH += lineGap
		}
	}
	width := height + margin
	if textW > 0 {
		width += textW + 2*margin
	}

	g := image.NewGray(image.Rect(0, 0, width, height))
	draw.Draw(g, g.Bounds(), &image.Uniform{white}, image.Point{}, draw.Src)
	off := (height - qrPx) / 2
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				r := image.Rect(off+(x+quiet)*scale, off+(y+quiet)*scale, off+(x+quiet+1)*scale, off+(y+quiet+1)*scale)
				draw.Draw(g, r, &image.Uniform{black}, image.Point{}, draw.Src)
			}
		}
	}
	y := (height - textH) / 2
	if y < margin {
		y = margin
	}
	for _, ln := range lines {
		m := ln.face.Metrics()
		d := font.Drawer{Dst: g, Src: &image.Uniform{black}, Face: ln.face,
			Dot: fixed.P(height+margin, y+m.Ascent.Ceil())}
		d.DrawString(ln.text)
		y += (m.Ascent + m.Descent).Ceil() + lineGap
	}

	// threshold to pure black/white – ideal for thermal tape
	out := image.NewPaletted(g.Bounds(), bwPalette)
	for i, v := range g.Pix {
		if v >= 128 {
			out.Pix[i] = 1
		}
	}
	return out, nil
}

// PNG renders a label as a 1-bit PNG tagged with 360 dpi.
func PNG(l Label) ([]byte, error) {
	img, err := Image(l)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, img); err != nil {
		return nil, err
	}
	return withDPI(buf.Bytes(), dpi), nil
}

// withDPI inserts a pHYs chunk after IHDR (Go's encoder writes none).
func withDPI(p []byte, dpi int) []byte {
	const ihdrEnd = 8 + 4 + 4 + 13 + 4
	if len(p) < ihdrEnd {
		return p
	}
	ppm := uint32(float64(dpi)/0.0254 + 0.5)
	data := make([]byte, 9)
	binary.BigEndian.PutUint32(data[0:], ppm)
	binary.BigEndian.PutUint32(data[4:], ppm)
	data[8] = 1 // unit: metre
	chunk := make([]byte, 0, 21)
	chunk = binary.BigEndian.AppendUint32(chunk, uint32(len(data)))
	chunk = append(chunk, "pHYs"...)
	chunk = append(chunk, data...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	out := make([]byte, 0, len(p)+len(chunk))
	out = append(out, p[:ihdrEnd]...)
	out = append(out, chunk...)
	return append(out, p[ihdrEnd:]...)
}

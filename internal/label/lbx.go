package label

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"
)

// .lbx is P-touch Editor's file format: a ZIP (stored, not compressed) with label.xml, prop.xml and one 32-bit BMP
// per image object. Reverse-engineered from P-touch Editor output (see github.com/orochi235/bil-lbx and
// github.com/Sibyx/griminventory-api). Sized for 24 mm TZe tape (68 pt across, format code 261). Each label is one
// image object – scale it as a whole in the editor. Experimental: check the preview in P-touch Editor before printing.

// Tape geometry in points.
const (
	tapeW      = 68.0 // 24 mm tape
	format24mm = 261  // Brother's format code for 24 mm
	endMargin  = 5.6  // 2 mm unprintable leader/trailer
	gap        = 5.6  // 2 mm between labels
	sideMargin = 8.4  // the PT-P700's head covers 18 mm (51.2 pt) of a 24 mm tape
	bandH      = tapeW - 2*sideMargin
	paperH     = 2834.4 // P-touch Editor's default maximum length
)

func esc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}

func pt(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) + "pt" }

func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

func objectStyle(x, y, w, h float64, name string) string {
	return fmt.Sprintf(`<pt:objectStyle x="%s" y="%s" width="%s" height="%s" backColor="#FFFFFF" backPrintColorNumber="0" ropMode="COPYPEN" angle="0" anchor="TOPLEFT" flip="NONE">`+
		`<pt:pen style="NULL" widthX="0.5pt" widthY="0.5pt" color="#000000" printColorNumber="1"/>`+
		`<pt:brush style="NULL" color="#000000" printColorNumber="1" id="0"/>`+
		`<pt:expanded objectName="%s" ID="0" lock="2" templateMergeTarget="LABELLIST" templateMergeType="NONE" templateMergeID="0" linkStatus="NONE" linkID="0"/>`+
		`</pt:objectStyle>`, pt(x), pt(y), pt(w), pt(h), esc(name))
}

func imageObject(file string, x, y, w, h float64, name string) string {
	return `<image:image>` + objectStyle(x, y, w, h, name) +
		fmt.Sprintf(`<image:imageStyle originalName="%s" alignInText="NONE" firstMerge="true" IpName="" fileName="%s">`, file, file) +
		`<image:transparent flag="false" color="#FFFFFF"/>` +
		`<image:trimming flag="false" shape="RECTANGLE" trimOrgX="0pt" trimOrgY="0pt" trimOrgWidth="0pt" trimOrgHeight="0pt"/>` +
		fmt.Sprintf(`<image:orgPos x="%s" y="%s" width="%s" height="%s"/>`, pt(x), pt(y), pt(w), pt(h)) +
		`<image:effect effect="MONO" brightness="50" contrast="50" photoIndex="4"/>` +
		`<image:mono operationKind="BINARY" reverse="0" ditherKind="MESH" threshold="128" gamma="100" ditherEdge="0" rgbconvProportionRed="30" rgbconvProportionGreen="59" rgbconvProportionBlue="11" rgbconvProportionReversed="0"/>` +
		`</image:imageStyle></image:image>`
}

// bmp32 encodes an image as an uncompressed 32-bit bottom-up BMP (BGRA).
func bmp32(img image.Image) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	size := 54 + w*h*4
	out := make([]byte, 54, size)
	out[0], out[1] = 'B', 'M'
	binary.LittleEndian.PutUint32(out[2:], uint32(size))
	binary.LittleEndian.PutUint32(out[10:], 54)
	binary.LittleEndian.PutUint32(out[14:], 40)
	binary.LittleEndian.PutUint32(out[18:], uint32(w))
	binary.LittleEndian.PutUint32(out[22:], uint32(h)) // positive = bottom-up
	binary.LittleEndian.PutUint16(out[26:], 1)
	binary.LittleEndian.PutUint16(out[28:], 32)
	binary.LittleEndian.PutUint32(out[34:], uint32(w*h*4))
	ppm := uint32(14173) // 360 dpi in pixels per metre
	binary.LittleEndian.PutUint32(out[38:], ppm)
	binary.LittleEndian.PutUint32(out[42:], ppm)
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			out = append(out, byte(bl>>8), byte(g>>8), byte(r>>8), 0xFF)
		}
	}
	return out
}

// LBX builds one P-touch Editor file with all labels in a row on 24 mm tape, 2 mm apart – print once, cut between.
func LBX(labels []Label, title string) ([]byte, error) {
	var objects strings.Builder
	type file struct {
		name string
		data []byte
	}
	var bmps []file
	x := endMargin
	for i, l := range labels {
		img, err := Image(l)
		if err != nil {
			return nil, err
		}
		name := fmt.Sprintf("Object%d.bmp", i)
		bmps = append(bmps, file{name, bmp32(img)})
		if i > 0 {
			x += gap
		}
		w := round2(bandH * float64(img.Bounds().Dx()) / float64(img.Bounds().Dy()))
		objects.WriteString(imageObject(name, round2(x), sideMargin, w, bandH, fmt.Sprintf("Image%d", i+1)))
		x += w
	}
	bgW := round2(x - endMargin)
	labelXML := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<pt:document xmlns:pt="http://schemas.brother.info/ptouch/2007/lbx/main" xmlns:style="http://schemas.brother.info/ptouch/2007/lbx/style" xmlns:text="http://schemas.brother.info/ptouch/2007/lbx/text" xmlns:draw="http://schemas.brother.info/ptouch/2007/lbx/draw" xmlns:image="http://schemas.brother.info/ptouch/2007/lbx/image" xmlns:barcode="http://schemas.brother.info/ptouch/2007/lbx/barcode" xmlns:database="http://schemas.brother.info/ptouch/2007/lbx/database" xmlns:table="http://schemas.brother.info/ptouch/2007/lbx/table" xmlns:cable="http://schemas.brother.info/ptouch/2007/lbx/cable" version="1.10" generator="wohin">` +
		`<pt:body currentSheet="Sheet 1" direction="LTR"><style:sheet name="Sheet 1">` +
		fmt.Sprintf(`<style:paper media="0" width="%s" height="%s" marginLeft="%s" marginTop="%s" marginRight="%s" marginBottom="%s" orientation="landscape" autoLength="true" monochromeDisplay="true" printColorDisplay="false" printColorsID="0" paperColor="#FFFFFF" paperInk="#000000" split="1" format="%d" backgroundTheme="0" printerID="30256" printerName="Brother PT-P700"/>`,
			pt(tapeW), pt(paperH), pt(sideMargin), pt(endMargin), pt(sideMargin), pt(endMargin), format24mm) +
		`<style:cutLine regularCut="0pt" freeCut=""/>` +
		fmt.Sprintf(`<style:backGround x="%s" y="%s" width="%s" height="%s" brushStyle="NULL" brushId="0" userPattern="NONE" userPatternId="0" color="#000000" printColorNumber="1" backColor="#FFFFFF" backPrintColorNumber="0"/>`,
			pt(endMargin), pt(sideMargin), pt(bgW), pt(bandH)) +
		`<pt:objects>` + objects.String() + `</pt:objects></style:sheet></pt:body></pt:document>`
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	propXML := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<meta:properties xmlns:meta="http://schemas.brother.info/ptouch/2007/lbx/meta" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/">` +
		`<meta:appName>P-touch Editor</meta:appName><dc:title>` + esc(title) + `</dc:title><dc:subject></dc:subject><dc:creator>wohin</dc:creator>` +
		`<meta:keyword></meta:keyword><dc:description></dc:description><meta:template></meta:template>` +
		`<dcterms:created>` + now + `</dcterms:created><dcterms:modified>` + now + `</dcterms:modified>` +
		`<meta:lastPrinted></meta:lastPrinted><meta:modifiedBy></meta:modifiedBy><meta:revision>1</meta:revision><meta:editTime>0</meta:editTime>` +
		`<meta:numPages>1</meta:numPages><meta:numWords>0</meta:numWords><meta:numChars>0</meta:numChars><meta:security>0</meta:security></meta:properties>`

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	put := func(name string, data []byte) error {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: time.Now()})
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	}
	if err := put("label.xml", []byte(labelXML)); err != nil {
		return nil, err
	}
	if err := put("prop.xml", []byte(propXML)); err != nil {
		return nil, err
	}
	for _, f := range bmps {
		if err := put(f.name, f.data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

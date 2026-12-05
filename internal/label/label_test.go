package label

import (
	"archive/zip"
	"bytes"
	"image/png"
	"strings"
	"testing"
)

func TestPNG(t *testing.T) {
	b, err := PNG(Label{URL: "https://inventory.example.com/c/W-0042", Code: "W-0042", Name: "Kabel USB und ein sehr langer Name der gekürzt wird"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b[:80], []byte("pHYs")) {
		t.Fatal("no pHYs chunk after IHDR")
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dy() != height || img.Bounds().Dx() <= height {
		t.Fatalf("size %v", img.Bounds())
	}
}

func TestLBX(t *testing.T) {
	ls := []Label{{URL: "https://x.example/c/1", Code: "1", Name: "a"}, {URL: "https://x.example/c/K3", Code: "K3", Name: "b & <c>"}}
	b, err := LBX(ls, "Labels & co")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range zr.File {
		if f.Method != zip.Store {
			t.Errorf("%s compressed", f.Name)
		}
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "label.xml,prop.xml,Object0.bmp,Object1.bmp" {
		t.Fatalf("files %v", names)
	}
	f, _ := zr.File[0].Open()
	var x bytes.Buffer
	_, _ = x.ReadFrom(f)
	if !strings.Contains(x.String(), `format="261"`) || strings.Count(x.String(), "<image:image>") != 2 {
		t.Fatal("label.xml content")
	}
	bm, _ := zr.File[2].Open()
	var bb bytes.Buffer
	_, _ = bb.ReadFrom(bm)
	if bb.Len() < 54 || bb.Bytes()[0] != 'B' || bb.Bytes()[28] != 32 {
		t.Fatal("bmp header")
	}
}

package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"regexp"
	"strings"
	"testing"

	"github.com/yniverz/wohin/internal/store"
)

func oneImage(t *testing.T) (string, string) {
	var pb bytes.Buffer
	_ = png.Encode(&pb, image.NewRGBA(image.Rect(0, 0, 20, 20)))
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("photo", "x.png")
	_, _ = fw.Write(pb.Bytes())
	_ = mw.Close()
	return body.String(), mw.FormDataContentType()
}

func TestUploadLink(t *testing.T) {
	ts, st := setup(t)
	home, _ := st.Create(store.NewEntry{Entry: store.Entry{Kind: store.KindSite, Name: "Home"}}, "t")
	room, _ := st.Create(store.NewEntry{Entry: store.Entry{Kind: store.KindPlace, Name: "Room", ParentID: &home.ID}}, "t")
	dock, _ := st.Create(store.NewEntry{Entry: store.Entry{Kind: store.KindItem, Name: "USB-C Dock", ParentID: &room.ID}}, "t")

	// the MCP tool hands out a link under the public URL
	res, err := (&Server{st: st, cfg: Config{PublicURL: "https://inv.example.com"}}).mcpUploadLink(args{"entry": fmt.Sprint(dock.ID)}, "mcp:Claude")
	if err != nil {
		t.Fatal(err)
	}
	text := res["content"].([]map[string]any)[0]["text"].(string)
	m := regexp.MustCompile(`https://inv\.example\.com(/u/[A-Za-z0-9_-]{20,})`).FindStringSubmatch(text)
	if m == nil {
		t.Fatal(text)
	}
	path := m[1]

	// no sign-in needed – but still the proxy key (the proxy lets /u/ through, nobody can go around it)
	if r, _ := do(t, ts, req{path: path, noKey: true}); r.StatusCode != 403 {
		t.Fatal("without proxy key", r.StatusCode)
	}
	r, page := do(t, ts, req{path: path})
	if r.StatusCode != 200 || !strings.Contains(page, "USB-C Dock") || !strings.Contains(page, "Home › Room") {
		t.Fatal(r.StatusCode, page)
	}
	// the link opens nothing else: no API, no photos, no UI
	for _, p := range []string{"/api/entries", "/api/entries/" + fmt.Sprint(dock.ID), "/"} {
		if r, _ := do(t, ts, req{path: p}); r.StatusCode != 401 {
			t.Fatalf("%s without sign-in = %d", p, r.StatusCode)
		}
	}
	// upload: one photo per request, counted, the entry gets it
	body, ct := oneImage(t)
	r, b := do(t, ts, req{method: "POST", path: path, body: body, ctype: ct, noCSRF: true})
	var got struct {
		OK   bool `json:"ok"`
		Left int  `json:"left"`
	}
	_ = json.Unmarshal([]byte(b), &got)
	if r.StatusCode != 200 || !got.OK || got.Left != store.UploadLinkMax-1 {
		t.Fatal(r.StatusCode, b)
	}
	if ps, _ := st.Photos(dock.ID); len(ps) != 1 {
		t.Fatal("photo not on the entry")
	}
	// a broken file does not use up the link
	r, _ = do(t, ts, req{method: "POST", path: path, body: "--x--", ctype: "multipart/form-data; boundary=x", noCSRF: true})
	if r.StatusCode == 200 {
		t.Fatal("broken upload accepted")
	}
	// used up after the limit, then the page says so
	for i := 1; i < store.UploadLinkMax; i++ {
		body, ct := oneImage(t)
		if r, b := do(t, ts, req{method: "POST", path: path, body: body, ctype: ct, noCSRF: true}); r.StatusCode != 200 {
			t.Fatal(i, r.StatusCode, b)
		}
	}
	body, ct = oneImage(t)
	if r, _ := do(t, ts, req{method: "POST", path: path, body: body, ctype: ct, noCSRF: true}); r.StatusCode != 410 {
		t.Fatal("over the limit", r.StatusCode)
	}
	if r, _ := do(t, ts, req{path: path}); r.StatusCode != 410 {
		t.Fatal("used-up page", r.StatusCode)
	}
	// a made-up secret gets nothing
	if r, _ := do(t, ts, req{path: "/u/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}); r.StatusCode != 410 {
		t.Fatal("unknown link", r.StatusCode)
	}
}

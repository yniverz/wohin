package server

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yniverz/wohin/internal/namer"
	"github.com/yniverz/wohin/internal/store"
)

// a fake worker: checks the token and what it gets, answers with a fixed JSON
func fakeWorker(t *testing.T, answer string, seen *namer.Request) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/run" || r.Header.Get("Authorization") != "Bearer wtok" {
			http.Error(w, `{"error":"unauthorized"}`, 401)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(seen)
		_, _ = io.WriteString(w, `{"json":`+answer+`,"model":"fake","seconds":0.1}`)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func photoForm(t *testing.T) (string, string) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var pb bytes.Buffer
	_ = png.Encode(&pb, img)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("photo", "x.png")
	_, _ = fw.Write(pb.Bytes())
	_ = mw.WriteField("lang", "de")
	_ = mw.Close()
	return body.String(), mw.FormDataContentType()
}

func TestNameFromPhoto(t *testing.T) {
	st, err := store.Open(store.Config{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	home, _ := st.Create(store.NewEntry{Entry: store.Entry{Kind: store.KindSite, Name: "Home"}}, "t")
	room, _ := st.Create(store.NewEntry{Entry: store.Entry{Kind: store.KindPlace, Name: "Room", ParentID: &home.ID}}, "t")
	lamp, _ := st.Create(store.NewEntry{Entry: store.Entry{Kind: store.KindItem, Name: "Schreibtischlampe", ParentID: &room.ID}}, "t")

	for _, c := range []struct {
		answer, wantName string
		wantType         bool
		wantPorts        string
	}{
		{`{"name":"Schreibtischlampe","type_id":` + itoa(*lamp.TypeID) + `,"ports":[]}`, "Schreibtischlampe", true, ""},
		{`{"name":"Akkuschrauber","type_id":999,"ports":[]}`, "Akkuschrauber", false, ""}, // an id the user doesn't have is dropped
		// known standards (also by alias) pass with their canonical name, invented ones and bad sides are dropped
		{`{"name":"USB-Hub","type_id":null,"ports":[{"standard":"usb c","side":"plug","count":1},{"standard":"USB-A","side":"socket","count":4},
			{"standard":"Flux-Kompensator","side":"socket","count":1},{"standard":"HDMI","side":"sideways","count":1},{"standard":"USB-A","side":"socket","count":2}]}`,
			"USB-Hub", false, "USB-C|plug|1,USB-A|socket|4"},
	} {
		var seen namer.Request
		wk := fakeWorker(t, c.answer, &seen)
		s := New(Config{ProxyKey: key, UserHeader: "X-NetBird-User", Users: map[string]bool{me: true}, Namer: &namer.Client{URL: wk.URL, Token: "wtok"}},
			st, slog.New(slog.NewTextHandler(io.Discard, nil)))
		ts := httptest.NewServer(s.Handler())
		body, ct := photoForm(t)
		r, b := do(t, ts, req{method: "POST", path: "/api/name-from-photo", user: me, body: body, ctype: ct})
		ts.Close()
		var got PhotoName
		_ = json.Unmarshal([]byte(b), &got)
		if r.StatusCode != 200 || got.Name != c.wantName || (got.Type != nil) != c.wantType {
			t.Fatalf("%s → %d %s", c.answer, r.StatusCode, b)
		}
		var ps []string
		for _, p := range got.Ports {
			ps = append(ps, p.Standard+"|"+p.Side+"|"+itoa(int64(p.Count)))
		}
		if strings.Join(ps, ",") != c.wantPorts {
			t.Fatalf("ports %v, want %s", ps, c.wantPorts)
		}
		if !strings.Contains(seen.Prompt, "Schreibtischlampe") || !strings.Contains(seen.Prompt, "IEC C13/C14") || seen.Image == "" || len(seen.Schema) == 0 {
			t.Fatalf("worker got %+v", seen.Prompt)
		}
	}
	// without a worker the feature is off
	ts, _ := setup(t)
	_, b := do(t, ts, req{path: "/api/me", user: me})
	if !strings.Contains(b, `"photo_name":false`) {
		t.Fatal(b)
	}
	body, ct := photoForm(t)
	if r, _ := do(t, ts, req{method: "POST", path: "/api/name-from-photo", user: me, body: body, ctype: ct}); r.StatusCode != 400 {
		t.Fatal("no worker → 400", r.StatusCode)
	}
}

func TestWorkerAuth(t *testing.T) {
	w := &namer.Worker{Token: "wtok", Bin: "/nonexistent/claude"}
	ts := httptest.NewServer(w.Handler())
	defer ts.Close()
	for _, tok := range []string{"", "wrong"} {
		c := &namer.Client{URL: ts.URL, Token: tok}
		if _, err := c.Run(t.Context(), namer.Request{Prompt: "x", Image: "eA=="}); err == nil || !strings.Contains(err.Error(), "unauthorized") {
			t.Fatalf("token %q: %v", tok, err)
		}
	}
	c := &namer.Client{URL: ts.URL, Token: "wtok"}
	if _, err := c.Run(t.Context(), namer.Request{Prompt: "x", Image: "eA=="}); err == nil || !strings.Contains(err.Error(), "claude") {
		t.Fatalf("missing CLI should fail with a claude error: %v", err)
	}
}

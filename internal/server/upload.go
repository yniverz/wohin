package server

import (
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yniverz/wohin/internal/store"
)

// Upload links (see store/uploads.go): /u/<secret> is a small page that adds photos to one entry. It is reachable
// without sign-in (the reverse proxy lets /u/ through) – the secret is the only key, and it opens nothing but this.

var uploadPage = template.Must(template.New("u").Parse(`<!doctype html>
<html lang="{{.Lang}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="color-scheme" content="dark light"><meta name="robots" content="noindex">
<title>{{.T.Title}}</title>
<link rel="stylesheet" href="/static/stipple.css"><link rel="stylesheet" href="/static/app.css">
<script src="/static/upload.js" defer></script></head>
<body><div class="app upload-page">
<section class="panel"><div class="panel-head"><h3>{{.T.Title}}</h3></div>
<div class="panel-body form" id="up" data-left="{{.Left}}" data-done="{{.T.Done}}" data-fail="{{.T.Fail}}" data-left-text="{{.T.Left}}" data-gone="{{.T.Gone}}">
{{if .Name}}<p class="meta">{{.Path}}</p><h2 class="up-name">{{.Name}}</h2>
<label class="btn primary block up-pick">{{.T.Pick}}<input type="file" accept="image/*" multiple id="up-file" hidden></label>
<p class="muted" id="up-left">{{.LeftText}}</p>
<div class="photos" id="up-photos"></div>
{{else}}<p>{{.T.Gone}}</p>{{end}}
</div></section></div></body></html>`))

type uploadTexts struct{ Title, Pick, Done, Fail, Left, Gone string }

var uploadTextsDE = uploadTexts{"Foto hinzufügen", "Foto aufnehmen oder auswählen", "Hochgeladen", "Hochladen fehlgeschlagen",
	"Noch %d Fotos über diesen Link möglich.", "Dieser Link ist abgelaufen oder aufgebraucht. Lass dir in Claude einen neuen geben."}
var uploadTextsEN = uploadTexts{"Add a photo", "Take or choose a photo", "Uploaded", "Upload failed",
	"%d more photos possible with this link.", "This link has expired or is used up. Ask Claude for a new one."}

func uploadLang(r *http.Request) (string, uploadTexts) {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Accept-Language")), "de") {
		return "de", uploadTextsDE
	}
	return "en", uploadTextsEN
}

func (s *Server) uploadGet(w http.ResponseWriter, r *http.Request) {
	lang, tx := uploadLang(r)
	data := struct {
		Lang, Name, Path, LeftText string
		Left                       int
		T                          uploadTexts
	}{Lang: lang, T: tx}
	status := http.StatusOK
	if l, err := s.st.CheckUploadLink(r.PathValue("token")); err == nil {
		if e, err := s.st.Get(l.EntryID); err == nil {
			p, _ := s.st.Path(e.ID)
			data.Name = e.Name
			if e.Label != "" {
				data.Name += " · " + e.Label
			}
			data.Path = pathText(p)
			data.Left = l.MaxUses - l.Uses
			data.LeftText = fmt.Sprintf(tx.Left, data.Left)
		}
	}
	if data.Name == "" {
		status = http.StatusGone
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; form-action 'none'")
	w.WriteHeader(status)
	_ = uploadPage.Execute(w, data)
}

func (s *Server) uploadPost(w http.ResponseWriter, r *http.Request) {
	secret := r.PathValue("token")
	if _, err := s.st.CheckUploadLink(secret); err != nil {
		writeJSON(w, http.StatusGone, map[string]string{"error": "link expired or used up"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		s.writeErr(w, &store.UserError{Msg: "upload too large or broken (max 30 MB)"})
		return
	}
	defer r.MultipartForm.RemoveAll()
	fhs := r.MultipartForm.File["photo"]
	if len(fhs) != 1 {
		s.writeErr(w, &store.UserError{Msg: "send one photo per request"})
		return
	}
	f, err := fhs[0].Open()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	data, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	p, err := s.st.UseUploadLink(secret, data)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusGone, map[string]string{"error": "link expired or used up"})
		return
	}
	if err != nil {
		s.writeErr(w, err)
		return
	}
	left := 0
	if l, err := s.st.CheckUploadLink(secret); err == nil {
		left = l.MaxUses - l.Uses
	}
	// no thumbnail URL: the page has no session and /photos stays behind the sign-in – it shows a local preview
	writeJSON(w, http.StatusOK, map[string]any{"ok": p.ID > 0, "left": left})
}

// ---------- MCP

func init() {
	tools = append(tools, map[string]any{"name": "photo_upload_link",
		"description": "A link the user opens on their phone to take or pick photos for one entry (valid 24 h, up to 10 photos). Use it after adding things from photos in a chat – you cannot pass the chat's images on yourself. Give the user one link per entry, labelled with the entry's name.",
		"inputSchema": obj(map[string]any{"entry": ref}, "entry")})
}

func (s *Server) mcpUploadLink(a args, who string) (map[string]any, error) {
	id, err := s.resolve(a, "entry")
	if err != nil {
		return nil, err
	}
	secret, l, err := s.st.CreateUploadLink(id, who)
	if err != nil {
		return nil, err
	}
	e, _ := s.st.Get(id)
	base := strings.TrimRight(s.cfg.PublicURL, "/")
	url := base + "/u/" + secret
	exp := time.Unix(l.Expires, 0).UTC().Format("2006-01-02 15:04 UTC")
	return textResult(fmt.Sprintf("Upload link for %q (valid until %s, up to %d photos): %s", e.Name, exp, l.MaxUses, url), false), nil
}

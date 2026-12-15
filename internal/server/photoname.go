package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/yniverz/wohin/internal/namer"
	"github.com/yniverz/wohin/internal/store"
)

// Name from a photo: while adding an item, its first photo goes to the vision model (through the worker) together
// with the names of the existing types; the answer is only a suggestion – a name, and an existing type if the thing
// is one of those. The UI fills nothing in by itself.

const photoNameSystem = `You name things for a personal inventory app from a photo. Look at the main object in the photo.
Answer only with the JSON the schema asks for.`

var photoNameSchema = json.RawMessage(`{"type":"object","properties":{
"name":{"type":"string","description":"short name for the main object, like a shop would list it: kind of thing plus brand/model if readable"},
"type_id":{"type":["integer","null"],"description":"id of the user's existing type if the photo shows exactly that kind of thing, else null"}},
"required":["name","type_id"],"additionalProperties":false}`)

// PhotoName is the suggestion.
type PhotoName struct {
	Name    string          `json:"name"`
	Type    *store.TypeName `json:"type,omitempty"`
	Seconds float64         `json:"seconds"`
}

func (s *Server) photoName(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Namer == nil {
		s.writeErr(w, &store.UserError{Msg: "name suggestions are not set up (WOHIN_NAMER_URL)"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		s.writeErr(w, &store.UserError{Msg: "upload too large or broken (max 30 MB)"})
		return
	}
	defer r.MultipartForm.RemoveAll()
	fhs := r.MultipartForm.File["photo"]
	if len(fhs) == 0 {
		s.writeErr(w, &store.UserError{Msg: "no photo"})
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
	small, err := store.SmallJPEG(data, 1024)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	types, err := s.st.TypeNames(600)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	lang := "German"
	if strings.HasPrefix(strings.ToLower(r.FormValue("lang")), "en") {
		lang = "English"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "What is the main object in this photo? Give it a short %s name in the style of the user's existing names below.\n", lang)
	b.WriteString("If it is exactly the same kind of thing as one of the user's types (same product, or clearly the same generic thing), give that type's id – otherwise null. When in doubt: null.\n\n")
	b.WriteString("The user's types (id | name | category):\n")
	byID := map[int64]store.TypeName{}
	for _, t := range types {
		byID[t.ID] = t
		fmt.Fprintf(&b, "%d | %s | %s\n", t.ID, t.Name, t.Category)
	}
	if len(types) == 0 {
		b.WriteString("(none yet)\n")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
	defer cancel()
	res, err := s.cfg.Namer.Run(ctx, namer.Request{System: photoNameSystem, Prompt: b.String(),
		Image: base64.StdEncoding.EncodeToString(small), Schema: photoNameSchema})
	if err != nil {
		s.log.Warn("photo name", "err", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "no suggestion right now – " + err.Error()})
		return
	}
	var ans struct {
		Name   string `json:"name"`
		TypeID *int64 `json:"type_id"`
	}
	if err := json.Unmarshal(res.JSON, &ans); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "no suggestion right now"})
		return
	}
	out := PhotoName{Name: strings.TrimSpace(ans.Name), Seconds: res.Seconds}
	if len([]rune(out.Name)) > 120 {
		out.Name = string([]rune(out.Name)[:120])
	}
	if ans.TypeID != nil {
		if t, ok := byID[*ans.TypeID]; ok { // only ids that exist – never trust the model with an id
			out.Type = &t
		}
	}
	writeJSON(w, 200, out)
}

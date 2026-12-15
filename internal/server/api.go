package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/yniverz/wohin/internal/label"
	"github.com/yniverz/wohin/internal/store"
)

func itoa(i int64) string { return strconv.FormatInt(i, 10) }

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return id, err == nil && id > 0
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &store.UserError{Msg: "invalid JSON: " + err.Error()}
	}
	return nil
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"user": userFrom(r), "title": s.cfg.Title, "version": s.cfg.Version,
		"public_url": s.publicURL(r), "photo_name": s.cfg.Namer != nil})
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	st, err := s.st.Stats()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) children(w http.ResponseWriter, r *http.Request) {
	var parent *int64
	if p := r.URL.Query().Get("parent"); p != "" {
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil {
			s.writeErr(w, &store.UserError{Msg: "bad parent"})
			return
		}
		parent = &id
	}
	out, err := s.st.Children(parent)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		s.writeErr(w, &store.UserError{Msg: "could not read the request"})
		return
	}
	// a double submit (same body, same user, moments apart) answers with the entry the first one made
	sum := sha256.Sum256(append([]byte(actor(r)+"\x00"), raw...))
	key := hex.EncodeToString(sum[:])
	s.dupMu.Lock()
	for k, c := range s.created {
		if time.Since(c.at) > dupWindow {
			delete(s.created, k)
		}
	}
	prev, dup := s.created[key]
	s.dupMu.Unlock()
	if dup {
		if e, err := s.st.Get(prev.id); err == nil {
			w.Header().Set("X-Wohin-Duplicate", "1")
			writeJSON(w, http.StatusOK, e)
			return
		}
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var n store.NewEntry
	if err := decode(r, &n); err != nil {
		s.writeErr(w, err)
		return
	}
	rep := &store.JoinReport{}
	n.Report = rep
	e, err := s.st.Create(n, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	s.dupMu.Lock()
	s.created[key] = recentCreate{id: e.ID, at: time.Now()}
	s.dupMu.Unlock()
	writeJSON(w, http.StatusCreated, struct {
		store.Entry
		store.JoinReport
	}{e, *rep})
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	f, err := s.st.GetFull(id)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, f)
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var p store.Patch
	if err := decode(r, &p); err != nil {
		s.writeErr(w, err)
		return
	}
	e, err := s.st.Update(id, p, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, e)
}

func (s *Server) del(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	files, err := s.st.Delete(id, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	s.st.RemoveFiles(files)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// refTo resolves an entry given as id or code.
func (s *Server) refTo(id int64, code string) (int64, error) {
	if id == 0 && strings.TrimSpace(code) != "" {
		to, err := s.st.ByCode(code)
		if err != nil {
			return 0, &store.UserError{Msg: fmt.Sprintf("no entry has the code %q", code)}
		}
		return to, nil
	}
	return id, nil
}

// moveQuantity moves part of a counted item to another place (merging into a matching entry there).
func (s *Server) moveQuantity(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body struct {
		store.MoveQtyRequest
		Code string `json:"code"` // alternatively: the target's code
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	to, err := s.refTo(body.To, body.Code)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	body.To = to
	res, err := s.st.MoveQuantity(id, body.MoveQtyRequest, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// attach makes the entry an accessory of another item (or puts it back with it).
func (s *Server) attach(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body struct {
		To   int64  `json:"to"`
		Code string `json:"code"`
		store.JoinOpts
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	to, err := s.refTo(body.To, body.Code)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	e, err := s.st.AttachJoin(id, to, body.JoinOpts, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

// takeOut takes an accessory away from its main item (keep_link, default true) and optionally puts it elsewhere.
func (s *Server) takeOut(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body struct {
		To       int64  `json:"to"`
		Code     string `json:"code"`
		KeepLink *bool  `json:"keep_link"`
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	var to *int64
	if body.To != 0 || body.Code != "" {
		t, err := s.refTo(body.To, body.Code)
		if err != nil {
			s.writeErr(w, err)
			return
		}
		to = &t
	}
	e, err := s.st.TakeOut(id, to, body.KeepLink == nil || *body.KeepLink, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body struct {
		To   int64  `json:"to"`
		Code string `json:"code"` // alternatively: the destination's code
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	if body.To == 0 && body.Code != "" {
		to, err := s.st.ByCode(body.Code)
		if err != nil {
			s.writeErr(w, &store.UserError{Msg: fmt.Sprintf("no entry has the code %q", body.Code)})
			return
		}
		body.To = to
	}
	e, err := s.st.Move(id, body.To, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, e)
}

func (s *Server) quantity(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body struct {
		Delta int64 `json:"delta"`
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	e, err := s.st.AdjustQuantity(id, body.Delta, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, e)
}

const maxUpload = 30 << 20

func (s *Server) addPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		s.writeErr(w, &store.UserError{Msg: "upload too large or broken (max 30 MB)"})
		return
	}
	defer r.MultipartForm.RemoveAll()
	var out []store.Photo
	for _, fh := range r.MultipartForm.File["photo"] {
		f, err := fh.Open()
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
		p, err := s.st.AddPhoto(id, data, actor(r))
		if err != nil {
			s.writeErr(w, err)
			return
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		s.writeErr(w, &store.UserError{Msg: "no file in field \"photo\""})
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) delPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok1 := pathID(r, "id")
	pid, ok2 := pathID(r, "pid")
	if !ok1 || !ok2 {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	if err := s.st.DeletePhoto(id, pid, actor(r)); err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) coverPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok1 := pathID(r, "id")
	pid, ok2 := pathID(r, "pid")
	if !ok1 || !ok2 {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	if err := s.st.MakeCover(id, pid); err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) addAlias(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	if err := s.st.AddAlias(id, body.Code, actor(r)); err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) delAlias(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	if err := s.st.RemoveAlias(id, r.PathValue("code"), actor(r)); err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	hits, err := s.st.Search(q.Get("q"), q.Get("kind"), limit)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, hits)
}

func (s *Server) suggest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var tags []string
	if t := q.Get("tags"); t != "" {
		tags = strings.Split(t, ",")
	}
	out, err := s.st.Suggest(q.Get("name"), q.Get("category"), tags, 8)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) locations(w http.ResponseWriter, r *http.Request) {
	root, _ := strconv.ParseInt(r.URL.Query().Get("root"), 10, 64)
	out, err := s.st.Locations(root)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) codeLookup(w http.ResponseWriter, r *http.Request) {
	id, err := s.st.ByCode(r.PathValue("code"))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]int64{"id": id})
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	out, err := s.st.History(0, limit)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) vocab(w http.ResponseWriter, r *http.Request) {
	cats, err := s.st.Categories()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	tags, err := s.st.Tags()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string][]string{"categories": cats, "tags": tags})
}

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	ex, err := s.st.ExportAll()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="wohin-export-`+timeNow().UTC().Format("20060102-150405")+`.json"`)
	writeJSON(w, 200, ex)
}

func (s *Server) clients(w http.ResponseWriter, r *http.Request) {
	out, err := s.st.Clients()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) revokeClient(w http.ResponseWriter, r *http.Request) {
	if err := s.st.RevokeClient(r.PathValue("id")); err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---- uses and projects

func (s *Server) startUse(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body store.UseRequest
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	u, err := s.st.StartUse(id, body, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) endUse(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	u, err := s.st.EndUse(id, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, u)
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	out, err := s.st.Projects(r.URL.Query().Get("all") == "1")
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	p, err := s.st.CreateProject(body.Name, body.Description)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	p, err := s.st.GetProject(id)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body store.ProjectPatch
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	p, err := s.st.UpdateProject(id, body)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) finishProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body struct {
		Release bool `json:"release"`
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	p, err := s.st.FinishProject(id, body.Release, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	if err := s.st.DeleteProject(id); err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---- types

func (s *Server) listTypes(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	out, err := s.st.Types(r.URL.Query().Get("q"), limit)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) getType(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	t, err := s.st.GetType(id)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, t)
}

func (s *Server) createType(w http.ResponseWriter, r *http.Request) {
	var in store.TypeInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, err)
		return
	}
	t, err := s.st.CreateType(in)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) updateType(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var in store.TypeInput
	if err := decode(r, &in); err != nil {
		s.writeErr(w, err)
		return
	}
	t, err := s.st.UpdateType(id, in)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, t)
}

func (s *Server) deleteType(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	if err := s.st.DeleteType(id); err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) typeFits(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	t, err := s.st.GetType(id)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	out := []store.PortFits{}
	for _, p := range t.Ports {
		f, err := s.st.FitsFor(store.Endpoint{Standard: p.Standard, Side: p.Side}, 0)
		if err != nil {
			s.writeErr(w, err)
			return
		}
		// items of this very type don't fit themselves
		keep := f[:0]
		for _, x := range f {
			if x.TypeID != id {
				keep = append(keep, x)
			}
		}
		out = append(out, store.PortFits{Port: p, Fits: keep})
	}
	writeJSON(w, 200, out)
}

// ---- in use and loans

func (s *Server) setInUse(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body struct {
		InUse bool   `json:"in_use"`
		Note  string `json:"note"`
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	e, err := s.st.SetInUse(id, body.InUse, body.Note, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, e)
}

func (s *Server) lend(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	var body store.LendRequest
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	l, err := s.st.Lend(id, body, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

func (s *Server) returnLoan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	l, err := s.st.ReturnLoan(id, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

func (s *Server) loans(w http.ResponseWriter, r *http.Request) {
	out, err := s.st.OpenLoans()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) holders(w http.ResponseWriter, r *http.Request) {
	out, err := s.st.Holders()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// ---- ports: standards, connections, fits

func (s *Server) standards(w http.ResponseWriter, r *http.Request) {
	out, err := s.st.Standards(r.URL.Query().Get("q"))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) connect(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	site, _ := strconv.ParseInt(q.Get("site"), 10, 64)
	maxPieces, _ := strconv.Atoi(q.Get("max"))
	out, err := s.st.FindConnection(store.Endpoint{Standard: q.Get("from_standard"), Side: q.Get("from_side")},
		store.Endpoint{Standard: q.Get("to_standard"), Side: q.Get("to_side")}, store.ConnectOptions{Site: site, MaxPieces: maxPieces})
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) fits(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := s.st.FitsFor(store.Endpoint{Standard: q.Get("standard"), Side: q.Get("side")}, 0)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) entryFits(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		s.writeErr(w, store.ErrNotFound)
		return
	}
	out, err := s.st.FitsForEntry(id)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// ---- named API tokens for headless MCP clients (created here, used only at /mcp)

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) {
	out, err := s.st.APITokens()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// createToken returns the token's secret exactly once (field "token").
func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Scope       string `json:"scope"`
		ExpiresDays int    `json:"expires_days"`
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	t, secret, err := s.st.CreateAPIToken(body.Name, body.Scope, body.ExpiresDays, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": t.ID, "name": t.Name, "scope": t.Scope, "expires": t.Expires,
		"token": secret, "mcp_url": s.publicURL(r) + "/mcp"})
}

func (s *Server) revokeToken(w http.ResponseWriter, r *http.Request) {
	if err := s.st.RevokeAPIToken(r.PathValue("id")); err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---- labels

func (s *Server) labelFor(r *http.Request, id int64) (label.Label, error) {
	e, err := s.st.Get(id)
	if err != nil {
		return label.Label{}, err
	}
	if e.Code == "" {
		return label.Label{}, &store.UserError{Msg: fmt.Sprintf("%q has no code yet – give it one first", e.Name)}
	}
	return label.Label{URL: s.publicURL(r) + "/c/" + url.PathEscape(e.Code), Code: e.Code, Name: e.Name}, nil
}

// labelPNG serves /labels/<id>.png (and /labels/<id>.lbx for a single label).
func (s *Server) labelPNG(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("id")
	ext := ""
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		name, ext = name[:i], name[i+1:]
	}
	id, err := strconv.ParseInt(name, 10, 64)
	if err != nil || (ext != "png" && ext != "lbx") {
		http.NotFound(w, r)
		return
	}
	l, err := s.labelFor(r, id)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	if ext == "lbx" {
		s.sendLBX(w, []label.Label{l}, l.Code)
		return
	}
	b, err := label.PNG(l)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-cache")
	if r.URL.Query().Has("download") {
		w.Header().Set("Content-Disposition", `attachment; filename="label-`+safeName(l.Code)+`.png"`)
	}
	_, _ = w.Write(b)
}

// labelsLBX serves /labels.lbx?ids=1,2,3 – all labels on one tape.
func (s *Server) labelsLBX(w http.ResponseWriter, r *http.Request) {
	var ls []label.Label
	for _, p := range strings.Split(r.URL.Query().Get("ids"), ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64)
		if err != nil {
			continue
		}
		l, err := s.labelFor(r, id)
		if err != nil {
			s.writeErr(w, err)
			return
		}
		ls = append(ls, l)
		if len(ls) > 200 {
			s.writeErr(w, &store.UserError{Msg: "at most 200 labels at once"})
			return
		}
	}
	if len(ls) == 0 {
		s.writeErr(w, &store.UserError{Msg: "no labels selected"})
		return
	}
	s.sendLBX(w, ls, "labels")
}

func (s *Server) sendLBX(w http.ResponseWriter, ls []label.Label, name string) {
	b, err := label.LBX(ls, name)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+safeName(name)+`.lbx"`)
	_, _ = w.Write(b)
}

func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "label"
	}
	return b.String()
}

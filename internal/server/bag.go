package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/yniverz/wohin/internal/store"
)

// The bag (see store/bag.go): JSON API for the UI and MCP tools.

func (s *Server) bagRoutes(app *http.ServeMux) {
	app.HandleFunc("GET /api/bag", s.bagGet)
	app.HandleFunc("POST /api/bag/start", s.bagStart)
	app.HandleFunc("POST /api/bag/add", s.bagAdd)
	app.HandleFunc("POST /api/bag/return", s.bagReturn)
	app.HandleFunc("POST /api/bag/unpack", s.bagUnpack)
	app.HandleFunc("POST /api/bag/close", s.bagClose)
}

func (s *Server) bagGet(w http.ResponseWriter, r *http.Request) {
	st, err := s.st.Bag()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) bagStart(w http.ResponseWriter, r *http.Request) {
	var body store.UseRequest
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	st, err := s.st.BagStart(store.UseRequest{ProjectID: body.ProjectID, Project: body.Project}, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) bagAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID       int64  `json:"id"`
		Code     string `json:"code"`
		Quantity *int64 `json:"quantity"`
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	id, err := s.refTo(body.ID, body.Code)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	res, err := s.st.BagAdd(id, body.Quantity, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) bagReturn(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs []int64 `json:"ids"`
	}
	if err := decode(r, &body); err != nil {
		s.writeErr(w, err)
		return
	}
	res, err := s.st.BagReturn(body.IDs, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) bagUnpack(w http.ResponseWriter, r *http.Request) {
	var body struct {
		store.BagUnpackRequest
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
	res, err := s.st.BagUnpack(body.BagUnpackRequest, actor(r))
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) bagClose(w http.ResponseWriter, r *http.Request) {
	if err := s.st.BagClose(); err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- MCP

const bagInstructions = `

The bag ("Rucksack"): for gathering things for a project. bag_start begins packing (optionally for a project);
bag_add takes an item or box out of its place into the bag (counted items: quantity = just some pieces; attached
accessories come along) – it is then really in the bag, not at its old place, and remembers where it came from.
bag_list shows the contents with their old places. At the end bag_unpack puts everything (or some ids) to one place –
create a new place first with add_entry if needed – and marks the items in use for the project packing started with
(or another one, or none with no_project); bag_return puts things back where they came from. Ask the user before
unpacking or putting back; when they ask you to pack things, search for them, say which ones you would take and where
they are, and add them after they agreed.`

var bagTools = []map[string]any{
	{"name": "bag_list", "description": "The bag: whether packing is going on, its project, and what is in it with the place each thing came from.",
		"inputSchema": obj(map[string]any{})},
	{"name": "bag_start", "description": "Start packing the bag, optionally for a project (id or name – a new name creates it; \"me\" = with me / on the go). Calling it again changes the project.",
		"inputSchema": obj(map[string]any{"project": str})},
	{"name": "bag_add", "description": "Take an item or box out of its place into the bag (it remembers where it came from; attached accessories come along). Counted items: quantity = how many pieces (default: all). Something in use or lent stays so.",
		"inputSchema": obj(map[string]any{"entry": ref, "quantity": integer}, "entry")},
	{"name": "bag_return", "description": "Put things from the bag back where they came from: entries = ids/codes (default: everything). Accessories taken from their main item's place go back onto it; counted pieces rejoin their stock.",
		"inputSchema": obj(map[string]any{"entries": map[string]any{"type": "array", "items": ref}})},
	{"name": "bag_unpack", "description": "Unpack the bag to one place (id or code; create a new place first with add_entry if needed): entries = ids/codes (default: everything). Items are marked in use for project (default: the project packing started with; no_project=true: none). Things already in use stay as they are. The bag closes when it is empty.",
		"inputSchema": obj(map[string]any{"to": ref, "entries": map[string]any{"type": "array", "items": ref}, "project": str,
			"no_project": map[string]any{"type": "boolean"}}, "to")},
	{"name": "bag_close", "description": "End packing (only when the bag is empty).",
		"inputSchema": obj(map[string]any{})},
}

func init() {
	tools = append(tools, bagTools...)
	readTools["bag_list"] = true
}

func (s *Server) bagEntries(a args) ([]int64, error) {
	raw, ok := a["entries"].([]any)
	if !ok {
		return nil, nil
	}
	var ids []int64
	for _, v := range raw {
		id, err := s.resolve(args{"e": fmt.Sprint(v)}, "e")
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func bagResultText(verb string, r store.BagResult) string {
	var b strings.Builder
	if len(r.Done) == 0 {
		b.WriteString("nothing " + verb)
	} else {
		fmt.Fprintf(&b, "%s: %s", verb, strings.Join(r.Done, ", "))
	}
	if r.To != "" {
		b.WriteString(" → " + r.To)
	}
	if len(r.Used) > 0 {
		fmt.Fprintf(&b, "; in use for %s: %s", r.Project, strings.Join(r.Used, ", "))
	}
	if len(r.Skipped) > 0 {
		b.WriteString("; not done: " + strings.Join(r.Skipped, "; "))
	}
	if r.Closed {
		b.WriteString("; the bag is empty, packing ended")
	}
	return b.String()
}

func (s *Server) runBagTool(name string, a args, who string) (map[string]any, error) {
	switch name {
	case "bag_list":
		st, err := s.st.Bag()
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(st.Items))
		for _, it := range st.Items {
			m := map[string]any{"id": it.ID, "kind": it.Kind, "name": it.Name, "label": it.Label, "code": it.Code, "quantity": it.Quantity,
				"came_from": pathText(it.From)}
			if it.GoesWith != 0 {
				m["belongs_to"] = it.MainName
				m["attached"] = it.Attached
			}
			if it.InUse {
				m["in_use"] = true
			}
			if it.Lent > 0 {
				m["lent_to"] = it.LentTo
			}
			items = append(items, m)
		}
		return jsonResult(map[string]any{"packing": st.Open, "project": st.Project, "items": items}), nil
	case "bag_start":
		r := store.UseRequest{}
		if pv, ok := a.str("project"); ok && strings.TrimSpace(pv) != "" {
			if pid, ok := s.projectRef(pv); ok {
				r.ProjectID = &pid
			} else {
				r.Project = pv
			}
		}
		st, err := s.st.BagStart(r, who)
		if err != nil {
			return nil, err
		}
		msg := "packing the bag"
		if st.Project != "" {
			msg += " for " + st.Project
		}
		return textResult(fmt.Sprintf("%s (%d things in it)", msg, len(st.Items)), false), nil
	case "bag_add":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		var qty *int64
		if q, ok := a.num("quantity"); ok {
			qty = &q
		}
		res, err := s.st.BagAdd(id, qty, who)
		if err != nil {
			return nil, err
		}
		msg := fmt.Sprintf("%q is in the bag now (from %s)", res.Entry.Name, res.From)
		if res.Entry.Quantity != nil {
			msg += fmt.Sprintf(", %d pieces", *res.Entry.Quantity)
		}
		if res.Note != "" {
			msg += "; " + res.Note
		}
		return textResult(msg, false), nil
	case "bag_return":
		ids, err := s.bagEntries(a)
		if err != nil {
			return nil, err
		}
		res, err := s.st.BagReturn(ids, who)
		if err != nil {
			return nil, err
		}
		return textResult(bagResultText("put back", res), false), nil
	case "bag_unpack":
		to, err := s.resolve(a, "to")
		if err != nil {
			return nil, err
		}
		ids, err := s.bagEntries(a)
		if err != nil {
			return nil, err
		}
		req := store.BagUnpackRequest{To: to, IDs: ids}
		req.NoProject, _ = a["no_project"].(bool)
		if pv, ok := a.str("project"); ok && strings.TrimSpace(pv) != "" && !req.NoProject {
			if pid, ok := s.projectRef(pv); ok {
				req.ProjectID = &pid
			} else {
				req.Project = pv
			}
		}
		res, err := s.st.BagUnpack(req, who)
		if err != nil {
			return nil, err
		}
		return textResult(bagResultText("unpacked", res), false), nil
	case "bag_close":
		if err := s.st.BagClose(); err != nil {
			return nil, err
		}
		return textResult("packing ended", false), nil
	}
	return nil, &store.UserError{Msg: "unknown tool " + name}
}

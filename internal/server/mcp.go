package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/yniverz/wohin/internal/store"
)

// MCP endpoint (Streamable HTTP, JSON responses only – no server-initiated messages needed).

var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

const mcpInstructions = `wohin is a personal inventory: everything the user owns and where it is. Entries form a tree:
sites (homes, offices) at the top, places inside them (rooms, shelves, compartments, drawers), boxes (containers that can
move with their content) and items (things). Nesting rules: places go directly into a site (never into another place); boxes into a
place or another box; items into a place or a box. Nothing goes into an item, and boxes/items never sit directly in a site. Boxes and places often have a code
printed on a label (e.g. "W-0042" or a number the user wrote on the box) – codes work wherever an id is asked for.

Finding things: search_inventory (substring + typo tolerant), then get_entry for details, the full location path and
contents. To solve a problem ("I need an adapter from A to C"), search for the relevant parts (cables, adapters,
connectors), read their properties, and combine what exists; say exactly where each part is.

Putting things away: call suggest_location with the new thing's name/category/tags – it returns places that already
hold similar things – and list_locations for the descriptions of all places; propose the best spot, and only call
add_entry after the user agreed. Ask before deleting anything. Answer with the location path, e.g.
"Home › Cellar › Shelf 2 › Box Cables (W-0001)".`

var str = map[string]any{"type": "string"}
var integer = map[string]any{"type": "integer"}
var ref = map[string]any{"type": "string", "description": "entry id (number) or code (as printed on a label)"}

func obj(props map[string]any, required ...string) map[string]any {
	o := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		o["required"] = required
	}
	return o
}

var entryFields = map[string]any{
	"name":        str,
	"code":        map[string]any{"type": "string", "description": "code for a label, e.g. the number written on a box; boxes get an automatic one when empty"},
	"category":    str,
	"tags":        map[string]any{"type": "array", "items": str},
	"quantity":    map[string]any{"type": "integer", "description": "for counted things (screws, batteries); omit for single things"},
	"unit":        map[string]any{"type": "string", "description": "unit of the quantity, e.g. pcs, m"},
	"description": map[string]any{"type": "string", "description": "for places/boxes: what belongs there (helps future placement)"},
	"notes":       str,
	"properties": map[string]any{"type": "object", "additionalProperties": str,
		"description": "free facts as key → value, e.g. {\"connector A\": \"USB-C male\", \"length\": \"2 m\"}"},
}

func withFields(extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range entryFields {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

var tools = []map[string]any{
	{"name": "search_inventory", "description": "Find entries by text (name, code, category, tags, description, notes, properties). Substrings of 3+ characters match inside words, typos are tolerated. Returns id, kind, name, code, quantity and the location path.",
		"inputSchema": obj(map[string]any{"query": str, "kind": map[string]any{"type": "string", "enum": []string{"site", "place", "box", "item"}}, "limit": integer}, "query")},
	{"name": "get_entry", "description": "One entry with all details, its location path, aliases, contents (children) and recent history.",
		"inputSchema": obj(map[string]any{"entry": ref}, "entry")},
	{"name": "list_children", "description": "What is directly inside an entry; without an entry: the sites (top level).",
		"inputSchema": obj(map[string]any{"entry": ref})},
	{"name": "list_locations", "description": "All sites, places and boxes (optionally below one entry) with path, description and how many things are directly inside – use it to decide where something new fits.",
		"inputSchema": obj(map[string]any{"below": ref})},
	{"name": "suggest_location", "description": "Places that already hold things similar to a new one (same words in the name, same category, shared tags), best first.",
		"inputSchema": obj(map[string]any{"name": str, "category": str, "tags": map[string]any{"type": "array", "items": str}}, "name")},
	{"name": "add_entry", "description": "Add a site, place, box or item. Everything except a site needs a parent: a place goes directly into a site, a box into a place or box, an item into a place or box. Only after the user agreed to the place.",
		"inputSchema": obj(withFields(map[string]any{"kind": map[string]any{"type": "string", "enum": []string{"site", "place", "box", "item"}}, "parent": ref}), "kind", "name")},
	{"name": "update_entry", "description": "Change fields of an entry (only the given ones). properties replaces all properties; code \"\" removes the code.",
		"inputSchema": obj(withFields(map[string]any{"entry": ref, "kind": map[string]any{"type": "string", "enum": []string{"place", "box", "item"}}}), "entry")},
	{"name": "move_entry", "description": "Move an entry (with everything inside it) somewhere else – same nesting rules as add_entry.",
		"inputSchema": obj(map[string]any{"entry": ref, "to": ref}, "entry", "to")},
	{"name": "adjust_quantity", "description": "Add to or take from a counted entry's quantity (e.g. -2 when two batteries were used).",
		"inputSchema": obj(map[string]any{"entry": ref, "delta": integer}, "entry", "delta")},
	{"name": "add_code", "description": "Link an extra code (e.g. an existing barcode or a number on the box) to an entry, so scanning or searching it finds the entry.",
		"inputSchema": obj(map[string]any{"entry": ref, "code": str}, "entry", "code")},
	{"name": "delete_entry", "description": "Delete an empty entry (it must not contain anything). Ask the user first.",
		"inputSchema": obj(map[string]any{"entry": ref}, "entry")},
	{"name": "get_photos", "description": "The photos of an entry (small JPEGs), e.g. to see what a box contains.",
		"inputSchema": obj(map[string]any{"entry": ref, "limit": integer}, "entry")},
	{"name": "recent_changes", "description": "The latest changes in the inventory (added, moved, edited, deleted).",
		"inputSchema": obj(map[string]any{"limit": integer})},
}

// readTools are the tools a read-only API token may see and call; everything else changes the inventory.
var readTools = map[string]bool{
	"search_inventory": true, "get_entry": true, "list_children": true, "list_locations": true,
	"suggest_location": true, "get_photos": true, "recent_changes": true,
}

// toolsFor returns the tools a caller with this scope may use.
func toolsFor(scope string) []map[string]any {
	if scope == store.ScopeWrite {
		return tools
	}
	out := []map[string]any{}
	for _, t := range tools {
		if readTools[t["name"].(string)] {
			out = append(out, t)
		}
	}
	return out
}

func textResult(s string, isErr bool) map[string]any {
	return map[string]any{"content": []map[string]any{{"type": "text", "text": s}}, "isError": isErr}
}

func jsonResult(v any) map[string]any {
	b, _ := json.MarshalIndent(v, "", " ")
	return textResult(string(b), false)
}

func pathText(p []store.PathPart) string {
	parts := make([]string, 0, len(p))
	for _, x := range p {
		if x.Code != "" {
			parts = append(parts, fmt.Sprintf("%s (%s)", x.Name, x.Code))
		} else {
			parts = append(parts, x.Name)
		}
	}
	return strings.Join(parts, " › ")
}

type mcpSummary struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Code     string `json:"code,omitempty"`
	Category string `json:"category,omitempty"`
	Quantity *int64 `json:"quantity,omitempty"`
	Unit     string `json:"unit,omitempty"`
	Contains int    `json:"contains,omitempty"`
	Location string `json:"location,omitempty"`
	Photos   bool   `json:"has_photo,omitempty"`
	Fuzzy    bool   `json:"similar_spelling,omitempty"`
}

func summarize(x store.Summary) mcpSummary {
	return mcpSummary{ID: x.ID, Kind: x.Kind, Name: x.Name, Code: x.Code, Category: x.Category, Quantity: x.Quantity,
		Unit: x.Unit, Contains: x.Children, Location: pathText(x.Path), Photos: x.Thumb != ""}
}

type args map[string]any

func (a args) str(k string) (string, bool) {
	v, ok := a[k]
	if !ok || v == nil {
		return "", false
	}
	switch t := v.(type) {
	case string:
		return t, true
	case float64:
		return fmt.Sprint(int64(t)), true
	}
	return fmt.Sprint(v), true
}

func (a args) num(k string) (int64, bool) {
	switch t := a[k].(type) {
	case float64:
		return int64(t), true
	case string:
		var n int64
		_, err := fmt.Sscan(t, &n)
		return n, err == nil
	}
	return 0, false
}

func (a args) strs(k string) ([]string, bool) {
	raw, ok := a[k].([]any)
	if !ok {
		if s, ok := a[k].(string); ok { // "a, b"
			return strings.Split(s, ","), true
		}
		return nil, false
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		out = append(out, fmt.Sprint(v))
	}
	return out, true
}

func (a args) props() ([]store.Prop, bool) {
	switch t := a["properties"].(type) {
	case map[string]any:
		out := []store.Prop{}
		for k, v := range t {
			out = append(out, store.Prop{K: k, V: fmt.Sprint(v)})
		}
		return out, true
	case []any: // [{"k":..,"v":..}]
		out := []store.Prop{}
		for _, x := range t {
			if m, ok := x.(map[string]any); ok {
				out = append(out, store.Prop{K: fmt.Sprint(m["k"]), V: fmt.Sprint(m["v"])})
			}
		}
		return out, true
	}
	return nil, false
}

// resolve turns an id or a code into an entry id.
func (s *Server) resolve(a args, k string) (int64, error) {
	v, ok := a.str(k)
	if !ok || strings.TrimSpace(v) == "" {
		return 0, &store.UserError{Msg: k + " is required"}
	}
	v = strings.TrimSpace(v)
	if id, err := s.st.ByCode(v); err == nil {
		return id, nil
	}
	var id int64
	if _, err := fmt.Sscan(strings.TrimPrefix(v, "#"), &id); err == nil && id > 0 {
		if _, err := s.st.Get(id); err == nil {
			return id, nil
		}
	}
	return 0, &store.UserError{Msg: fmt.Sprintf("no entry with id or code %q", v)}
}

func (s *Server) runTool(name string, a args, who string) (map[string]any, error) {
	switch name {
	case "search_inventory":
		q, _ := a.str("query")
		kind, _ := a.str("kind")
		limit, _ := a.num("limit")
		hits, err := s.st.Search(q, kind, int(limit))
		if err != nil {
			return nil, err
		}
		out := make([]mcpSummary, 0, len(hits))
		for _, h := range hits {
			m := summarize(h.Summary)
			m.Fuzzy = h.Fuzzy
			out = append(out, m)
		}
		if len(out) == 0 {
			return textResult("nothing found for "+q, false), nil
		}
		return jsonResult(out), nil
	case "get_entry":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		f, err := s.st.GetFull(id)
		if err != nil {
			return nil, err
		}
		children := make([]mcpSummary, 0, len(f.Children))
		for _, c := range f.Children {
			children = append(children, summarize(c))
		}
		aliases := make([]string, 0, len(f.Aliases))
		for _, al := range f.Aliases {
			aliases = append(aliases, al.Code)
		}
		hist := f.History
		if len(hist) > 10 {
			hist = hist[:10]
		}
		props := map[string]string{}
		for _, p := range f.Props {
			props[p.K] = p.V
		}
		return jsonResult(map[string]any{"id": f.ID, "kind": f.Kind, "name": f.Name, "code": f.Code, "extra_codes": aliases,
			"location": pathText(f.Path), "category": f.Category, "tags": f.Tags, "quantity": f.Quantity, "unit": f.Unit,
			"description": f.Description, "properties": props, "notes": f.Notes, "photos": len(f.Photos),
			"contains": children, "history": hist}), nil
	case "list_children":
		var parent *int64
		if _, ok := a.str("entry"); ok {
			id, err := s.resolve(a, "entry")
			if err != nil {
				return nil, err
			}
			parent = &id
		}
		cs, err := s.st.Children(parent)
		if err != nil {
			return nil, err
		}
		out := make([]mcpSummary, 0, len(cs))
		for _, c := range cs {
			out = append(out, summarize(c))
		}
		return jsonResult(out), nil
	case "list_locations":
		var root int64
		if _, ok := a.str("below"); ok {
			id, err := s.resolve(a, "below")
			if err != nil {
				return nil, err
			}
			root = id
		}
		ls, err := s.st.Locations(root)
		if err != nil {
			return nil, err
		}
		type loc struct {
			mcpSummary
			Description string `json:"description,omitempty"`
			Items       int    `json:"things_inside"`
		}
		out := make([]loc, 0, len(ls))
		for _, l := range ls {
			out = append(out, loc{summarize(l.Summary), l.Description, l.Items})
		}
		return jsonResult(out), nil
	case "suggest_location":
		n, _ := a.str("name")
		c, _ := a.str("category")
		t, _ := a.strs("tags")
		sg, err := s.st.Suggest(n, c, t, 8)
		if err != nil {
			return nil, err
		}
		if len(sg) == 0 {
			return textResult("no similar things in the inventory yet – use list_locations and the descriptions to pick a place", false), nil
		}
		type sug struct {
			mcpSummary
			Description string   `json:"description,omitempty"`
			Similar     []string `json:"similar_things_there"`
		}
		out := make([]sug, 0, len(sg))
		for _, x := range sg {
			m := summarize(x.Summary)
			out = append(out, sug{m, x.Description, x.Similar})
		}
		return jsonResult(out), nil
	case "add_entry":
		var e store.NewEntry
		e.Kind, _ = a.str("kind")
		e.Name, _ = a.str("name")
		if _, ok := a.str("parent"); ok {
			id, err := s.resolve(a, "parent")
			if err != nil {
				return nil, err
			}
			e.ParentID = &id
		}
		e.Code, _ = a.str("code")
		e.Category, _ = a.str("category")
		e.Tags, _ = a.strs("tags")
		if q, ok := a.num("quantity"); ok {
			e.Quantity = &q
		}
		e.Unit, _ = a.str("unit")
		e.Description, _ = a.str("description")
		e.Notes, _ = a.str("notes")
		e.Props, _ = a.props()
		created, err := s.st.Create(e, who)
		if err != nil {
			return nil, err
		}
		p, _ := s.st.Path(created.ID)
		return jsonResult(map[string]any{"added": created.ID, "name": created.Name, "code": created.Code, "location": pathText(p)}), nil
	case "update_entry":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		var p store.Patch
		strField := func(k string) *string {
			if v, ok := a.str(k); ok {
				return &v
			}
			return nil
		}
		p.Name, p.Code, p.Category, p.Unit = strField("name"), strField("code"), strField("category"), strField("unit")
		p.Description, p.Notes, p.Kind = strField("description"), strField("notes"), strField("kind")
		if t, ok := a.strs("tags"); ok {
			p.Tags = &t
		}
		if q, ok := a.num("quantity"); ok {
			p.Quantity = &q
		}
		if pr, ok := a.props(); ok {
			p.Props = &pr
		}
		e, err := s.st.Update(id, p, who)
		if err != nil {
			return nil, err
		}
		return jsonResult(map[string]any{"updated": e.ID, "name": e.Name, "code": e.Code}), nil
	case "move_entry":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		to, err := s.resolve(a, "to")
		if err != nil {
			return nil, err
		}
		if _, err := s.st.Move(id, to, who); err != nil {
			return nil, err
		}
		p, _ := s.st.Path(id)
		e, _ := s.st.Get(id)
		return textResult(fmt.Sprintf("moved %q – now in %s", e.Name, pathText(p)), false), nil
	case "adjust_quantity":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		d, ok := a.num("delta")
		if !ok {
			return nil, &store.UserError{Msg: "delta is required"}
		}
		e, err := s.st.AdjustQuantity(id, d, who)
		if err != nil {
			return nil, err
		}
		return textResult(fmt.Sprintf("%s: %d %s left", e.Name, *e.Quantity, e.Unit), false), nil
	case "add_code":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		c, _ := a.str("code")
		if err := s.st.AddAlias(id, c, who); err != nil {
			return nil, err
		}
		return textResult("code linked", false), nil
	case "delete_entry":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		e, _ := s.st.Get(id)
		files, err := s.st.Delete(id, who)
		if err != nil {
			return nil, err
		}
		s.st.RemoveFiles(files)
		return textResult(fmt.Sprintf("deleted %q", e.Name), false), nil
	case "get_photos":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		limit, _ := a.num("limit")
		if limit <= 0 || limit > 6 {
			limit = 3
		}
		ps, err := s.st.Photos(id)
		if err != nil {
			return nil, err
		}
		if len(ps) == 0 {
			return textResult("no photos", false), nil
		}
		content := []map[string]any{}
		for i, p := range ps {
			if int64(i) >= limit {
				break
			}
			path, err := s.st.PhotoFile(p.Thumb)
			if err != nil {
				continue
			}
			b, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			content = append(content, map[string]any{"type": "image", "mimeType": "image/jpeg", "data": base64.StdEncoding.EncodeToString(b)})
		}
		content = append(content, map[string]any{"type": "text", "text": fmt.Sprintf("%d of %d photos", len(content), len(ps))})
		return map[string]any{"content": content, "isError": false}, nil
	case "recent_changes":
		limit, _ := a.num("limit")
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		h, err := s.st.History(0, int(limit))
		if err != nil {
			return nil, err
		}
		return jsonResult(h), nil
	}
	return textResult("unknown tool "+name, true), nil
}

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// caller is who calls the MCP endpoint and what they may do.
type caller struct {
	who   string // history actor
	scope string // store.ScopeRead or store.ScopeWrite
}

func (s *Server) rpc(m rpcMsg, c caller) map[string]any {
	who := c.who
	if len(m.ID) == 0 || string(m.ID) == "null" { // notification
		return nil
	}
	var res any
	switch m.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(m.Params, &p)
		v := protocolVersions[0]
		for _, x := range protocolVersions {
			if x == p.ProtocolVersion {
				v = x
			}
		}
		res = map[string]any{"protocolVersion": v, "capabilities": map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo": map[string]any{"name": "wohin", "title": s.cfg.Title, "version": s.cfg.Version}, "instructions": mcpInstructions}
	case "ping":
		res = map[string]any{}
	case "tools/list":
		res = map[string]any{"tools": toolsFor(c.scope)}
	case "tools/call":
		var p struct {
			Name      string `json:"name"`
			Arguments args   `json:"arguments"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32602, "message": "invalid params"}}
		}
		if p.Arguments == nil {
			p.Arguments = args{}
		}
		if c.scope != store.ScopeWrite && !readTools[p.Name] {
			res = textResult("this token is read-only – "+p.Name+" is not allowed", true)
			break
		}
		out, err := s.runTool(p.Name, p.Arguments, who)
		if err != nil {
			var ue *store.UserError
			switch {
			case errors.As(err, &ue):
				out = textResult(ue.Msg, true)
			case errors.Is(err, store.ErrNotFound):
				out = textResult("not found", true)
			default:
				s.log.Error("mcp tool failed", "tool", p.Name, "err", err)
				out = textResult("internal error", true)
			}
		}
		res = out
	default:
		return map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found: " + m.Method}}
	}
	return map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": res}
}

func (s *Server) mcp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var c caller
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		tok := strings.TrimSpace(auth[7:])
		if strings.HasPrefix(tok, store.APITokenPrefix) {
			if t, err := s.st.CheckAPIToken(tok); err == nil {
				c = caller{who: "token:" + t.Name, scope: t.Scope}
			}
		} else if cl, user, err := s.st.CheckAccess(tok); err == nil {
			c = caller{who: "mcp:" + cl.Name, scope: store.ScopeWrite}
			if user != "" && user != "local" {
				c.who += " (" + user + ")"
			}
		}
	}
	if c.who == "" {
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer resource_metadata="%s/.well-known/oauth-protected-resource", scope="%s"`, s.publicURL(r), scope))
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	trim := strings.TrimSpace(string(body))
	if strings.HasPrefix(trim, "[") {
		var batch []rpcMsg
		if err := json.Unmarshal(body, &batch); err != nil {
			writeJSON(w, 400, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
			return
		}
		var out []map[string]any
		for _, m := range batch {
			if res := s.rpc(m, c); res != nil {
				out = append(out, res)
			}
		}
		if len(out) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, 200, out)
		return
	}
	var m rpcMsg
	if err := json.Unmarshal(body, &m); err != nil {
		writeJSON(w, 400, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
		return
	}
	res := s.rpc(m, c)
	if res == nil {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeJSON(w, 200, res)
}

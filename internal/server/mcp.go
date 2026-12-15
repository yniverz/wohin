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
	"time"

	"github.com/yniverz/wohin/internal/store"
)

// MCP endpoint (Streamable HTTP, JSON responses only – no server-initiated messages needed).

var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

const mcpInstructions = `wohin is a personal inventory: everything the user owns and where it is. Entries form a tree:
sites (homes, offices) at the top, places inside them (rooms, shelves, compartments, drawers), boxes (containers that can
move with their content) and items (things). Nesting rules: places go directly into a site (never into another place); boxes into a
place or another box; items into a place or a box. Nothing goes into an item, and boxes/items only sit directly in a site that
is marked "direct" (itself one place, e.g. a car). Boxes and places often have a code
printed on a label (e.g. "W-0042" or a number the user wrote on the box) – codes work wherever an id is asked for.

Items and types: every item is an instance of a type ("Raspberry Pi 5"); the type holds name, category, tags,
description, unit, properties and ports, shared by all its items; each item has its own place, optional label
("home server"), quantity, code, notes, photos, status and loans. When adding an item, look for an existing type first
(search_types – it matches descriptions and typos too) and reuse it; only invent a new type name when nothing fits.
Changing shared fields (update_type, or those fields in update_entry) changes them for all items of the type.

Finding things: search_inventory (substring + typo tolerant), then get_entry for details, the full location path and
contents. To solve a problem ("I need an adapter from A to C"), search for the relevant parts (cables, adapters,
connectors), read their properties, and combine what exists; say exactly where each part is.

How things fit together: items can have ports – a standard (USB-C, HDMI, AA, E27, M4, GEKA …) plus a side: "plug"
(goes into something: male connector, external thread, a battery, a bit), "socket" (takes something: female connector,
internal thread, a battery compartment, a screw head) or "neutral" (genderless, fits the same neutral). A cable or
adapter is an item with two or more ports. find_connection searches chains of such items from the port the user has
to the port they need ("laptop USB-C socket" → "monitor HDMI socket"); what_fits lists what fits a port or an item
(batteries for a remote, bits for a screw). When adding cables, adapters, batteries, bulbs, screws etc., record their
ports (list_standards shows the known names; new names are learned). Check voltages, power, lengths etc. in the
properties yourself – the port model only knows standard and side.

In use, projects and loans: an item (or part of a counted item) can be "in use" – installed, running, used for
something – for a project or without one; it stays at its place. Projects are labels (name, description, active or
finished) that answer "what did I use for X" (get_project: what is used for it now and what was used before). One
project is built in and always there: "with me / on the go" – use it (project "me") when the user just takes something
along, instead of inventing a project. Items/boxes can be lent to other people (holder, quantity, due date); lending
to "me" is the same as taking it along (a use of the built-in project). Search results, get_entry and find_connection
show all this – still suggest such things when they are the only or best option, but say they are in use or lent.
Use set_in_use (with project), lend and return_item when the user tells you; list_loans / list_projects show what is out.

Accessories: an item can belong to another item (the label printer's USB cable, a camera's charger). Both stay
separate items with their own codes; the accessory is "attached" (with its main item: same place, moves along with it)
or "taken out" (still belongs to it, but lives elsewhere – get_entry of the main item lists it with its location, so
"the printer's cable is in box 12" is answerable). attach_accessory links (or puts back), take_out_accessory takes it
away (keep_link=false: it no longer belongs). Taking a main item along, using or lending it includes its attached
accessories (with_accessories=false: only the item itself); ending that use / returning that loan ends theirs too.
Attaching (or adding with goes_with) to a main item that is in use or lent joins that use/loan by default – ask the
user first and pass join_use / join_loan. Accessories can have accessories (printer ← power supply ← IEC cable, up to
5 levels, no loops); attached ones sit and move with the top item, taking out a middle one takes its attached ones
along, and taking along/using/lending includes the whole attached tree. When the user wants just the accessory: take it out to
another place (it still belongs) or disconnect it – there is no "taken out but nowhere"; moving it also takes it out.

Counted things (6 smart plugs in a box): move_quantity moves some of them elsewhere – they merge into a matching entry
there or become a new one; mark them in use in the same call when they get installed.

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
	"bulk":        map[string]any{"type": "boolean", "description": "items: loose stock (\"many\") – there are some, nobody counts (e.g. cinch cables in the cinch box). Never in use, lent or packed; a number ends it, bulk=false makes it a single thing again"},
	"unit":        map[string]any{"type": "string", "description": "unit of the quantity, e.g. pcs, m"},
	"description": map[string]any{"type": "string", "description": "for places/boxes: what belongs there (helps future placement)"},
	"notes":       str,
	"properties": map[string]any{"type": "object", "additionalProperties": str,
		"description": "free facts as key → value, e.g. {\"length\": \"2 m\", \"max power\": \"60 W\"}"},
	"direct": map[string]any{"type": "boolean", "description": "sites only: the site is itself one place (e.g. a car) – boxes and items go directly into it"},
	"ports": map[string]any{"type": "array", "description": "items only: how it connects/fits – replaces all ports. A USB-A to USB-C cable: [{standard: USB-A, side: plug}, {standard: USB-C, side: plug}]; a remote: [{standard: AA, side: socket, count: 2}]",
		"items": obj(map[string]any{"standard": str, "side": sideSchema, "count": integer, "label": str}, "standard", "side")},
}

var sideSchema = map[string]any{"type": "string", "enum": []string{"plug", "socket", "neutral"},
	"description": "plug = goes into something; socket = takes something; neutral = genderless"}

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
	{"name": "add_entry", "description": "Add a site, place, box or item. Everything except a site needs a parent: a place goes directly into a site, a box into a place or box, an item into a place or box. Items: give type (an existing type's id or name – reused – or a new name, then the shared fields describe the new type) and optionally label. Only after the user agreed to the place.",
		"inputSchema": obj(withFields(map[string]any{"kind": map[string]any{"type": "string", "enum": []string{"site", "place", "box", "item"}}, "parent": ref,
			"type":           map[string]any{"type": "string", "description": "items: type id or name (existing types are reused, new names create a type)"},
			"label":          map[string]any{"type": "string", "description": "items: what tells this one apart, e.g. \"home server\""},
			"in_use":         map[string]any{"type": "boolean", "description": "items: mark it in use right away (installed/running somewhere), like set_in_use"},
			"in_use_note":    map[string]any{"type": "string", "description": "items, with in_use: details"},
			"in_use_project": map[string]any{"type": "string", "description": "items, with in_use: project id or name (new names create one; \"me\" = with me / on the go)"},
			"goes_with":      map[string]any{"type": "string", "description": "items: the item it belongs to (id or code), e.g. the device a new cable belongs to – it is created attached to it, in its place (leave parent out)"},
			"join_use":       map[string]any{"type": "boolean", "description": "if the main item is in use: the accessory joins that use (default true – ask the user)"},
			"join_loan":      map[string]any{"type": "boolean", "description": "if the main item is lent: the accessory is lent along (default true – ask the user)"}}), "kind")},
	{"name": "update_entry", "description": "Change fields of an entry (only the given ones). For items, name/category/tags/description/unit/properties/ports belong to the type and change for all its items; label, quantity, code, notes are the item's own; type switches the item to another (or a new) type. properties replaces all properties; code \"\" removes the code.",
		"inputSchema": obj(withFields(map[string]any{"entry": ref, "kind": map[string]any{"type": "string", "enum": []string{"place", "box", "item"}},
			"type": map[string]any{"type": "string", "description": "items: switch to this type (id or name)"}, "label": str}), "entry")},
	{"name": "search_types", "description": "Find item types by name, category, tags, description, properties or ports (substrings, typos tolerated); empty query = most used. Shows how many items each type has and where.",
		"inputSchema": obj(map[string]any{"query": str, "limit": integer})},
	{"name": "get_type", "description": "One type with its shared fields and all its items (location, label, status).",
		"inputSchema": obj(map[string]any{"type": map[string]any{"type": "string", "description": "type id or name"}}, "type")},
	{"name": "update_type", "description": "Change shared fields of a type – for all its items (only the given ones).",
		"inputSchema": obj(map[string]any{"type": map[string]any{"type": "string", "description": "type id or name"}, "name": str, "category": str,
			"tags": map[string]any{"type": "array", "items": str}, "description": str, "unit": str,
			"properties": entryFields["properties"], "ports": entryFields["ports"]}, "type")},
	{"name": "move_entry", "description": "Move an entry (with everything inside it) somewhere else – same nesting rules as add_entry.",
		"inputSchema": obj(map[string]any{"entry": ref, "to": ref}, "entry", "to")},
	{"name": "attach_accessory", "description": "Make an item an accessory of another item (it belongs to / goes with it – e.g. a label printer's USB cable) and put it where that item is; also puts a taken-out accessory back. Both stay separate items. Accessories may have accessories (printer ← power supply ← IEC cable; up to 5 levels, no loops); the accessory's own attached ones come along. If the main item is in use or lent (get_entry shows it), ask the user whether the accessory joins that – join_use / join_loan, default yes.",
		"inputSchema": obj(map[string]any{"entry": ref, "to": map[string]any{"type": "string", "description": "the main item: id or code"},
			"join_use":  map[string]any{"type": "boolean", "description": "if the main item is in use: the accessory joins that use (default true – ask the user)"},
			"join_loan": map[string]any{"type": "boolean", "description": "if the main item is lent: the accessory is lent along (default true – ask the user)"}}, "entry", "to")},
	{"name": "take_out_accessory", "description": "Take an accessory away from its main item, e.g. when the user needs just the cable. Two choices: keep_link=true (default) = put it somewhere else but it still belongs to it (the main item shows where it is) – to is required and must be another place than the main item's; keep_link=false = disconnect it (standalone; stays where it is unless to is given). A use or loan it joined through the main item ends when it leaves it. move_entry on an attached accessory also takes it out.",
		"inputSchema": obj(map[string]any{"entry": ref, "to": map[string]any{"type": "string", "description": "place or box (id or code) – required with keep_link=true"}, "keep_link": map[string]any{"type": "boolean"}}, "entry")},
	{"name": "move_quantity", "description": "Move some pieces of a counted item to another place (e.g. 1 of the 6 smart plugs in a box gets installed in the living room). Only free pieces move (not in use / lent). At the target they join an entry of the same type with the same label (counted, not an accessory, no accessories) if there is one, otherwise a new entry of that type is created. in_use=true marks the moved pieces in use right away (project, note like set_in_use). If the source reaches 0, ask the user whether to delete it (delete_entry).",
		"inputSchema": obj(map[string]any{"entry": ref, "quantity": integer, "to": map[string]any{"type": "string", "description": "place or box (id or code)"},
			"in_use": map[string]any{"type": "boolean"}, "project": str, "note": str}, "entry", "quantity", "to")},
	{"name": "adjust_quantity", "description": "Add to or take from a counted entry's quantity (e.g. -2 when two batteries were used).",
		"inputSchema": obj(map[string]any{"entry": ref, "delta": integer}, "entry", "delta")},
	{"name": "add_code", "description": "Link an extra code (e.g. an existing barcode or a number on the box) to an entry, so scanning or searching it finds the entry.",
		"inputSchema": obj(map[string]any{"entry": ref, "code": str}, "entry", "code")},
	{"name": "delete_entry", "description": "Delete an empty entry (it must not contain anything). Ask the user first.",
		"inputSchema": obj(map[string]any{"entry": ref}, "entry")},
	{"name": "find_connection", "description": "Find chains of cables/adapters in the inventory that connect the port you have to the port you need, shortest first, preferring pieces at the given site. Example: laptop has a USB-C socket, monitor has an HDMI socket → from USB-C/socket to HDMI/socket.",
		"inputSchema": obj(map[string]any{"from_standard": str, "from_side": sideSchema, "to_standard": str, "to_side": sideSchema,
			"site": map[string]any{"type": "string", "description": "optional: id or code of the site where the user is (pieces there first)"}}, "from_standard", "from_side", "to_standard", "to_side")},
	{"name": "what_fits", "description": "What fits a port (standard + side) or every port of an entry: e.g. batteries for a device, a bit for a screw, a plug for a socket. One step only – use find_connection for chains.",
		"inputSchema": obj(map[string]any{"entry": ref, "standard": str, "side": sideSchema})},
	{"name": "list_standards", "description": "Known port standards (name, family, aliases, description – which end is which side, e.g. IEC C13 = cable end = plug, C14 = device inlet = socket), most used first. With query (matches names, aliases, families and descriptions): full entries. Without: the ones in use in full, the others only by name per family.",
		"inputSchema": obj(map[string]any{"query": str})},
	{"name": "set_in_use", "description": "Mark an item as in use – for a project (id or name; a new name creates the project; \"me\" = the built-in \"with me / on the go\") or without one – or no longer in use. Counted things can be used in parts (quantity; default: all that is available); several uses at once are fine. in_use=false ends all its uses, or only use_id. note: details.",
		"inputSchema": obj(map[string]any{"entry": ref, "in_use": map[string]any{"type": "boolean"}, "project": str, "quantity": integer, "note": str, "use_id": integer,
			"with_accessories": map[string]any{"type": "boolean", "description": "default true: attached accessories come along"}}, "entry", "in_use")},
	{"name": "list_projects", "description": "Projects (the built-in \"with me / on the go\" first, then active ones; finished ones with include_finished) with how many things are in use for each.",
		"inputSchema": obj(map[string]any{"include_finished": map[string]any{"type": "boolean"}})},
	{"name": "get_project", "description": "What is used for a project: the items in use for it now (with their places) and what was used for it before. project: id or name (\"me\" = with me / on the go).",
		"inputSchema": obj(map[string]any{"project": str}, "project")},
	{"name": "create_project", "description": "Create a project (a label for things in use).",
		"inputSchema": obj(map[string]any{"name": str, "description": str}, "name")},
	{"name": "update_project", "description": "Rename or describe a project, or set status active/finished (finishing here keeps its items in use – use finish_project to end them).",
		"inputSchema": obj(map[string]any{"project": str, "name": str, "description": str, "status": map[string]any{"type": "string", "enum": []string{"active", "finished"}}}, "project")},
	{"name": "finish_project", "description": "Finish a project; release_items=true also ends its uses (its items are no longer in use). It stays in the history. Ask the user whether the items go back to not in use.",
		"inputSchema": obj(map[string]any{"project": str, "release_items": map[string]any{"type": "boolean"}}, "project")},
	{"name": "lend", "description": "Record that an item or box is lent to someone (to: their name). to \"me\" = the user takes it along: recorded as in use for the built-in \"with me / on the go\" project. Counted things can be lent in parts (quantity; default: all that is available). due: optional return date YYYY-MM-DD.",
		"inputSchema": obj(map[string]any{"entry": ref, "to": str, "quantity": integer, "due": map[string]any{"type": "string", "description": "YYYY-MM-DD"}, "note": str,
			"with_accessories": map[string]any{"type": "boolean", "description": "default true: attached accessories go along"}}, "entry", "to")},
	{"name": "return_item", "description": "Mark a loan as returned: give the entry (if it has exactly one open loan) or the loan id from get_entry/list_loans.",
		"inputSchema": obj(map[string]any{"entry": ref, "loan_id": integer})},
	{"name": "list_loans", "description": "Everything that is lent out or checked out right now: holder, quantity, since, due date, overdue first.",
		"inputSchema": obj(map[string]any{})},
	{"name": "get_photos", "description": "The photos of an entry (small JPEGs), e.g. to see what a box contains.",
		"inputSchema": obj(map[string]any{"entry": ref, "limit": integer}, "entry")},
	{"name": "recent_changes", "description": "The latest changes in the inventory (added, moved, edited, deleted).",
		"inputSchema": obj(map[string]any{"limit": integer})},
}

// readTools are the tools a read-only API token may see and call; everything else changes the inventory.
var readTools = map[string]bool{
	"search_inventory": true, "get_entry": true, "list_children": true, "list_locations": true,
	"suggest_location": true, "get_photos": true, "recent_changes": true,
	"find_connection": true, "what_fits": true, "list_standards": true, "list_loans": true,
	"search_types": true, "get_type": true, "list_projects": true, "get_project": true,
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
	Label    string `json:"label,omitempty"`
	TypeID   int64  `json:"type_id,omitempty"`
	Code     string `json:"code,omitempty"`
	Category string `json:"category,omitempty"`
	Quantity *int64 `json:"quantity,omitempty"`
	Many     bool   `json:"many,omitempty"` // loose stock, not counted
	Unit     string `json:"unit,omitempty"`
	Contains int    `json:"contains,omitempty"`
	Location string `json:"location,omitempty"`
	Photos   bool   `json:"has_photo,omitempty"`
	Fuzzy    bool   `json:"similar_spelling,omitempty"`
	InUse    string `json:"in_use,omitempty"` // "yes" or what it is used for
	LentOut  string `json:"lent_out,omitempty"`
	Belongs  string `json:"belongs_to,omitempty"`  // an accessory: its main item, "(attached)" or "(taken out)"
	Accs     int    `json:"accessories,omitempty"` // a main item: how many accessories belong to it
}

func statusText(x store.Summary) (inUse, lent string) {
	if x.InUse {
		inUse = "yes"
		if x.UseNote != "" {
			inUse = x.UseNote
		}
	}
	if x.Lent > 0 {
		lent = "to " + x.LentTo
		if x.Quantity != nil {
			lent = fmt.Sprintf("%d %s", x.Lent, lent)
		}
		if x.Due != "" {
			lent += " until " + x.Due
		}
		if x.Overdue {
			lent += " (overdue)"
		}
	}
	return
}

func summarize(x store.Summary) mcpSummary {
	u, l := statusText(x)
	return mcpSummary{ID: x.ID, Kind: x.Kind, Name: x.Name, Label: x.Label, TypeID: x.TypeID, Code: x.Code, Category: x.Category, Quantity: x.Quantity, Many: x.Bulk,
		Unit: x.Unit, Contains: x.Children, Location: pathText(x.Path), Photos: x.Thumb != "", InUse: u, LentOut: l, Belongs: belongsText(x), Accs: x.Accs}
}

func belongsText(x store.Summary) string {
	if x.GoesWith == 0 {
		return ""
	}
	state := "taken out"
	if x.Attached {
		state = "attached"
	}
	return fmt.Sprintf("%s (#%d, %s)", x.MainName, x.GoesWith, state)
}

// accessoryList shows a main item's accessories: attached ones are with it, others with their own location.
func accessoryList(xs []store.Summary) []map[string]any {
	out := make([]map[string]any, 0, len(xs))
	for _, x := range xs {
		m := map[string]any{"id": x.ID, "name": x.Name, "code": x.Code, "attached": x.Attached, "depth": x.Depth}
		if x.Depth > 1 {
			m["belongs_to"] = x.MainName // nested: the accessory it belongs to
		}
		if !x.Attached {
			m["location"] = pathText(x.Path)
		}
		if u, l := statusText(x); u != "" || l != "" {
			m["in_use"], m["lent_out"] = u, l
		}
		out = append(out, m)
	}
	return out
}

func mainOf(f store.Full) any {
	if f.Main == nil {
		return nil
	}
	chain := make([]string, 0, len(f.Chain))
	for _, c := range f.Chain {
		chain = append(chain, c.Name)
	}
	return map[string]any{"id": f.Main.ID, "name": f.Main.Name, "code": f.Main.Code, "location": pathText(f.Main.Path), "attached": f.Attached,
		"chain": strings.Join(chain, " → ")}
}

func joinText(joined, skipped []string) string {
	t := ""
	if len(joined) > 0 {
		t += "; joined the main item's use/loan: " + strings.Join(joined, ", ")
	}
	if len(skipped) > 0 {
		t += "; could not join: " + strings.Join(skipped, "; ")
	}
	return t
}

func alongText(along, skipped []string) string {
	t := ""
	if len(along) > 0 {
		t += "; accessories along: " + strings.Join(along, ", ")
	}
	if len(skipped) > 0 {
		t += "; not along: " + strings.Join(skipped, "; ")
	}
	return t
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

func (a args) ports() ([]store.Port, bool) {
	raw, ok := a["ports"].([]any)
	if !ok {
		return nil, false
	}
	out := []store.Port{}
	for _, x := range raw {
		m, ok := x.(map[string]any)
		if !ok {
			continue
		}
		p := store.Port{Standard: fmt.Sprint(m["standard"]), Side: fmt.Sprint(m["side"])}
		if m["side"] == nil {
			p.Side = ""
		}
		if c, ok := m["count"].(float64); ok {
			p.Count = int(c)
		}
		if l, ok := m["label"].(string); ok {
			p.Label = l
		}
		out = append(out, p)
	}
	return out, true
}

type mcpSummaryFit struct {
	mcpSummary
	Port store.Port `json:"fitting_port"`
}

func fitList(fs []store.Fit) []mcpSummaryFit {
	out := make([]mcpSummaryFit, 0, len(fs))
	for _, f := range fs {
		out = append(out, mcpSummaryFit{summarize(f.Summary), f.Port})
	}
	return out
}

func loanList(ls []store.Loan) string {
	parts := make([]string, 0, len(ls))
	for _, l := range ls {
		t := fmt.Sprintf("%d (to %s", l.ID, l.Holder)
		if l.Quantity != nil {
			t += fmt.Sprintf(", %d", *l.Quantity)
		}
		parts = append(parts, t+")")
	}
	return strings.Join(parts, ", ")
}

func portText(p store.Port) string {
	t := p.Standard + " " + p.Side
	if p.Count > 1 {
		t += fmt.Sprintf(" ×%d", p.Count)
	}
	return t
}

// connectionsText renders chains for Claude: one numbered list per alternative.
func connectionsText(conns []store.Connection) string {
	var b strings.Builder
	for i, c := range conns {
		if len(c.Pieces) == 0 {
			return "the two ports fit directly – nothing needed in between"
		}
		fmt.Fprintf(&b, "Option %d (%d piece(s)", i+1, len(c.Pieces))
		if c.OffSite > 0 {
			fmt.Fprintf(&b, ", %d at another site", c.OffSite)
		}
		b.WriteString("):\n")
		for j, p := range c.Pieces {
			loc := pathText(p.Path)
			name := p.Name
			if p.Code != "" {
				name += " (" + p.Code + ")"
			}
			hint := ""
			if u, l := statusText(p.Summary); u != "" || l != "" {
				if u != "" {
					hint += " – IN USE (" + u + ")"
				}
				if l != "" {
					hint += " – LENT OUT " + l
				}
			}
			fmt.Fprintf(&b, "  %d. %s [id %d] – plug in via %s, continues as %s – in %s%s\n", j+1, name, p.ID, portText(p.In), portText(p.Out), loc, hint)
		}
	}
	return b.String()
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

// projectRef resolves a project by id or (normalised) name ("me"/"with me" = the built-in one).
func (s *Server) projectRef(v string) (int64, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	var id int64
	if _, err := fmt.Sscan(v, &id); err == nil && id > 0 && strings.Trim(v, "0123456789") == "" {
		if _, err := s.st.GetProject(id); err == nil {
			return id, true
		}
	}
	id, err := s.st.ProjectByName(v)
	return id, err == nil
}

// typeRef resolves a type by id or (normalised) name.
func (s *Server) typeRef(v string) (int64, bool) {
	v = strings.TrimSpace(v)
	var id int64
	if _, err := fmt.Sscan(v, &id); err == nil && id > 0 && strings.Trim(v, "0123456789") == "" {
		if _, err := s.st.GetType(id); err == nil {
			return id, true
		}
	}
	ts, err := s.st.Types(v, 50)
	if err != nil {
		return 0, false
	}
	for _, t := range ts {
		if store.NormalizeTypeName(t.Name) == store.NormalizeTypeName(v) {
			return t.ID, true
		}
	}
	return 0, false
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
	if strings.HasPrefix(name, "bag_") {
		return s.runBagTool(name, a, who)
	}
	if name == "photo_upload_link" {
		return s.mcpUploadLink(a, who)
	}
	if name == "merge_entry" {
		return s.mcpMerge(a, who)
	}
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
		return jsonResult(map[string]any{"id": f.ID, "kind": f.Kind, "name": f.Name, "type_id": f.TypeID, "label": f.Label, "code": f.Code, "extra_codes": aliases,
			"location": pathText(f.Path), "category": f.Category, "tags": f.Tags, "quantity": f.Quantity, "many": f.Bulk, "unit": f.Unit,
			"description": f.Description, "properties": props, "ports": f.Ports, "notes": f.Notes, "photos": len(f.Photos),
			"in_use": f.InUse, "in_use_note": f.UseNote, "uses": f.Uses, "open_loans": f.Loans,
			"contains": children, "accessories": accessoryList(f.Accs), "belongs_to": mainOf(f), "history": hist}), nil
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
		e.Label, _ = a.str("label")
		e.InUse, _ = a["in_use"].(bool)
		e.UseNote, _ = a.str("in_use_note")
		if pv, ok := a.str("in_use_project"); ok && strings.TrimSpace(pv) != "" {
			if pid, ok := s.projectRef(pv); ok {
				e.UseProjectID = &pid
			} else {
				e.UseProject = pv
			}
		}
		if tv, ok := a.str("type"); ok && strings.TrimSpace(tv) != "" {
			if tid, ok := s.typeRef(tv); ok {
				e.TypeID = &tid
			} else {
				e.Name = tv
			}
		}
		if _, ok := a.str("parent"); ok {
			id, err := s.resolve(a, "parent")
			if err != nil {
				return nil, err
			}
			e.ParentID = &id
		}
		if v, ok := a.str("goes_with"); ok && strings.TrimSpace(v) != "" {
			id, err := s.resolve(a, "goes_with")
			if err != nil {
				return nil, err
			}
			e.GoesWith = &id
		}
		e.Code, _ = a.str("code")
		e.Category, _ = a.str("category")
		e.Tags, _ = a.strs("tags")
		if q, ok := a.num("quantity"); ok {
			e.Quantity = &q
		}
		e.Bulk, _ = a["bulk"].(bool)
		e.Unit, _ = a.str("unit")
		e.Description, _ = a.str("description")
		e.Notes, _ = a.str("notes")
		e.Props, _ = a.props()
		e.Ports, _ = a.ports()
		e.Direct, _ = a["direct"].(bool)
		if v, ok := a["join_use"].(bool); ok {
			e.JoinUse = &v
		}
		if v, ok := a["join_loan"].(bool); ok {
			e.JoinLoan = &v
		}
		rep := &store.JoinReport{}
		e.Report = rep
		created, err := s.st.Create(e, who)
		if err != nil {
			return nil, err
		}
		p, _ := s.st.Path(created.ID)
		out := map[string]any{"added": created.ID, "name": created.Name, "code": created.Code, "location": pathText(p), "in_use": created.InUse}
		if created.GoesWith != nil {
			out["belongs_to"] = *created.GoesWith
			out["joined"], out["not_joined"] = rep.Joined, rep.Skipped
		}
		return jsonResult(out), nil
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
		p.Label = strField("label")
		if tv, ok := a.str("type"); ok && strings.TrimSpace(tv) != "" {
			if tid, ok := s.typeRef(tv); ok {
				p.TypeID = &tid
			} else {
				p.TypeName = &tv
			}
		}
		if t, ok := a.strs("tags"); ok {
			p.Tags = &t
		}
		if q, ok := a.num("quantity"); ok {
			p.Quantity = &q
		}
		if b, ok := a["bulk"].(bool); ok {
			p.Bulk = &b
		}
		if pr, ok := a.props(); ok {
			p.Props = &pr
		}
		if po, ok := a.ports(); ok {
			p.Ports = &po
		}
		if d, ok := a["direct"].(bool); ok {
			p.Direct = &d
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
	case "attach_accessory":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		to, err := s.resolve(a, "to")
		if err != nil {
			return nil, err
		}
		var j store.JoinOpts
		if v, ok := a["join_use"].(bool); ok {
			j.JoinUse = &v
		}
		if v, ok := a["join_loan"].(bool); ok {
			j.JoinLoan = &v
		}
		res, err := s.st.AttachJoin(id, to, j, who)
		if err != nil {
			return nil, err
		}
		m, _ := s.st.Get(to)
		p, _ := s.st.Path(id)
		return textResult(fmt.Sprintf("%q now belongs to %q and is with it in %s%s", res.Name, m.Name, pathText(p), joinText(res.Joined, res.Skipped)), false), nil
	case "take_out_accessory":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		var to *int64
		if v, ok := a.str("to"); ok && strings.TrimSpace(v) != "" {
			t, err := s.resolve(a, "to")
			if err != nil {
				return nil, err
			}
			to = &t
		}
		keep := true
		if k, ok := a["keep_link"].(bool); ok {
			keep = k
		}
		e, err := s.st.TakeOut(id, to, keep, who)
		if err != nil {
			return nil, err
		}
		p, _ := s.st.Path(id)
		if keep {
			return textResult(fmt.Sprintf("%q taken out – still belongs to its main item, now in %s", e.Name, pathText(p)), false), nil
		}
		return textResult(fmt.Sprintf("%q no longer belongs to another item – it is in %s", e.Name, pathText(p)), false), nil
	case "move_quantity":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		to, err := s.resolve(a, "to")
		if err != nil {
			return nil, err
		}
		q, ok := a.num("quantity")
		if !ok {
			return nil, &store.UserError{Msg: "quantity is required"}
		}
		req := store.MoveQtyRequest{Quantity: q, To: to}
		req.InUse, _ = a["in_use"].(bool)
		req.Note, _ = a.str("note")
		if pv, ok := a.str("project"); ok && strings.TrimSpace(pv) != "" {
			if pid, ok := s.projectRef(pv); ok {
				req.ProjectID = &pid
			} else {
				req.Project = pv
			}
		}
		res, err := s.st.MoveQuantity(id, req, who)
		if err != nil {
			return nil, err
		}
		tp, _ := s.st.Path(res.Target.ID)
		msg := fmt.Sprintf("moved %d of %q to %s – ", q, res.Source.Name, pathText(tp))
		if res.Merged {
			msg += fmt.Sprintf("added to the entry there (#%d, now %d)", res.Target.ID, *res.Target.Quantity)
		} else {
			msg += fmt.Sprintf("new entry #%d with %d", res.Target.ID, *res.Target.Quantity)
		}
		if res.Use != nil {
			msg += "; marked in use"
			if res.Use.Project != "" {
				msg += " for " + res.Use.Project
			}
		}
		msg += fmt.Sprintf("; %d left at the source (#%d)", *res.Source.Quantity, res.Source.ID)
		if res.SourceEmpty {
			msg += " – the source is empty now: ask the user whether to delete it"
		}
		return textResult(msg, false), nil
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
	case "find_connection":
		var site int64
		if _, ok := a.str("site"); ok {
			id, err := s.resolve(a, "site")
			if err != nil {
				return nil, err
			}
			site = id
		}
		fs, _ := a.str("from_standard")
		fd, _ := a.str("from_side")
		ts, _ := a.str("to_standard")
		td, _ := a.str("to_side")
		conns, err := s.st.FindConnection(store.Endpoint{Standard: fs, Side: fd}, store.Endpoint{Standard: ts, Side: td}, store.ConnectOptions{Site: site})
		if err != nil {
			return nil, err
		}
		if len(conns) == 0 {
			return textResult("no chain of items in the inventory connects these ports (up to 4 pieces)", false), nil
		}
		return textResult(connectionsText(conns), false), nil
	case "what_fits":
		if _, ok := a.str("entry"); ok {
			id, err := s.resolve(a, "entry")
			if err != nil {
				return nil, err
			}
			pf, err := s.st.FitsForEntry(id)
			if err != nil {
				return nil, err
			}
			if len(pf) == 0 {
				return textResult("this entry has no ports recorded", false), nil
			}
			type row struct {
				Port store.Port      `json:"port"`
				Fits []mcpSummaryFit `json:"fits"`
			}
			out := []row{}
			for _, x := range pf {
				out = append(out, row{x.Port, fitList(x.Fits)})
			}
			return jsonResult(out), nil
		}
		st, _ := a.str("standard")
		sd, _ := a.str("side")
		fs, err := s.st.FitsFor(store.Endpoint{Standard: st, Side: sd}, 0)
		if err != nil {
			return nil, err
		}
		return jsonResult(fitList(fs)), nil
	case "set_in_use":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		on, _ := a["in_use"].(bool)
		note, _ := a.str("note")
		pv, hasProject := a.str("project")
		q, hasQty := a.num("quantity")
		withAcc, hasWith := a["with_accessories"].(bool)
		if on && (hasProject && strings.TrimSpace(pv) != "" || hasQty || hasWith) {
			req := store.UseRequest{Note: note}
			if hasWith {
				req.WithAccessories = &withAcc
			}
			if pid, ok := s.projectRef(pv); ok {
				req.ProjectID = &pid
			} else {
				req.Project = pv
			}
			if hasQty {
				req.Quantity = &q
			}
			u, err := s.st.StartUse(id, req, who)
			if err != nil {
				return nil, err
			}
			msg := "now in use"
			if u.Project != "" {
				msg += " for " + u.Project
			}
			return textResult(fmt.Sprintf("%s (use_id %d)%s", msg, u.ID, alongText(u.Along, u.Skipped)), false), nil
		}
		if !on {
			if uid, ok := a.num("use_id"); ok && uid > 0 {
				if _, err := s.st.EndUse(uid, who); err != nil {
					return nil, err
				}
				return textResult("that use has ended", false), nil
			}
		}
		e, err := s.st.SetInUse(id, on, note, who)
		if err != nil {
			return nil, err
		}
		if e.InUse {
			return textResult(fmt.Sprintf("%q is now marked in use (attached accessories too, if any – see get_entry)", e.Name), false), nil
		}
		return textResult(fmt.Sprintf("%q is no longer in use", e.Name), false), nil
	case "lend":
		id, err := s.resolve(a, "entry")
		if err != nil {
			return nil, err
		}
		var req store.LendRequest
		req.Holder, _ = a.str("to")
		req.Due, _ = a.str("due")
		req.Note, _ = a.str("note")
		if q, ok := a.num("quantity"); ok {
			req.Quantity = &q
		}
		if w, ok := a["with_accessories"].(bool); ok {
			req.WithAccessories = &w
		}
		l, err := s.st.Lend(id, req, who)
		if err != nil {
			return nil, err
		}
		if l.UseID != 0 {
			return textResult(fmt.Sprintf("recorded as taken along – in use for the built-in \"with me\" project (use_id %d)%s", l.UseID, alongText(l.Along, l.Skipped)), false), nil
		}
		return jsonResult(map[string]any{"loan_id": l.ID, "to": l.Holder, "quantity": l.Quantity, "due": l.Due, "accessories_along": l.Along, "accessories_skipped": l.Skipped}), nil
	case "return_item":
		var loanID int64
		if n, ok := a.num("loan_id"); ok && n > 0 {
			loanID = n
		} else {
			id, err := s.resolve(a, "entry")
			if err != nil {
				return nil, err
			}
			ls, err := s.st.EntryLoans(id)
			if err != nil {
				return nil, err
			}
			switch len(ls) {
			case 0:
				return textResult("this entry is not lent out", true), nil
			case 1:
				loanID = ls[0].ID
			default:
				return textResult("several open loans – call again with loan_id: "+loanList(ls), true), nil
			}
		}
		l, err := s.st.ReturnLoan(loanID, who)
		if err != nil {
			return nil, err
		}
		return textResult(fmt.Sprintf("returned (from %s)", l.Holder), false), nil
	case "list_loans":
		ls, err := s.st.OpenLoans()
		if err != nil {
			return nil, err
		}
		if len(ls) == 0 {
			return textResult("nothing is lent out", false), nil
		}
		type row struct {
			LoanID   int64      `json:"loan_id"`
			Entry    mcpSummary `json:"entry"`
			To       string     `json:"to"`
			Quantity *int64     `json:"quantity,omitempty"`
			Since    string     `json:"since"`
			Due      string     `json:"due,omitempty"`
			Overdue  bool       `json:"overdue,omitempty"`
			Note     string     `json:"note,omitempty"`
		}
		out := []row{}
		for _, l := range ls {
			out = append(out, row{l.ID, summarize(*l.Entry), l.Holder, l.Quantity, time.Unix(l.Since, 0).Format("2006-01-02"), l.Due, l.Overdue, l.Note})
		}
		return jsonResult(out), nil
	case "search_types":
		q, _ := a.str("query")
		limit, _ := a.num("limit")
		ts, err := s.st.Types(q, int(limit))
		if err != nil {
			return nil, err
		}
		if len(ts) == 0 {
			return textResult("no type matches "+q, false), nil
		}
		type row struct {
			ID       int64    `json:"type_id"`
			Name     string   `json:"name"`
			Category string   `json:"category,omitempty"`
			Items    int      `json:"items"`
			Units    int64    `json:"units"`
			Where    []string `json:"where,omitempty"`
			Desc     string   `json:"description,omitempty"`
		}
		out := []row{}
		for _, t := range ts {
			out = append(out, row{t.ID, t.Name, t.Category, t.Instances, t.Units, t.Where, t.Description})
		}
		return jsonResult(out), nil
	case "get_type":
		tv, _ := a.str("type")
		tid, ok := s.typeRef(tv)
		if !ok {
			return nil, &store.UserError{Msg: fmt.Sprintf("no type %q", tv)}
		}
		t, err := s.st.GetType(tid)
		if err != nil {
			return nil, err
		}
		items := make([]mcpSummary, 0, len(t.Items))
		for _, x := range t.Items {
			items = append(items, summarize(x))
		}
		props := map[string]string{}
		for _, p := range t.Props {
			props[p.K] = p.V
		}
		return jsonResult(map[string]any{"type_id": t.ID, "name": t.Name, "category": t.Category, "tags": t.Tags, "description": t.Description,
			"unit": t.Unit, "properties": props, "ports": t.Ports, "items": items}), nil
	case "update_type":
		tv, _ := a.str("type")
		tid, ok := s.typeRef(tv)
		if !ok {
			return nil, &store.UserError{Msg: fmt.Sprintf("no type %q", tv)}
		}
		var in store.TypeInput
		strField := func(k string) *string {
			if v, ok := a.str(k); ok {
				return &v
			}
			return nil
		}
		in.Name, in.Category, in.Description, in.Unit = strField("name"), strField("category"), strField("description"), strField("unit")
		if t, ok := a.strs("tags"); ok {
			in.Tags = &t
		}
		if pr, ok := a.props(); ok {
			in.Props = &pr
		}
		if po, ok := a.ports(); ok {
			in.Ports = &po
		}
		t, err := s.st.UpdateType(tid, in)
		if err != nil {
			return nil, err
		}
		return textResult(fmt.Sprintf("type %q updated (for all its items)", t.Name), false), nil
	case "list_projects":
		all, _ := a["include_finished"].(bool)
		ps, err := s.st.Projects(all)
		if err != nil {
			return nil, err
		}
		return jsonResult(ps), nil
	case "get_project":
		pv, _ := a.str("project")
		pid, ok := s.projectRef(pv)
		if !ok {
			return nil, &store.UserError{Msg: fmt.Sprintf("no project %q", pv)}
		}
		p, err := s.st.GetProject(pid)
		if err != nil {
			return nil, err
		}
		type row struct {
			UseID    int64      `json:"use_id"`
			Item     mcpSummary `json:"item"`
			Quantity *int64     `json:"quantity,omitempty"`
			Since    string     `json:"since"`
			Ended    string     `json:"ended,omitempty"`
			Note     string     `json:"note,omitempty"`
		}
		conv := func(us []store.Use) []row {
			out := []row{}
			for _, u := range us {
				r := row{UseID: u.ID, Item: summarize(*u.Entry), Quantity: u.Quantity, Since: time.Unix(u.Since, 0).Format("2006-01-02"), Note: u.Note}
				if u.Ended != 0 {
					r.Ended = time.Unix(u.Ended, 0).Format("2006-01-02")
				}
				out = append(out, r)
			}
			return out
		}
		return jsonResult(map[string]any{"project_id": p.ID, "name": p.Name, "description": p.Description, "status": p.Status,
			"builtin": p.Builtin, "in_use_now": conv(p.Uses), "used_before": conv(p.Was)}), nil
	case "create_project":
		n, _ := a.str("name")
		d, _ := a.str("description")
		p, err := s.st.CreateProject(n, d)
		if err != nil {
			return nil, err
		}
		return jsonResult(map[string]any{"project_id": p.ID, "name": p.Name}), nil
	case "update_project":
		pv, _ := a.str("project")
		pid, ok := s.projectRef(pv)
		if !ok {
			return nil, &store.UserError{Msg: fmt.Sprintf("no project %q", pv)}
		}
		var pp store.ProjectPatch
		if v, ok := a.str("name"); ok {
			pp.Name = &v
		}
		if v, ok := a.str("description"); ok {
			pp.Description = &v
		}
		if v, ok := a.str("status"); ok {
			pp.Status = &v
		}
		p, err := s.st.UpdateProject(pid, pp)
		if err != nil {
			return nil, err
		}
		return textResult(fmt.Sprintf("project %q updated (%s)", p.Name, p.Status), false), nil
	case "finish_project":
		pv, _ := a.str("project")
		pid, ok := s.projectRef(pv)
		if !ok {
			return nil, &store.UserError{Msg: fmt.Sprintf("no project %q", pv)}
		}
		rel, _ := a["release_items"].(bool)
		p, err := s.st.FinishProject(pid, rel, who)
		if err != nil {
			return nil, err
		}
		msg := fmt.Sprintf("project %q finished", p.Name)
		if rel {
			msg += " – its items are no longer in use"
		}
		return textResult(msg, false), nil
	case "list_standards":
		q, _ := a.str("query")
		sts, err := s.st.Standards(q)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(q) != "" {
			return jsonResult(sts), nil
		}
		// the whole catalogue is hundreds of entries: used ones in full, the rest only by name per family
		used := []store.Standard{}
		known := map[string][]string{}
		for _, st := range sts {
			if st.Uses > 0 {
				used = append(used, st)
				continue
			}
			f := st.Family
			if f == "" {
				f = "-"
			}
			known[f] = append(known[f], st.Name)
		}
		return jsonResult(map[string]any{
			"used":           used,
			"known_unused":   known,
			"details_needed": "pass query (name, alias, family or a word from the description) for aliases and descriptions",
		}), nil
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
			"serverInfo": map[string]any{"name": "wohin", "title": s.cfg.Title, "version": s.cfg.Version}, "instructions": mcpInstructions + bagInstructions + stockInstructions}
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

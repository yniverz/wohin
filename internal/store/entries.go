package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Prop is one free property ("Länge" = "2 m"). A list keeps the user's order.
type Prop struct {
	K string `json:"k"`
	V string `json:"v"`
}

// Entry is a site, place, box or item.
type Entry struct {
	ID          int64    `json:"id"`
	Kind        string   `json:"kind"`
	ParentID    *int64   `json:"parent_id"`
	Name        string   `json:"name"`
	Code        string   `json:"code,omitempty"`
	Description string   `json:"description,omitempty"`
	Category    string   `json:"category,omitempty"`
	Tags        []string `json:"tags"`
	Quantity    *int64   `json:"quantity"` // nil = a single thing, not counted (or loose stock, see Bulk)
	Bulk        bool     `json:"bulk"`     // items: loose stock ("many") – there are some, nobody counts; never in use, lent or packed
	Unit        string   `json:"unit,omitempty"`
	Props       []Prop   `json:"props"`
	Notes       string   `json:"notes,omitempty"`
	Ports       []Port   `json:"ports"`           // only items; loaded by GetFull/Export, set by Create/Update
	TypeID      *int64   `json:"type_id"`         // items: their type (name, category, tags, description, unit, props, ports come from it)
	Label       string   `json:"label,omitempty"` // items: what tells this one apart ("home server", "#2")
	Direct      bool     `json:"direct"`          // sites only: the site is itself one place (a car) – boxes and items go directly in
	GoesWith    *int64   `json:"goes_with"`       // items: the item this one belongs to (an accessory)
	Attached    bool     `json:"attached"`        // accessories: with their main item right now (else taken out)
	InUse       bool     `json:"in_use"`
	UseNote     string   `json:"in_use_note,omitempty"`
	UseSince    int64    `json:"in_use_since,omitempty"`
	Created     int64    `json:"created"`
	Updated     int64    `json:"updated"`
}

// PathPart is one step of an entry's location.
type PathPart struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Code string `json:"code,omitempty"`
}

// Summary is an entry as shown in lists.
type Summary struct {
	ID       int64      `json:"id"`
	Kind     string     `json:"kind"`
	Name     string     `json:"name"`
	Code     string     `json:"code,omitempty"`
	Category string     `json:"category,omitempty"`
	Quantity *int64     `json:"quantity"`
	Bulk     bool       `json:"bulk,omitempty"` // loose stock ("many")
	Unit     string     `json:"unit,omitempty"`
	Children int        `json:"children"`
	Thumb    string     `json:"thumb,omitempty"` // file of the first photo's thumbnail
	Path     []PathPart `json:"path,omitempty"`  // ancestors, top first (not including the entry)
	Label    string     `json:"label,omitempty"`
	TypeID   int64      `json:"type_id,omitempty"`
	Direct   bool       `json:"direct,omitempty"` // a site that is itself a place
	InUse    bool       `json:"in_use,omitempty"`
	UseNote  string     `json:"in_use_note,omitempty"`
	Lent     int64      `json:"lent,omitempty"`    // units out on open loans (1 for a single thing)
	Used     int64      `json:"used,omitempty"`    // units in use (1 for a single thing)
	LentTo   string     `json:"lent_to,omitempty"` // holder of the oldest open loan
	Due      string     `json:"due,omitempty"`     // earliest due date of the open loans (YYYY-MM-DD)
	Overdue  bool       `json:"overdue,omitempty"`
	GoesWith int64      `json:"goes_with,omitempty"`      // an accessory: the item it belongs to
	MainName string     `json:"goes_with_name,omitempty"` // … and its name
	Attached bool       `json:"attached,omitempty"`       // … and it is with it right now
	Accs     int        `json:"accessories,omitempty"`    // a main item: how many accessories belong to it
	Depth    int        `json:"depth,omitempty"`          // in an accessory tree: 1 = belongs directly to the item
}

// Alias is an extra code (e.g. an existing barcode) that points to an entry.
type Alias struct {
	Code    string `json:"code"`
	Created int64  `json:"created"`
}

// Photo of an entry.
type Photo struct {
	ID     int64  `json:"id"`
	File   string `json:"file"`
	Thumb  string `json:"thumb"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// Event is a history line.
type Event struct {
	ID        int64  `json:"id"`
	EntryID   int64  `json:"entry_id"`
	EntryName string `json:"entry_name"`
	At        int64  `json:"at"`
	Action    string `json:"action"` // created, edited, moved, quantity, deleted, photo, code
	Detail    string `json:"detail,omitempty"`
	Actor     string `json:"actor,omitempty"`
}

// Full is an entry with everything around it.
type Full struct {
	Entry
	Path     []PathPart `json:"path"`
	Children []Summary  `json:"children"`
	Photos   []Photo    `json:"photos"`
	Uses     []Use      `json:"uses"`  // open uses (in use, per project)
	Loans    []Loan     `json:"loans"` // open loans
	Aliases  []Alias    `json:"aliases"`
	History  []Event    `json:"history"`
	Accs     []Summary  `json:"accessories"`             // items: what belongs to it (attached ones first, others with their path)
	Main     *Summary   `json:"belongs_to,omitempty"`    // accessories: the item it belongs to (with its path)
	Chain    []PathPart `json:"belongs_chain,omitempty"` // accessories: every item above it, direct main item first
	IsBag    bool       `json:"is_bag,omitempty"`        // this is the bag
	InBag    bool       `json:"in_bag,omitempty"`        // it lies in the bag …
	BagFrom  []PathPart `json:"bag_from,omitempty"`      // … and came from there (the place itself last)
}

const entryCols = `id, kind, parent_id, name, code, description, category, tags, quantity, unit, props, notes, created, updated, in_use, in_use_note, in_use_since, direct, type_id, label, goes_with, attached, bulk`

func scanEntry(sc interface{ Scan(...any) error }) (Entry, error) {
	var e Entry
	var parent, qty sql.NullInt64
	var code sql.NullString
	var tags, props string
	var inUse, direct int
	var since, typeID, goesWith sql.NullInt64
	var attached, bulk int
	err := sc.Scan(&e.ID, &e.Kind, &parent, &e.Name, &code, &e.Description, &e.Category, &tags, &qty, &e.Unit, &props,
		&e.Notes, &e.Created, &e.Updated, &inUse, &e.UseNote, &since, &direct, &typeID, &e.Label, &goesWith, &attached, &bulk)
	e.InUse, e.UseSince, e.Direct, e.Attached, e.Bulk = inUse == 1, since.Int64, direct == 1, attached == 1, bulk == 1
	if goesWith.Valid {
		g := goesWith.Int64
		e.GoesWith = &g
	}
	if typeID.Valid {
		t := typeID.Int64
		e.TypeID = &t
	}
	if err != nil {
		return e, err
	}
	if parent.Valid {
		p := parent.Int64
		e.ParentID = &p
	}
	if qty.Valid {
		q := qty.Int64
		e.Quantity = &q
	}
	e.Code = code.String
	_ = json.Unmarshal([]byte(tags), &e.Tags)
	_ = json.Unmarshal([]byte(props), &e.Props)
	if e.Tags == nil {
		e.Tags = []string{}
	}
	if e.Props == nil {
		e.Props = []Prop{}
	}
	return e, nil
}

func getEntry(q queryer, id int64) (Entry, error) {
	e, err := scanEntry(q.QueryRow(`SELECT `+entryCols+` FROM entries WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	if err != nil {
		return e, err
	}
	return e, overlayType(q, &e)
}

// overlayType fills an item's shared fields from its type.
func overlayType(q queryer, e *Entry) error {
	if e.Kind != KindItem || e.TypeID == nil {
		return nil
	}
	t, err := getType(q, *e.TypeID)
	if err != nil {
		return err
	}
	e.Name, e.Category, e.Tags, e.Description, e.Unit, e.Props, e.Ports = t.Name, t.Category, t.Tags, t.Description, t.Unit, t.Props, t.Ports
	return nil
}

// Get returns one entry.
func (s *Store) Get(id int64) (Entry, error) { return getEntry(s.db, id) }

// CleanTags trims, drops empties and duplicates (case-insensitive), keeps order.
func CleanTags(in []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.Join(strings.Fields(strings.TrimPrefix(strings.TrimSpace(t), "#")), " ")
		if t == "" || utf8.RuneCountInString(t) > 40 {
			continue
		}
		k := strings.ToLower(t)
		if !seen[k] {
			seen[k] = true
			out = append(out, t)
		}
	}
	if len(out) > 30 {
		out = out[:30]
	}
	return out
}

func cleanProps(in []Prop) []Prop {
	out := []Prop{}
	for _, p := range in {
		p.K, p.V = strings.TrimSpace(p.K), strings.TrimSpace(p.V)
		if p.K == "" && p.V == "" {
			continue
		}
		if utf8.RuneCountInString(p.K) > 60 || utf8.RuneCountInString(p.V) > 500 {
			continue
		}
		out = append(out, p)
	}
	if len(out) > 50 {
		out = out[:50]
	}
	return out
}

func limitText(field, s string, max int) error {
	if utf8.RuneCountInString(s) > max {
		return userErr("%s is longer than %d characters", field, max)
	}
	return nil
}

func (e *Entry) clean() error {
	e.Name = strings.TrimSpace(e.Name)
	e.Description = strings.TrimSpace(e.Description)
	e.Category = strings.Join(strings.Fields(e.Category), " ")
	e.Unit = strings.TrimSpace(e.Unit)
	e.Notes = strings.TrimSpace(e.Notes)
	e.Tags = CleanTags(e.Tags)
	e.Props = cleanProps(e.Props)
	if e.Name == "" && !(e.Kind == KindItem && e.TypeID != nil) {
		return userErr("name is empty")
	}
	e.Label = strings.Join(strings.Fields(e.Label), " ")
	if err := limitText("label", e.Label, 80); err != nil {
		return err
	}
	for _, c := range []struct {
		f, v string
		max  int
	}{{"name", e.Name, 200}, {"description", e.Description, 4000}, {"category", e.Category, 80}, {"unit", e.Unit, 20}, {"notes", e.Notes, 10000}} {
		if err := limitText(c.f, c.v, c.max); err != nil {
			return err
		}
	}
	if e.Quantity != nil && (*e.Quantity < 0 || *e.Quantity > 1e9) {
		return userErr("quantity must be between 0 and 1000000000")
	}
	if e.Kind == KindSite || e.Kind == KindPlace {
		e.Quantity, e.Unit = nil, ""
	}
	if e.Kind != KindItem {
		e.Bulk = false
	}
	if e.Bulk {
		e.Quantity = nil // "many" is not a number
	}
	return nil
}

// Nesting rules: a site is the top; places go directly into sites; boxes into places or other boxes; items into
// places or boxes. Nothing goes into an item, and boxes and items never sit directly in a site.
var allowedParents = map[string][]string{
	KindPlace: {KindSite},
	KindBox:   {KindPlace, KindBox},
	KindItem:  {KindPlace, KindBox},
}

// AllowedIn reports whether an entry of kind child may be placed directly inside one of kind parent. A site marked
// "direct" (itself one place, e.g. a car) also takes boxes and items.
func AllowedIn(child, parent string, parentDirect ...bool) bool {
	if parent == KindSite && len(parentDirect) > 0 && parentDirect[0] && (child == KindBox || child == KindItem) {
		return true
	}
	for _, k := range allowedParents[child] {
		if k == parent {
			return true
		}
	}
	return false
}

var kindNames = map[string]string{KindSite: "a site", KindPlace: "a place", KindBox: "a box", KindItem: "an item"}

func placementRule(kind string) string {
	switch kind {
	case KindPlace:
		return "a place goes directly into a site"
	case KindBox:
		return "a box goes into a place or another box"
	default:
		return "an item goes into a place or a box"
	}
}

// checkParent validates where an entry of kind may live.
func checkParent(q queryer, kind string, parent *int64) error {
	if kind == KindSite {
		if parent != nil {
			return userErr("a site is always at the top")
		}
		return nil
	}
	if parent == nil {
		return userErr("everything except a site needs a parent – %s", placementRule(kind))
	}
	p, err := getEntry(q, *parent)
	if errors.Is(err, ErrNotFound) {
		return userErr("parent %d does not exist", *parent)
	}
	if err != nil {
		return err
	}
	if !AllowedIn(kind, p.Kind, p.Direct) {
		hint := ""
		if p.Kind == KindSite && (kind == KindBox || kind == KindItem) {
			hint = ", or mark the site as itself a place (e.g. a car)"
		}
		return userErr("%s cannot be directly inside %s (%q) – %s%s", kindNames[kind], kindNames[p.Kind], p.Name, placementRule(kind), hint)
	}
	return nil
}

// checkChildren validates that everything inside an entry may stay there if the entry becomes kind.
func checkChildren(q queryer, id int64, kind string) error {
	rows, err := q.Query(`SELECT kind, name FROM entries WHERE parent_id = ?`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var ck, cn string
		if err := rows.Scan(&ck, &cn); err != nil {
			return err
		}
		if !AllowedIn(ck, kind) {
			return userErr("cannot become %s: it contains %s (%q) – %s", kindNames[kind], kindNames[ck], cn, placementRule(ck))
		}
	}
	return rows.Err()
}

func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func nullInt(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// refreshFTS rewrites the search row of an entry.
func refreshFTS(q queryer, id int64) error {
	e, err := getEntry(q, id)
	if err != nil {
		return err
	}
	codes := []string{e.Code}
	rows, err := q.Query(`SELECT code FROM aliases WHERE entry_id = ?`, id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err == nil {
			codes = append(codes, c)
		}
	}
	rows.Close()
	props := make([]string, 0, len(e.Props))
	for _, p := range e.Props {
		props = append(props, p.K+" "+p.V)
	}
	if ports, err := loadPorts(q, id); err == nil {
		for _, p := range ports {
			props = append(props, p.Standard+" "+p.Side+" "+p.Label)
		}
	}
	if e.GoesWith != nil { // an accessory is found by its main items' names too (all the way up)
		chain, _ := mainChain(q, id)
		for _, c := range chain {
			var mn string
			if q.QueryRow(`SELECT name || ' ' || label FROM entries WHERE id = ?`, c).Scan(&mn) == nil {
				props = append(props, mn)
			}
		}
	}
	if _, err := q.Exec(`DELETE FROM entries_fts WHERE rowid = ?`, id); err != nil {
		return err
	}
	_, err = q.Exec(`INSERT INTO entries_fts(rowid, name, code, category, tags, description, notes, props) VALUES (?,?,?,?,?,?,?,?)`,
		id, strings.TrimSpace(e.Name+" "+e.Label), strings.Join(codes, " "), e.Category, strings.Join(e.Tags, " "), e.Description, e.Notes, strings.Join(props, "\n"))
	return err
}

func addEvent(q queryer, at int64, id int64, name, action, detail, actor string) error {
	_, err := q.Exec(`INSERT INTO history(entry_id, entry_name, at, action, detail, actor) VALUES (?,?,?,?,?,?)`,
		id, name, at, action, detail, actor)
	return err
}

// NewEntry is what Create takes. AutoCode gives the entry the next automatic code when Code is empty
// (boxes get one by default).
type NewEntry struct {
	Entry
	AutoCode     *bool       `json:"auto_code"`
	UseProjectID *int64      `json:"in_use_project_id"` // with in_use: the project (id) …
	UseProject   string      `json:"in_use_project"`    // … or its name (new names create one; "me" = the built-in one)
	JoinOpts                 // with goes_with: join the main item's use / loan (default yes)
	Report       *JoinReport `json:"-"` // optional: filled with what the new accessory joined
}

// JoinReport says what a new accessory joined of its main item's use/loan.
type JoinReport struct {
	Joined  []string `json:"joined,omitempty"`
	Skipped []string `json:"skipped,omitempty"`
}

// Create adds an entry.
func (s *Store) Create(n NewEntry, actor string) (Entry, error) {
	e := n.Entry
	if !ValidKind(e.Kind) {
		return e, userErr("unknown kind %q (site, place, box, item)", e.Kind)
	}
	if err := e.clean(); err != nil {
		return e, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return e, err
	}
	defer tx.Rollback()
	// created as an accessory of another item: it goes where that item is (attached)
	var main Entry
	if e.GoesWith != nil {
		if e.Kind != KindItem {
			return e, userErr("only items can belong to items (a box holds things instead)")
		}
		if main, err = getEntry(tx, *e.GoesWith); errors.Is(err, ErrNotFound) {
			return e, userErr("entry %d does not exist", *e.GoesWith)
		} else if err != nil {
			return e, err
		}
		if main.Kind != KindItem {
			return e, userErr("%q is not an item – only items have accessories", main.Name)
		}
		if err := checkAccessoryPlace(tx, 0, main.ID, e.Name, main.Name); err != nil {
			return e, err
		}
		if e.ParentID != nil && main.ParentID != nil && *e.ParentID != *main.ParentID {
			return e, userErr("an accessory goes where its main item is (%s) – leave the place out", describe(tx, *main.ParentID))
		}
		e.ParentID, e.Attached = main.ParentID, true
	} else {
		e.Attached = false
	}
	if err := checkParent(tx, e.Kind, e.ParentID); err != nil {
		return e, err
	}
	auto := e.Kind == KindBox
	if n.AutoCode != nil {
		auto = *n.AutoCode
	}
	if strings.TrimSpace(e.Code) != "" {
		if err := ValidateCode(e.Code); err != nil {
			return e, err
		}
		e.Code = strings.Join(strings.Fields(e.Code), " ")
		if owner, err := codeOwner(tx, NormalizeCode(e.Code)); err != nil {
			return e, err
		} else if owner != 0 {
			return e, userErr("code %q is already used by entry %d", e.Code, owner)
		}
	} else if auto {
		if e.Code, err = s.nextCode(tx); err != nil {
			return e, err
		}
	} else {
		e.Code = ""
	}
	now := s.unix()
	e.Created, e.Updated = now, now
	if e.Kind != KindSite {
		e.Direct = false
	}
	// items are instances of a type: an existing one (type_id) or the one with this name (created when new)
	tags, desc, props := jsonText(e.Tags), e.Description, jsonText(e.Props)
	var typeID any
	if e.Kind == KindItem {
		var tid int64
		if e.TypeID != nil && *e.TypeID > 0 {
			if _, err := getType(tx, *e.TypeID); err != nil {
				return e, userErr("type %d does not exist", *e.TypeID)
			}
			tid = *e.TypeID
		} else {
			in := TypeInput{Name: &e.Name, Category: &e.Category, Tags: &e.Tags, Description: &e.Description, Unit: &e.Unit, Props: &e.Props}
			if len(e.Ports) > 0 {
				in.Ports = &e.Ports
			}
			if tid, _, err = s.findOrCreateType(tx, in); err != nil {
				return e, err
			}
		}
		e.TypeID, typeID = &tid, tid
		if err := overlayType(tx, &e); err != nil {
			return e, err
		}
		tags, desc, props = "[]", "", "[]" // shared fields live on the type
	} else {
		if len(e.Ports) > 0 {
			return e, userErr("only items have ports")
		}
		if e.InUse {
			return e, userErr("only items can be in use")
		}
		e.TypeID, e.Label, e.Ports = nil, "", []Port{}
	}
	if e.Bulk && (e.GoesWith != nil || e.InUse) {
		return e, userErr("loose stock (\"many\") cannot belong to an item or be in use – add one single piece for that")
	}
	res, err := tx.Exec(`INSERT INTO entries(kind, parent_id, name, code, code_norm, description, category, tags, quantity, unit, props, notes, created, updated, direct, type_id, label, goes_with, attached, bulk)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		e.Kind, nullInt(e.ParentID), e.Name, nullStr(e.Code), nullStr(NormalizeCode(e.Code)), desc, e.Category,
		tags, nullInt(e.Quantity), e.Unit, props, e.Notes, now, now, boolInt(e.Direct), typeID, e.Label, nullInt(e.GoesWith), boolInt(e.Attached), boolInt(e.Bulk))
	if err != nil {
		return e, err
	}
	e.ID, _ = res.LastInsertId()
	if err := refreshFTS(tx, e.ID); err != nil {
		return e, err
	}
	detail := ""
	if e.ParentID != nil {
		detail = "in " + describe(tx, *e.ParentID)
	}
	if e.GoesWith != nil {
		detail += " (belongs to " + describe(tx, *e.GoesWith) + ")"
	}
	if err := addEvent(tx, now, e.ID, e.Name, "created", detail, actor); err != nil {
		return e, err
	}
	if e.GoesWith != nil {
		if err := addEvent(tx, now, main.ID, main.Name, "accessory", "+ "+e.Name, actor); err != nil {
			return e, err
		}
	}
	// "in use" right away (same as StartUse afterwards), optionally for a project
	if e.InUse {
		u, err := s.startUse(tx, e.ID, UseRequest{ProjectID: n.UseProjectID, Project: n.UseProject, Note: e.UseNote}, actor)
		if err != nil {
			return e, err
		}
		e.UseNote, e.UseSince = u.Note, u.Since
	}
	if e.GoesWith != nil {
		joined, skipped, err := s.joinMain(tx, e.ID, main.ID, n.JoinOpts, actor)
		if err != nil {
			return e, err
		}
		if n.Report != nil {
			n.Report.Joined, n.Report.Skipped = joined, skipped
		}
		if len(joined) > 0 {
			if e, err = getEntry(tx, e.ID); err != nil {
				return e, err
			}
		}
	}
	return e, tx.Commit()
}

// describe names an entry for history lines: "Box K3 (W-0003)".
func describe(q queryer, id int64) string {
	e, err := getEntry(q, id)
	if err != nil {
		return fmt.Sprintf("#%d", id)
	}
	if e.Code != "" {
		return fmt.Sprintf("%s (%s)", e.Name, e.Code)
	}
	return e.Name
}

// Patch changes fields of an entry; nil = keep.
type Patch struct {
	Name        *string   `json:"name"`
	Code        *string   `json:"code"` // "" removes the code
	Description *string   `json:"description"`
	Category    *string   `json:"category"`
	Tags        *[]string `json:"tags"`
	Quantity    *int64    `json:"quantity"`
	Counted     *bool     `json:"counted"` // false = not counted (quantity becomes null)
	Bulk        *bool     `json:"bulk"`    // items: true = loose stock ("many", no number); false = back to a single thing / counted
	Unit        *string   `json:"unit"`
	Props       *[]Prop   `json:"props"`
	Notes       *string   `json:"notes"`
	Kind        *string   `json:"kind"`      // box <-> item <-> place (not to/from site)
	AutoCode    bool      `json:"auto_code"` // give it the next automatic code (when it has none)
	Ports       *[]Port   `json:"ports"`     // replaces all ports (items only)
	Direct      *bool     `json:"direct"`    // sites only: itself a place
	Label       *string   `json:"label"`     // items only
	TypeID      *int64    `json:"type_id"`   // items: switch to another type
	TypeName    *string   `json:"type_name"` // items: switch to the type with this name (created when new)
}

// Update applies a patch.
func (s *Store) Update(id int64, p Patch, actor string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()
	e, err := getEntry(tx, id)
	if err != nil {
		return e, err
	}
	old := e
	var changed []string
	if bag, err := bagID(tx); err != nil {
		return e, err
	} else if bag == id && ((p.Direct != nil && !*p.Direct) || (p.Kind != nil && *p.Kind != KindSite)) {
		return e, userErr("the bag stays a site that is itself a place – only its name and notes can change")
	}
	if e.Kind == KindItem && e.TypeID != nil && (p.Kind == nil || *p.Kind == KindItem) {
		// switch to another type
		if p.TypeID != nil && *p.TypeID != *e.TypeID {
			if _, err := getType(tx, *p.TypeID); err != nil {
				return e, userErr("type %d does not exist", *p.TypeID)
			}
			t := *p.TypeID
			e.TypeID = &t
			changed = append(changed, "type")
		} else if p.TypeName != nil && NormalizeTypeName(*p.TypeName) != NormalizeTypeName(e.Name) {
			tid, _, err := s.findOrCreateType(tx, TypeInput{Name: p.TypeName})
			if err != nil {
				return e, err
			}
			e.TypeID = &tid
			changed = append(changed, "type")
		}
		// shared fields are edited on the type – for all its items
		tin := TypeInput{Name: p.Name, Category: p.Category, Tags: p.Tags, Description: p.Description, Unit: p.Unit, Props: p.Props, Ports: p.Ports}
		if tin.Name != nil || tin.Category != nil || tin.Tags != nil || tin.Description != nil || tin.Unit != nil || tin.Props != nil || tin.Ports != nil {
			ch, err := s.updateType(tx, *e.TypeID, tin)
			if err != nil {
				return e, err
			}
			if ch {
				changed = append(changed, "type details")
			}
		}
		if p.Label != nil && strings.Join(strings.Fields(*p.Label), " ") != e.Label {
			e.Label = *p.Label
			changed = append(changed, "label")
		}
		if err := overlayType(tx, &e); err != nil {
			return e, err
		}
		p.Name, p.Category, p.Tags, p.Description, p.Unit, p.Props, p.Ports = nil, nil, nil, nil, nil, nil, nil
	}
	set := func(name string, dst *string, v *string) {
		if v != nil && strings.TrimSpace(*v) != *dst {
			*dst = *v
			changed = append(changed, name)
		}
	}
	set("name", &e.Name, p.Name)
	set("description", &e.Description, p.Description)
	set("category", &e.Category, p.Category)
	set("unit", &e.Unit, p.Unit)
	set("notes", &e.Notes, p.Notes)
	if p.Tags != nil {
		e.Tags = *p.Tags
		changed = append(changed, "tags")
	}
	if p.Props != nil {
		e.Props = *p.Props
		changed = append(changed, "properties")
	}
	wasBulk := e.Bulk
	if p.Bulk != nil && *p.Bulk && !e.Bulk {
		if e.Kind != KindItem && (p.Kind == nil || *p.Kind != KindItem) {
			return e, userErr("only items can be loose stock (\"many\")")
		}
		if e.GoesWith != nil {
			return e, userErr("%q belongs to an item – loose stock (\"many\") is for loose things only", e.Name)
		}
		if busy, err := busyText(tx, e); err != nil {
			return e, err
		} else if busy != "" {
			return e, userErr("%q: %s – end that first, loose stock is not tracked", e.Name, busy)
		}
		var accs int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM entries WHERE goes_with = ?`, id).Scan(&accs); err != nil {
			return e, err
		}
		if accs > 0 {
			return e, userErr("%q has accessories – loose stock (\"many\") cannot", e.Name)
		}
		e.Bulk, e.Quantity = true, nil
	} else if p.Bulk != nil && !*p.Bulk && e.Bulk {
		e.Bulk = false
	}
	if p.Counted != nil && !*p.Counted {
		if e.Quantity != nil {
			changed = append(changed, "quantity")
		}
		e.Quantity = nil
	} else if p.Quantity != nil && (e.Quantity == nil || *e.Quantity != *p.Quantity) {
		q := *p.Quantity
		e.Quantity = &q
		e.Bulk = false // a number ends "many"
		changed = append(changed, "quantity")
	}
	if e.Bulk != wasBulk && !contains(changed, "quantity") {
		changed = append(changed, "quantity")
	}
	if p.Kind != nil && *p.Kind != e.Kind {
		if !ValidKind(*p.Kind) || *p.Kind == KindSite || e.Kind == KindSite {
			return e, userErr("kind can only change between place, box and item")
		}
		if err := checkParent(tx, *p.Kind, e.ParentID); err != nil {
			return e, err
		}
		if err := checkChildren(tx, id, *p.Kind); err != nil {
			return e, err
		}
		e.Kind = *p.Kind
		changed = append(changed, "kind")
	}
	if err := e.clean(); err != nil {
		return e, err
	}
	if p.AutoCode && e.Code == "" && p.Code == nil {
		c, err := s.nextCode(tx)
		if err != nil {
			return e, err
		}
		e.Code = c
		changed = append(changed, "code")
	}
	if p.Code != nil {
		c := strings.Join(strings.Fields(*p.Code), " ")
		if NormalizeCode(c) != NormalizeCode(e.Code) || c != e.Code {
			if c != "" {
				if err := ValidateCode(c); err != nil {
					return e, err
				}
				if owner, err := codeOwner(tx, NormalizeCode(c)); err != nil {
					return e, err
				} else if owner != 0 && owner != id {
					return e, userErr("code %q is already used by entry %d", c, owner)
				}
				// the new main code may have been an alias of this entry
				if _, err := tx.Exec(`DELETE FROM aliases WHERE code_norm = ? AND entry_id = ?`, NormalizeCode(c), id); err != nil {
					return e, err
				}
			}
			e.Code = c
			changed = append(changed, "code")
		}
	}
	if p.Direct != nil && *p.Direct != e.Direct {
		if e.Kind != KindSite {
			return e, userErr("only a site can be itself a place")
		}
		if !*p.Direct {
			var n int
			if err := tx.QueryRow(`SELECT COUNT(*) FROM entries WHERE parent_id = ? AND kind IN ('box', 'item')`, id).Scan(&n); err != nil {
				return e, err
			}
			if n > 0 {
				return e, userErr("%q still holds %d boxes/items directly – move them into a place first", e.Name, n)
			}
		}
		if _, err := tx.Exec(`UPDATE entries SET direct = ? WHERE id = ?`, boolInt(*p.Direct), id); err != nil {
			return e, err
		}
		e.Direct = *p.Direct
		changed = append(changed, "direct")
	}
	if p.Ports != nil && len(*p.Ports) > 0 && e.Kind != KindItem {
		return e, userErr("only items have ports")
	}
	// kind changes across the item boundary: an item turned box keeps its type's fields as its own; a box turned item
	// becomes an instance of the type with its name
	if old.Kind == KindItem && e.Kind != KindItem {
		if e.Label != "" {
			e.Name = e.Name + " (" + e.Label + ")"
		}
		e.TypeID, e.Label = nil, ""
	} else if old.Kind != KindItem && e.Kind == KindItem {
		in := TypeInput{Name: &e.Name, Category: &e.Category, Tags: &e.Tags, Description: &e.Description, Unit: &e.Unit, Props: &e.Props}
		tid, _, err := s.findOrCreateType(tx, in)
		if err != nil {
			return e, err
		}
		e.TypeID = &tid
		if err := overlayType(tx, &e); err != nil {
			return e, err
		}
	}
	if e.Kind != KindItem && old.Kind == KindItem { // only items belong to items
		now := s.unix()
		if err := releaseAccessories(tx, now, id, "it is no longer an item", actor); err != nil {
			return e, err
		}
		if old.GoesWith != nil {
			if _, err := tx.Exec(`UPDATE entries SET goes_with = NULL, attached = 0 WHERE id = ?`, id); err != nil {
				return e, err
			}
			if err := addEvent(tx, now, *old.GoesWith, describe(tx, *old.GoesWith), "accessory", "− "+old.Name+" (no longer an item)", actor); err != nil {
				return e, err
			}
			e.GoesWith, e.Attached = nil, false
		}
	}
	if e.Kind != KindItem && old.InUse { // only items can be in use
		if err := s.endAllUses(tx, id, actor); err != nil {
			return e, err
		}
	}
	if len(changed) == 0 {
		return e, nil
	}
	e.Updated = s.unix()
	tags, desc, props := jsonText(e.Tags), e.Description, jsonText(e.Props)
	if e.Kind == KindItem {
		tags, desc, props = "[]", "", "[]" // shared fields live on the type
	}
	if e.Kind != KindItem {
		e.Bulk = false
	}
	_, err = tx.Exec(`UPDATE entries SET kind=?, name=?, code=?, code_norm=?, description=?, category=?, tags=?, quantity=?, unit=?, props=?, notes=?, updated=?, type_id=?, label=?, bulk=? WHERE id=?`,
		e.Kind, e.Name, nullStr(e.Code), nullStr(NormalizeCode(e.Code)), desc, e.Category, tags,
		nullInt(e.Quantity), e.Unit, props, e.Notes, e.Updated, nullInt(e.TypeID), e.Label, boolInt(e.Bulk), id)
	if err != nil {
		return e, err
	}
	if err := refreshFTS(tx, id); err != nil {
		return e, err
	}
	if accs, err := descendantIDs(tx, id); err != nil {
		return e, err
	} else {
		for _, a := range accs { // they are found by this item's name
			if err := refreshFTS(tx, a); err != nil {
				return e, err
			}
		}
	}
	detail := strings.Join(changed, ", ")
	action := "edited"
	if len(changed) == 1 && changed[0] == "quantity" {
		action = "quantity"
		detail = fmt.Sprintf("%s → %s", qtyTextB(old.Quantity, old.Bulk), qtyTextB(e.Quantity, e.Bulk))
	}
	if old.Name != e.Name {
		detail += fmt.Sprintf(" (was %q)", old.Name)
	}
	if err := addEvent(tx, e.Updated, id, e.Name, action, detail, actor); err != nil {
		return e, err
	}
	return e, tx.Commit()
}

func qtyTextB(q *int64, bulk bool) string {
	if bulk {
		return "many"
	}
	return qtyText(q)
}

func qtyText(q *int64) string {
	if q == nil {
		return "not counted"
	}
	return fmt.Sprint(*q)
}

// AdjustQuantity adds delta to a counted entry's quantity (never below 0).
func (s *Store) AdjustQuantity(id, delta int64, actor string) (Entry, error) {
	e, err := s.Get(id)
	if err != nil {
		return e, err
	}
	if e.Bulk {
		return e, userErr("%q is loose stock (\"many\") – it is not counted", e.Name)
	}
	q := int64(0)
	if e.Quantity != nil {
		q = *e.Quantity
	} else if delta < 0 {
		return e, userErr("%q is not counted", e.Name)
	} else {
		q = 1
	}
	q += delta
	if q < 0 {
		q = 0
	}
	return s.Update(id, Patch{Quantity: &q}, actor)
}

// isAncestor reports whether anc is id itself or one of its ancestors.
func isAncestor(q queryer, anc, id int64) (bool, error) {
	cur := id
	for i := 0; i < 1000; i++ {
		if cur == anc {
			return true, nil
		}
		var p sql.NullInt64
		if err := q.QueryRow(`SELECT parent_id FROM entries WHERE id = ?`, cur).Scan(&p); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return false, nil
			}
			return false, err
		}
		if !p.Valid {
			return false, nil
		}
		cur = p.Int64
	}
	return false, errors.New("tree too deep or cyclic")
}

// Move puts an entry (with everything inside it) into another parent. The bag is filled with BagAdd instead (it
// remembers where things came from).
func (s *Store) Move(id, to int64, actor string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()
	if bag, err := bagID(tx); err != nil {
		return Entry{}, err
	} else if bag != 0 && to == bag {
		return Entry{}, userErr("use \"put in the bag\" (bag_add) for the bag – it remembers where things came from")
	}
	e, err := s.moveTx(tx, id, to, actor)
	if err != nil {
		return e, err
	}
	return e, tx.Commit()
}

// moveTx moves an entry inside a transaction; leaving the bag forgets where it came from.
func (s *Store) moveTx(tx queryer, id, to int64, actor string) (Entry, error) {
	e, err := getEntry(tx, id)
	if err != nil {
		return e, err
	}
	if e.Kind == KindSite {
		return e, userErr("a site cannot be moved")
	}
	if e.ParentID != nil && *e.ParentID == to {
		return e, nil
	}
	if err := checkParent(tx, e.Kind, &to); err != nil {
		return e, err
	}
	if cyc, err := isAncestor(tx, id, to); err != nil {
		return e, err
	} else if cyc {
		return e, userErr("cannot move %q into itself", e.Name)
	}
	from := ""
	if e.ParentID != nil {
		from = describe(tx, *e.ParentID)
	}
	e.ParentID = &to
	e.Updated = s.unix()
	if _, err := tx.Exec(`UPDATE entries SET parent_id = ?, updated = ?, bag_from = NULL, bag_since = NULL WHERE id = ?`, to, e.Updated, id); err != nil {
		return e, err
	}
	if err := addEvent(tx, e.Updated, id, e.Name, "moved", from+" → "+describe(tx, to), actor); err != nil {
		return e, err
	}
	// an attached accessory moved on its own is taken out (it still belongs to its main item) …
	if e.GoesWith != nil && e.Attached {
		if err := unlinkTx(tx, e.Updated, e, true, "", "", actor); err != nil {
			return e, err
		}
		if err := s.endLinked(tx, e.Updated, id, actor); err != nil { // it left the main item: its joined use/loan ends
			return e, err
		}
		e.Attached = false
	}
	// … and a main item takes its attached accessories along
	if err := moveAccessoriesAlong(tx, e.Updated, id, to, e.Name, actor); err != nil {
		return e, err
	}
	return e, nil
}

// Delete removes an entry without children. It returns the photo files to delete.
func (s *Store) Delete(id int64, actor string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	e, err := getEntry(tx, id)
	if err != nil {
		return nil, err
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM entries WHERE parent_id = ?`, id).Scan(&n); err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, userErr("%q still contains %d entries – move or delete them first", e.Name, n)
	}
	now := s.unix()
	if err := releaseAccessories(tx, now, id, "it was deleted", actor); err != nil {
		return nil, err
	}
	if e.GoesWith != nil {
		if err := addEvent(tx, now, *e.GoesWith, describe(tx, *e.GoesWith), "accessory", "− "+e.Name+" (deleted)", actor); err != nil {
			return nil, err
		}
	}
	var files []string
	rows, err := tx.Query(`SELECT file FROM photos WHERE entry_id = ?`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var f string
		if rows.Scan(&f) == nil {
			files = append(files, f)
		}
	}
	rows.Close()
	for _, q := range []string{`DELETE FROM photos WHERE entry_id = ?`, `DELETE FROM aliases WHERE entry_id = ?`,
		`DELETE FROM entries_fts WHERE rowid = ?`, `DELETE FROM entries WHERE id = ?`} {
		if _, err := tx.Exec(q, id); err != nil {
			return nil, err
		}
	}
	detail := ""
	if e.ParentID != nil {
		detail = "from " + describe(tx, *e.ParentID)
	}
	if err := addEvent(tx, s.unix(), id, e.Name, "deleted", detail, actor); err != nil {
		return nil, err
	}
	return files, tx.Commit()
}

// tree is a snapshot of every entry's place in the tree, for paths.
type tree map[int64]struct {
	parent sql.NullInt64
	part   PathPart
}

func loadTree(q queryer) (tree, error) {
	rows, err := q.Query(`SELECT id, parent_id, name, kind, code FROM entries`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	t := tree{}
	for rows.Next() {
		var id int64
		var p sql.NullInt64
		var pp PathPart
		var code sql.NullString
		if err := rows.Scan(&id, &p, &pp.Name, &pp.Kind, &code); err != nil {
			return nil, err
		}
		pp.ID, pp.Code = id, code.String
		t[id] = struct {
			parent sql.NullInt64
			part   PathPart
		}{p, pp}
	}
	return t, rows.Err()
}

// under reports whether id lies somewhere below anc.
func (t tree) under(id, anc int64) bool {
	n, ok := t[id]
	for i := 0; ok && n.parent.Valid && i < 1000; i++ {
		if n.parent.Int64 == anc {
			return true
		}
		n, ok = t[n.parent.Int64]
	}
	return false
}

// path returns the ancestors of id, top first.
func (t tree) path(id int64) []PathPart {
	var out []PathPart
	n, ok := t[id]
	for i := 0; ok && n.parent.Valid && i < 1000; i++ {
		n, ok = t[n.parent.Int64]
		if ok {
			out = append(out, n.part)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if out == nil {
		out = []PathPart{}
	}
	return out
}

// Path returns the ancestors of an entry, top first.
func (s *Store) Path(id int64) ([]PathPart, error) {
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	return t.path(id), nil
}

const summaryCols = `e.id, e.kind, e.name, COALESCE(e.code, ''), e.category, e.quantity, e.unit, e.label, COALESCE(e.type_id, 0), e.direct, e.in_use, e.in_use_note,
	COALESCE((SELECT SUM(COALESCE(l.quantity, 1)) FROM loans l WHERE l.entry_id = e.id AND l.returned IS NULL), 0),
	COALESCE((SELECT l.holder FROM loans l WHERE l.entry_id = e.id AND l.returned IS NULL ORDER BY l.since, l.id LIMIT 1), ''),
	COALESCE((SELECT MIN(l.due) FROM loans l WHERE l.entry_id = e.id AND l.returned IS NULL AND l.due != ''), ''),
	COALESCE((SELECT SUM(COALESCE(u.quantity, 1)) FROM uses u WHERE u.entry_id = e.id AND u.ended IS NULL), 0),
	COALESCE(e.goes_with, 0), e.attached,
	COALESCE((SELECT g.name || CASE WHEN g.label != '' THEN ' (' || g.label || ')' ELSE '' END FROM entries g WHERE g.id = e.goes_with), ''),
	(SELECT COUNT(*) FROM entries a WHERE a.goes_with = e.id),
	(SELECT COUNT(*) FROM entries c WHERE c.parent_id = e.id),
	COALESCE((SELECT file FROM photos p WHERE p.entry_id = e.id ORDER BY pos, id LIMIT 1), ''), e.bulk`

func scanSummary(sc interface{ Scan(...any) error }, extra ...any) (Summary, error) {
	var x Summary
	var qty sql.NullInt64
	var inUse, direct, attached, bulk int
	dest := append([]any{&x.ID, &x.Kind, &x.Name, &x.Code, &x.Category, &qty, &x.Unit, &x.Label, &x.TypeID, &direct, &inUse, &x.UseNote, &x.Lent, &x.LentTo, &x.Due, &x.Used,
		&x.GoesWith, &attached, &x.MainName, &x.Accs, &x.Children, &x.Thumb, &bulk}, extra...)
	err := sc.Scan(dest...)
	x.InUse, x.Direct, x.Attached, x.Bulk = inUse == 1, direct == 1, attached == 1, bulk == 1
	x.Overdue = x.Due != "" && x.Due < today()
	if qty.Valid {
		q := qty.Int64
		x.Quantity = &q
	}
	if x.Thumb != "" {
		x.Thumb = thumbName(x.Thumb)
	}
	return x, err
}

var kindOrder = map[string]int{KindSite: 0, KindPlace: 1, KindBox: 2, KindItem: 3}

// Children lists the entries directly inside parent (nil = the sites).
func (s *Store) Children(parent *int64) ([]Summary, error) {
	var rows *sql.Rows
	var err error
	if parent == nil {
		rows, err = s.db.Query(`SELECT ` + summaryCols + ` FROM entries e WHERE e.parent_id IS NULL AND e.bag = 0`) // the bag has its own view
	} else {
		rows, err = s.db.Query(`SELECT `+summaryCols+` FROM entries e WHERE e.parent_id = ?`, *parent)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Summary{}
	for rows.Next() {
		x, err := scanSummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if kindOrder[out[i].Kind] != kindOrder[out[j].Kind] {
			return kindOrder[out[i].Kind] < kindOrder[out[j].Kind]
		}
		return naturalLess(out[i].Name, out[j].Name)
	})
	return out, rows.Err()
}

// naturalLess compares names case-insensitively with numbers by value ("Regal 2" < "Regal 10").
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := leadingDigits(a), leadingDigits(b)
		if da != "" && db != "" {
			na, nb := strings.TrimLeft(da, "0"), strings.TrimLeft(db, "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[len(da):], b[len(db):]
			continue
		}
		ra, sa := utf8.DecodeRuneInString(a)
		rb, sb := utf8.DecodeRuneInString(b)
		if ra != rb {
			return ra < rb
		}
		a, b = a[sa:], b[sb:]
	}
	return len(a) < len(b)
}

func leadingDigits(s string) string {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

// GetFull returns an entry with path, children, photos, aliases and recent history.
func (s *Store) GetFull(id int64) (Full, error) {
	var f Full
	e, err := s.Get(id)
	if err != nil {
		return f, err
	}
	f.Entry = e
	if f.Path, err = s.Path(id); err != nil {
		return f, err
	}
	if f.Children, err = s.Children(&id); err != nil {
		return f, err
	}
	if f.Photos, err = s.Photos(id); err != nil {
		return f, err
	}
	if f.Aliases, err = s.Aliases(id); err != nil {
		return f, err
	}
	if f.Ports, err = s.Ports(id); err != nil {
		return f, err
	}
	if f.Loans, err = s.EntryLoans(id); err != nil {
		return f, err
	}
	if f.Uses, err = s.EntryUses(id); err != nil {
		return f, err
	}
	if f.History, err = s.History(id, 30); err != nil {
		return f, err
	}
	if f.Accs, err = s.accessorySummaries(id); err != nil {
		return f, err
	}
	if e.GoesWith != nil {
		if f.Main, err = s.summaryOf(*e.GoesWith); err != nil {
			return f, err
		}
		chain, err := mainChain(s.db, id)
		if err != nil {
			return f, err
		}
		for _, c := range chain {
			if m, err := getEntry(s.db, c); err == nil {
				f.Chain = append(f.Chain, PathPart{ID: m.ID, Name: m.Name, Kind: m.Kind, Code: m.Code})
			}
		}
	}
	return f, s.bagInfo(&f)
}

// History of one entry (newest first); id 0 = all entries.
func (s *Store) History(id int64, limit int) ([]Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if id == 0 {
		rows, err = s.db.Query(`SELECT id, entry_id, entry_name, at, action, detail, actor FROM history ORDER BY at DESC, id DESC LIMIT ?`, limit)
	} else {
		rows, err = s.db.Query(`SELECT id, entry_id, entry_name, at, action, detail, actor FROM history WHERE entry_id = ? ORDER BY at DESC, id DESC LIMIT ?`, id, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.ID, &ev.EntryID, &ev.EntryName, &ev.At, &ev.Action, &ev.Detail, &ev.Actor); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// Aliases of an entry.
func (s *Store) Aliases(id int64) ([]Alias, error) {
	rows, err := s.db.Query(`SELECT code, created FROM aliases WHERE entry_id = ? ORDER BY created`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alias{}
	for rows.Next() {
		var a Alias
		if err := rows.Scan(&a.Code, &a.Created); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AddAlias links an extra code (e.g. a scanned barcode) to an entry.
func (s *Store) AddAlias(id int64, code, actor string) error {
	code = strings.Join(strings.Fields(code), " ")
	if err := ValidateCode(code); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	e, err := getEntry(tx, id)
	if err != nil {
		return err
	}
	if owner, err := codeOwner(tx, NormalizeCode(code)); err != nil {
		return err
	} else if owner == id {
		return nil
	} else if owner != 0 {
		return userErr("code %q is already used by entry %d", code, owner)
	}
	now := s.unix()
	if _, err := tx.Exec(`INSERT INTO aliases(code_norm, code, entry_id, created) VALUES (?,?,?,?)`, NormalizeCode(code), code, id, now); err != nil {
		return err
	}
	if err := refreshFTS(tx, id); err != nil {
		return err
	}
	if err := addEvent(tx, now, id, e.Name, "code", "alias "+code+" added", actor); err != nil {
		return err
	}
	return tx.Commit()
}

// RemoveAlias unlinks an extra code.
func (s *Store) RemoveAlias(id int64, code, actor string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	e, err := getEntry(tx, id)
	if err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM aliases WHERE code_norm = ? AND entry_id = ?`, NormalizeCode(code), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := refreshFTS(tx, id); err != nil {
		return err
	}
	if err := addEvent(tx, s.unix(), id, e.Name, "code", "alias "+code+" removed", actor); err != nil {
		return err
	}
	return tx.Commit()
}

// ByCode finds the entry with a code or alias.
func (s *Store) ByCode(code string) (int64, error) {
	id, err := codeOwner(s.db, NormalizeCode(code))
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return 0, ErrNotFound
	}
	return id, nil
}

// Location is a non-item entry as listed for placement decisions.
type Location struct {
	Summary
	Description string `json:"description,omitempty"`
	Items       int    `json:"items"` // things directly inside
}

// Locations lists every site, place and box (optionally below root) with path and description.
func (s *Store) Locations(root int64) ([]Location, error) {
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	bag, err := bagID(s.db) // before the query below: one connection, no nested queries
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT ` + summaryCols + `, e.description,
		(SELECT COUNT(*) FROM entries c WHERE c.parent_id = e.id AND c.kind = 'item')
		FROM entries e WHERE e.kind != 'item'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Location{}
	for rows.Next() {
		var l Location
		var desc string
		var items int
		sum, err := scanSummary(rows, &desc, &items)
		if err != nil {
			return nil, err
		}
		l.Summary, l.Description, l.Items = sum, desc, items
		l.Path = t.path(l.ID)
		if bag != 0 && root != bag && (l.ID == bag || t.under(l.ID, bag)) {
			continue // nothing is put into the bag or stored there by picking it as a place
		}
		if root != 0 && l.ID != root {
			under := false
			for _, p := range l.Path {
				if p.ID == root {
					under = true
					break
				}
			}
			if !under {
				continue
			}
		}
		out = append(out, l)
	}
	sort.SliceStable(out, func(i, j int) bool { return pathKey(out[i].Path, out[i].Name) < pathKey(out[j].Path, out[j].Name) })
	return out, rows.Err()
}

func pathKey(p []PathPart, name string) string {
	parts := make([]string, 0, len(p)+1)
	for _, x := range p {
		parts = append(parts, strings.ToLower(x.Name))
	}
	return strings.Join(append(parts, strings.ToLower(name)), "\x00")
}

// Stats counts entries per kind.
func (s *Store) Stats() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT kind, COUNT(*) FROM entries GROUP BY kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{KindSite: 0, KindPlace: 0, KindBox: 0, KindItem: 0}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, err
		}
		out[k] = n
	}
	return out, rows.Err()
}

// Categories lists the categories in use (most used first).
func (s *Store) Categories() ([]string, error) {
	return s.strings(`SELECT category FROM entries WHERE category != '' GROUP BY category ORDER BY COUNT(*) DESC, category LIMIT 200`)
}

// Tags lists the tags in use (most used first).
func (s *Store) Tags() ([]string, error) {
	return s.strings(`SELECT j.value FROM entries, json_each(entries.tags) j GROUP BY lower(j.value) ORDER BY COUNT(*) DESC, j.value LIMIT 300`)
}

func (s *Store) strings(q string) ([]string, error) {
	rows, err := s.db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

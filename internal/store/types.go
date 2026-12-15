package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode/utf8"
)

// Types ("what is it"): every item is an instance of a type that carries everything instances share – name, category,
// tags, description, unit, properties and ports. Five identical Raspberry Pi 5 are five items of one type, each with its
// own place, label ("home server"), quantity, code, notes, photos, status and loans. Boxes, places and sites have no type.

// Type of items.
type Type struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Category    string   `json:"category,omitempty"`
	Tags        []string `json:"tags"`
	Description string   `json:"description,omitempty"`
	Unit        string   `json:"unit,omitempty"`
	Props       []Prop   `json:"props"`
	Ports       []Port   `json:"ports"`
	Created     int64    `json:"created"`
	Updated     int64    `json:"updated"`
	Instances   int      `json:"instances"`       // items of this type
	Units       int64    `json:"units"`           // sum of their quantities (single things count 1)
	Thumb       string   `json:"thumb,omitempty"` // a photo of one of its items
	Where       []string `json:"where,omitempty"` // where some of its items are (paths, in lists)
	Via         string   `json:"via,omitempty"`   // found through one of its items (notes, label, code), not the type itself
	Score       float64  `json:"-"`
}

// TypeFull is a type with all its items.
type TypeFull struct {
	Type
	Items []Summary `json:"items"`
}

// TypeInput describes a type to create or (with nil = keep) to change.
type TypeInput struct {
	Name        *string   `json:"name"`
	Category    *string   `json:"category"`
	Tags        *[]string `json:"tags"`
	Description *string   `json:"description"`
	Unit        *string   `json:"unit"`
	Props       *[]Prop   `json:"props"`
	Ports       *[]Port   `json:"ports"`
}

// NormalizeTypeName is the comparison form of a type name: trimmed, inner spaces collapsed, lower case.
func NormalizeTypeName(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

const typesSchema = `
CREATE TABLE IF NOT EXISTS types (
	id INTEGER PRIMARY KEY, name TEXT NOT NULL, name_norm TEXT NOT NULL UNIQUE,
	category TEXT NOT NULL DEFAULT '', tags TEXT NOT NULL DEFAULT '[]', description TEXT NOT NULL DEFAULT '',
	unit TEXT NOT NULL DEFAULT '', props TEXT NOT NULL DEFAULT '[]', created INTEGER NOT NULL, updated INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS type_ports (
	id INTEGER PRIMARY KEY,
	type_id INTEGER NOT NULL REFERENCES types(id) ON DELETE CASCADE,
	standard_id INTEGER NOT NULL REFERENCES standards(id),
	side TEXT NOT NULL, count INTEGER NOT NULL DEFAULT 1, label TEXT NOT NULL DEFAULT '', pos INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS type_ports_type ON type_ports(type_id);
CREATE INDEX IF NOT EXISTS type_ports_standard ON type_ports(standard_id, side);
`

// ensureTypes creates the type tables and turns items of older versions into instances of types (one type per name;
// ports move from the item to its type).
func (s *Store) ensureTypes() error {
	if _, err := s.db.Exec(typesSchema); err != nil {
		return err
	}
	cols, err := tableColumns(s.db, "entries")
	if err != nil {
		return err
	}
	for col, ddl := range map[string]string{
		"type_id": `ALTER TABLE entries ADD COLUMN type_id INTEGER REFERENCES types(id)`,
		"label":   `ALTER TABLE entries ADD COLUMN label TEXT NOT NULL DEFAULT ''`,
	} {
		if !cols[col] {
			if _, err := s.db.Exec(ddl); err != nil {
				return err
			}
		}
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS entries_type ON entries(type_id)`); err != nil {
		return err
	}
	hasOldPorts := false
	if err := s.db.QueryRow(`SELECT COUNT(*) > 0 FROM sqlite_master WHERE type = 'table' AND name = 'ports'`).Scan(&hasOldPorts); err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id, name, category, tags, description, unit, props FROM entries WHERE kind = 'item' AND type_id IS NULL`)
	if err != nil {
		return err
	}
	type old struct {
		id                                   int64
		name, cat, tags, desc, unit, propsJS string
	}
	var olds []old
	for rows.Next() {
		var o old
		if err := rows.Scan(&o.id, &o.name, &o.cat, &o.tags, &o.desc, &o.unit, &o.propsJS); err != nil {
			rows.Close()
			return err
		}
		olds = append(olds, o)
	}
	rows.Close()
	now := s.unix()
	for _, o := range olds {
		tid, err := typeIDByName(tx, o.name)
		if err != nil {
			return err
		}
		if tid == 0 {
			res, err := tx.Exec(`INSERT INTO types(name, name_norm, category, tags, description, unit, props, created, updated) VALUES (?,?,?,?,?,?,?,?,?)`,
				o.name, NormalizeTypeName(o.name), o.cat, o.tags, o.desc, o.unit, o.propsJS, now, now)
			if err != nil {
				return err
			}
			tid, _ = res.LastInsertId()
			if hasOldPorts {
				if _, err := tx.Exec(`INSERT INTO type_ports(type_id, standard_id, side, count, label, pos)
					SELECT ?, standard_id, side, count, label, pos FROM ports WHERE entry_id = ?`, tid, o.id); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(`UPDATE entries SET type_id = ?, tags = '[]', description = '', props = '[]' WHERE id = ?`, tid, o.id); err != nil {
			return err
		}
	}
	if hasOldPorts {
		if _, err := tx.Exec(`DROP TABLE ports`); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, o := range olds {
		_ = refreshFTS(s.db, o.id)
	}
	return nil
}

func tableColumns(q queryer, table string) (map[string]bool, error) {
	cols := map[string]bool{}
	rows, err := q.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var def sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &def, &pk); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

func typeIDByName(q queryer, name string) (int64, error) {
	var id int64
	err := q.QueryRow(`SELECT id FROM types WHERE name_norm = ?`, NormalizeTypeName(name)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func getType(q queryer, id int64) (Type, error) {
	var t Type
	var tags, props string
	err := q.QueryRow(`SELECT id, name, category, tags, description, unit, props, created, updated FROM types WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Category, &tags, &t.Description, &t.Unit, &props, &t.Created, &t.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, err
	}
	_ = json.Unmarshal([]byte(tags), &t.Tags)
	_ = json.Unmarshal([]byte(props), &t.Props)
	if t.Tags == nil {
		t.Tags = []string{}
	}
	if t.Props == nil {
		t.Props = []Prop{}
	}
	if t.Ports, err = loadTypePorts(q, id); err != nil {
		return t, err
	}
	return t, nil
}

// cleanType validates the given fields of a type.
func cleanTypeInput(in *TypeInput) error {
	trim := func(p **string, field string, max int, collapse bool) error {
		if *p == nil {
			return nil
		}
		v := strings.TrimSpace(**p)
		if collapse {
			v = strings.Join(strings.Fields(v), " ")
		}
		*p = &v
		return limitText(field, v, max)
	}
	if err := trim(&in.Name, "name", 200, true); err != nil {
		return err
	}
	if in.Name != nil && *in.Name == "" {
		return userErr("name is empty")
	}
	if err := trim(&in.Category, "category", 80, true); err != nil {
		return err
	}
	if err := trim(&in.Description, "description", 4000, false); err != nil {
		return err
	}
	if err := trim(&in.Unit, "unit", 20, false); err != nil {
		return err
	}
	if in.Tags != nil {
		t := CleanTags(*in.Tags)
		in.Tags = &t
	}
	if in.Props != nil {
		p := cleanProps(*in.Props)
		in.Props = &p
	}
	return nil
}

func strOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// createType adds a type (the name must be new).
func (s *Store) createType(q queryer, in TypeInput) (int64, error) {
	if err := cleanTypeInput(&in); err != nil {
		return 0, err
	}
	if in.Name == nil {
		return 0, userErr("a new type needs a name")
	}
	tags, props := []string{}, []Prop{}
	if in.Tags != nil {
		tags = *in.Tags
	}
	if in.Props != nil {
		props = *in.Props
	}
	now := s.unix()
	res, err := q.Exec(`INSERT INTO types(name, name_norm, category, tags, description, unit, props, created, updated) VALUES (?,?,?,?,?,?,?,?,?)`,
		*in.Name, NormalizeTypeName(*in.Name), strOr(in.Category), jsonText(tags), strOr(in.Description), strOr(in.Unit), jsonText(props), now, now)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if in.Ports != nil {
		clean, ids, err := cleanPorts(q, *in.Ports)
		if err != nil {
			return 0, err
		}
		if err := writeTypePorts(q, id, clean, ids); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// findOrCreateType returns the type with that name, creating it from in when it is new.
func (s *Store) findOrCreateType(q queryer, in TypeInput) (int64, bool, error) {
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		return 0, false, userErr("an item needs a type – give its name")
	}
	if id, err := typeIDByName(q, *in.Name); err != nil || id != 0 {
		return id, false, err
	}
	id, err := s.createType(q, in)
	return id, true, err
}

// updateType changes a type and brings its items (mirrored name/category/unit, search rows) up to date.
func (s *Store) updateType(q queryer, id int64, in TypeInput) (bool, error) {
	if err := cleanTypeInput(&in); err != nil {
		return false, err
	}
	t, err := getType(q, id)
	if err != nil {
		return false, err
	}
	changed := false
	if in.Name != nil && *in.Name != t.Name {
		if other, err := typeIDByName(q, *in.Name); err != nil {
			return false, err
		} else if other != 0 && other != id {
			return false, userErr("there is already a type %q", *in.Name)
		}
		t.Name, changed = *in.Name, true
	}
	for _, f := range []struct {
		in  *string
		dst *string
	}{{in.Category, &t.Category}, {in.Description, &t.Description}, {in.Unit, &t.Unit}} {
		if f.in != nil && *f.in != *f.dst {
			*f.dst, changed = *f.in, true
		}
	}
	if in.Tags != nil {
		t.Tags, changed = *in.Tags, true
	}
	if in.Props != nil {
		t.Props, changed = *in.Props, true
	}
	if in.Ports != nil {
		clean, ids, err := cleanPorts(q, *in.Ports)
		if err != nil {
			return false, err
		}
		if err := writeTypePorts(q, id, clean, ids); err != nil {
			return false, err
		}
		changed = true
	}
	if !changed {
		return false, nil
	}
	if _, err := q.Exec(`UPDATE types SET name=?, name_norm=?, category=?, tags=?, description=?, unit=?, props=?, updated=? WHERE id=?`,
		t.Name, NormalizeTypeName(t.Name), t.Category, jsonText(t.Tags), t.Description, t.Unit, jsonText(t.Props), s.unix(), id); err != nil {
		return false, err
	}
	return true, syncTypeItems(q, id)
}

// syncTypeItems copies a type's name, category and unit into its items (lists and sorting use them) and rewrites their
// search rows.
func syncTypeItems(q queryer, typeID int64) error {
	t, err := getType(q, typeID)
	if err != nil {
		return err
	}
	if _, err := q.Exec(`UPDATE entries SET name = ?, category = ?, unit = ? WHERE type_id = ?`, t.Name, t.Category, t.Unit, typeID); err != nil {
		return err
	}
	rows, err := q.Query(`SELECT id FROM entries WHERE type_id = ?`, typeID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if err := refreshFTS(q, id); err != nil {
			return err
		}
	}
	return nil
}

// UpdateType changes a type (for all its items).
func (s *Store) UpdateType(id int64, in TypeInput) (Type, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Type{}, err
	}
	defer tx.Rollback()
	if _, err := s.updateType(tx, id, in); err != nil {
		return Type{}, err
	}
	t, err := getType(tx, id)
	if err != nil {
		return t, err
	}
	return t, tx.Commit()
}

// CreateType adds a type without items yet.
func (s *Store) CreateType(in TypeInput) (Type, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Type{}, err
	}
	defer tx.Rollback()
	if in.Name != nil {
		if id, err := typeIDByName(tx, *in.Name); err != nil {
			return Type{}, err
		} else if id != 0 {
			return Type{}, userErr("there is already a type %q", *in.Name)
		}
	}
	id, err := s.createType(tx, in)
	if err != nil {
		return Type{}, err
	}
	t, err := getType(tx, id)
	if err != nil {
		return t, err
	}
	return t, tx.Commit()
}

// DeleteType removes a type that has no items.
func (s *Store) DeleteType(id int64) error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM entries WHERE type_id = ?`, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return userErr("this type still has %d item(s)", n)
	}
	res, err := s.db.Exec(`DELETE FROM types WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return ErrNotFound
	}
	return nil
}

// GetType returns a type with all its items (with path and status).
func (s *Store) GetType(id int64) (TypeFull, error) {
	var f TypeFull
	t, err := getType(s.db, id)
	if err != nil {
		return f, err
	}
	f.Type = t
	tr, err := loadTree(s.db)
	if err != nil {
		return f, err
	}
	rows, err := s.db.Query(`SELECT `+summaryCols+` FROM entries e WHERE e.type_id = ?`, id)
	if err != nil {
		return f, err
	}
	defer rows.Close()
	f.Items = []Summary{}
	for rows.Next() {
		x, err := scanSummary(rows)
		if err != nil {
			return f, err
		}
		x.Path = tr.path(x.ID)
		f.Items = append(f.Items, x)
		f.Instances++
		if x.Quantity != nil {
			f.Units += *x.Quantity
		} else {
			f.Units++
		}
		if f.Thumb == "" {
			f.Thumb = x.Thumb
		}
	}
	sort.SliceStable(f.Items, func(i, j int) bool {
		return pathKey(f.Items[i].Path, f.Items[i].Label) < pathKey(f.Items[j].Path, f.Items[j].Label)
	})
	return f, rows.Err()
}

// Types finds types by text – name, category, tags, description, properties and ports, substrings and similar spellings
// – for the "what is it?" field and type search. Empty query = the most used types.
func (s *Store) Types(query string, limit int) ([]Type, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.Query(`SELECT t.id FROM types t`)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	tr, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	qws := terms(fold(query))
	var out []Type
	for _, id := range ids {
		t, err := getType(s.db, id)
		if err != nil {
			return nil, err
		}
		if len(qws) > 0 {
			name := fold(t.Name)
			hay := name + " " + fold(t.Category+" "+strings.Join(t.Tags, " ")+" "+t.Description)
			for _, p := range t.Props {
				hay += " " + fold(p.K+" "+p.V)
			}
			for _, p := range t.Ports {
				hay += " " + fold(p.Standard)
			}
			words := terms(hay)
			score := 0.0
			ok := true
			for _, w := range qws {
				switch {
				case strings.Contains(name, w):
					score += 3
				case strings.Contains(hay, w):
					score += 1.5
				default:
					if sim := similarity(w, words); utf8.RuneCountInString(w) >= 3 && sim >= 0.75 {
						score += sim
					} else {
						ok = false
					}
				}
				if !ok {
					break
				}
			}
			if !ok {
				continue
			}
			if strings.HasPrefix(name, fold(query)) {
				score += 2
			}
			t.Score = score
		}
		// instances and where they are
		irows, err := s.db.Query(`SELECT e.id, e.quantity, COALESCE((SELECT file FROM photos p WHERE p.entry_id = e.id ORDER BY pos, id LIMIT 1), '')
			FROM entries e WHERE e.type_id = ?`, id)
		if err != nil {
			return nil, err
		}
		for irows.Next() {
			var eid int64
			var qty sql.NullInt64
			var photo string
			if err := irows.Scan(&eid, &qty, &photo); err != nil {
				irows.Close()
				return nil, err
			}
			t.Instances++
			if qty.Valid {
				t.Units += qty.Int64
			} else {
				t.Units++
			}
			if t.Thumb == "" && photo != "" {
				t.Thumb = thumbName(photo)
			}
			if len(t.Where) < 3 {
				p := tr.path(eid)
				names := make([]string, 0, len(p))
				for _, x := range p {
					names = append(names, x.Name)
				}
				t.Where = append(t.Where, strings.Join(names, " › "))
			}
		}
		irows.Close()
		out = append(out, t)
	}
	// like the normal search, items count too: a match in an item's notes, label or code brings its type along
	if len(qws) > 0 {
		have := map[int64]bool{}
		for _, t := range out {
			have[t.ID] = true
		}
		hits, err := s.Search(query, KindItem, 30)
		if err != nil {
			return nil, err
		}
		for _, h := range hits {
			if h.TypeID == 0 || have[h.TypeID] {
				continue
			}
			have[h.TypeID] = true
			full, err := s.GetType(h.TypeID)
			if err != nil {
				continue
			}
			t := full.Type
			names := make([]string, 0, len(h.Path))
			for _, x := range h.Path {
				names = append(names, x.Name)
			}
			t.Via = strings.Join(names, " › ")
			if h.Label != "" {
				t.Via = h.Label + " – " + t.Via
			}
			t.Score = 1
			if h.Fuzzy {
				t.Score = 0.5
			}
			out = append(out, t)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Instances != out[j].Instances {
			return out[i].Instances > out[j].Instances
		}
		return naturalLess(out[i].Name, out[j].Name)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []Type{}
	}
	return out, nil
}

// ---- type ports

func loadTypePorts(q queryer, typeID int64) ([]Port, error) {
	rows, err := q.Query(`SELECT s.name, p.side, p.count, p.label FROM type_ports p JOIN standards s ON s.id = p.standard_id
		WHERE p.type_id = ? ORDER BY p.pos, p.id`, typeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Port{}
	for rows.Next() {
		var p Port
		if err := rows.Scan(&p.Standard, &p.Side, &p.Count, &p.Label); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func writeTypePorts(q queryer, typeID int64, ports []Port, ids []int64) error {
	if _, err := q.Exec(`DELETE FROM type_ports WHERE type_id = ?`, typeID); err != nil {
		return err
	}
	for i, p := range ports {
		if _, err := q.Exec(`INSERT INTO type_ports(type_id, standard_id, side, count, label, pos) VALUES (?,?,?,?,?,?)`,
			typeID, ids[i], p.Side, p.Count, p.Label, i); err != nil {
			return err
		}
	}
	return nil
}

// TypeName is a type in short: what a language model needs to recognise it.
type TypeName struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
	Items    int    `json:"items"`
}

// TypeNames lists all types (most items first), at most limit.
func (s *Store) TypeNames(limit int) ([]TypeName, error) {
	rows, err := s.db.Query(`SELECT t.id, t.name, t.category, (SELECT COUNT(*) FROM entries e WHERE e.type_id = t.id)
		FROM types t ORDER BY 4 DESC, t.name LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TypeName{}
	for rows.Next() {
		var x TypeName
		if err := rows.Scan(&x.ID, &x.Name, &x.Category, &x.Items); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

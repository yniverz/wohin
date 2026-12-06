package store

import (
	"database/sql"
	"errors"
	"sort"
	"strings"
	"unicode"
)

// Ports ("Anschlüsse") describe how things fit together, generically: a port is a standard (USB-C, AA, E27, M4,
// GEKA …) plus a side. A plug fits a socket of the same standard; neutral (hermaphroditic) fits neutral. Cables and
// adapters are simply items with two or more ports, which makes "how do I get from A to C" a path search.

// Port sides.
const (
	SidePlug    = "plug"    // goes into something (male, external thread, the battery, the bit)
	SideSocket  = "socket"  // takes something (female, internal thread, the battery compartment, the screw head)
	SideNeutral = "neutral" // genderless: fits the same standard's neutral side
)

// ValidSide reports whether s is a side.
func ValidSide(s string) bool { return s == SidePlug || s == SideSocket || s == SideNeutral }

// Mates reports whether a port of side a fits one of side b (same standard assumed).
func Mates(a, b string) bool {
	return (a == SidePlug && b == SideSocket) || (a == SideSocket && b == SidePlug) || (a == SideNeutral && b == SideNeutral)
}

// Port of an entry.
type Port struct {
	Standard string `json:"standard"`
	Side     string `json:"side"`
	Count    int    `json:"count"`           // how many of this port (a remote with 2 × AA)
	Label    string `json:"label,omitempty"` // optional: "end A", "input"
}

// Standard is a known connector/fit standard.
type Standard struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Family  string   `json:"family,omitempty"`
	Neutral bool     `json:"neutral,omitempty"` // usually genderless
	Aliases []string `json:"aliases,omitempty"`
	Desc    string   `json:"description,omitempty"` // what it is, which end is which side (built-in ones)
	Uses    int      `json:"uses"`
}

const portsSchema = `
CREATE TABLE IF NOT EXISTS standards (
	id INTEGER PRIMARY KEY, name TEXT NOT NULL, name_norm TEXT NOT NULL UNIQUE,
	family TEXT NOT NULL DEFAULT '', neutral INTEGER NOT NULL DEFAULT 0, builtin INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS standard_aliases (
	alias_norm TEXT PRIMARY KEY, alias TEXT NOT NULL,
	standard_id INTEGER NOT NULL REFERENCES standards(id) ON DELETE CASCADE
);
`

// NormalizeStandard is the comparison form of a standard's name: lower case, letters and digits only, with "," and
// "." kept between digits ("5,5×2,1" = "5.5x2.1"), so "USB-C", "usb c" and "USBC" are the same.
func NormalizeStandard(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("×", "x", "″", "in", "\"", "in", ",", ".").Replace(s)
	var b strings.Builder
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == '.' && i > 0 && i+1 < len(rs) && unicode.IsDigit(rs[i-1]) && unicode.IsDigit(rs[i+1]):
			b.WriteRune(r)
		case r == '/' && i > 0 && i+1 < len(rs) && unicode.IsDigit(rs[i-1]) && unicode.IsDigit(rs[i+1]):
			b.WriteRune(r) // 1/4in
		}
	}
	return b.String()
}

// standardsSeedVersion: bump when seedStandards changes; existing databases then get the new built-ins, aliases and
// descriptions (user-learned standards are never changed).
const standardsSeedVersion = "2"

func (s *Store) ensurePorts() error {
	if _, err := s.db.Exec(portsSchema); err != nil {
		return err
	}
	if err := addColumns(s.db, "standards", map[string]string{
		"description": `ALTER TABLE standards ADD COLUMN description TEXT NOT NULL DEFAULT ''`,
	}); err != nil {
		return err
	}
	var seeded string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = 'standards_seed'`).Scan(&seeded)
	if err == nil && seeded == standardsSeedVersion {
		return nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, st := range seedStandards {
		id, err := ensureStandard(tx, st.Name, st.Family, st.Neutral, true)
		if err != nil {
			return err
		}
		// describe it only if it really is this standard (not one an alias of the new name led to) and it is built in
		// or has no description yet
		if _, err := tx.Exec(`UPDATE standards SET description = ?, family = CASE WHEN family = '' THEN ? ELSE family END
			WHERE id = ? AND name_norm = ? AND (builtin = 1 OR description = '')`, st.Desc, st.Family, id, NormalizeStandard(st.Name)); err != nil {
			return err
		}
		for _, a := range st.Aliases {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO standard_aliases(alias_norm, alias, standard_id) VALUES (?,?,?)`, NormalizeStandard(a), a, id); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(`INSERT INTO meta(key, value) VALUES ('standards_seed', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, standardsSeedVersion); err != nil {
		return err
	}
	return tx.Commit()
}

// lookupStandard finds a standard by name or alias (0 if unknown).
func lookupStandard(q queryer, name string) (int64, string, error) {
	n := NormalizeStandard(name)
	if n == "" {
		return 0, "", nil
	}
	var id int64
	var canon string
	err := q.QueryRow(`SELECT id, name FROM standards WHERE name_norm = ?`, n).Scan(&id, &canon)
	if err == nil {
		return id, canon, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", err
	}
	err = q.QueryRow(`SELECT s.id, s.name FROM standard_aliases a JOIN standards s ON s.id = a.standard_id WHERE a.alias_norm = ?`, n).Scan(&id, &canon)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	return id, canon, err
}

// ensureStandard returns the id of a standard, creating it when it is new (user-typed standards are learned).
func ensureStandard(q queryer, name, family string, neutral, builtin bool) (int64, error) {
	name = strings.Join(strings.Fields(name), " ")
	if id, _, err := lookupStandard(q, name); err != nil || id != 0 {
		return id, err
	}
	if NormalizeStandard(name) == "" || len([]rune(name)) > 60 {
		return 0, userErr("standard %q: 1–60 characters with letters or digits", name)
	}
	res, err := q.Exec(`INSERT INTO standards(name, name_norm, family, neutral, builtin) VALUES (?,?,?,?,?)`,
		name, NormalizeStandard(name), family, boolInt(neutral), boolInt(builtin))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// cleanPorts validates ports and resolves their standards (creating new ones).
func cleanPorts(q queryer, in []Port) ([]Port, []int64, error) {
	var out []Port
	var ids []int64
	for _, p := range in {
		p.Standard = strings.Join(strings.Fields(p.Standard), " ")
		p.Label = strings.TrimSpace(p.Label)
		if p.Standard == "" {
			continue
		}
		if p.Side == "" {
			p.Side = SidePlug
		}
		if !ValidSide(p.Side) {
			return nil, nil, userErr("port side must be plug, socket or neutral (got %q)", p.Side)
		}
		if p.Count <= 0 {
			p.Count = 1
		}
		if p.Count > 999 || len([]rune(p.Label)) > 60 {
			return nil, nil, userErr("port: count 1–999, label up to 60 characters")
		}
		id, err := ensureStandard(q, p.Standard, "", false, false)
		if err != nil {
			return nil, nil, err
		}
		_ = q.QueryRow(`SELECT name FROM standards WHERE id = ?`, id).Scan(&p.Standard) // canonical spelling
		out = append(out, p)
		ids = append(ids, id)
	}
	if len(out) > 30 {
		return nil, nil, userErr("at most 30 ports per entry")
	}
	return out, ids, nil
}

// entryTypeID returns the type of an item (0 for anything else).
func entryTypeID(q queryer, entryID int64) (int64, error) {
	var tid sql.NullInt64
	err := q.QueryRow(`SELECT type_id FROM entries WHERE id = ?`, entryID).Scan(&tid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return tid.Int64, err
}

// Ports of an entry (an item's ports are its type's).
func (s *Store) Ports(entryID int64) ([]Port, error) { return loadPorts(s.db, entryID) }

func loadPorts(q queryer, entryID int64) ([]Port, error) {
	tid, err := entryTypeID(q, entryID)
	if err != nil || tid == 0 {
		return []Port{}, err
	}
	return loadTypePorts(q, tid)
}

// SetPorts replaces the ports of an item's type (they are shared by all items of the type).
func (s *Store) SetPorts(entryID int64, ports []Port, actor string) ([]Port, error) {
	tid, err := entryTypeID(s.db, entryID)
	if err != nil {
		return nil, err
	}
	if tid == 0 {
		return nil, userErr("only items have ports")
	}
	if _, err := s.UpdateType(tid, TypeInput{Ports: &ports}); err != nil {
		return nil, err
	}
	return s.Ports(entryID)
}

// Standards lists the known standards (optionally filtered by a query), most used first.
func (s *Store) Standards(q string) ([]Standard, error) {
	rows, err := s.db.Query(`SELECT s.id, s.name, s.family, s.neutral, s.description,
		(SELECT COUNT(*) FROM type_ports p WHERE p.standard_id = s.id),
		COALESCE((SELECT group_concat(alias, '|') FROM standard_aliases a WHERE a.standard_id = s.id), '')
		FROM standards s`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	qn := NormalizeStandard(q)
	out := []Standard{}
	for rows.Next() {
		var st Standard
		var neutral int
		var aliases string
		if err := rows.Scan(&st.ID, &st.Name, &st.Family, &neutral, &st.Desc, &st.Uses, &aliases); err != nil {
			return nil, err
		}
		st.Neutral = neutral == 1
		if aliases != "" {
			st.Aliases = strings.Split(aliases, "|")
		}
		if qn != "" {
			hay := NormalizeStandard(st.Name) + " " + NormalizeStandard(st.Family) + " " + NormalizeStandard(st.Desc)
			for _, a := range st.Aliases {
				hay += " " + NormalizeStandard(a)
			}
			if !strings.Contains(hay, qn) {
				continue
			}
		}
		out = append(out, st)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Uses != out[j].Uses {
			return out[i].Uses > out[j].Uses
		}
		if out[i].Family != out[j].Family {
			return out[i].Family < out[j].Family
		}
		return naturalLess(out[i].Name, out[j].Name)
	})
	return out, rows.Err()
}

// ResolveStandard returns the canonical name of a standard (by name or alias), "" if unknown.
func (s *Store) ResolveStandard(name string) (string, error) {
	_, canon, err := lookupStandard(s.db, name)
	return canon, err
}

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
CREATE TABLE IF NOT EXISTS ports (
	id INTEGER PRIMARY KEY,
	entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
	standard_id INTEGER NOT NULL REFERENCES standards(id),
	side TEXT NOT NULL, count INTEGER NOT NULL DEFAULT 1, label TEXT NOT NULL DEFAULT '', pos INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS ports_entry ON ports(entry_id);
CREATE INDEX IF NOT EXISTS ports_standard ON ports(standard_id, side);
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

func (s *Store) ensurePorts() error {
	if _, err := s.db.Exec(portsSchema); err != nil {
		return err
	}
	var seeded string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = 'standards_seed'`).Scan(&seeded)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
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
		for _, a := range st.Aliases {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO standard_aliases(alias_norm, alias, standard_id) VALUES (?,?,?)`, NormalizeStandard(a), a, id); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(`INSERT INTO meta(key, value) VALUES ('standards_seed', '1')`); err != nil {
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

// writePorts replaces an entry's ports.
func writePorts(q queryer, entryID int64, ports []Port, ids []int64) error {
	if _, err := q.Exec(`DELETE FROM ports WHERE entry_id = ?`, entryID); err != nil {
		return err
	}
	for i, p := range ports {
		if _, err := q.Exec(`INSERT INTO ports(entry_id, standard_id, side, count, label, pos) VALUES (?,?,?,?,?,?)`,
			entryID, ids[i], p.Side, p.Count, p.Label, i); err != nil {
			return err
		}
	}
	return nil
}

// Ports of an entry.
func (s *Store) Ports(entryID int64) ([]Port, error) { return loadPorts(s.db, entryID) }

func loadPorts(q queryer, entryID int64) ([]Port, error) {
	rows, err := q.Query(`SELECT s.name, p.side, p.count, p.label FROM ports p JOIN standards s ON s.id = p.standard_id
		WHERE p.entry_id = ? ORDER BY p.pos, p.id`, entryID)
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

// SetPorts replaces the ports of an entry.
func (s *Store) SetPorts(entryID int64, ports []Port, actor string) ([]Port, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	e, err := getEntry(tx, entryID)
	if err != nil {
		return nil, err
	}
	if e.Kind != KindItem {
		return nil, userErr("only items have ports")
	}
	clean, ids, err := cleanPorts(tx, ports)
	if err != nil {
		return nil, err
	}
	if err := writePorts(tx, entryID, clean, ids); err != nil {
		return nil, err
	}
	if err := refreshFTS(tx, entryID); err != nil {
		return nil, err
	}
	if err := addEvent(tx, s.unix(), entryID, e.Name, "edited", "ports", actor); err != nil {
		return nil, err
	}
	if clean == nil {
		clean = []Port{}
	}
	return clean, tx.Commit()
}

// Standards lists the known standards (optionally filtered by a query), most used first.
func (s *Store) Standards(q string) ([]Standard, error) {
	rows, err := s.db.Query(`SELECT s.id, s.name, s.family, s.neutral,
		(SELECT COUNT(*) FROM ports p WHERE p.standard_id = s.id),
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
		if err := rows.Scan(&st.ID, &st.Name, &st.Family, &neutral, &st.Uses, &aliases); err != nil {
			return nil, err
		}
		st.Neutral = neutral == 1
		if aliases != "" {
			st.Aliases = strings.Split(aliases, "|")
		}
		if qn != "" {
			hay := NormalizeStandard(st.Name) + " " + NormalizeStandard(st.Family)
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

// seedStandards is a small starting catalogue; everything else is learned as users type it.
var seedStandards = []struct {
	Name, Family string
	Neutral      bool
	Aliases      []string
}{
	{"USB-A", "USB", false, []string{"USB Typ A", "USB Type A"}},
	{"USB-B", "USB", false, []string{"USB Typ B", "USB Type B"}},
	{"USB-C", "USB", false, []string{"USB Typ C", "USB Type C", "Type-C"}},
	{"Micro-USB", "USB", false, []string{"Micro USB B", "microUSB"}},
	{"Mini-USB", "USB", false, []string{"Mini USB B"}},
	{"Lightning", "USB", false, nil},
	{"HDMI", "Video", false, nil},
	{"Mini-HDMI", "Video", false, []string{"HDMI Typ C"}},
	{"Micro-HDMI", "Video", false, []string{"HDMI Typ D"}},
	{"DisplayPort", "Video", false, []string{"DP"}},
	{"Mini DisplayPort", "Video", false, []string{"mDP", "Mini DP"}},
	{"DVI", "Video", false, nil},
	{"VGA", "Video", false, nil},
	{"Klinke 3,5 mm", "Audio", false, []string{"3.5 mm jack", "Miniklinke", "AUX", "TRS 3.5"}},
	{"Klinke 6,35 mm", "Audio", false, []string{"6.3 mm jack", "6,3 mm Klinke", "Großklinke"}},
	{"XLR", "Audio", false, []string{"XLR 3-pol"}},
	{"Cinch", "Audio", false, []string{"RCA"}},
	{"Toslink", "Audio", false, []string{"optisch", "optical"}},
	{"Speakon", "Audio", false, nil},
	{"RJ45", "Netzwerk", false, []string{"Ethernet", "LAN", "8P8C"}},
	{"RJ11", "Netzwerk", false, nil},
	{"Schuko", "Strom", false, []string{"Typ F", "CEE 7/4"}},
	{"Eurostecker", "Strom", false, []string{"Typ C", "CEE 7/16"}},
	{"IEC C13/C14", "Strom", false, []string{"Kaltgeräte", "C13", "C14", "Kaltgerätestecker"}},
	{"IEC C7/C8", "Strom", false, []string{"C7", "C8", "Euro 8", "Doppelnut"}},
	{"IEC C5/C6", "Strom", false, []string{"C5", "C6", "Kleeblatt", "Mickey Mouse"}},
	{"powerCON", "Strom", false, nil},
	{"powerCON TRUE1", "Strom", false, nil},
	{"CEE 16 A blau", "Strom", false, []string{"CEE blau", "Camping-Stecker"}},
	{"CEE 32 A rot", "Strom", false, nil},
	{"Hohlstecker 5,5×2,1", "Strom", false, []string{"barrel 5.5x2.1", "DC 5.5x2.1"}},
	{"Hohlstecker 5,5×2,5", "Strom", false, []string{"barrel 5.5x2.5", "DC 5.5x2.5"}},
	{"Anderson Powerpole", "Strom", true, nil},
	{"AA", "Batterie", false, []string{"Mignon", "LR6"}},
	{"AAA", "Batterie", false, []string{"LR03"}},
	{"C", "Batterie", false, []string{"Baby", "LR14"}},
	{"D", "Batterie", false, []string{"Mono", "LR20"}},
	{"9V", "Batterie", false, []string{"9V-Block", "E-Block", "6LR61"}},
	{"CR2032", "Batterie", false, nil},
	{"CR123A", "Batterie", false, nil},
	{"18650", "Batterie", false, nil},
	{"LR44", "Batterie", false, []string{"AG13"}},
	{"E27", "Leuchtmittel", false, nil},
	{"E14", "Leuchtmittel", false, nil},
	{"GU10", "Leuchtmittel", false, nil},
	{"GU5.3", "Leuchtmittel", false, []string{"MR16"}},
	{"G9", "Leuchtmittel", false, nil},
	{"B22", "Leuchtmittel", false, nil},
	{"SD", "Speicherkarte", false, []string{"SDHC", "SDXC"}},
	{"microSD", "Speicherkarte", false, []string{"microSDHC", "microSDXC"}},
	{"M3", "Gewinde", false, nil},
	{"M4", "Gewinde", false, nil},
	{"M5", "Gewinde", false, nil},
	{"M6", "Gewinde", false, nil},
	{"M8", "Gewinde", false, nil},
	{"1/4\" Stativgewinde", "Gewinde", false, []string{"1/4-20 UNC", "Stativschraube"}},
	{"3/8\" Stativgewinde", "Gewinde", false, []string{"3/8-16 UNC"}},
	{"PH1", "Schraubenantrieb", false, []string{"Phillips 1", "Kreuz 1"}},
	{"PH2", "Schraubenantrieb", false, []string{"Phillips 2", "Kreuz 2"}},
	{"PZ2", "Schraubenantrieb", false, []string{"Pozidriv 2"}},
	{"T20", "Schraubenantrieb", false, []string{"Torx 20", "TX20"}},
	{"T25", "Schraubenantrieb", false, []string{"Torx 25", "TX25"}},
	{"Innensechskant 4 mm", "Schraubenantrieb", false, []string{"Inbus 4", "Hex 4"}},
	{"GEKA", "Schlauch", true, []string{"Klauenkupplung"}},
	{"Gardena-Klick", "Schlauch", false, []string{"Schlauchsteckverbinder"}},
	{"Canon EF", "Objektiv", false, []string{"EF"}},
	{"Canon RF", "Objektiv", false, []string{"RF"}},
	{"Sony E", "Objektiv", false, []string{"E-Mount"}},
	{"Nikon F", "Objektiv", false, nil},
	{"Nikon Z", "Objektiv", false, nil},
	{"Micro Four Thirds", "Objektiv", false, []string{"MFT", "M4/3"}},
}

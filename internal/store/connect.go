package store

import (
	"database/sql"
	"sort"
	"strconv"
)

// Endpoint is an open port somebody wants to connect: "the laptop's USB-C socket", "the monitor's HDMI socket".
type Endpoint struct {
	Standard string `json:"standard"`
	Side     string `json:"side"`
}

// ConnPiece is one item used in a connection, with the port that plugs into the previous open end and the port that
// becomes the next open end.
type ConnPiece struct {
	Summary
	In  Port `json:"in"`
	Out Port `json:"out"`
}

// Connection is one way to get from an endpoint to another.
type Connection struct {
	Pieces  []ConnPiece `json:"pieces"`   // empty = the two endpoints fit directly
	OffSite int         `json:"off_site"` // pieces outside the preferred site
	Busy    int         `json:"busy"`     // pieces in use or lent out – shown with a hint, never hidden
}

// ConnectOptions tune FindConnection.
type ConnectOptions struct {
	Site      int64 // prefer pieces below this site (0 = no preference)
	MaxPieces int   // longest chain (default 4)
	Limit     int   // number of alternatives (default 5)
}

type piece struct {
	sum   Summary
	site  int64
	avail int // how many of this item exist
	ports []Port
}

type portRow struct {
	entry int64
	p     Port
}

// loadPortRows reads every item port.
func (s *Store) loadPortRows() ([]portRow, error) {
	rows, err := s.db.Query(`SELECT e.id, st.name, p.side, p.count, p.label FROM entries e
		JOIN type_ports p ON p.type_id = e.type_id JOIN standards st ON st.id = p.standard_id
		WHERE e.kind = 'item' ORDER BY e.id, p.pos, p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []portRow
	for rows.Next() {
		var r portRow
		if err := rows.Scan(&r.entry, &r.p.Standard, &r.p.Side, &r.p.Count, &r.p.Label); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) summaryWithPath(t tree, id int64) (Summary, error) {
	x, err := scanSummary(s.db.QueryRow(`SELECT `+summaryCols+` FROM entries e WHERE e.id = ?`, id))
	if err != nil {
		return x, err
	}
	x.Path = t.path(id)
	return x, nil
}

func (s *Store) canonEndpoint(e Endpoint) (Endpoint, error) {
	if !ValidSide(e.Side) {
		return e, userErr("side must be plug, socket or neutral (got %q)", e.Side)
	}
	canon, err := s.ResolveStandard(e.Standard)
	if err != nil {
		return e, err
	}
	if canon == "" {
		return e, userErr("unknown standard %q – no item in the inventory has it", e.Standard)
	}
	e.Standard = canon
	return e, nil
}

func fits(open Endpoint, p Port) bool { return open.Standard == p.Standard && Mates(open.Side, p.Side) }

// FindConnection searches chains of cables/adapters (items with two or more ports) that connect from to to: the first
// piece plugs into from, each next piece into the previous piece's other port, and the last open port fits to.
// Shortest chains first, then those with the fewest pieces outside opts.Site; an item is never used more often than
// it exists.
func (s *Store) FindConnection(from, to Endpoint, opts ConnectOptions) ([]Connection, error) {
	var err error
	if from, err = s.canonEndpoint(from); err != nil {
		return nil, err
	}
	if to, err = s.canonEndpoint(to); err != nil {
		return nil, err
	}
	if opts.MaxPieces <= 0 || opts.MaxPieces > 6 {
		opts.MaxPieces = 4
	}
	if opts.Limit <= 0 || opts.Limit > 20 {
		opts.Limit = 5
	}
	if fits(from, Port{Standard: to.Standard, Side: to.Side}) {
		return []Connection{{Pieces: []ConnPiece{}}}, nil
	}
	rows, err := s.loadPortRows()
	if err != nil {
		return nil, err
	}
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	byEntry := map[int64]*piece{}
	var order []int64
	for _, r := range rows {
		pc, ok := byEntry[r.entry]
		if !ok {
			pc = &piece{}
			byEntry[r.entry] = pc
			order = append(order, r.entry)
		}
		pc.ports = append(pc.ports, r.p)
	}
	var pieces []*piece
	for _, id := range order {
		pc := byEntry[id]
		slots := 0
		for _, p := range pc.ports {
			slots += p.Count
		}
		if slots < 2 { // a battery or a single plug is never a link in a chain
			continue
		}
		sum, err := s.summaryWithPath(t, id)
		if err != nil {
			return nil, err
		}
		pc.sum = sum
		pc.avail = 1
		if sum.Quantity != nil {
			pc.avail = int(*sum.Quantity)
		}
		if sum.Bulk {
			pc.avail = 99 // loose stock: there are always some
		}
		if len(sum.Path) > 0 {
			pc.site = sum.Path[0].ID
		}
		if pc.avail > 0 {
			pieces = append(pieces, pc)
		}
	}

	type partial struct {
		open  Endpoint
		steps []ConnPiece
		used  map[int64]int
	}
	var found []Connection
	level := []partial{{open: from, used: map[int64]int{}}}
	shortest := 0
	for depth := 1; depth <= opts.MaxPieces && len(level) > 0; depth++ {
		if shortest > 0 && depth > shortest+1 {
			break
		}
		var next []partial
		for _, pa := range level {
			for _, pc := range pieces {
				if pa.used[pc.sum.ID] >= pc.avail {
					continue
				}
				for i, in := range pc.ports {
					if !fits(pa.open, in) {
						continue
					}
					for j, out := range pc.ports {
						if j == i && out.Count < 2 {
							continue
						}
						step := ConnPiece{Summary: pc.sum, In: in, Out: out}
						steps := append(append([]ConnPiece{}, pa.steps...), step)
						openNext := Endpoint{Standard: out.Standard, Side: out.Side}
						if fits(openNext, Port{Standard: to.Standard, Side: to.Side}) {
							c := Connection{Pieces: steps}
							for _, st := range steps {
								if opts.Site != 0 && (len(st.Path) == 0 || st.Path[0].ID != opts.Site) {
									c.OffSite++
								}
								if st.InUse || st.Lent > 0 {
									c.Busy++
								}
							}
							found = append(found, c)
							if shortest == 0 {
								shortest = depth
							}
							continue
						}
						if len(next) >= 5000 { // keep the search bounded on big inventories
							continue
						}
						used := make(map[int64]int, len(pa.used)+1)
						for k, v := range pa.used {
							used[k] = v
						}
						used[pc.sum.ID]++
						next = append(next, partial{open: openNext, steps: steps, used: used})
					}
				}
			}
		}
		level = next
	}
	sort.SliceStable(found, func(i, j int) bool {
		if len(found[i].Pieces) != len(found[j].Pieces) {
			return len(found[i].Pieces) < len(found[j].Pieces)
		}
		if found[i].OffSite != found[j].OffSite {
			return found[i].OffSite < found[j].OffSite
		}
		return found[i].Busy < found[j].Busy
	})
	// drop duplicates (same items in the same order, e.g. via the other identical port)
	seen := map[string]bool{}
	out := []Connection{}
	for _, c := range found {
		key := ""
		for _, p := range c.Pieces {
			key += strconv.FormatInt(p.ID, 10) + ">" + p.Out.Standard + p.Out.Side + ";"
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
		if len(out) >= opts.Limit {
			break
		}
	}
	return out, nil
}

// Fit is an item with a port that fits a given port.
type Fit struct {
	Summary
	Port Port `json:"port"` // the fitting port of this item
}

// FitsFor lists the items that have a port fitting the endpoint (one step – for chains use FindConnection).
func (s *Store) FitsFor(e Endpoint, exclude int64) ([]Fit, error) {
	var err error
	if e, err = s.canonEndpoint(e); err != nil {
		return nil, err
	}
	rows, err := s.loadPortRows()
	if err != nil {
		return nil, err
	}
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	out := []Fit{}
	seen := map[int64]bool{}
	for _, r := range rows {
		if r.entry == exclude || seen[r.entry] || !fits(e, r.p) {
			continue
		}
		sum, err := s.summaryWithPath(t, r.entry)
		if err != nil {
			if err == sql.ErrNoRows {
				continue
			}
			return nil, err
		}
		seen[r.entry] = true
		out = append(out, Fit{Summary: sum, Port: r.p})
	}
	return out, nil
}

// PortFits is one port of an entry with what fits it.
type PortFits struct {
	Port Port  `json:"port"`
	Fits []Fit `json:"fits"`
}

// FitsForEntry answers "what fits this?" for every port of an entry.
func (s *Store) FitsForEntry(id int64) ([]PortFits, error) {
	ports, err := s.Ports(id)
	if err != nil {
		return nil, err
	}
	out := []PortFits{}
	for _, p := range ports {
		f, err := s.FitsFor(Endpoint{Standard: p.Standard, Side: p.Side}, id)
		if err != nil {
			return nil, err
		}
		out = append(out, PortFits{Port: p, Fits: f})
	}
	return out, nil
}

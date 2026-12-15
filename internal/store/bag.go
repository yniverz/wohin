package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
)

// The bag: packing things for a project. Things put into the bag leave their place for real (they are not "loose"
// and not in some room) and remember where they came from. At the end they are unpacked all at once – to one place,
// optionally marked in use for a project – or put back where they came from.
//
// The bag is a built-in site that is itself a place (like a car), created on first use and flagged entries.bag = 1.
// It is hidden from the sites list, the place pickers and the placement suggestions; it has its own view. Direct
// children of the bag carry bag_from (their old place) and bag_since. Packing state (open, project) lives in meta.

// DefaultBagName is the name the bag gets when it is created (it can be renamed like any site).
const DefaultBagName = "Rucksack"

// BagItem is one thing in the bag with where it came from.
type BagItem struct {
	Summary
	FromID int64      `json:"from_id,omitempty"`
	From   []PathPart `json:"from,omitempty"` // the old place, top first, the place itself last
	Since  int64      `json:"since,omitempty"`
}

// BagState is the bag and what is in it.
type BagState struct {
	ID        int64     `json:"id"` // 0 = no bag yet
	Name      string    `json:"name"`
	Open      bool      `json:"open"` // packing has started (or something is in it)
	ProjectID *int64    `json:"project_id,omitempty"`
	Project   string    `json:"project,omitempty"`
	Items     []BagItem `json:"items"`
}

// BagResult says what unpacking or putting back did.
type BagResult struct {
	Done    []string `json:"done"`              // what left the bag
	Used    []string `json:"used,omitempty"`    // … and is now in use for the project
	Skipped []string `json:"skipped,omitempty"` // "name: why"
	To      string   `json:"to,omitempty"`
	Project string   `json:"project,omitempty"`
	Closed  bool     `json:"closed,omitempty"` // the bag is empty now and packing ended
}

// BagUnpackRequest is what BagUnpack takes.
type BagUnpackRequest struct {
	IDs       []int64 `json:"ids"` // empty = everything in the bag
	To        int64   `json:"to"`
	ProjectID *int64  `json:"project_id"` // nil and no project = the project packing started with
	Project   string  `json:"project"`
	NoProject bool    `json:"no_project"` // unpack without marking anything in use
}

func (s *Store) ensureBag() error {
	if err := addColumns(s.db, "entries", map[string]string{
		"bag":       `ALTER TABLE entries ADD COLUMN bag INTEGER NOT NULL DEFAULT 0`,
		"bag_from":  `ALTER TABLE entries ADD COLUMN bag_from INTEGER REFERENCES entries(id) ON DELETE SET NULL`,
		"bag_since": `ALTER TABLE entries ADD COLUMN bag_since INTEGER`,
	}); err != nil {
		return err
	}
	_, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS entries_bag_from ON entries(bag_from)`)
	return err
}

// bagID is the bag's entry id (0 if there is none yet).
func bagID(q queryer) (int64, error) {
	var id int64
	err := q.QueryRow(`SELECT id FROM entries WHERE bag = 1 ORDER BY id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// ensureBagEntry returns the bag, creating it on first use.
func (s *Store) ensureBagEntry(tx queryer, actor string) (int64, error) {
	id, err := bagID(tx)
	if err != nil || id != 0 {
		return id, err
	}
	now := s.unix()
	res, err := tx.Exec(`INSERT INTO entries(kind, parent_id, name, description, category, tags, unit, props, notes, created, updated, direct, label, bag)
		VALUES ('site', NULL, ?, '', '', '[]', '', '[]', '', ?, ?, 1, '', 1)`, DefaultBagName, now, now)
	if err != nil {
		return 0, err
	}
	id, _ = res.LastInsertId()
	if err := refreshFTS(tx, id); err != nil {
		return 0, err
	}
	return id, addEvent(tx, now, id, DefaultBagName, "created", "the bag", actor)
}

func metaGet(q queryer, key string) (string, error) {
	var v string
	err := q.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

func metaSet(q queryer, key, value string) error {
	if value == "" {
		_, err := q.Exec(`DELETE FROM meta WHERE key = ?`, key)
		return err
	}
	_, err := q.Exec(`INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// bagProject is the project packing started with (0 = none, or it is gone / finished).
func bagProject(q queryer) (int64, string, error) {
	v, err := metaGet(q, "bag_project")
	if err != nil || v == "" {
		return 0, "", err
	}
	id, _ := strconv.ParseInt(v, 10, 64)
	var name, status string
	if err := q.QueryRow(`SELECT name, status FROM projects WHERE id = ?`, id).Scan(&name, &status); err != nil || status != ProjectActive {
		return 0, "", nil
	}
	return id, name, nil
}

// Bag returns the bag with its contents (attached accessories of things in the bag are listed too, with their main item).
func (s *Store) Bag() (BagState, error) {
	st := BagState{Name: DefaultBagName, Items: []BagItem{}}
	id, err := bagID(s.db)
	if err != nil {
		return st, err
	}
	open, err := metaGet(s.db, "bag_open")
	if err != nil {
		return st, err
	}
	st.Open = open == "1"
	if pid, pname, err := bagProject(s.db); err != nil {
		return st, err
	} else if pid != 0 {
		st.ProjectID, st.Project = &pid, pname
	}
	if id == 0 {
		return st, nil
	}
	st.ID = id
	if e, err := getEntry(s.db, id); err == nil {
		st.Name = e.Name
	}
	t, err := loadTree(s.db)
	if err != nil {
		return st, err
	}
	rows, err := s.db.Query(`SELECT `+summaryCols+`, COALESCE(e.bag_from, 0), COALESCE(e.bag_since, 0) FROM entries e WHERE e.parent_id = ? ORDER BY e.bag_since, e.id`, id)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var it BagItem
		sum, err := scanSummary(rows, &it.FromID, &it.Since)
		if err != nil {
			return st, err
		}
		it.Summary = sum
		if it.FromID != 0 {
			if n, ok := t[it.FromID]; ok {
				it.From = append(t.path(it.FromID), n.part)
			}
		}
		st.Items = append(st.Items, it)
	}
	if len(st.Items) > 0 {
		st.Open = true
	}
	return st, rows.Err()
}

// BagStart starts packing (optionally for a project: id, name – a new name creates it – or "me").
func (s *Store) BagStart(r UseRequest, actor string) (BagState, error) {
	s.mu.Lock()
	tx, err := s.db.Begin()
	if err != nil {
		s.mu.Unlock()
		return BagState{}, err
	}
	err = func() error {
		defer tx.Rollback()
		if _, err := s.ensureBagEntry(tx, actor); err != nil {
			return err
		}
		pid, _, err := s.resolveProject(tx, r)
		if err != nil {
			return err
		}
		if err := metaSet(tx, "bag_open", "1"); err != nil {
			return err
		}
		pv := ""
		if pid != 0 {
			pv = strconv.FormatInt(pid, 10)
		}
		if err := metaSet(tx, "bag_project", pv); err != nil {
			return err
		}
		return tx.Commit()
	}()
	s.mu.Unlock()
	if err != nil {
		return BagState{}, err
	}
	return s.Bag()
}

// BagClose ends packing; the bag must be empty (unpack or put back first).
func (s *Store) BagClose() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	bag, err := bagID(s.db)
	if err != nil {
		return err
	}
	if bag != 0 {
		var n int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM entries WHERE parent_id = ?`, bag).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return userErr("the bag still holds %d things – unpack them or put them back first", n)
		}
	}
	if err := metaSet(s.db, "bag_open", ""); err != nil {
		return err
	}
	return metaSet(s.db, "bag_project", "")
}

// BagAddResult says what went into the bag.
type BagAddResult struct {
	Entry Entry  `json:"entry"` // the entry now in the bag (a new one when only some pieces were taken)
	From  string `json:"from"`
	Note  string `json:"note,omitempty"` // e.g. "it is in use for …" – it stays in use
}

// BagAdd puts an item or box into the bag. qty (counted items only): take just that many pieces – they become an
// entry of their own in the bag (or join one from the same place); nil = the whole entry. Attached accessories come along.
func (s *Store) BagAdd(id int64, qty *int64, actor string) (BagAddResult, error) {
	var res BagAddResult
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	e, err := getEntry(tx, id)
	if err != nil {
		return res, err
	}
	if e.Kind != KindItem && e.Kind != KindBox {
		return res, userErr("only items and boxes go into the bag")
	}
	if e.Bulk {
		return res, errBulk(e)
	}
	if e.ParentID == nil {
		return res, userErr("%q has no place", e.Name)
	}
	bag, err := s.ensureBagEntry(tx, actor)
	if err != nil {
		return res, err
	}
	t, err := loadTree(tx)
	if err != nil {
		return res, err
	}
	if *e.ParentID == bag || t.under(id, bag) {
		return res, userErr("%q is already in the bag", e.Name)
	}
	from := *e.ParentID
	res.From = describe(tx, from)
	now := s.unix()
	target := id
	if qty != nil && e.Quantity == nil && *qty != 1 {
		return res, userErr("%q is a single thing – take it as a whole", e.Name)
	}
	if qty != nil && e.Quantity != nil && *qty < *e.Quantity {
		mr, err := s.moveQtyTx(tx, id, MoveQtyRequest{Quantity: *qty, To: bag}, actor)
		if err != nil {
			return res, err
		}
		target = mr.Target.ID
		if _, err := tx.Exec(`UPDATE entries SET bag_from = COALESCE(bag_from, ?), bag_since = COALESCE(bag_since, ?) WHERE id = ?`, from, now, target); err != nil {
			return res, err
		}
	} else {
		if qty != nil && e.Quantity != nil && *qty > *e.Quantity {
			return res, userErr("%q: only %d there", e.Name, *e.Quantity)
		}
		if busy, err := busyText(tx, e); err != nil {
			return res, err
		} else if busy != "" {
			res.Note = busy + " – it stays that way"
		}
		if _, err := s.moveTx(tx, id, bag, actor); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`UPDATE entries SET bag_from = ?, bag_since = ? WHERE id = ?`, from, now, id); err != nil {
			return res, err
		}
	}
	if err := metaSet(tx, "bag_open", "1"); err != nil {
		return res, err
	}
	if res.Entry, err = getEntry(tx, target); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// busyText says whether something is in use or lent ("" if neither).
func busyText(q queryer, e Entry) (string, error) {
	used, nUses, err := usedUnits(q, e.ID)
	if err != nil {
		return "", err
	}
	lent, nLoans, err := openLent(q, e.ID)
	if err != nil {
		return "", err
	}
	switch {
	case nUses > 0 && nLoans > 0:
		return fmt.Sprintf("%d in use, %d lent", used, lent), nil
	case nUses > 0:
		return "it is in use", nil
	case nLoans > 0:
		return "it is lent out", nil
	}
	return "", nil
}

// bagContents lists the bag's direct children to work on: ids (empty = all), things that are not accessories first,
// so attached accessories travel with their main item.
func bagContents(tx queryer, bag int64, ids []int64) ([]Entry, []string, error) {
	rows, err := tx.Query(`SELECT id FROM entries WHERE parent_id = ? ORDER BY (goes_with IS NOT NULL AND attached = 1), bag_since, id`, bag)
	if err != nil {
		return nil, nil, err
	}
	var all []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, nil, err
		}
		all = append(all, id)
	}
	rows.Close()
	want := map[int64]bool{}
	for _, id := range ids {
		want[id] = true
	}
	var out []Entry
	var skipped []string
	in := map[int64]bool{}
	for _, id := range all {
		in[id] = true
		if len(ids) > 0 && !want[id] {
			continue
		}
		e, err := getEntry(tx, id)
		if err != nil {
			return nil, nil, err
		}
		out = append(out, e)
	}
	for _, id := range ids {
		if !in[id] {
			skipped = append(skipped, fmt.Sprintf("#%d: not in the bag", id))
		}
	}
	return out, skipped, nil
}

// plainStock: a counted entry that is nothing but a number of pieces (no code, photos, extra codes, accessories,
// uses or loans) – it can simply be added to matching stock and disappear.
func plainStock(q queryer, e Entry) (bool, error) {
	if e.Kind != KindItem || e.Quantity == nil || e.TypeID == nil || e.Code != "" || e.GoesWith != nil {
		return false, nil
	}
	var n int
	err := q.QueryRow(`SELECT (SELECT COUNT(*) FROM photos WHERE entry_id = ?) + (SELECT COUNT(*) FROM aliases WHERE entry_id = ?)
		+ (SELECT COUNT(*) FROM entries WHERE goes_with = ?) + (SELECT COUNT(*) FROM uses WHERE entry_id = ? AND ended IS NULL)
		+ (SELECT COUNT(*) FROM loans WHERE entry_id = ? AND returned IS NULL)`, e.ID, e.ID, e.ID, e.ID, e.ID).Scan(&n)
	return n == 0, err
}

// placeFromBag puts an entry from the bag to a place: counted plain stock joins a matching entry there (and the bag
// entry disappears), everything else moves. It returns the entry that holds the pieces now and, when they joined
// other stock, how many were added (nil when the entry itself moved).
func (s *Store) placeFromBag(tx queryer, e Entry, to int64, actor string) (int64, *int64, error) {
	if ok, err := plainStock(tx, e); err != nil {
		return 0, nil, err
	} else if ok {
		if err := checkParent(tx, KindItem, &to); err != nil {
			return 0, nil, err
		}
		tid, err := mergeTarget(tx, e, to)
		if err != nil {
			return 0, nil, err
		}
		if tid != 0 {
			now := s.unix()
			if _, err := tx.Exec(`UPDATE entries SET quantity = quantity + ?, updated = ? WHERE id = ?`, *e.Quantity, now, tid); err != nil {
				return 0, nil, err
			}
			if err := addEvent(tx, now, tid, describe(tx, tid), "quantity", fmt.Sprintf("+%d from %s", *e.Quantity, describe(tx, *e.ParentID)), actor); err != nil {
				return 0, nil, err
			}
			for _, q := range []string{`DELETE FROM entries_fts WHERE rowid = ?`, `DELETE FROM entries WHERE id = ?`} {
				if _, err := tx.Exec(q, e.ID); err != nil {
					return 0, nil, err
				}
			}
			if err := addEvent(tx, now, e.ID, e.Name, "merged", fmt.Sprintf("%d into #%d in %s", *e.Quantity, tid, describe(tx, to)), actor); err != nil {
				return 0, nil, err
			}
			return tid, e.Quantity, nil
		}
	}
	if _, err := s.moveTx(tx, e.ID, to, actor); err != nil {
		return 0, nil, err
	}
	return e.ID, nil, nil
}

// bagDone ends packing when the bag is empty.
func bagDone(tx queryer, bag int64) (bool, error) {
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM entries WHERE parent_id = ?`, bag).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	if err := metaSet(tx, "bag_open", ""); err != nil {
		return false, err
	}
	return true, metaSet(tx, "bag_project", "")
}

// BagReturn puts things from the bag back where they came from (ids empty = all). An accessory that was taken from
// its main item's place goes back onto it.
func (s *Store) BagReturn(ids []int64, actor string) (BagResult, error) {
	res := BagResult{Done: []string{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	bag, err := bagID(tx)
	if err != nil || bag == 0 {
		return res, err
	}
	list, skipped, err := bagContents(tx, bag, ids)
	if err != nil {
		return res, err
	}
	res.Skipped = skipped
	for _, x := range list {
		e, err := getEntry(tx, x.ID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return res, err
		}
		if e.ParentID == nil || *e.ParentID != bag {
			continue // went along with its main item
		}
		var from sql.NullInt64
		if err := tx.QueryRow(`SELECT bag_from FROM entries WHERE id = ?`, e.ID).Scan(&from); err != nil {
			return res, err
		}
		if !from.Valid {
			res.Skipped = append(res.Skipped, e.Name+": its old place is unknown or gone – unpack it to a place instead")
			continue
		}
		if e.GoesWith != nil && !e.Attached {
			if m, err := getEntry(tx, *e.GoesWith); err == nil && m.ParentID != nil && *m.ParentID == from.Int64 {
				if _, err := s.attachTx(tx, e.ID, m.ID, actor); err != nil {
					return res, err
				}
				if _, err := tx.Exec(`UPDATE entries SET bag_from = NULL, bag_since = NULL WHERE id = ?`, e.ID); err != nil {
					return res, err
				}
				res.Done = append(res.Done, e.Name)
				continue
			}
		}
		if _, _, err := s.placeFromBag(tx, e, from.Int64, actor); err != nil {
			var ue *UserError
			if errors.As(err, &ue) {
				res.Skipped = append(res.Skipped, e.Name+": "+ue.Msg)
				continue
			}
			return res, err
		}
		res.Done = append(res.Done, e.Name)
	}
	if res.Closed, err = bagDone(tx, bag); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// BagUnpack puts things from the bag (ids empty = all) to one place and marks the items in use for a project (the
// one packing started with unless another or none is given). Something already in use stays in use as it is.
func (s *Store) BagUnpack(r BagUnpackRequest, actor string) (BagResult, error) {
	res := BagResult{Done: []string{}}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	bag, err := bagID(tx)
	if err != nil {
		return res, err
	}
	if bag == 0 {
		return res, userErr("the bag is empty")
	}
	to, err := getEntry(tx, r.To)
	if errors.Is(err, ErrNotFound) {
		return res, userErr("place %d does not exist", r.To)
	}
	if err != nil {
		return res, err
	}
	t, err := loadTree(tx)
	if err != nil {
		return res, err
	}
	if to.ID == bag || t.under(to.ID, bag) {
		return res, userErr("choose a place outside the bag")
	}
	res.To = describe(tx, to.ID)
	var pid int64
	if !r.NoProject {
		if r.ProjectID != nil || r.Project != "" {
			if pid, res.Project, err = s.resolveProject(tx, UseRequest{ProjectID: r.ProjectID, Project: r.Project}); err != nil {
				return res, err
			}
		} else if pid, res.Project, err = bagProject(tx); err != nil {
			return res, err
		}
	}
	list, skipped, err := bagContents(tx, bag, r.IDs)
	if err != nil {
		return res, err
	}
	res.Skipped = skipped
	if len(list) == 0 {
		return res, userErr("nothing to unpack")
	}
	for _, x := range list {
		e, err := getEntry(tx, x.ID)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return res, err
		}
		if e.ParentID == nil || *e.ParentID != bag {
			continue // went along with its main item
		}
		held, n, err := s.placeFromBag(tx, e, to.ID, actor)
		if err != nil {
			var ue *UserError
			if errors.As(err, &ue) {
				res.Skipped = append(res.Skipped, e.Name+": "+ue.Msg)
				continue
			}
			return res, err
		}
		res.Done = append(res.Done, e.Name)
		if pid == 0 || e.Kind != KindItem {
			continue
		}
		if n == nil && e.Quantity == nil { // a single thing already in use or lent stays as it is
			if busy, err := busyText(tx, e); err != nil {
				return res, err
			} else if busy != "" {
				res.Skipped = append(res.Skipped, e.Name+": "+busy+" – left as it is")
				continue
			}
		}
		p := pid
		if _, err := s.startUse(tx, held, UseRequest{ProjectID: &p, Quantity: n}, actor); err != nil {
			var ue *UserError
			if errors.As(err, &ue) {
				res.Skipped = append(res.Skipped, e.Name+": not marked in use – "+ue.Msg)
				continue
			}
			return res, err
		}
		res.Used = append(res.Used, e.Name)
	}
	if res.Closed, err = bagDone(tx, bag); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// bagInfo is the bag part of an entry's full view.
func (s *Store) bagInfo(f *Full) error {
	bag, err := bagID(s.db)
	if err != nil || bag == 0 {
		return err
	}
	if f.ID == bag {
		f.IsBag = true
		return nil
	}
	if f.ParentID == nil || *f.ParentID != bag {
		return nil
	}
	f.InBag = true
	var from sql.NullInt64
	if err := s.db.QueryRow(`SELECT bag_from FROM entries WHERE id = ?`, f.ID).Scan(&from); err != nil {
		return err
	}
	if from.Valid {
		p, err := s.Path(from.Int64)
		if err != nil {
			return err
		}
		if e, err := getEntry(s.db, from.Int64); err == nil {
			p = append(p, PathPart{ID: e.ID, Name: e.Name, Kind: e.Kind, Code: e.Code})
		}
		f.BagFrom = p
	}
	return nil
}

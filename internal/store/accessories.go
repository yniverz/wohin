package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Accessories: an item can belong to another item ("goes with" – the sticker printer's USB cable). Both stay separate
// entries with their own type, codes, photos and history; it is a relation, not nesting (nothing goes inside an item).
//
//   - attached: the accessory is with its main item – it sits where the main item sits and moves along with it.
//   - taken out: it still belongs to the main item (shown there as "normally goes with it"), but it lives somewhere
//     else of its own. Putting it back = attaching it again.
//   - detached: the link is gone; it is an ordinary standalone item.
//
// Accessories can have accessories (printer ← power supply ← IEC cable), up to maxAccessoryDepth levels, never in a
// loop. "Attached" always means "with its direct main item": an attached accessory sits where that item sits, so a
// whole attached subtree sits with the top item and moves along with it; taking out a middle item takes its attached
// subtree with it. Taking a main item along, using it for a project or lending it takes its attached subtree along
// too (unless asked not to); ending that use or returning that loan ends theirs, all the way down.

// ensureAccessories adds the columns; it runs right after ensureLoans, before anything reads entries (uses.with_use is
// added by ensureProjects, which creates that table).
func (s *Store) ensureAccessories() error {
	if err := addColumns(s.db, "entries", map[string]string{
		"goes_with": `ALTER TABLE entries ADD COLUMN goes_with INTEGER REFERENCES entries(id) ON DELETE SET NULL`,
		"attached":  `ALTER TABLE entries ADD COLUMN attached INTEGER NOT NULL DEFAULT 0`,
	}); err != nil {
		return err
	}
	if err := addColumns(s.db, "loans", map[string]string{
		"with_loan": `ALTER TABLE loans ADD COLUMN with_loan INTEGER`, // lent together with this loan of the main item
	}); err != nil {
		return err
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS entries_goes_with ON entries(goes_with)`); err != nil {
		return err
	}
	// since 0.11 taking out always names another place: one still lying with its main item is attached
	var done string
	if err := s.db.QueryRow(`SELECT value FROM meta WHERE key = 'takeout_v1'`).Scan(&done); errors.Is(err, sql.ErrNoRows) {
		if _, err := s.db.Exec(`UPDATE entries SET attached = 1 WHERE goes_with IS NOT NULL AND attached = 0
			AND parent_id = (SELECT m.parent_id FROM entries m WHERE m.id = entries.goes_with)`); err != nil {
			return err
		}
		if _, err := s.db.Exec(`INSERT INTO meta(key, value) VALUES ('takeout_v1', '1')`); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	return nil
}

// addColumns adds the columns a table does not have yet.
func addColumns(q queryer, table string, ddl map[string]string) error {
	cols := map[string]bool{}
	rows, err := q.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var def sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &def, &pk); err != nil {
			rows.Close()
			return err
		}
		cols[name] = true
	}
	rows.Close()
	for col, stmt := range ddl {
		if !cols[col] {
			if _, err := q.Exec(stmt); err != nil {
				return err
			}
		}
	}
	return nil
}

// maxAccessoryDepth is the most levels a tree of accessories may have, the top item included.
const maxAccessoryDepth = 5

// mainChain lists the items an entry belongs to, its direct main item first, the top item last.
func mainChain(q queryer, id int64) ([]int64, error) {
	var out []int64
	cur := id
	for i := 0; i <= 50; i++ {
		var g sql.NullInt64
		if err := q.QueryRow(`SELECT goes_with FROM entries WHERE id = ?`, cur).Scan(&g); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return out, nil
			}
			return nil, err
		}
		if !g.Valid {
			return out, nil
		}
		out = append(out, g.Int64)
		cur = g.Int64
	}
	return out, errors.New("accessory chain too long or cyclic")
}

// subtreeHeight is how many levels an item's accessory tree has (the item alone = 1).
func subtreeHeight(q queryer, id int64, depth int) (int, error) {
	if depth > 50 {
		return 0, errors.New("accessory tree too deep or cyclic")
	}
	ids, err := accessoryIDs(q, id, false)
	if err != nil {
		return 0, err
	}
	best := 0
	for _, c := range ids {
		h, err := subtreeHeight(q, c, depth+1)
		if err != nil {
			return 0, err
		}
		if h > best {
			best = h
		}
	}
	return best + 1, nil
}

// descendantIDs lists every accessory below an item (any depth).
func descendantIDs(q queryer, id int64) ([]int64, error) {
	var out []int64
	queue := []int64{id}
	for len(queue) > 0 && len(out) < 10000 {
		ids, err := accessoryIDs(q, queue[0], false)
		if err != nil {
			return nil, err
		}
		queue = append(queue[1:], ids...)
		out = append(out, ids...)
	}
	return out, nil
}

// checkAccessoryPlace refuses a link acc → main that would make a loop or a tree deeper than maxAccessoryDepth.
// accID 0 = a new item (no subtree yet).
func checkAccessoryPlace(q queryer, accID, mainID int64, accName, mainName string) error {
	chain, err := mainChain(q, mainID)
	if err != nil {
		return err
	}
	if accID != 0 {
		for _, c := range chain {
			if c == accID {
				return userErr("%q already belongs (through %q) to %q – that would make a loop", mainName, describe(q, chain[0]), accName)
			}
		}
	}
	height := 1
	if accID != 0 {
		if height, err = subtreeHeight(q, accID, 0); err != nil {
			return err
		}
	}
	if len(chain)+1+height > maxAccessoryDepth {
		return userErr("that would make the accessory tree deeper than %d levels", maxAccessoryDepth)
	}
	return nil
}

func isUserErr(err error) bool {
	var ue *UserError
	return errors.As(err, &ue)
}

// accessoryIDs lists the accessories of a main item (attachedOnly: only those with it right now).
func accessoryIDs(q queryer, mainID int64, attachedOnly bool) ([]int64, error) {
	query := `SELECT id FROM entries WHERE goes_with = ?`
	if attachedOnly {
		query += ` AND attached = 1`
	}
	rows, err := q.Query(query+` ORDER BY id`, mainID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// JoinOpts: when an accessory is attached to a main item that is in use or lent, it joins that use / loan (a linked
// use or loan, as if it had been attached when the main item was marked) – unless declined. nil = yes.
type JoinOpts struct {
	JoinUse  *bool `json:"join_use"`
	JoinLoan *bool `json:"join_loan"`
}

// AttachResult is the attached accessory plus what it joined.
type AttachResult struct {
	Entry
	Joined  []string `json:"joined,omitempty"`  // "in use for X", "lent to Y"
	Skipped []string `json:"skipped,omitempty"` // the main item's use/loan it could not join, and why
}

// Attach makes an item an accessory of another item (joining its use/loan, the default).
func (s *Store) Attach(accID, mainID int64, actor string) (Entry, error) {
	r, err := s.AttachJoin(accID, mainID, JoinOpts{}, actor)
	return r.Entry, err
}

// AttachJoin makes an item an accessory of another item and puts it with it (also: putting a taken-out accessory
// back). If the main item is in use or lent, the accessory joins that unless j declines it.
func (s *Store) AttachJoin(accID, mainID int64, j JoinOpts, actor string) (AttachResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return AttachResult{}, err
	}
	defer tx.Rollback()
	acc, err := s.attachTx(tx, accID, mainID, actor)
	if err != nil {
		return AttachResult{Entry: acc}, err
	}
	res := AttachResult{Entry: acc}
	if res.Joined, res.Skipped, err = s.joinMain(tx, accID, mainID, j, actor); err != nil {
		return res, err
	}
	if res.Entry, err = getEntry(tx, accID); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// joinMain lets a freshly attached accessory join its main item's open use and open loan (the first of each).
func (s *Store) joinMain(tx queryer, accID, mainID int64, j JoinOpts, actor string) (joined, skipped []string, err error) {
	if wantAccessories(j.JoinUse) {
		us, err := queryUses(tx, `WHERE u.entry_id = ? AND u.ended IS NULL`, mainID)
		if err != nil {
			return nil, nil, err
		}
		if len(us) > 0 {
			u := us[0]
			var pid *int64
			if u.ProjectID != nil {
				p := *u.ProjectID
				pid = &p
			}
			what := "in use"
			if u.Project != "" {
				what += " for " + u.Project
			}
			_, err := s.startUse(tx, accID, UseRequest{ProjectID: pid, withUse: u.ID}, actor)
			if isUserErr(err) {
				skipped = append(skipped, what+": "+err.Error())
			} else if err != nil {
				return nil, nil, err
			} else {
				joined = append(joined, what)
			}
		}
	}
	if wantAccessories(j.JoinLoan) {
		var ls []Loan
		rows, err := tx.Query(`SELECT `+loanCols+` FROM loans WHERE entry_id = ? AND returned IS NULL ORDER BY since, id`, mainID)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			l, err := scanLoan(rows)
			if err != nil {
				rows.Close()
				return nil, nil, err
			}
			ls = append(ls, l)
		}
		rows.Close()
		if len(ls) > 0 {
			l := ls[0]
			what := "lent to " + l.Holder
			_, err := s.lendTx(tx, accID, LendRequest{Holder: l.Holder, Due: l.Due, withLoan: l.ID}, actor)
			if isUserErr(err) {
				skipped = append(skipped, what+": "+err.Error())
			} else if err != nil {
				return nil, nil, err
			} else {
				joined = append(joined, what)
			}
		}
	}
	return joined, skipped, nil
}

// endLinked ends the uses and returns the loans an accessory joined through its main item (it left that item).
func (s *Store) endLinked(q queryer, now, accID int64, actor string) error {
	us, err := queryUses(q, `WHERE u.entry_id = ? AND u.ended IS NULL AND u.with_use IS NOT NULL`, accID)
	if err != nil {
		return err
	}
	for _, u := range us {
		if err := endUse(q, now, u, actor); err != nil {
			return err
		}
	}
	rows, err := q.Query(`SELECT `+loanCols+` FROM loans WHERE entry_id = ? AND returned IS NULL AND with_loan IS NOT NULL`, accID)
	if err != nil {
		return err
	}
	var ls []Loan
	for rows.Next() {
		l, err := scanLoan(rows)
		if err != nil {
			rows.Close()
			return err
		}
		ls = append(ls, l)
	}
	rows.Close()
	for i := range ls {
		if err := returnLoanTx(q, now, &ls[i], actor); err != nil {
			return err
		}
	}
	return nil
}

// attachTx links and places the accessory (inside a transaction).
func (s *Store) attachTx(tx queryer, accID, mainID int64, actor string) (Entry, error) {
	acc, err := getEntry(tx, accID)
	if err != nil {
		return acc, err
	}
	main, err := getEntry(tx, mainID)
	if errors.Is(err, ErrNotFound) {
		return acc, userErr("entry %d does not exist", mainID)
	}
	if err != nil {
		return acc, err
	}
	if acc.Kind != KindItem || main.Kind != KindItem {
		return acc, userErr("only items can belong to items (a box holds things instead)")
	}
	if acc.Bulk || main.Bulk {
		return acc, userErr("loose stock (\"many\") cannot belong to an item or have accessories – add one single piece for that")
	}
	if accID == mainID {
		return acc, userErr("an item cannot belong to itself")
	}
	if err := checkAccessoryPlace(tx, accID, mainID, acc.Name, main.Name); err != nil {
		return acc, err
	}
	if main.ParentID == nil {
		return acc, userErr("%q has no location", main.Name)
	}
	if acc.GoesWith != nil && *acc.GoesWith == mainID && acc.Attached && acc.ParentID != nil && *acc.ParentID == *main.ParentID {
		return acc, nil // already there
	}
	now := s.unix()
	putBack := acc.GoesWith != nil && *acc.GoesWith == mainID
	if acc.GoesWith != nil && *acc.GoesWith != mainID {
		old := *acc.GoesWith
		if err := addEvent(tx, now, old, describe(tx, old), "accessory", acc.Name+" now belongs to "+main.Name, actor); err != nil {
			return acc, err
		}
	}
	moved := ""
	if acc.ParentID == nil || *acc.ParentID != *main.ParentID {
		if acc.ParentID != nil {
			moved = describe(tx, *acc.ParentID) + " → " + describe(tx, *main.ParentID)
		} else {
			moved = "→ " + describe(tx, *main.ParentID)
		}
	}
	if _, err := tx.Exec(`UPDATE entries SET goes_with = ?, attached = 1, parent_id = ?, updated = ? WHERE id = ?`, mainID, *main.ParentID, now, accID); err != nil {
		return acc, err
	}
	detail, mainDetail := "to "+describe(tx, mainID), "+ "+acc.Name
	if putBack {
		detail, mainDetail = "put back with "+describe(tx, mainID), acc.Name+" put back"
	}
	if moved != "" {
		detail += " (" + moved + ")"
	}
	if err := addEvent(tx, now, accID, acc.Name, "attached", detail, actor); err != nil {
		return acc, err
	}
	if err := addEvent(tx, now, mainID, main.Name, "accessory", mainDetail, actor); err != nil {
		return acc, err
	}
	// its own attached accessories come with it
	if err := moveAccessoriesAlong(tx, now, accID, *main.ParentID, acc.Name, actor); err != nil {
		return acc, err
	}
	if err := refreshTreeFTS(tx, accID); err != nil {
		return acc, err
	}
	return getEntry(tx, accID)
}

// TakeOut takes an accessory away from its main item. keepLink: it still belongs to it (shown there as elsewhere) –
// then to is required and must be another place than the main item's (taken out but still lying with it would only
// be a note in the user's head); otherwise the link is gone and it is standalone, staying where it is unless to is
// given. Leaving the main item ends the use/loan it joined through it.
func (s *Store) TakeOut(accID int64, to *int64, keepLink bool, actor string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback()
	acc, err := getEntry(tx, accID)
	if err != nil {
		return acc, err
	}
	if acc.GoesWith == nil {
		return acc, userErr("%q does not belong to another item", acc.Name)
	}
	now := s.unix()
	if keepLink {
		main, err := getEntry(tx, *acc.GoesWith)
		if err != nil {
			return acc, err
		}
		if to == nil {
			return acc, userErr("taking %q out needs a new place for it – or detach it (keep_link=false) if it no longer belongs", acc.Name)
		}
		if main.ParentID != nil && *to == *main.ParentID {
			return acc, userErr("%s is where %q is – put it back instead, or pick another place", describe(tx, *to), main.Name)
		}
	}
	moved, toName := "", ""
	if to != nil && (acc.ParentID == nil || *acc.ParentID != *to) {
		if err := checkParent(tx, acc.Kind, to); err != nil {
			return acc, err
		}
		from := ""
		if acc.ParentID != nil {
			from = describe(tx, *acc.ParentID)
		}
		toName = describe(tx, *to)
		moved = from + " → " + toName
		if _, err := tx.Exec(`UPDATE entries SET parent_id = ? WHERE id = ?`, *to, accID); err != nil {
			return acc, err
		}
	}
	if keepLink && !acc.Attached && moved == "" {
		return acc, nil // already taken out there, nothing to do
	}
	if err := unlinkTx(tx, now, acc, keepLink, moved, toName, actor); err != nil {
		return acc, err
	}
	if to != nil { // its own attached accessories go with it
		if err := moveAccessoriesAlong(tx, now, accID, *to, acc.Name, actor); err != nil {
			return acc, err
		}
	}
	if err := refreshTreeFTS(tx, accID); err != nil {
		return acc, err
	}
	if keepLink || moved != "" {
		if err := s.endLinked(tx, now, accID, actor); err != nil {
			return acc, err
		}
	}
	if acc, err = getEntry(tx, accID); err != nil {
		return acc, err
	}
	return acc, tx.Commit()
}

// unlinkTx takes an accessory out (keepLink) or removes the link, with history on both sides.
func unlinkTx(q queryer, now int64, acc Entry, keepLink bool, moved, toName, actor string) error {
	mainID := *acc.GoesWith
	mainName := describe(q, mainID)
	var detail, mainDetail, action string
	if keepLink {
		if _, err := q.Exec(`UPDATE entries SET attached = 0, updated = ? WHERE id = ?`, now, acc.ID); err != nil {
			return err
		}
		action, detail, mainDetail = "taken out", "of "+mainName+" (still belongs to it)", acc.Name+" taken out"
	} else {
		if _, err := q.Exec(`UPDATE entries SET goes_with = NULL, attached = 0, updated = ? WHERE id = ?`, now, acc.ID); err != nil {
			return err
		}
		action, detail, mainDetail = "detached", "no longer belongs to "+mainName, "− "+acc.Name
	}
	if moved != "" {
		detail += " (" + moved + ")"
		mainDetail += " → " + toName
	}
	if err := addEvent(q, now, acc.ID, acc.Name, action, detail, actor); err != nil {
		return err
	}
	if err := addEvent(q, now, mainID, mainName, "accessory", mainDetail, actor); err != nil {
		return err
	}
	return refreshFTS(q, acc.ID)
}

// releaseAccessories detaches every accessory of an entry that stops being a main item (deleted, no longer an item).
func releaseAccessories(q queryer, now, mainID int64, why, actor string) error {
	ids, err := accessoryIDs(q, mainID, false)
	if err != nil {
		return err
	}
	mainName := describe(q, mainID)
	for _, id := range ids {
		e, err := getEntry(q, id)
		if err != nil {
			return err
		}
		if _, err := q.Exec(`UPDATE entries SET goes_with = NULL, attached = 0, updated = ? WHERE id = ?`, now, id); err != nil {
			return err
		}
		if err := addEvent(q, now, id, e.Name, "detached", fmt.Sprintf("no longer belongs to %s (%s)", mainName, why), actor); err != nil {
			return err
		}
		if err := refreshFTS(q, id); err != nil {
			return err
		}
	}
	return nil
}

// moveAccessoriesAlong puts the attached accessories of a main item – and theirs, all the way down – where it now is.
func moveAccessoriesAlong(q queryer, now, mainID, to int64, mainName, actor string) error {
	return moveAlong(q, now, mainID, to, mainName, actor, 0)
}

func moveAlong(q queryer, now, mainID, to int64, mainName, actor string, depth int) error {
	if depth > maxAccessoryDepth+2 {
		return errors.New("accessory tree too deep or cyclic")
	}
	ids, err := accessoryIDs(q, mainID, true)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := moveOne(q, now, id, to, mainName, actor); err != nil {
			return err
		}
		e, err := getEntry(q, id)
		if err != nil {
			return err
		}
		if err := moveAlong(q, now, id, to, e.Name, actor, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func moveOne(q queryer, now, id, to int64, mainName, actor string) error {
	e, err := getEntry(q, id)
	if err != nil {
		return err
	}
	from := ""
	if e.ParentID != nil {
		if *e.ParentID == to {
			return nil
		}
		from = describe(q, *e.ParentID)
	}
	if _, err := q.Exec(`UPDATE entries SET parent_id = ?, updated = ? WHERE id = ?`, to, now, id); err != nil {
		return err
	}
	return addEvent(q, now, id, e.Name, "moved", from+" → "+describe(q, to)+" (with "+mainName+")", actor)
}

// refreshTreeFTS rewrites the search rows of an item and everything below it (they are found by their main items'
// names).
func refreshTreeFTS(q queryer, id int64) error {
	ids, err := descendantIDs(q, id)
	if err != nil {
		return err
	}
	for _, x := range append([]int64{id}, ids...) {
		if err := refreshFTS(q, x); err != nil {
			return err
		}
	}
	return nil
}

// wantAccessories: taking along / using / lending a main item includes its attached accessories unless asked not to.
func wantAccessories(p *bool) bool { return p == nil || *p }

// useAccessories starts uses of the attached accessories together with use u of their main item. Accessories that
// can't (already in use, lent, nothing free) are skipped and named.
func (s *Store) useAccessories(tx queryer, u *Use, r UseRequest, actor string) error {
	ids, err := accessoryIDs(tx, u.EntryID, true)
	if err != nil {
		return err
	}
	for _, id := range ids {
		var pid *int64
		if u.ProjectID != nil {
			p := *u.ProjectID
			pid = &p
		}
		cu, err := s.startUse(tx, id, UseRequest{ProjectID: pid, withUse: u.ID}, actor) // its attached ones follow
		name := describe(tx, id)
		if isUserErr(err) {
			u.Skipped = append(u.Skipped, name+": "+err.Error())
			continue
		}
		if err != nil {
			return err
		}
		u.Along = append(append(u.Along, name), cu.Along...)
		u.Skipped = append(u.Skipped, cu.Skipped...)
	}
	return nil
}

// lendAccessories lends the attached accessories together with loan l of their main item.
func (s *Store) lendAccessories(tx queryer, l *Loan, r LendRequest, actor string) error {
	ids, err := accessoryIDs(tx, l.EntryID, true)
	if err != nil {
		return err
	}
	for _, id := range ids {
		cl, err := s.lendTx(tx, id, LendRequest{Holder: r.Holder, Due: r.Due, withLoan: l.ID}, actor) // its attached ones follow
		name := describe(tx, id)
		if isUserErr(err) {
			l.Skipped = append(l.Skipped, name+": "+err.Error())
			continue
		}
		if err != nil {
			return err
		}
		l.Along = append(append(l.Along, name), cl.Along...)
		l.Skipped = append(l.Skipped, cl.Skipped...)
	}
	return nil
}

// accessorySummaries returns a main item's accessory tree, depth first (attached ones first on each level), each with
// its path and depth (1 = belongs directly to the item).
func (s *Store) accessorySummaries(mainID int64) ([]Summary, error) {
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	var walk func(id int64, depth int) error
	walk = func(id int64, depth int) error {
		if depth > maxAccessoryDepth+2 {
			return nil
		}
		rows, err := s.db.Query(`SELECT `+summaryCols+` FROM entries e WHERE e.goes_with = ? ORDER BY e.attached DESC, e.name`, id)
		if err != nil {
			return err
		}
		var level []Summary
		for rows.Next() {
			x, err := scanSummary(rows)
			if err != nil {
				rows.Close()
				return err
			}
			x.Path, x.Depth = t.path(x.ID), depth
			level = append(level, x)
		}
		rows.Close()
		for _, x := range level {
			out = append(out, x)
			if err := walk(x.ID, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	return out, walk(mainID, 1)
}

// summaryOf returns one entry as a list entry with its path.
func (s *Store) summaryOf(id int64) (*Summary, error) {
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	x, err := scanSummary(s.db.QueryRow(`SELECT `+summaryCols+` FROM entries e WHERE e.id = ?`, id))
	if err != nil {
		return nil, err
	}
	x.Path = t.path(id)
	return &x, nil
}

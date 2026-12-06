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
// One level only: a main item is never itself an accessory, and an accessory has no accessories of its own. Taking a
// main item along, using it for a project or lending it takes its attached accessories along too (unless asked not
// to); ending that use or returning that loan ends theirs as well.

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
	_, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS entries_goes_with ON entries(goes_with)`)
	return err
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

// Attach makes an item an accessory of another item and puts it with it (also: putting a taken-out accessory back).
func (s *Store) Attach(accID, mainID int64, actor string) (Entry, error) {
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
	if accID == mainID {
		return acc, userErr("an item cannot belong to itself")
	}
	if main.GoesWith != nil {
		return acc, userErr("%q itself belongs to %q – attach it to that one instead", main.Name, describe(tx, *main.GoesWith))
	}
	if own, err := accessoryIDs(tx, accID, false); err != nil {
		return acc, err
	} else if len(own) > 0 {
		return acc, userErr("%q has accessories of its own (%d) – only one level: detach those first", acc.Name, len(own))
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
	if err := refreshFTS(tx, accID); err != nil {
		return acc, err
	}
	if acc, err = getEntry(tx, accID); err != nil {
		return acc, err
	}
	return acc, tx.Commit()
}

// TakeOut takes an accessory away from its main item. keepLink: it still belongs to it (shown there as elsewhere),
// otherwise the link is gone and it is standalone. to: where it goes now (nil = it stays where it is).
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
		return acc, nil // already taken out, nothing to do
	}
	if err := unlinkTx(tx, now, acc, keepLink, moved, toName, actor); err != nil {
		return acc, err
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

// moveAccessoriesAlong puts the attached accessories of a main item where it now is.
func moveAccessoriesAlong(q queryer, now, mainID, to int64, mainName, actor string) error {
	ids, err := accessoryIDs(q, mainID, true)
	if err != nil {
		return err
	}
	for _, id := range ids {
		e, err := getEntry(q, id)
		if err != nil {
			return err
		}
		from := ""
		if e.ParentID != nil {
			if *e.ParentID == to {
				continue
			}
			from = describe(q, *e.ParentID)
		}
		if _, err := q.Exec(`UPDATE entries SET parent_id = ?, updated = ? WHERE id = ?`, to, now, id); err != nil {
			return err
		}
		if err := addEvent(q, now, id, e.Name, "moved", from+" → "+describe(q, to)+" (with "+mainName+")", actor); err != nil {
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
		no := false
		_, err := s.startUse(tx, id, UseRequest{ProjectID: pid, WithAccessories: &no, withUse: u.ID}, actor)
		name := describe(tx, id)
		if isUserErr(err) {
			u.Skipped = append(u.Skipped, name+": "+err.Error())
			continue
		}
		if err != nil {
			return err
		}
		u.Along = append(u.Along, name)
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
		no := false
		_, err := s.lendTx(tx, id, LendRequest{Holder: r.Holder, Due: r.Due, WithAccessories: &no, withLoan: l.ID}, actor)
		name := describe(tx, id)
		if isUserErr(err) {
			l.Skipped = append(l.Skipped, name+": "+err.Error())
			continue
		}
		if err != nil {
			return err
		}
		l.Along = append(l.Along, name)
	}
	return nil
}

// accessorySummaries returns a main item's accessories with their paths (attached ones first).
func (s *Store) accessorySummaries(mainID int64) ([]Summary, error) {
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT `+summaryCols+` FROM entries e WHERE e.goes_with = ? ORDER BY e.attached DESC, e.name`, mainID)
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
		x.Path = t.path(x.ID)
		out = append(out, x)
	}
	return out, rows.Err()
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

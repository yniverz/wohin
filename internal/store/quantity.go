package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Moving part of a counted item: "2 of the 6 smart plugs go to the living room". The pieces leave the source entry
// (its quantity goes down) and join an entry of the same type at the target – an existing one if it is the same kind
// of stock (see mergeTarget), otherwise a new one. Only free pieces move (not in use, not lent); the moved pieces can
// be marked in use right away. The type's total stays the same.

// MoveQtyRequest is what MoveQuantity takes.
type MoveQtyRequest struct {
	Quantity  int64  `json:"quantity"`
	To        int64  `json:"to"`
	InUse     bool   `json:"in_use"`     // the moved pieces are in use right away …
	ProjectID *int64 `json:"project_id"` // … for this project (id) …
	Project   string `json:"project"`    // … or name ("me" = with me / on the go)
	Note      string `json:"note"`
}

// MoveQtyResult says what happened.
type MoveQtyResult struct {
	Source      Entry `json:"source"`
	Target      Entry `json:"target"`
	Merged      bool  `json:"merged"`       // added to an existing entry at the target
	SourceEmpty bool  `json:"source_empty"` // the source is at 0 now – ask the user whether to delete it
	Use         *Use  `json:"use,omitempty"`
}

// mergeTarget finds the entry at place to that the moved pieces can simply be added to: an item of the same type,
// counted, with the same label (so it is the same kind of stock), not an accessory and without accessories of its
// own (those are individual things, not stock). The oldest such entry wins.
func mergeTarget(q queryer, src Entry, to int64) (int64, error) {
	var id int64
	err := q.QueryRow(`SELECT e.id FROM entries e WHERE e.parent_id = ? AND e.kind = 'item' AND e.type_id = ? AND e.id != ?
		AND e.quantity IS NOT NULL AND e.label = ? AND e.goes_with IS NULL
		AND NOT EXISTS (SELECT 1 FROM entries a WHERE a.goes_with = e.id)
		ORDER BY e.id LIMIT 1`, to, *src.TypeID, src.ID, src.Label).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// MoveQuantity moves r.Quantity free pieces of a counted item to place r.To.
func (s *Store) MoveQuantity(id int64, r MoveQtyRequest, actor string) (MoveQtyResult, error) {
	var res MoveQtyResult
	if len([]rune(r.Note)) > 200 {
		return res, userErr("note is longer than 200 characters")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	if bag, err := bagID(tx); err != nil {
		return res, err
	} else if bag != 0 && r.To == bag {
		return res, userErr("use \"put in the bag\" (bag_add) for the bag – it remembers where things came from")
	}
	if res, err = s.moveQtyTx(tx, id, r, actor); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

// moveQtyTx is MoveQuantity inside a transaction.
func (s *Store) moveQtyTx(tx queryer, id int64, r MoveQtyRequest, actor string) (MoveQtyResult, error) {
	var res MoveQtyResult
	src, err := getEntry(tx, id)
	if err != nil {
		return res, err
	}
	if src.Kind != KindItem || src.Quantity == nil || src.TypeID == nil {
		return res, userErr("%q is not counted – move it as a whole instead", src.Name)
	}
	if r.Quantity <= 0 {
		return res, userErr("quantity must be at least 1")
	}
	lent, _, err := openLent(tx, id)
	if err != nil {
		return res, err
	}
	used, _, err := usedUnits(tx, id)
	if err != nil {
		return res, err
	}
	free := *src.Quantity - lent - used
	if r.Quantity > free {
		return res, userErr("%q: only %d of %d are free (the rest is in use or lent) – end that first or move fewer", src.Name, max(free, 0), *src.Quantity)
	}
	if src.ParentID != nil && *src.ParentID == r.To {
		return res, userErr("%q is already there", src.Name)
	}
	if err := checkParent(tx, KindItem, &r.To); err != nil {
		return res, err
	}
	now := s.unix()
	toName, fromName := describe(tx, r.To), ""
	if src.ParentID != nil {
		fromName = describe(tx, *src.ParentID)
	}
	// source down
	left := *src.Quantity - r.Quantity
	if _, err := tx.Exec(`UPDATE entries SET quantity = ?, updated = ? WHERE id = ?`, left, now, id); err != nil {
		return res, err
	}
	if err := addEvent(tx, now, id, src.Name, "quantity", fmt.Sprintf("%d → %s (%d left)", r.Quantity, toName, left), actor); err != nil {
		return res, err
	}
	// target up, or a new entry of the same type
	tid, err := mergeTarget(tx, src, r.To)
	if err != nil {
		return res, err
	}
	if tid != 0 {
		t, err := getEntry(tx, tid)
		if err != nil {
			return res, err
		}
		if _, err := tx.Exec(`UPDATE entries SET quantity = quantity + ?, updated = ? WHERE id = ?`, r.Quantity, now, tid); err != nil {
			return res, err
		}
		if err := addEvent(tx, now, tid, t.Name, "quantity", fmt.Sprintf("+%d from %s", r.Quantity, fromName), actor); err != nil {
			return res, err
		}
		res.Merged = true
	} else {
		ins, err := tx.Exec(`INSERT INTO entries(kind, parent_id, name, description, category, tags, quantity, unit, props, notes, created, updated, type_id, label)
			VALUES ('item', ?, ?, '', ?, '[]', ?, ?, '[]', '', ?, ?, ?, ?)`, r.To, src.Name, src.Category, r.Quantity, src.Unit, now, now, *src.TypeID, src.Label)
		if err != nil {
			return res, err
		}
		tid, _ = ins.LastInsertId()
		if err := refreshFTS(tx, tid); err != nil {
			return res, err
		}
		if err := addEvent(tx, now, tid, src.Name, "created", fmt.Sprintf("in %s (%d from %s)", toName, r.Quantity, fromName), actor); err != nil {
			return res, err
		}
	}
	if r.InUse {
		q := r.Quantity
		u, err := s.startUse(tx, tid, UseRequest{ProjectID: r.ProjectID, Project: r.Project, Quantity: &q, Note: r.Note}, actor)
		if err != nil {
			return res, err
		}
		res.Use = &u
	}
	if res.Source, err = getEntry(tx, id); err != nil {
		return res, err
	}
	if res.Target, err = getEntry(tx, tid); err != nil {
		return res, err
	}
	res.SourceEmpty = left == 0
	return res, nil
}

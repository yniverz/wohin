package store

import (
	"fmt"
)

// MergeResult says what merging did.
type MergeResult struct {
	Into        Entry  `json:"into"`
	Photos      int    `json:"photos"`       // photos moved over
	Codes       int    `json:"codes"`        // codes moved over (the merged entry's own code becomes an extra code)
	TypeDeleted string `json:"type_deleted"` // the merged entry's type, when it had no items left
}

// MergeEntry folds item src into item dst: dst keeps its name, type and place; src's photos, codes (its own code
// becomes an extra code of dst, so printed labels still lead there) and notes move over, the pieces add up (single
// thing = 1; loose stock stays loose stock), and src is deleted. src's type is deleted when it has no items left and
// deleteEmptyType is set. Only plain things merge: no uses, loans or accessories on src.
func (s *Store) MergeEntry(srcID, dstID int64, deleteEmptyType bool, actor string) (MergeResult, error) {
	var res MergeResult
	if srcID == dstID {
		return res, userErr("an entry cannot be merged into itself")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	src, err := getEntry(tx, srcID)
	if err != nil {
		return res, err
	}
	dst, err := getEntry(tx, dstID)
	if err != nil {
		return res, err
	}
	if src.Kind != KindItem || dst.Kind != KindItem {
		return res, userErr("only items can be merged")
	}
	if busy, err := busyText(tx, src); err != nil {
		return res, err
	} else if busy != "" {
		return res, userErr("%q: %s – end that first", src.Name, busy)
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM entries WHERE goes_with = ?`, srcID).Scan(&n); err != nil {
		return res, err
	}
	if n > 0 || src.GoesWith != nil {
		return res, userErr("%q has accessories or belongs to an item – merge only loose things", src.Name)
	}
	now := s.unix()
	// pieces
	if !dst.Bulk {
		if src.Bulk {
			dst.Bulk, dst.Quantity = true, nil
		} else {
			q := int64(1)
			if dst.Quantity != nil {
				q = *dst.Quantity
			}
			add := int64(1)
			if src.Quantity != nil {
				add = *src.Quantity
			}
			q += add
			dst.Quantity = &q
		}
	}
	if _, err := tx.Exec(`UPDATE entries SET quantity = ?, bulk = ?, updated = ? WHERE id = ?`, nullInt(dst.Quantity), boolInt(dst.Bulk), now, dstID); err != nil {
		return res, err
	}
	// photos after dst's own, codes over, notes appended
	r, err := tx.Exec(`UPDATE photos SET entry_id = ?, pos = pos + COALESCE((SELECT MAX(pos) + 1 FROM photos WHERE entry_id = ?), 0) WHERE entry_id = ?`, dstID, dstID, srcID)
	if err != nil {
		return res, err
	}
	k, _ := r.RowsAffected()
	res.Photos = int(k)
	r, err = tx.Exec(`UPDATE aliases SET entry_id = ? WHERE entry_id = ?`, dstID, srcID)
	if err != nil {
		return res, err
	}
	k, _ = r.RowsAffected()
	res.Codes = int(k)
	if src.Code != "" {
		if _, err := tx.Exec(`UPDATE entries SET code = NULL, code_norm = NULL WHERE id = ?`, srcID); err != nil {
			return res, err
		}
		if _, err := tx.Exec(`INSERT INTO aliases(code_norm, code, entry_id, created) VALUES (?,?,?,?)`, NormalizeCode(src.Code), src.Code, dstID, now); err != nil {
			return res, err
		}
		res.Codes++
	}
	if src.Notes != "" && src.Notes != dst.Notes {
		notes := src.Notes
		if dst.Notes != "" {
			notes = dst.Notes + "\n" + src.Notes
		}
		if _, err := tx.Exec(`UPDATE entries SET notes = ? WHERE id = ?`, notes, dstID); err != nil {
			return res, err
		}
	}
	srcName := src.Name
	if src.Label != "" {
		srcName += " (" + src.Label + ")"
	}
	for _, q := range []string{`DELETE FROM entries_fts WHERE rowid = ?`, `DELETE FROM entries WHERE id = ?`} {
		if _, err := tx.Exec(q, srcID); err != nil {
			return res, err
		}
	}
	if err := refreshFTS(tx, dstID); err != nil {
		return res, err
	}
	if err := addEvent(tx, now, dstID, dst.Name, "merged", fmt.Sprintf("+ %s (#%d): %s", srcName, srcID, qtyTextB(src.Quantity, src.Bulk)), actor); err != nil {
		return res, err
	}
	if err := addEvent(tx, now, srcID, srcName, "merged", fmt.Sprintf("into %s (#%d)", describe(tx, dstID), dstID), actor); err != nil {
		return res, err
	}
	if deleteEmptyType && src.TypeID != nil && (dst.TypeID == nil || *src.TypeID != *dst.TypeID) {
		var left int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM entries WHERE type_id = ?`, *src.TypeID).Scan(&left); err != nil {
			return res, err
		}
		if left == 0 {
			if t, err := getType(tx, *src.TypeID); err == nil {
				res.TypeDeleted = t.Name
			}
			if _, err := tx.Exec(`DELETE FROM types WHERE id = ?`, *src.TypeID); err != nil {
				return res, err
			}
		}
	}
	if res.Into, err = getEntry(tx, dstID); err != nil {
		return res, err
	}
	return res, tx.Commit()
}

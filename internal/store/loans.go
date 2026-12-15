package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// "In use" and loans: an item can be marked as in use (installed, running – it stays where it is, but nobody should
// count on it), and items or boxes can be lent out (to a friend, or checked out to oneself) – with holder, optional
// quantity for counted things, optional due date. Both keep the entry at its home location, so it is clear where it
// goes back to.

// Loan is one lending of an entry.
type Loan struct {
	ID        int64      `json:"id"`
	EntryID   int64      `json:"entry_id"`
	Holder    string     `json:"holder"`
	Quantity  *int64     `json:"quantity"` // nil = the whole (single) thing
	Since     int64      `json:"since"`
	Due       string     `json:"due,omitempty"` // YYYY-MM-DD
	Note      string     `json:"note,omitempty"`
	Returned  int64      `json:"returned,omitempty"`
	CreatedBy string     `json:"created_by,omitempty"`
	Overdue   bool       `json:"overdue,omitempty"`
	UseID     int64      `json:"use_id,omitempty"`  // lending to "me" became this use of the built-in project
	Along     []string   `json:"along,omitempty"`   // accessories lent together with it (in the answer to Lend)
	Skipped   []string   `json:"skipped,omitempty"` // attached accessories that could not come along, and why
	Entry     *Summary   `json:"entry,omitempty"`   // in lists
	Path      []PathPart `json:"-"`
}

// today is the current date (local time of the server) as YYYY-MM-DD.
func today() string { return time.Now().Format("2006-01-02") }

// ensureBulk adds the "many" flag; it runs right after ensureLoans, before anything reads entries.
func (s *Store) ensureBulk() error {
	return addColumns(s.db, "entries", map[string]string{
		"bulk": `ALTER TABLE entries ADD COLUMN bulk INTEGER NOT NULL DEFAULT 0`,
	})
}

func (s *Store) ensureLoans() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS loans (
		id INTEGER PRIMARY KEY,
		entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
		holder TEXT NOT NULL, quantity INTEGER, since INTEGER NOT NULL, due TEXT NOT NULL DEFAULT '',
		note TEXT NOT NULL DEFAULT '', returned INTEGER, created_by TEXT NOT NULL DEFAULT '')`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS loans_entry ON loans(entry_id, returned)`); err != nil {
		return err
	}
	// entries got the in-use columns later
	cols := map[string]bool{}
	rows, err := s.db.Query(`PRAGMA table_info(entries)`)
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
	for col, ddl := range map[string]string{
		"in_use":       `ALTER TABLE entries ADD COLUMN in_use INTEGER NOT NULL DEFAULT 0`,
		"in_use_note":  `ALTER TABLE entries ADD COLUMN in_use_note TEXT NOT NULL DEFAULT ''`,
		"in_use_since": `ALTER TABLE entries ADD COLUMN in_use_since INTEGER`,
		"direct":       `ALTER TABLE entries ADD COLUMN direct INTEGER NOT NULL DEFAULT 0`,
	} {
		if !cols[col] {
			if _, err := s.db.Exec(ddl); err != nil {
				return err
			}
		}
	}
	return nil
}

// SetInUse is the simple switch: on = in use without a project (if it isn't already; then only the note of its first
// use changes), off = every open use ends. StartUse/EndUse are the full form.
func (s *Store) SetInUse(id int64, on bool, note, actor string) (Entry, error) {
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 200 {
		return Entry{}, userErr("note is longer than 200 characters")
	}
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
	if e.Kind != KindItem {
		return e, userErr("only items can be in use")
	}
	if on && e.Bulk {
		return e, errBulk(e)
	}
	if on {
		open, err := queryUses(tx, `WHERE u.entry_id = ? AND u.ended IS NULL`, id)
		if err != nil {
			return e, err
		}
		if len(open) > 0 {
			if _, err := tx.Exec(`UPDATE uses SET note = ? WHERE id = ?`, note, open[0].ID); err != nil {
				return e, err
			}
			if err := syncUseCache(tx, id); err != nil {
				return e, err
			}
		} else if _, err := s.startUse(tx, id, UseRequest{Note: note}, actor); err != nil {
			return e, err
		}
	} else if err := s.endAllUses(tx, id, actor); err != nil {
		return e, err
	}
	if e, err = getEntry(tx, id); err != nil {
		return e, err
	}
	return e, tx.Commit()
}

// LendRequest is what Lend takes.
type LendRequest struct {
	Holder   string `json:"holder"`
	Quantity *int64 `json:"quantity"`
	Due      string `json:"due"` // YYYY-MM-DD, optional
	Note     string `json:"note"`
	// WithAccessories: the attached accessories go along (default true)
	WithAccessories *bool `json:"with_accessories"`
	withLoan        int64
}

func openLent(q queryer, id int64) (int64, int, error) {
	var units int64
	var n int
	err := q.QueryRow(`SELECT COALESCE(SUM(COALESCE(quantity, 1)), 0), COUNT(*) FROM loans WHERE entry_id = ? AND returned IS NULL`, id).Scan(&units, &n)
	return units, n, err
}

// Lend records that (part of) an entry is out with someone.
func (s *Store) Lend(id int64, r LendRequest, actor string) (Loan, error) {
	r.Holder = strings.Join(strings.Fields(r.Holder), " ")
	r.Note = strings.TrimSpace(r.Note)
	r.Due = strings.TrimSpace(r.Due)
	if r.Holder == "" || len([]rune(r.Holder)) > 80 {
		return Loan{}, userErr("holder must be 1–80 characters")
	}
	if len([]rune(r.Note)) > 500 {
		return Loan{}, userErr("note is longer than 500 characters")
	}
	if r.Due != "" {
		if _, err := time.Parse("2006-01-02", r.Due); err != nil {
			return Loan{}, userErr("due must be a date like 2026-12-24")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Loan{}, err
	}
	defer tx.Rollback()
	l, err := s.lendTx(tx, id, r, actor)
	if err != nil {
		return l, err
	}
	return l, tx.Commit()
}

// lendTx is Lend inside a transaction (r already cleaned).
func (s *Store) lendTx(tx queryer, id int64, r LendRequest, actor string) (Loan, error) {
	e, err := getEntry(tx, id)
	if err != nil {
		return Loan{}, err
	}
	if e.Kind != KindItem && e.Kind != KindBox {
		return Loan{}, userErr("only items and boxes can be lent")
	}
	if e.Bulk {
		return Loan{}, errBulk(e)
	}
	// lending to oneself is taking it along: a use of the built-in "with me" project (one concept, not two)
	if isMe(r.Holder) && e.Kind == KindItem {
		note := r.Note
		if r.Due != "" {
			note = strings.TrimSpace(note + " (until " + r.Due + ")")
		}
		u, err := s.startUse(tx, id, UseRequest{Project: "me", Quantity: r.Quantity, Note: note, WithAccessories: r.WithAccessories}, actor)
		if err != nil {
			return Loan{}, err
		}
		return Loan{EntryID: id, Holder: r.Holder, Quantity: u.Quantity, Since: u.Since, Due: r.Due, Note: r.Note, CreatedBy: actor, UseID: u.ID,
			Along: u.Along, Skipped: u.Skipped}, nil
	}
	units, n, err := openLent(tx, id)
	if err != nil {
		return Loan{}, err
	}
	used, nUses, err := usedUnits(tx, id)
	if err != nil {
		return Loan{}, err
	}
	if e.Quantity == nil {
		if r.Quantity != nil && *r.Quantity != 1 {
			return Loan{}, userErr("%q is a single thing – it cannot be lent in parts", e.Name)
		}
		r.Quantity = nil
		if n > 0 {
			return Loan{}, userErr("%q is already lent out – return it first", e.Name)
		}
		if nUses > 0 {
			return Loan{}, userErr("%q is in use – end that first", e.Name)
		}
	} else {
		free := *e.Quantity - units - used
		if r.Quantity == nil {
			q := free
			r.Quantity = &q
		}
		if *r.Quantity <= 0 || *r.Quantity > free {
			return Loan{}, userErr("%q: %d of %d available – lend 1 to %d", e.Name, free, *e.Quantity, free)
		}
	}
	now := s.unix()
	var withLoan any
	if r.withLoan != 0 {
		withLoan = r.withLoan
	}
	res, err := tx.Exec(`INSERT INTO loans(entry_id, holder, quantity, since, due, note, created_by, with_loan) VALUES (?,?,?,?,?,?,?,?)`,
		id, r.Holder, nullInt(r.Quantity), now, r.Due, r.Note, actor, withLoan)
	if err != nil {
		return Loan{}, err
	}
	l := Loan{EntryID: id, Holder: r.Holder, Quantity: r.Quantity, Since: now, Due: r.Due, Note: r.Note, CreatedBy: actor}
	l.ID, _ = res.LastInsertId()
	detail := "to " + r.Holder
	if r.Quantity != nil {
		detail = qtyText(r.Quantity) + " " + detail
	}
	if r.Due != "" {
		detail += " until " + r.Due
	}
	if r.withLoan != 0 {
		var mainID int64
		if tx.QueryRow(`SELECT entry_id FROM loans WHERE id = ?`, r.withLoan).Scan(&mainID) == nil {
			detail += " (with " + describe(tx, mainID) + ")"
		}
	}
	if err := addEvent(tx, now, id, e.Name, "lent", detail, actor); err != nil {
		return l, err
	}
	if e.Kind == KindItem && wantAccessories(r.WithAccessories) {
		if err := s.lendAccessories(tx, &l, r, actor); err != nil {
			return l, err
		}
	}
	return l, nil
}

// ReturnLoan closes a loan.
func (s *Store) ReturnLoan(loanID int64, actor string) (Loan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Loan{}, err
	}
	defer tx.Rollback()
	l, err := scanLoan(tx.QueryRow(`SELECT `+loanCols+` FROM loans WHERE id = ?`, loanID))
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	if err != nil {
		return l, err
	}
	if l.Returned != 0 {
		return l, userErr("this loan was already returned")
	}
	if err := returnLoanTx(tx, s.unix(), &l, actor); err != nil {
		return l, err
	}
	return l, tx.Commit()
}

// returnLoanTx closes a loan and the loans of accessories that went along with it.
func returnLoanTx(tx queryer, now int64, l *Loan, actor string) error {
	if _, err := tx.Exec(`UPDATE loans SET returned = ? WHERE id = ?`, now, l.ID); err != nil {
		return err
	}
	l.Returned = now
	name := ""
	if e, err := getEntry(tx, l.EntryID); err == nil {
		name = e.Name
	}
	detail := "from " + l.Holder
	if l.Quantity != nil {
		detail = qtyText(l.Quantity) + " " + detail
	}
	if err := addEvent(tx, now, l.EntryID, name, "returned", detail, actor); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT `+loanCols+` FROM loans WHERE with_loan = ? AND returned IS NULL`, l.ID)
	if err != nil {
		return err
	}
	var along []Loan
	for rows.Next() {
		a, err := scanLoan(rows)
		if err != nil {
			rows.Close()
			return err
		}
		along = append(along, a)
	}
	rows.Close()
	for i := range along {
		if err := returnLoanTx(tx, now, &along[i], actor); err != nil {
			return err
		}
	}
	return nil
}

const loanCols = `id, entry_id, holder, quantity, since, due, note, returned, created_by`

func scanLoan(sc interface{ Scan(...any) error }) (Loan, error) {
	var l Loan
	var qty, ret sql.NullInt64
	err := sc.Scan(&l.ID, &l.EntryID, &l.Holder, &qty, &l.Since, &l.Due, &l.Note, &ret, &l.CreatedBy)
	if qty.Valid {
		q := qty.Int64
		l.Quantity = &q
	}
	l.Returned = ret.Int64
	l.Overdue = l.Returned == 0 && l.Due != "" && l.Due < today()
	return l, err
}

// EntryLoans returns the open loans of an entry.
func (s *Store) EntryLoans(id int64) ([]Loan, error) {
	rows, err := s.db.Query(`SELECT `+loanCols+` FROM loans WHERE entry_id = ? AND returned IS NULL ORDER BY since, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Loan{}
	for rows.Next() {
		l, err := scanLoan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// OpenLoans lists everything that is out (overdue first, then by due date, then oldest), with the entries.
func (s *Store) OpenLoans() ([]Loan, error) {
	rows, err := s.db.Query(`SELECT ` + loanCols + ` FROM loans WHERE returned IS NULL
		ORDER BY CASE WHEN due = '' THEN 1 ELSE 0 END, due, since, id`)
	if err != nil {
		return nil, err
	}
	var out []Loan
	for rows.Next() {
		l, err := scanLoan(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, l)
	}
	rows.Close()
	t, err := loadTree(s.db)
	if err != nil {
		return nil, err
	}
	res := []Loan{}
	for _, l := range out {
		sum, err := s.summaryWithPath(t, l.EntryID)
		if err != nil {
			continue
		}
		l.Entry = &sum
		res = append(res, l)
	}
	return res, nil
}

// Holders lists the names things were lent to, most frequent first (for suggestions).
func (s *Store) Holders() ([]string, error) {
	return s.strings(`SELECT holder FROM loans GROUP BY lower(holder) ORDER BY COUNT(*) DESC, MAX(since) DESC LIMIT 50`)
}

// errBulk: loose stock is never tracked piece by piece.
func errBulk(e Entry) error {
	return userErr("%q is loose stock (\"many\") – it is not tracked: just take one, or add a single piece (e.g. as an accessory) if it should be", e.Name)
}

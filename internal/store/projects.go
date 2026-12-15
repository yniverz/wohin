package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Projects and uses: "in use" is a record – an item (or part of a counted item) is used for a project, or just "in
// use" without one – with quantity, since, note and an end. A project is a label (name, description, active or
// finished), it has no place of its own: items keep theirs. One project is built in and always there: "with me / on
// the go" – taking something along is a use for it (lending to "me" ends up there too, so there is one concept for
// "it's with me", not two). A project page answers "what did I use for this", now and in the past.

// Project statuses.
const (
	ProjectActive   = "active"
	ProjectFinished = "finished"
)

// Project groups things in use.
type Project struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Status      string `json:"status"`
	Builtin     bool   `json:"builtin,omitempty"` // the "with me / on the go" default
	Created     int64  `json:"created"`
	Finished    int64  `json:"finished,omitempty"`
	Open        int    `json:"open"` // uses still open
	Past        int    `json:"past"` // ended uses
}

// Use is one item (or part of a counted item) in use.
type Use struct {
	ID        int64    `json:"id"`
	EntryID   int64    `json:"entry_id"`
	ProjectID *int64   `json:"project_id"`
	Project   string   `json:"project,omitempty"`
	Builtin   bool     `json:"builtin,omitempty"`
	Quantity  *int64   `json:"quantity"` // nil = the whole (single) thing
	Since     int64    `json:"since"`
	Ended     int64    `json:"ended,omitempty"`
	Note      string   `json:"note,omitempty"`
	CreatedBy string   `json:"created_by,omitempty"`
	Entry     *Summary `json:"entry,omitempty"`    // in project pages
	WithUse   int64    `json:"with_use,omitempty"` // started together with this use of its main item
	Along     []string `json:"along,omitempty"`    // accessories taken along (in the answer to StartUse)
	Skipped   []string `json:"skipped,omitempty"`  // attached accessories that could not come along, and why
}

// UseRequest starts a use. Project: an existing project's id, or a name (an existing project of that name, a new one
// otherwise, or the default for "with me"/"me"); none = in use without a project.
type UseRequest struct {
	ProjectID *int64 `json:"project_id"`
	Project   string `json:"project"`
	Quantity  *int64 `json:"quantity"`
	Note      string `json:"note"`
	// WithAccessories: the attached accessories come along (default true)
	WithAccessories *bool `json:"with_accessories"`
	withUse         int64
}

// ProjectPatch changes a project; nil = keep.
type ProjectPatch struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Status      *string `json:"status"` // active or finished (finishing here keeps the uses open – see FinishProject)
}

func isMe(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "me", "ich", "mir", "myself", "with me", "bei mir":
		return true
	}
	return false
}

// defaultProjectName is used when the built-in project is created (WOHIN_DEFAULT_PROJECT, renamable later).
func defaultProjectName() string {
	if n := strings.TrimSpace(os.Getenv("WOHIN_DEFAULT_PROJECT")); n != "" {
		return n
	}
	return "With me / on the go"
}

func (s *Store) ensureProjects() error {
	if _, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS projects (
	id INTEGER PRIMARY KEY, name TEXT NOT NULL, name_norm TEXT NOT NULL UNIQUE, description TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'active', builtin INTEGER NOT NULL DEFAULT 0, created INTEGER NOT NULL, finished INTEGER
);
CREATE TABLE IF NOT EXISTS uses (
	id INTEGER PRIMARY KEY,
	entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
	project_id INTEGER REFERENCES projects(id) ON DELETE SET NULL,
	quantity INTEGER, since INTEGER NOT NULL, ended INTEGER, note TEXT NOT NULL DEFAULT '', created_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS uses_entry ON uses(entry_id, ended);
CREATE INDEX IF NOT EXISTS uses_project ON uses(project_id, ended);`); err != nil {
		return err
	}
	if err := addColumns(s.db, "uses", map[string]string{
		"with_use": `ALTER TABLE uses ADD COLUMN with_use INTEGER`, // started together with this use of the main item (accessories)
	}); err != nil {
		return err
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM projects WHERE builtin = 1`).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		name := defaultProjectName()
		if _, err := s.db.Exec(`INSERT INTO projects(name, name_norm, status, builtin, created) VALUES (?,?,?,1,?)`,
			name, NormalizeTypeName(name), ProjectActive, s.unix()); err != nil {
			return err
		}
	}
	var done string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE key = 'uses_v1'`).Scan(&done)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	// one-time migration: the in-use flag becomes a use without project, loans to oneself become uses of the default
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	def, err := defaultProjectID(tx)
	if err != nil {
		return err
	}
	now := s.unix()
	var touched []int64
	rows, err := tx.Query(`SELECT id, in_use_note, COALESCE(in_use_since, updated) FROM entries WHERE in_use = 1`)
	if err != nil {
		return err
	}
	type flag struct {
		id    int64
		note  string
		since int64
	}
	var flags []flag
	for rows.Next() {
		var f flag
		if err := rows.Scan(&f.id, &f.note, &f.since); err != nil {
			rows.Close()
			return err
		}
		flags = append(flags, f)
	}
	rows.Close()
	for _, f := range flags {
		if _, err := tx.Exec(`INSERT INTO uses(entry_id, quantity, since, note) VALUES (?, NULL, ?, ?)`, f.id, f.since, f.note); err != nil {
			return err
		}
		touched = append(touched, f.id)
	}
	lrows, err := tx.Query(`SELECT id, entry_id, holder, quantity, since, due, note FROM loans WHERE returned IS NULL`)
	if err != nil {
		return err
	}
	type loanRow struct {
		id, entry   int64
		holder, due string
		qty         sql.NullInt64
		since       int64
		note        string
	}
	var mine []loanRow
	for lrows.Next() {
		var l loanRow
		if err := lrows.Scan(&l.id, &l.entry, &l.holder, &l.qty, &l.since, &l.due, &l.note); err != nil {
			lrows.Close()
			return err
		}
		if isMe(l.holder) {
			mine = append(mine, l)
		}
	}
	lrows.Close()
	for _, l := range mine {
		note := l.note
		if l.due != "" {
			note = strings.TrimSpace(note + " (until " + l.due + ")")
		}
		var q any
		if l.qty.Valid {
			q = l.qty.Int64
		}
		if _, err := tx.Exec(`INSERT INTO uses(entry_id, project_id, quantity, since, note) VALUES (?,?,?,?,?)`, l.entry, def, q, l.since, note); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE loans SET returned = ? WHERE id = ?`, now, l.id); err != nil {
			return err
		}
		touched = append(touched, l.entry)
	}
	for _, id := range touched {
		if err := syncUseCache(tx, id); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO meta(key, value) VALUES ('uses_v1', '1')`); err != nil {
		return err
	}
	return tx.Commit()
}

func defaultProjectID(q queryer) (int64, error) {
	var id int64
	err := q.QueryRow(`SELECT id FROM projects WHERE builtin = 1 ORDER BY id LIMIT 1`).Scan(&id)
	return id, err
}

// syncUseCache keeps the entry's in_use columns (read by every list and search) in step with its open uses.
func syncUseCache(q queryer, entryID int64) error {
	var n int
	var since sql.NullInt64
	if err := q.QueryRow(`SELECT COUNT(*), MIN(since) FROM uses WHERE entry_id = ? AND ended IS NULL`, entryID).Scan(&n, &since); err != nil {
		return err
	}
	if n == 0 {
		_, err := q.Exec(`UPDATE entries SET in_use = 0, in_use_note = '', in_use_since = NULL WHERE id = ?`, entryID)
		return err
	}
	var parts []string
	rows, err := q.Query(`SELECT COALESCE(p.name, ''), u.note, u.quantity FROM uses u LEFT JOIN projects p ON p.id = u.project_id
		WHERE u.entry_id = ? AND u.ended IS NULL ORDER BY u.since, u.id`, entryID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p, note string
		var qty sql.NullInt64
		if err := rows.Scan(&p, &note, &qty); err != nil {
			rows.Close()
			return err
		}
		t := p
		if note != "" {
			if t != "" {
				t += " – "
			}
			t += note
		}
		if qty.Valid {
			t = strings.TrimSpace(fmt.Sprintf("%d× %s", qty.Int64, t))
		}
		if t != "" {
			parts = append(parts, t)
		}
	}
	rows.Close()
	_, err = q.Exec(`UPDATE entries SET in_use = 1, in_use_note = ?, in_use_since = ? WHERE id = ?`, strings.Join(parts, "; "), since.Int64, entryID)
	return err
}

func usedUnits(q queryer, id int64) (int64, int, error) {
	var units int64
	var n int
	err := q.QueryRow(`SELECT COALESCE(SUM(COALESCE(quantity, 1)), 0), COUNT(*) FROM uses WHERE entry_id = ? AND ended IS NULL`, id).Scan(&units, &n)
	return units, n, err
}

// resolveProject finds or creates the project of a use request (0 = no project).
func (s *Store) resolveProject(q queryer, r UseRequest) (int64, string, error) {
	if r.ProjectID != nil && *r.ProjectID > 0 {
		var name, status string
		if err := q.QueryRow(`SELECT name, status FROM projects WHERE id = ?`, *r.ProjectID).Scan(&name, &status); err != nil {
			return 0, "", userErr("project %d does not exist", *r.ProjectID)
		}
		if status != ProjectActive {
			return 0, "", userErr("project %q is finished – reopen it first", name)
		}
		return *r.ProjectID, name, nil
	}
	name := strings.Join(strings.Fields(r.Project), " ")
	if name == "" {
		return 0, "", nil
	}
	if isMe(name) {
		id, err := defaultProjectID(q)
		if err != nil {
			return 0, "", err
		}
		var n string
		_ = q.QueryRow(`SELECT name FROM projects WHERE id = ?`, id).Scan(&n)
		return id, n, nil
	}
	var id int64
	var status, canon string
	err := q.QueryRow(`SELECT id, status, name FROM projects WHERE name_norm = ?`, NormalizeTypeName(name)).Scan(&id, &status, &canon)
	if err == nil {
		if status != ProjectActive {
			return 0, "", userErr("project %q is finished – reopen it first", canon)
		}
		return id, canon, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", err
	}
	if len([]rune(name)) > 80 {
		return 0, "", userErr("project name is longer than 80 characters")
	}
	res, err := q.Exec(`INSERT INTO projects(name, name_norm, status, created) VALUES (?,?,?,?)`, name, NormalizeTypeName(name), ProjectActive, s.unix())
	if err != nil {
		return 0, "", err
	}
	id, _ = res.LastInsertId()
	return id, name, nil
}

// startUse records a use (inside a transaction).
func (s *Store) startUse(tx queryer, entryID int64, r UseRequest, actor string) (Use, error) {
	r.Note = strings.TrimSpace(r.Note)
	if len([]rune(r.Note)) > 200 {
		return Use{}, userErr("note is longer than 200 characters")
	}
	e, err := getEntry(tx, entryID)
	if err != nil {
		return Use{}, err
	}
	if e.Kind != KindItem {
		return Use{}, userErr("only items can be in use")
	}
	if e.Bulk {
		return Use{}, errBulk(e)
	}
	used, nUses, err := usedUnits(tx, entryID)
	if err != nil {
		return Use{}, err
	}
	lent, nLoans, err := openLent(tx, entryID)
	if err != nil {
		return Use{}, err
	}
	if e.Quantity == nil {
		if r.Quantity != nil && *r.Quantity != 1 {
			return Use{}, userErr("%q is a single thing – it cannot be used in parts", e.Name)
		}
		r.Quantity = nil
		if nUses > 0 {
			return Use{}, userErr("%q is already in use – end that first", e.Name)
		}
		if nLoans > 0 {
			return Use{}, userErr("%q is lent out – return it first", e.Name)
		}
	} else {
		free := *e.Quantity - lent - used
		if r.Quantity == nil {
			q := free
			r.Quantity = &q
		}
		if *r.Quantity <= 0 || *r.Quantity > free {
			return Use{}, userErr("%q: %d of %d available – use 1 to %d", e.Name, free, *e.Quantity, free)
		}
	}
	pid, pname, err := s.resolveProject(tx, r)
	if err != nil {
		return Use{}, err
	}
	now := s.unix()
	var pidArg any
	if pid != 0 {
		pidArg = pid
	}
	var withUse any
	if r.withUse != 0 {
		withUse = r.withUse
	}
	res, err := tx.Exec(`INSERT INTO uses(entry_id, project_id, quantity, since, note, created_by, with_use) VALUES (?,?,?,?,?,?,?)`,
		entryID, pidArg, nullInt(r.Quantity), now, r.Note, actor, withUse)
	if err != nil {
		return Use{}, err
	}
	u := Use{EntryID: entryID, Project: pname, Quantity: r.Quantity, Since: now, Note: r.Note, CreatedBy: actor, WithUse: r.withUse}
	u.ID, _ = res.LastInsertId()
	if pid != 0 {
		u.ProjectID = &pid
	}
	detail := "in use"
	if pname != "" {
		detail += " for " + pname
	}
	if r.Quantity != nil {
		detail = qtyText(r.Quantity) + " " + detail
	}
	if r.Note != "" {
		detail += ": " + r.Note
	}
	if r.withUse != 0 {
		var mainID int64
		if tx.QueryRow(`SELECT entry_id FROM uses WHERE id = ?`, r.withUse).Scan(&mainID) == nil {
			detail += " (with " + describe(tx, mainID) + ")"
		}
	}
	if err := addEvent(tx, now, entryID, e.Name, "in_use", detail, actor); err != nil {
		return u, err
	}
	if err := syncUseCache(tx, entryID); err != nil {
		return u, err
	}
	if wantAccessories(r.WithAccessories) {
		if err := s.useAccessories(tx, &u, r, actor); err != nil {
			return u, err
		}
	}
	return u, nil
}

// StartUse marks (part of) an item as in use, for a project or without one.
func (s *Store) StartUse(entryID int64, r UseRequest, actor string) (Use, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Use{}, err
	}
	defer tx.Rollback()
	u, err := s.startUse(tx, entryID, r, actor)
	if err != nil {
		return u, err
	}
	return u, tx.Commit()
}

func endUse(q queryer, now int64, u Use, actor string) error {
	res, err := q.Exec(`UPDATE uses SET ended = ? WHERE id = ? AND ended IS NULL`, now, u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil // already ended (e.g. together with its main item's use)
	}
	name := ""
	if e, err := getEntry(q, u.EntryID); err == nil {
		name = e.Name
	}
	detail := "no longer in use"
	if u.Project != "" {
		detail += " (" + u.Project + ")"
	}
	if u.Quantity != nil {
		detail = qtyText(u.Quantity) + " " + detail
	}
	if err := addEvent(q, now, u.EntryID, name, "in_use", detail, actor); err != nil {
		return err
	}
	if err := syncUseCache(q, u.EntryID); err != nil {
		return err
	}
	// accessories that came along end with it
	along, err := queryUses(q, `WHERE u.with_use = ? AND u.ended IS NULL`, u.ID)
	if err != nil {
		return err
	}
	for _, a := range along {
		if err := endUse(q, now, a, actor); err != nil {
			return err
		}
	}
	return nil
}

// EndUse ends one use.
func (s *Store) EndUse(useID int64, actor string) (Use, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return Use{}, err
	}
	defer tx.Rollback()
	us, err := queryUses(tx, `WHERE u.id = ?`, useID)
	if err != nil {
		return Use{}, err
	}
	if len(us) == 0 {
		return Use{}, ErrNotFound
	}
	if us[0].Ended != 0 {
		return us[0], userErr("this use has already ended")
	}
	if err := endUse(tx, s.unix(), us[0], actor); err != nil {
		return us[0], err
	}
	return us[0], tx.Commit()
}

// endAllUses ends every open use of an entry.
func (s *Store) endAllUses(q queryer, entryID int64, actor string) error {
	us, err := queryUses(q, `WHERE u.entry_id = ? AND u.ended IS NULL`, entryID)
	if err != nil {
		return err
	}
	now := s.unix()
	for _, u := range us {
		if err := endUse(q, now, u, actor); err != nil {
			return err
		}
	}
	return nil
}

const useCols = `u.id, u.entry_id, u.project_id, COALESCE(p.name, ''), COALESCE(p.builtin, 0), u.quantity, u.since, u.ended, u.note, u.created_by, COALESCE(u.with_use, 0)`

func queryUses(q queryer, where string, args ...any) ([]Use, error) {
	rows, err := q.Query(`SELECT `+useCols+` FROM uses u LEFT JOIN projects p ON p.id = u.project_id `+where+` ORDER BY u.since, u.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Use{}
	for rows.Next() {
		var u Use
		var pid, qty, ended sql.NullInt64
		var builtin int
		if err := rows.Scan(&u.ID, &u.EntryID, &pid, &u.Project, &builtin, &qty, &u.Since, &ended, &u.Note, &u.CreatedBy, &u.WithUse); err != nil {
			return nil, err
		}
		if pid.Valid {
			p := pid.Int64
			u.ProjectID = &p
		}
		if qty.Valid {
			x := qty.Int64
			u.Quantity = &x
		}
		u.Ended, u.Builtin = ended.Int64, builtin == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

// EntryUses returns the open uses of an entry.
func (s *Store) EntryUses(entryID int64) ([]Use, error) {
	return queryUses(s.db, `WHERE u.entry_id = ? AND u.ended IS NULL`, entryID)
}

// ---- projects

func scanProject(sc interface{ Scan(...any) error }) (Project, error) {
	var p Project
	var builtin int
	var fin sql.NullInt64
	err := sc.Scan(&p.ID, &p.Name, &p.Description, &p.Status, &builtin, &p.Created, &fin, &p.Open, &p.Past)
	p.Builtin, p.Finished = builtin == 1, fin.Int64
	return p, err
}

const projectCols = `p.id, p.name, p.description, p.status, p.builtin, p.created, p.finished,
	(SELECT COUNT(*) FROM uses u WHERE u.project_id = p.id AND u.ended IS NULL),
	(SELECT COUNT(*) FROM uses u WHERE u.project_id = p.id AND u.ended IS NOT NULL)`

// Projects lists projects: the built-in one first, then active ones, then (optionally) finished ones.
func (s *Store) Projects(includeFinished bool) ([]Project, error) {
	q := `SELECT ` + projectCols + ` FROM projects p`
	if !includeFinished {
		q += ` WHERE p.status = 'active'`
	}
	rows, err := s.db.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return out[i].Builtin
		}
		if out[i].Status != out[j].Status {
			return out[i].Status == ProjectActive
		}
		if out[i].Status == ProjectFinished {
			return out[i].Finished > out[j].Finished
		}
		return out[i].Created > out[j].Created
	})
	return out, rows.Err()
}

// ProjectFull is a project with what is (and was) used for it.
type ProjectFull struct {
	Project
	Uses []Use `json:"uses"` // open
	Was  []Use `json:"was"`  // ended (newest first, at most 100)
}

func getProject(q queryer, id int64) (Project, error) {
	p, err := scanProject(q.QueryRow(`SELECT `+projectCols+` FROM projects p WHERE p.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// GetProject returns a project with its open and past uses, each with the item and its place.
func (s *Store) GetProject(id int64) (ProjectFull, error) {
	var f ProjectFull
	p, err := getProject(s.db, id)
	if err != nil {
		return f, err
	}
	f.Project = p
	t, err := loadTree(s.db)
	if err != nil {
		return f, err
	}
	withEntry := func(us []Use) []Use {
		out := []Use{}
		for _, u := range us {
			if sum, err := s.summaryWithPath(t, u.EntryID); err == nil {
				u.Entry = &sum
				out = append(out, u)
			}
		}
		return out
	}
	open, err := queryUses(s.db, `WHERE u.project_id = ? AND u.ended IS NULL`, id)
	if err != nil {
		return f, err
	}
	was, err := queryUses(s.db, `WHERE u.project_id = ? AND u.ended IS NOT NULL`, id)
	if err != nil {
		return f, err
	}
	sort.SliceStable(was, func(i, j int) bool { return was[i].Ended > was[j].Ended })
	if len(was) > 100 {
		was = was[:100]
	}
	f.Uses, f.Was = withEntry(open), withEntry(was)
	return f, nil
}

// ProjectByName finds a project by (normalised) name; "me"/"with me" is the built-in one.
func (s *Store) ProjectByName(name string) (int64, error) {
	if isMe(name) {
		return defaultProjectID(s.db)
	}
	var id int64
	err := s.db.QueryRow(`SELECT id FROM projects WHERE name_norm = ?`, NormalizeTypeName(name)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// CreateProject adds a project.
func (s *Store) CreateProject(name, description string) (Project, error) {
	name = strings.Join(strings.Fields(name), " ")
	description = strings.TrimSpace(description)
	if name == "" || len([]rune(name)) > 80 {
		return Project{}, userErr("project name must be 1–80 characters")
	}
	if err := limitText("description", description, 2000); err != nil {
		return Project{}, err
	}
	if _, err := s.ProjectByName(name); err == nil {
		return Project{}, userErr("there is already a project %q", name)
	}
	res, err := s.db.Exec(`INSERT INTO projects(name, name_norm, description, status, created) VALUES (?,?,?,?,?)`,
		name, NormalizeTypeName(name), description, ProjectActive, s.unix())
	if err != nil {
		return Project{}, err
	}
	id, _ := res.LastInsertId()
	return getProject(s.db, id)
}

// UpdateProject renames, describes, reopens or finishes a project (finishing here keeps open uses – use
// FinishProject to also end them). The built-in project can be renamed but never finished.
func (s *Store) UpdateProject(id int64, p ProjectPatch) (Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := getProject(s.db, id)
	if err != nil {
		return cur, err
	}
	if p.Name != nil {
		n := strings.Join(strings.Fields(*p.Name), " ")
		if n == "" || len([]rune(n)) > 80 {
			return cur, userErr("project name must be 1–80 characters")
		}
		var other int64
		err := s.db.QueryRow(`SELECT id FROM projects WHERE name_norm = ?`, NormalizeTypeName(n)).Scan(&other)
		if err == nil && other != id {
			return cur, userErr("there is already a project %q", n)
		}
		cur.Name = n
	}
	if p.Description != nil {
		d := strings.TrimSpace(*p.Description)
		if err := limitText("description", d, 2000); err != nil {
			return cur, err
		}
		cur.Description = d
	}
	fin := any(nil)
	if cur.Finished != 0 {
		fin = cur.Finished
	}
	if p.Status != nil && *p.Status != cur.Status {
		switch *p.Status {
		case ProjectActive:
			cur.Status, fin = ProjectActive, nil
		case ProjectFinished:
			if cur.Builtin {
				return cur, userErr("the built-in project cannot be finished")
			}
			cur.Status, fin = ProjectFinished, s.unix()
		default:
			return cur, userErr("status must be active or finished")
		}
	}
	if _, err := s.db.Exec(`UPDATE projects SET name = ?, name_norm = ?, description = ?, status = ?, finished = ? WHERE id = ?`,
		cur.Name, NormalizeTypeName(cur.Name), cur.Description, cur.Status, fin, id); err != nil {
		return cur, err
	}
	// the cached in-use text of its items names the project
	ids, err := s.ids(`SELECT DISTINCT entry_id FROM uses WHERE project_id = ? AND ended IS NULL`, id)
	if err != nil {
		return cur, err
	}
	for _, eid := range ids {
		if err := syncUseCache(s.db, eid); err != nil {
			return cur, err
		}
	}
	return getProject(s.db, id)
}

// FinishProject marks a project finished; release=true also ends its open uses (the items are no longer in use).
func (s *Store) FinishProject(id int64, release bool, actor string) (Project, error) {
	if release {
		s.mu.Lock()
		tx, err := s.db.Begin()
		if err != nil {
			s.mu.Unlock()
			return Project{}, err
		}
		p, err := getProject(tx, id)
		if err == nil && p.Builtin {
			err = userErr("the built-in project cannot be finished")
		}
		if err == nil {
			var us []Use
			if us, err = queryUses(tx, `WHERE u.project_id = ? AND u.ended IS NULL`, id); err == nil {
				now := s.unix()
				for _, u := range us {
					if err = endUse(tx, now, u, actor); err != nil {
						break
					}
				}
			}
		}
		if err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback()
		}
		s.mu.Unlock()
		if err != nil {
			return Project{}, err
		}
	}
	st := ProjectFinished
	return s.UpdateProject(id, ProjectPatch{Status: &st})
}

// DeleteProject removes a project nothing was ever used for (not the built-in one).
func (s *Store) DeleteProject(id int64) error {
	p, err := getProject(s.db, id)
	if err != nil {
		return err
	}
	if p.Builtin {
		return userErr("the built-in project cannot be deleted")
	}
	if p.Open+p.Past > 0 {
		return userErr("things were used for %q – finish it instead (it stays in the history)", p.Name)
	}
	_, err = s.db.Exec(`DELETE FROM projects WHERE id = ?`, id)
	return err
}

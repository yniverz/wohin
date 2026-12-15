// Package store keeps wohin's inventory in SQLite: one tree of entries (sites, places, boxes, items), their codes,
// photos and history, plus the OAuth state of the MCP endpoint.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // database/sql driver "sqlite"
)

// Kinds of entries.
const (
	KindSite  = "site"  // top level: a home, an office, a storage unit
	KindPlace = "place" // room, shelf, compartment, drawer … – a fixed location
	KindBox   = "box"   // a container that can move together with its content
	KindItem  = "item"  // a thing (contains nothing – a toolbox with content is a box)
)

// ValidKind reports whether k is one of the four kinds.
func ValidKind(k string) bool {
	return k == KindSite || k == KindPlace || k == KindBox || k == KindItem
}

// ErrNotFound is returned when an entry, code or photo does not exist.
var ErrNotFound = errors.New("not found")

// UserError is an error caused by the request (shown to the user as is).
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

func userErr(format string, a ...any) error { return &UserError{Msg: fmt.Sprintf(format, a...)} }

// Config of the store.
type Config struct {
	Dir        string // data directory (database + photos)
	CodePrefix string // prefix of automatic codes, e.g. "W-"
	CodeDigits int    // zero-padded digits of automatic codes
}

// Store is the inventory database.
type Store struct {
	db  *sql.DB
	cfg Config
	mu  sync.Mutex // serialises multi-statement writes
	now func() time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS entries (
	id INTEGER PRIMARY KEY,
	kind TEXT NOT NULL,
	parent_id INTEGER REFERENCES entries(id),
	name TEXT NOT NULL,
	code TEXT,
	code_norm TEXT UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	category TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '[]',
	quantity INTEGER,
	unit TEXT NOT NULL DEFAULT '',
	props TEXT NOT NULL DEFAULT '[]',
	notes TEXT NOT NULL DEFAULT '',
	created INTEGER NOT NULL,
	updated INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS entries_parent ON entries(parent_id);
CREATE TABLE IF NOT EXISTS aliases (
	code_norm TEXT PRIMARY KEY,
	code TEXT NOT NULL,
	entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
	created INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS aliases_entry ON aliases(entry_id);
CREATE TABLE IF NOT EXISTS photos (
	id INTEGER PRIMARY KEY,
	entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
	file TEXT NOT NULL,
	width INTEGER NOT NULL,
	height INTEGER NOT NULL,
	pos INTEGER NOT NULL DEFAULT 0,
	created INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS photos_entry ON photos(entry_id, pos);
CREATE TABLE IF NOT EXISTS history (
	id INTEGER PRIMARY KEY,
	entry_id INTEGER NOT NULL,
	entry_name TEXT NOT NULL,
	at INTEGER NOT NULL,
	action TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS history_entry ON history(entry_id, at);
CREATE INDEX IF NOT EXISTS history_at ON history(at);
CREATE TABLE IF NOT EXISTS counters (name TEXT PRIMARY KEY, value INTEGER NOT NULL);
CREATE VIRTUAL TABLE IF NOT EXISTS entries_fts USING fts5(
	name, code, category, tags, description, notes, props,
	tokenize = 'trigram remove_diacritics 1'
);
CREATE TABLE IF NOT EXISTS oauth_clients (
	client_id TEXT PRIMARY KEY, name TEXT NOT NULL, redirect_uris TEXT NOT NULL,
	created INTEGER NOT NULL, last_used INTEGER
);
CREATE TABLE IF NOT EXISTS oauth_codes (
	code_hash TEXT PRIMARY KEY, client_id TEXT NOT NULL, redirect_uri TEXT NOT NULL,
	challenge TEXT NOT NULL, actor TEXT NOT NULL, expires INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS oauth_tokens (
	token_hash TEXT PRIMARY KEY, kind TEXT NOT NULL, client_id TEXT NOT NULL,
	actor TEXT NOT NULL, expires INTEGER NOT NULL, created INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS oauth_nonces (nonce TEXT PRIMARY KEY, expires INTEGER NOT NULL);
`

// Open opens (and creates) the database in cfg.Dir.
func Open(cfg Config) (*Store, error) {
	if cfg.CodePrefix == "" {
		cfg.CodePrefix = "W-"
	}
	if cfg.CodeDigits <= 0 {
		cfg.CodeDigits = 4
	}
	if err := os.MkdirAll(filepath.Join(cfg.Dir, "photos"), 0o750); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.Join(cfg.Dir, "wohin.db") +
		"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; a personal inventory never needs more
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO meta(key, value) VALUES ('schema', '1')`); err != nil {
		_ = db.Close()
		return nil, err
	}
	st := &Store{db: db, cfg: cfg, now: time.Now}
	if err := st.ensureLoans(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := st.ensureBulk(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := st.ensureAccessories(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := st.ensureBag(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := st.ensurePorts(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := st.ensureTypes(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := st.ensureProjects(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := st.ensureUploads(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	if err := st.ensureTokenTable(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return st, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// Ping checks the database.
func (s *Store) Ping() error { return s.db.Ping() }

// PhotoDir is where photo files live.
func (s *Store) PhotoDir() string { return filepath.Join(s.cfg.Dir, "photos") }

func (s *Store) unix() int64 { return s.now().Unix() }

// NormalizeCode is the form codes are compared in: trimmed, inner spaces collapsed, upper case.
func NormalizeCode(c string) string {
	return strings.ToUpper(strings.Join(strings.Fields(c), " "))
}

// ValidateCode checks a user-chosen code (labels and URLs must be able to carry it).
func ValidateCode(c string) error {
	n := []rune(strings.Join(strings.Fields(c), " "))
	if len(n) == 0 {
		return userErr("code is empty")
	}
	if len(n) > 40 {
		return userErr("code is longer than 40 characters")
	}
	for _, r := range n {
		if r < 0x20 || r == 0x7f || strings.ContainsRune("/\\?#%", r) {
			return userErr("code must not contain / \\ ? # %% or control characters")
		}
	}
	return nil
}

type queryer interface {
	QueryRow(query string, args ...any) *sql.Row
	Query(query string, args ...any) (*sql.Rows, error)
	Exec(query string, args ...any) (sql.Result, error)
}

// codeOwner returns the entry that holds a code (main or alias), 0 if free.
func codeOwner(q queryer, norm string) (int64, error) {
	var id int64
	err := q.QueryRow(`SELECT id FROM entries WHERE code_norm = ? UNION ALL SELECT entry_id FROM aliases WHERE code_norm = ? LIMIT 1`,
		norm, norm).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// nextCode hands out the next free automatic code.
func (s *Store) nextCode(q queryer) (string, error) {
	var v int64
	err := q.QueryRow(`SELECT value FROM counters WHERE name = 'code'`).Scan(&v)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	for i := 0; i < 100000; i++ {
		v++
		code := fmt.Sprintf("%s%0*d", s.cfg.CodePrefix, s.cfg.CodeDigits, v)
		owner, err := codeOwner(q, NormalizeCode(code))
		if err != nil {
			return "", err
		}
		if owner == 0 {
			if _, err := q.Exec(`INSERT INTO counters(name, value) VALUES ('code', ?) ON CONFLICT(name) DO UPDATE SET value = excluded.value`, v); err != nil {
				return "", err
			}
			return code, nil
		}
	}
	return "", errors.New("no free code found")
}

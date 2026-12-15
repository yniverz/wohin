package store

import (
	"database/sql"
	"errors"
	"time"
)

// Upload links: a short-lived link that lets whoever holds it add photos to one entry – and nothing else. Claude (in a
// chat that can see a photo but cannot pass it on) hands the user such a link; the user opens it on the phone and
// takes or picks the photo there. Only the SHA-256 of the secret is stored.

const (
	UploadLinkTTL  = 24 * time.Hour
	UploadLinkMax  = 10 // photos per link
	maxOpenUploads = 200
)

// UploadLink is a link as stored (without its secret).
type UploadLink struct {
	EntryID int64 `json:"entry_id"`
	Expires int64 `json:"expires"`
	Uses    int   `json:"uses"`
	MaxUses int   `json:"max_uses"`
}

func (s *Store) ensureUploads() error {
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS upload_links (
		hash TEXT PRIMARY KEY, entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
		created INTEGER NOT NULL, expires INTEGER NOT NULL, uses INTEGER NOT NULL DEFAULT 0, max_uses INTEGER NOT NULL,
		created_by TEXT NOT NULL DEFAULT '')`)
	return err
}

// CreateUploadLink makes a link for adding photos to an entry; it returns the secret (part of the URL, shown once).
func (s *Store) CreateUploadLink(entryID int64, actor string) (string, UploadLink, error) {
	if _, err := s.Get(entryID); err != nil {
		return "", UploadLink{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.unix()
	if _, err := s.db.Exec(`DELETE FROM upload_links WHERE expires < ? OR uses >= max_uses`, now); err != nil {
		return "", UploadLink{}, err
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM upload_links`).Scan(&n); err != nil {
		return "", UploadLink{}, err
	}
	if n >= maxOpenUploads {
		return "", UploadLink{}, userErr("too many open upload links – use or let some expire first")
	}
	secret := Token(24)
	l := UploadLink{EntryID: entryID, Expires: now + int64(UploadLinkTTL/time.Second), MaxUses: UploadLinkMax}
	if _, err := s.db.Exec(`INSERT INTO upload_links(hash, entry_id, created, expires, max_uses, created_by) VALUES (?,?,?,?,?,?)`,
		Hash(secret), entryID, now, l.Expires, l.MaxUses, actor); err != nil {
		return "", l, err
	}
	return secret, l, nil
}

// CheckUploadLink returns the link for a secret if it is still usable (without using it up).
func (s *Store) CheckUploadLink(secret string) (UploadLink, error) {
	var l UploadLink
	err := s.db.QueryRow(`SELECT entry_id, expires, uses, max_uses FROM upload_links WHERE hash = ?`, Hash(secret)).
		Scan(&l.EntryID, &l.Expires, &l.Uses, &l.MaxUses)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	if err != nil {
		return l, err
	}
	if l.Expires < s.unix() || l.Uses >= l.MaxUses {
		return l, ErrNotFound
	}
	return l, nil
}

// UseUploadLink adds a photo through a link (counting it against the link's limit).
func (s *Store) UseUploadLink(secret string, data []byte) (Photo, error) {
	h := Hash(secret)
	s.mu.Lock()
	res, err := s.db.Exec(`UPDATE upload_links SET uses = uses + 1 WHERE hash = ? AND expires >= ? AND uses < max_uses`, h, s.unix())
	s.mu.Unlock()
	if err != nil {
		return Photo{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Photo{}, ErrNotFound
	}
	var entryID int64
	var by string
	if err := s.db.QueryRow(`SELECT entry_id, created_by FROM upload_links WHERE hash = ?`, h).Scan(&entryID, &by); err != nil {
		return Photo{}, ErrNotFound
	}
	p, err := s.AddPhoto(entryID, data, "upload link ("+by+")")
	if err != nil { // a broken file does not use up the link
		s.mu.Lock()
		_, _ = s.db.Exec(`UPDATE upload_links SET uses = uses - 1 WHERE hash = ? AND uses > 0`, h)
		s.mu.Unlock()
	}
	return p, err
}

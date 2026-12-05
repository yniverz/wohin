package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// OAuth state of the MCP endpoint. Only SHA-256 hashes of codes and tokens are stored.

// OAuth lifetimes in seconds.
const (
	AccessTTL  = 3600
	RefreshTTL = 30 * 86400
	CodeTTL    = 600
	NonceTTL   = 600
)

// Client is a registered OAuth client (dynamic client registration).
type Client struct {
	ID           string   `json:"client_id"`
	Name         string   `json:"name"`
	RedirectURIs []string `json:"redirect_uris"`
	Created      int64    `json:"created"`
	LastUsed     int64    `json:"last_used,omitempty"`
	Tokens       int      `json:"tokens"` // live access + refresh tokens
}

// Token returns a random URL-safe token.
func Token(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Hash is the stored form of a secret.
func Hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func (s *Store) cleanupOAuth() {
	now := s.unix()
	for _, t := range []string{"oauth_codes", "oauth_tokens", "oauth_nonces"} {
		_, _ = s.db.Exec(`DELETE FROM `+t+` WHERE expires < ?`, now)
	}
}

// RegisterClient stores a new client (at most max clients).
func (s *Store) RegisterClient(name string, uris []string, max int) (Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM oauth_clients`).Scan(&n); err != nil {
		return Client{}, err
	}
	if n >= max {
		return Client{}, userErr("too many registered clients – remove old ones in the settings")
	}
	c := Client{ID: "wh-" + Token(16), Name: name, RedirectURIs: uris, Created: s.unix()}
	_, err := s.db.Exec(`INSERT INTO oauth_clients(client_id, name, redirect_uris, created) VALUES (?,?,?,?)`,
		c.ID, c.Name, jsonText(uris), c.Created)
	return c, err
}

// GetClient loads a client.
func (s *Store) GetClient(id string) (Client, error) {
	var c Client
	var uris string
	var last sql.NullInt64
	err := s.db.QueryRow(`SELECT client_id, name, redirect_uris, created, last_used FROM oauth_clients WHERE client_id = ?`, id).
		Scan(&c.ID, &c.Name, &uris, &c.Created, &last)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	_ = json.Unmarshal([]byte(uris), &c.RedirectURIs)
	c.LastUsed = last.Int64
	return c, err
}

// Clients lists all clients with their number of live tokens.
func (s *Store) Clients() ([]Client, error) {
	s.cleanupOAuth()
	rows, err := s.db.Query(`SELECT client_id, name, redirect_uris, created, last_used,
		(SELECT COUNT(*) FROM oauth_tokens t WHERE t.client_id = c.client_id) FROM oauth_clients c ORDER BY created DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Client{}
	for rows.Next() {
		var c Client
		var uris string
		var last sql.NullInt64
		if err := rows.Scan(&c.ID, &c.Name, &uris, &c.Created, &last, &c.Tokens); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(uris), &c.RedirectURIs)
		c.LastUsed = last.Int64
		out = append(out, c)
	}
	return out, rows.Err()
}

// RevokeClient deletes a client and all its tokens.
func (s *Store) RevokeClient(id string) error {
	if _, err := s.db.Exec(`DELETE FROM oauth_tokens WHERE client_id = ?`, id); err != nil {
		return err
	}
	if _, err := s.db.Exec(`DELETE FROM oauth_codes WHERE client_id = ?`, id); err != nil {
		return err
	}
	res, err := s.db.Exec(`DELETE FROM oauth_clients WHERE client_id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// NewNonce creates a single-use form nonce (consent page).
func (s *Store) NewNonce() (string, error) {
	s.cleanupOAuth()
	n := Token(24)
	_, err := s.db.Exec(`INSERT INTO oauth_nonces(nonce, expires) VALUES (?, ?)`, n, s.unix()+NonceTTL)
	return n, err
}

// UseNonce consumes a nonce; false if unknown or expired.
func (s *Store) UseNonce(n string) bool {
	res, err := s.db.Exec(`DELETE FROM oauth_nonces WHERE nonce = ? AND expires > ?`, n, s.unix())
	if err != nil {
		return false
	}
	k, _ := res.RowsAffected()
	return k == 1
}

// NewCode stores an authorization code for a client and returns it.
func (s *Store) NewCode(clientID, redirectURI, challenge, actor string) (string, error) {
	code := Token(32)
	_, err := s.db.Exec(`INSERT INTO oauth_codes(code_hash, client_id, redirect_uri, challenge, actor, expires) VALUES (?,?,?,?,?,?)`,
		Hash(code), clientID, redirectURI, challenge, actor, s.unix()+CodeTTL)
	return code, err
}

// CodeGrant is a consumed authorization code.
type CodeGrant struct {
	ClientID, RedirectURI, Challenge, Actor string
}

// UseCode consumes a code (single use).
func (s *Store) UseCode(code string) (CodeGrant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var g CodeGrant
	var exp int64
	err := s.db.QueryRow(`SELECT client_id, redirect_uri, challenge, actor, expires FROM oauth_codes WHERE code_hash = ?`, Hash(code)).
		Scan(&g.ClientID, &g.RedirectURI, &g.Challenge, &g.Actor, &exp)
	_, _ = s.db.Exec(`DELETE FROM oauth_codes WHERE code_hash = ?`, Hash(code))
	if err != nil || exp < s.unix() {
		return g, ErrNotFound
	}
	return g, nil
}

// IssueTokens creates an access + refresh token pair.
func (s *Store) IssueTokens(clientID, actor string) (access, refresh string, err error) {
	access, refresh = Token(32), Token(32)
	now := s.unix()
	if _, err = s.db.Exec(`INSERT INTO oauth_tokens(token_hash, kind, client_id, actor, expires, created) VALUES (?,?,?,?,?,?)`,
		Hash(access), "access", clientID, actor, now+AccessTTL, now); err != nil {
		return
	}
	_, err = s.db.Exec(`INSERT INTO oauth_tokens(token_hash, kind, client_id, actor, expires, created) VALUES (?,?,?,?,?,?)`,
		Hash(refresh), "refresh", clientID, actor, now+RefreshTTL, now)
	return
}

// UseRefresh consumes a refresh token (rotation) and returns its client and actor.
func (s *Store) UseRefresh(token, clientID string) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cid, actor string
	var exp int64
	err := s.db.QueryRow(`SELECT client_id, actor, expires FROM oauth_tokens WHERE token_hash = ? AND kind = 'refresh'`, Hash(token)).
		Scan(&cid, &actor, &exp)
	if err != nil || exp < s.unix() || (clientID != "" && clientID != cid) {
		return "", "", ErrNotFound
	}
	if _, err := s.db.Exec(`DELETE FROM oauth_tokens WHERE token_hash = ?`, Hash(token)); err != nil {
		return "", "", err
	}
	return cid, actor, nil
}

// CheckAccess validates a bearer token; it returns the client and the user who granted it.
func (s *Store) CheckAccess(token string) (Client, string, error) {
	var cid, actor string
	err := s.db.QueryRow(`SELECT client_id, actor FROM oauth_tokens WHERE token_hash = ? AND kind = 'access' AND expires > ?`,
		Hash(token), s.unix()).Scan(&cid, &actor)
	if err != nil {
		return Client{}, "", ErrNotFound
	}
	c, err := s.GetClient(cid)
	if err != nil {
		return c, "", ErrNotFound
	}
	_, _ = s.db.Exec(`UPDATE oauth_clients SET last_used = ? WHERE client_id = ?`, s.unix(), cid)
	return c, actor, nil
}

// ---- named API tokens (long-lived bearer tokens for headless MCP clients)

// Token scopes.
const (
	ScopeRead  = "read"  // only the read tools
	ScopeWrite = "write" // all tools
)

// APIToken is a named bearer token for the MCP endpoint. The token itself is shown once and stored as a hash.
type APIToken struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Scope     string `json:"scope"`
	Created   int64  `json:"created"`
	CreatedBy string `json:"created_by,omitempty"`
	LastUsed  int64  `json:"last_used,omitempty"`
	Expires   int64  `json:"expires,omitempty"` // 0 = never
}

// APITokenPrefix marks wohin API tokens (OAuth access tokens have no prefix).
const APITokenPrefix = "wht_"

func (s *Store) ensureTokenTable() error {
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS api_tokens (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, scope TEXT NOT NULL, token_hash TEXT NOT NULL UNIQUE,
		created INTEGER NOT NULL, created_by TEXT NOT NULL DEFAULT '', last_used INTEGER, expires INTEGER)`)
	return err
}

// CreateAPIToken makes a new token and returns it with its secret (shown once).
func (s *Store) CreateAPIToken(name, scope string, expiresDays int, by string) (APIToken, string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" || len([]rune(name)) > 80 {
		return APIToken{}, "", userErr("token name must be 1–80 characters")
	}
	if scope != ScopeRead && scope != ScopeWrite {
		return APIToken{}, "", userErr("scope must be %q or %q", ScopeRead, ScopeWrite)
	}
	if expiresDays < 0 || expiresDays > 3650 {
		return APIToken{}, "", userErr("expires_days must be between 0 (never) and 3650")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM api_tokens`).Scan(&n); err != nil {
		return APIToken{}, "", err
	}
	if n >= 100 {
		return APIToken{}, "", userErr("too many API tokens – revoke old ones first")
	}
	secret := APITokenPrefix + Token(32)
	t := APIToken{ID: "tk-" + Token(9), Name: name, Scope: scope, Created: s.unix(), CreatedBy: by}
	var exp any
	if expiresDays > 0 {
		t.Expires = t.Created + int64(expiresDays)*86400
		exp = t.Expires
	}
	_, err := s.db.Exec(`INSERT INTO api_tokens(id, name, scope, token_hash, created, created_by, expires) VALUES (?,?,?,?,?,?,?)`,
		t.ID, t.Name, t.Scope, Hash(secret), t.Created, by, exp)
	return t, secret, err
}

// APITokens lists all tokens (without secrets).
func (s *Store) APITokens() ([]APIToken, error) {
	rows, err := s.db.Query(`SELECT id, name, scope, created, created_by, last_used, expires FROM api_tokens ORDER BY created DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		var t APIToken
		var last, exp sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Name, &t.Scope, &t.Created, &t.CreatedBy, &last, &exp); err != nil {
			return nil, err
		}
		t.LastUsed, t.Expires = last.Int64, exp.Int64
		out = append(out, t)
	}
	return out, rows.Err()
}

// RevokeAPIToken deletes a token.
func (s *Store) RevokeAPIToken(id string) error {
	res, err := s.db.Exec(`DELETE FROM api_tokens WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CheckAPIToken validates a named token and records its use.
func (s *Store) CheckAPIToken(secret string) (APIToken, error) {
	var t APIToken
	var last, exp sql.NullInt64
	err := s.db.QueryRow(`SELECT id, name, scope, created, created_by, last_used, expires FROM api_tokens WHERE token_hash = ?`, Hash(secret)).
		Scan(&t.ID, &t.Name, &t.Scope, &t.Created, &t.CreatedBy, &last, &exp)
	if err != nil {
		return t, ErrNotFound
	}
	t.LastUsed, t.Expires = last.Int64, exp.Int64
	now := s.unix()
	if t.Expires != 0 && t.Expires < now {
		return t, ErrNotFound
	}
	_, _ = s.db.Exec(`UPDATE api_tokens SET last_used = ? WHERE id = ?`, now, t.ID)
	return t, nil
}

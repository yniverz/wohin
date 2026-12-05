package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/yniverz/wohin/internal/store"
)

// OAuth 2.1 authorization server for the MCP endpoint (what claude.ai custom connectors and Claude Code expect):
// RFC 9728 + RFC 8414 metadata, dynamic client registration, PKCE S256 only, a consent page that the reverse proxy
// protects with its SSO, single-use codes, short access tokens and rotating refresh tokens. Only hashes are stored.

const scope = "inventory"

var fixedRedirects = map[string]bool{
	"https://claude.ai/api/mcp/auth_callback":  true,
	"https://claude.com/api/mcp/auth_callback": true,
}

var loopback = regexp.MustCompile(`^http://(localhost|127\.0\.0\.1)(:\d{1,5})?/[^\s#]*$`)

func redirectAllowed(u string) bool { return fixedRedirects[u] || loopback.MatchString(u) }

var challengeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)

func (s *Server) protectedResourceMeta(w http.ResponseWriter, r *http.Request) {
	base := s.publicURL(r)
	writeJSON(w, 200, map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base},
		"bearer_methods_supported": []string{"header"}, "scopes_supported": []string{scope}, "resource_name": s.cfg.Title})
}

func (s *Server) authServerMeta(w http.ResponseWriter, r *http.Request) {
	base := s.publicURL(r)
	writeJSON(w, 200, map[string]any{"issuer": base, "authorization_endpoint": base + "/authorize",
		"token_endpoint": base + "/token", "registration_endpoint": base + "/register",
		"response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported": []string{scope}})
}

func oauthError(w http.ResponseWriter, code, desc string, status int) {
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var meta struct {
		RedirectURIs []string `json:"redirect_uris"`
		ClientName   string   `json:"client_name"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&meta); err != nil {
		oauthError(w, "invalid_client_metadata", "JSON body required", 400)
		return
	}
	if len(meta.RedirectURIs) == 0 || len(meta.RedirectURIs) > 5 {
		oauthError(w, "invalid_redirect_uri", "1–5 redirect_uris required", 400)
		return
	}
	for _, u := range meta.RedirectURIs {
		if !redirectAllowed(u) {
			oauthError(w, "invalid_redirect_uri", "only claude.ai/claude.com callbacks or loopback addresses are allowed", 400)
			return
		}
	}
	name := strings.TrimSpace(meta.ClientName)
	if name == "" {
		name = "MCP client"
	}
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	c, err := s.st.RegisterClient(name, meta.RedirectURIs, 50)
	if err != nil {
		var ue *store.UserError
		if errors.As(err, &ue) {
			oauthError(w, "invalid_client_metadata", ue.Msg, 400)
			return
		}
		s.writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"client_id": c.ID, "client_id_issued_at": c.Created,
		"client_name": c.Name, "redirect_uris": c.RedirectURIs, "token_endpoint_auth_method": "none",
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"}})
}

// authorize is the consent page (GET shows it, POST is the decision). The reverse proxy protects it with SSO, and
// withUser has checked the user.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	q := r.Form
	c, err := s.st.GetClient(q.Get("client_id"))
	if err != nil {
		s.page(w, "Error", "<p>Unknown client – connect again from your MCP client.</p>")
		return
	}
	ruri := q.Get("redirect_uri")
	okURI := false
	for _, u := range c.RedirectURIs {
		if u == ruri {
			okURI = true
		}
	}
	if !okURI || !redirectAllowed(ruri) {
		s.page(w, "Error", "<p>Invalid redirect_uri.</p>")
		return
	}
	back := func(params map[string]string) {
		v := url.Values{}
		for k, x := range params {
			if x != "" {
				v.Set(k, x)
			}
		}
		sep := "?"
		if strings.Contains(ruri, "?") {
			sep = "&"
		}
		http.Redirect(w, r, ruri+sep+v.Encode(), http.StatusSeeOther)
	}
	state := q.Get("state")
	if q.Get("response_type") != "code" {
		back(map[string]string{"error": "unsupported_response_type", "state": state})
		return
	}
	if q.Get("code_challenge_method") != "S256" || !challengeRe.MatchString(q.Get("code_challenge")) {
		back(map[string]string{"error": "invalid_request", "error_description": "PKCE S256 required", "state": state})
		return
	}
	if r.Method == http.MethodGet {
		nonce, err := s.st.NewNonce()
		if err != nil {
			s.writeErr(w, err)
			return
		}
		var hidden strings.Builder
		for _, k := range []string{"client_id", "redirect_uri", "response_type", "code_challenge", "code_challenge_method", "state", "scope", "resource"} {
			if v := q.Get(k); v != "" {
				fmt.Fprintf(&hidden, `<input type="hidden" name="%s" value="%s">`, k, htmlEscape(v))
			}
		}
		host := ruri
		if u, err := url.Parse(ruri); err == nil {
			host = u.Host
		}
		who := ""
		if u := userFrom(r); u != "" {
			who = " as <b>" + htmlEscape(u) + "</b>"
		}
		s.page(w, "Allow access?", fmt.Sprintf(`<p><b>%s</b> (returns to <code>%s</code>) wants to use your inventory%s:
search it, read entries and photos, add, change, move and delete entries.</p>
<form method="post" action="/authorize">%s<input type="hidden" name="nonce" value="%s">
<div class="row"><button class="primary" name="decision" value="allow">Allow</button>
<button name="decision" value="deny">Deny</button></div></form>`, htmlEscape(c.Name), htmlEscape(host), who, hidden.String(), nonce))
		return
	}
	// POST: the decision
	if o := r.Header.Get("Origin"); o != "" && o != s.publicURL(r) {
		http.Error(w, "bad origin", http.StatusForbidden)
		return
	}
	if !s.st.UseNonce(q.Get("nonce")) {
		s.page(w, "Error", "<p>The form expired – connect again.</p>")
		return
	}
	if q.Get("decision") != "allow" {
		back(map[string]string{"error": "access_denied", "state": state})
		return
	}
	who := userFrom(r)
	if who == "" {
		who = "local"
	}
	code, err := s.st.NewCode(c.ID, ruri, q.Get("code_challenge"), who)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	back(map[string]string{"code": code, "state": state, "iss": s.publicURL(r)})
}

func (s *Server) sendTokens(w http.ResponseWriter, clientID, actor string) {
	access, refresh, err := s.st.IssueTokens(clientID, actor)
	if err != nil {
		s.writeErr(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": store.AccessTTL,
		"refresh_token": refresh, "scope": scope})
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthError(w, "invalid_request", "form body required", 400)
		return
	}
	f := r.PostForm
	switch f.Get("grant_type") {
	case "authorization_code":
		g, err := s.st.UseCode(f.Get("code"))
		if err != nil {
			oauthError(w, "invalid_grant", "code invalid or expired", 400)
			return
		}
		if g.ClientID != f.Get("client_id") || g.RedirectURI != f.Get("redirect_uri") {
			oauthError(w, "invalid_grant", "client or redirect_uri mismatch", 400)
			return
		}
		sum := sha256.Sum256([]byte(f.Get("code_verifier")))
		calc := base64.RawURLEncoding.EncodeToString(sum[:])
		if subtle.ConstantTimeCompare([]byte(calc), []byte(g.Challenge)) != 1 {
			oauthError(w, "invalid_grant", "PKCE verification failed", 400)
			return
		}
		s.sendTokens(w, g.ClientID, g.Actor)
	case "refresh_token":
		cid, who, err := s.st.UseRefresh(f.Get("refresh_token"), f.Get("client_id"))
		if err != nil {
			oauthError(w, "invalid_grant", "refresh token invalid", 400)
			return
		}
		s.sendTokens(w, cid, who)
	default:
		oauthError(w, "unsupported_grant_type", "authorization_code or refresh_token", 400)
	}
}

func (s *Server) page(w http.ResponseWriter, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self'; script-src 'self'; form-action 'self' https://claude.ai https://claude.com http://localhost:* http://127.0.0.1:*; frame-ancestors 'none'")
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="dark light"><title>%s – %s</title><link rel="stylesheet" href="/static/stipple.css"><link rel="stylesheet" href="/static/app.css">
<script src="/static/stipple-bg.js" defer></script></head><body><canvas id="stipple-bg" aria-hidden="true"></canvas>
<main class="center" data-bg><div class="auth surface consent"><h1>%s</h1>%s</div></main></body></html>`,
		htmlEscape(title), htmlEscape(s.cfg.Title), htmlEscape(title), body)
}

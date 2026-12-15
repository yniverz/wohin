// Package server is wohin's HTTP API, web UI, label downloads and MCP endpoint (with its OAuth authorization server).
package server

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/yniverz/wohin/internal/namer"
	"github.com/yniverz/wohin/internal/store"
)

//go:embed web
var webFS embed.FS

// Config of the server.
type Config struct {
	Title   string
	Version string
	// ProxyKey: if set, every request except /healthz needs header X-Wohin-Key with this value (set it as a custom
	// header in the reverse proxy, so nobody can reach wohin around the proxy).
	ProxyKey string
	// UserHeader names the header the authenticating proxy puts the signed-in user's email into (e.g.
	// X-NetBird-User). Empty = single-user mode without sign-in (local use). Only trusted together with ProxyKey.
	UserHeader string
	// Users: if not empty, only these (lower-case) emails may use wohin.
	Users map[string]bool
	// PublicURL is the address wohin is reached at (QR codes on labels, OAuth issuer). Empty = from the request.
	PublicURL string
	// Namer: the worker that suggests a name from a photo (nil = feature off).
	Namer *namer.Client
}

// Server wires the store into HTTP handlers.
type Server struct {
	cfg Config
	st  *store.Store
	log *slog.Logger

	dupMu   sync.Mutex
	created map[string]recentCreate // same create request from the same user moments ago → the entry it made
}

// recentCreate remembers a create for the duplicate guard.
type recentCreate struct {
	id int64
	at time.Time
}

// dupWindow: an identical create from the same user within this time is a double submit, not a second thing.
const dupWindow = 4 * time.Second

// New creates the server.
func New(cfg Config, st *store.Store, log *slog.Logger) *Server {
	if cfg.Title == "" {
		cfg.Title = "wohin"
	}
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	return &Server{cfg: cfg, st: st, log: log, created: map[string]recentCreate{}}
}

type userKey struct{}

// user returns the signed-in user of a request ("" in single-user mode).
func userFrom(r *http.Request) string {
	u, _ := r.Context().Value(userKey{}).(string)
	return u
}

// actor is the name history lines carry for a web request.
func actor(r *http.Request) string {
	if u := userFrom(r); u != "" {
		return u
	}
	return "web"
}

func (s *Server) checkProxyKey(r *http.Request) bool {
	if s.cfg.ProxyKey == "" {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Wohin-Key")), []byte(s.cfg.ProxyKey)) == 1
}

// identify returns the user of a request and whether they may use wohin.
func (s *Server) identify(r *http.Request) (string, bool) {
	if s.cfg.UserHeader == "" {
		return "", true
	}
	u := strings.ToLower(strings.TrimSpace(r.Header.Get(s.cfg.UserHeader)))
	if u == "" || len(u) > 254 || strings.ContainsAny(u, "\r\n") {
		return "", false
	}
	if len(s.cfg.Users) > 0 && !s.cfg.Users[u] {
		return u, false
	}
	return u, true
}

// publicURL is where wohin is reached (for QR codes and OAuth).
func (s *Server) publicURL(r *http.Request) string {
	if s.cfg.PublicURL != "" {
		return s.cfg.PublicURL
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	open := http.NewServeMux() // reachable without a signed-in user: OAuth + MCP (own bearer auth)
	open.HandleFunc("GET /.well-known/oauth-protected-resource", s.protectedResourceMeta)
	open.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", s.protectedResourceMeta)
	open.HandleFunc("GET /.well-known/oauth-authorization-server", s.authServerMeta)
	open.HandleFunc("GET /.well-known/oauth-authorization-server/mcp", s.authServerMeta)
	open.HandleFunc("POST /register", s.register)
	open.HandleFunc("POST /token", s.token)
	open.HandleFunc("/mcp", s.mcp)
	open.HandleFunc("GET /u/{token}", s.uploadGet)
	open.HandleFunc("POST /u/{token}", s.uploadPost)

	app := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(static))
	app.HandleFunc("GET /{$}", s.index)
	app.Handle("GET /static/", http.StripPrefix("/static/", noCache(files)))
	app.HandleFunc("GET /static/manifest.webmanifest", s.manifest)
	app.HandleFunc("GET /c/{code}", s.codeRedirect)
	app.HandleFunc("GET /photos/{file}", s.photo)
	app.HandleFunc("GET /labels/{id}", s.labelPNG) // {id}.png or {id}.lbx
	app.HandleFunc("GET /labels.lbx", s.labelsLBX)
	app.HandleFunc("GET /authorize", s.authorize)
	app.HandleFunc("POST /authorize", s.authorize)

	app.HandleFunc("GET /api/me", s.me)
	app.HandleFunc("GET /api/stats", s.stats)
	app.HandleFunc("GET /api/entries", s.children) // ?parent=ID (none = sites)
	app.HandleFunc("POST /api/entries", s.create)
	app.HandleFunc("GET /api/entries/{id}", s.get)
	app.HandleFunc("PATCH /api/entries/{id}", s.update)
	app.HandleFunc("DELETE /api/entries/{id}", s.del)
	app.HandleFunc("POST /api/entries/{id}/move", s.move)
	app.HandleFunc("POST /api/entries/{id}/attach", s.attach)
	app.HandleFunc("POST /api/entries/{id}/move-quantity", s.moveQuantity)
	app.HandleFunc("POST /api/entries/{id}/take-out", s.takeOut)
	app.HandleFunc("POST /api/entries/{id}/quantity", s.quantity)
	app.HandleFunc("POST /api/entries/{id}/photos", s.addPhoto)
	app.HandleFunc("DELETE /api/entries/{id}/photos/{pid}", s.delPhoto)
	app.HandleFunc("POST /api/entries/{id}/photos/{pid}/cover", s.coverPhoto)
	app.HandleFunc("POST /api/entries/{id}/aliases", s.addAlias)
	app.HandleFunc("DELETE /api/entries/{id}/aliases/{code}", s.delAlias)
	app.HandleFunc("GET /api/search", s.search)
	app.HandleFunc("GET /api/suggest", s.suggest)
	app.HandleFunc("GET /api/locations", s.locations)
	app.HandleFunc("GET /api/code/{code}", s.codeLookup)
	app.HandleFunc("GET /api/history", s.history)
	app.HandleFunc("GET /api/vocab", s.vocab)
	app.HandleFunc("GET /api/export", s.export)
	app.HandleFunc("GET /api/clients", s.clients)
	app.HandleFunc("DELETE /api/clients/{id}", s.revokeClient)
	app.HandleFunc("GET /api/types", s.listTypes)
	app.HandleFunc("POST /api/types", s.createType)
	app.HandleFunc("GET /api/types/{id}", s.getType)
	app.HandleFunc("PATCH /api/types/{id}", s.updateType)
	app.HandleFunc("DELETE /api/types/{id}", s.deleteType)
	app.HandleFunc("GET /api/types/{id}/fits", s.typeFits)
	app.HandleFunc("POST /api/entries/{id}/in-use", s.setInUse)
	app.HandleFunc("POST /api/entries/{id}/uses", s.startUse)
	app.HandleFunc("POST /api/uses/{id}/end", s.endUse)
	app.HandleFunc("GET /api/projects", s.listProjects)
	app.HandleFunc("POST /api/projects", s.createProject)
	app.HandleFunc("GET /api/projects/{id}", s.getProject)
	app.HandleFunc("PATCH /api/projects/{id}", s.updateProject)
	app.HandleFunc("POST /api/projects/{id}/finish", s.finishProject)
	app.HandleFunc("DELETE /api/projects/{id}", s.deleteProject)
	app.HandleFunc("POST /api/entries/{id}/loans", s.lend)
	app.HandleFunc("POST /api/loans/{id}/return", s.returnLoan)
	app.HandleFunc("GET /api/loans", s.loans)
	app.HandleFunc("GET /api/holders", s.holders)
	app.HandleFunc("GET /api/standards", s.standards)
	app.HandleFunc("GET /api/connect", s.connect)
	app.HandleFunc("GET /api/fits", s.fits)
	app.HandleFunc("GET /api/entries/{id}/fits", s.entryFits)
	app.HandleFunc("GET /api/tokens", s.listTokens)
	app.HandleFunc("POST /api/tokens", s.createToken)
	app.HandleFunc("DELETE /api/tokens/{id}", s.revokeToken)
	s.bagRoutes(app)
	app.HandleFunc("POST /api/name-from-photo", s.photoName)

	authed := s.withUser(app)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		if r.URL.Path == "/healthz" {
			_, _ = w.Write([]byte("ok\n"))
			return
		}
		if !s.checkProxyKey(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if isOpenPath(r.URL.Path) {
			open.ServeHTTP(w, r)
			return
		}
		authed.ServeHTTP(w, r)
	})
}

// isOpenPath: the paths the reverse proxy lets through without SSO (MCP clients call them from their servers).
func isOpenPath(p string) bool {
	return p == "/mcp" || p == "/token" || p == "/register" || strings.HasPrefix(p, "/.well-known/") || strings.HasPrefix(p, "/u/")
}

func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

func (s *Server) withUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.identify(r)
		if !ok && strings.HasPrefix(r.URL.Path, "/static/") {
			ok = true // styles and scripts are public code; the sign-in page needs them
		}
		if !ok {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "not signed in"})
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(notSignedIn))
			return
		}
		// state-changing API calls need a header a cross-site form cannot send
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Header.Get("X-Wohin") != "1" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "missing X-Wohin header"})
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	})
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	b, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	page := strings.ReplaceAll(string(b), "{{TITLE}}", htmlEscape(s.cfg.Title))
	page = strings.ReplaceAll(page, "{{VERSION}}", htmlEscape(s.cfg.Version))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")
	_, _ = w.Write([]byte(page))
}

// manifest is the web app manifest ("add to home screen": standalone window, icons, name from WOHIN_TITLE).
func (s *Server) manifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "/", "name": s.cfg.Title, "short_name": s.cfg.Title, "start_url": "/", "scope": "/",
		"display": "standalone", "orientation": "any", "background_color": "#08090a", "theme_color": "#08090a",
		"description": "What you own and where it is",
		"icons": []map[string]string{
			{"src": "/static/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
			{"src": "/static/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"},
			{"src": "/static/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
		},
	})
}

func htmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

// codeRedirect is where QR codes point: /c/<code> → the entry's page (or a page to assign the unknown code).
func (s *Server) codeRedirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	id, err := s.st.ByCode(code)
	if err != nil {
		http.Redirect(w, r, "/#/code/"+url.PathEscape(code), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/#/e/"+itoa(id), http.StatusFound)
}

func (s *Server) photo(w http.ResponseWriter, r *http.Request) {
	p, err := s.st.PhotoFile(r.PathValue("file"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // file names are random and never reused
	http.ServeFile(w, r, p)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) writeErr(w http.ResponseWriter, err error) {
	var ue *store.UserError
	switch {
	case errors.As(err, &ue):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": ue.Msg})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	default:
		s.log.Error("request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func timeNow() time.Time { return time.Now() }

const notSignedIn = `<!doctype html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="dark light"><title>Sign in required</title><link rel="stylesheet" href="/static/stipple.css">
<link rel="stylesheet" href="/static/app.css"></head><body><main class="center"><div class="auth surface">
<h1>Sign in required</h1><p>wohin doesn't know who you are (or you may not use it). Open it through its normal address,
where you are asked to sign in.</p></div></main></body></html>`

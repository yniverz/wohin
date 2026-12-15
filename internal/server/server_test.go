package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/yniverz/wohin/internal/store"
)

const key = "proxy-secret"
const me = "owner@example.com"

func setup(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(store.Config{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(Config{ProxyKey: key, UserHeader: "X-NetBird-User", Users: map[string]bool{me: true}, PublicURL: "https://inv.example.com"},
		st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts, st
}

type req struct {
	method, path, body, user, ctype string
	noKey, noCSRF                   bool
	hdr                             map[string]string
}

func do(t *testing.T, ts *httptest.Server, r req) (*http.Response, string) {
	t.Helper()
	if r.method == "" {
		r.method = "GET"
	}
	hr, _ := http.NewRequest(r.method, ts.URL+r.path, strings.NewReader(r.body))
	if !r.noKey {
		hr.Header.Set("X-Wohin-Key", key)
	}
	if r.user != "" {
		hr.Header.Set("X-NetBird-User", r.user)
	}
	if r.method != "GET" && !r.noCSRF {
		hr.Header.Set("X-Wohin", "1")
	}
	ct := r.ctype
	if ct == "" && r.body != "" {
		ct = "application/json"
	}
	if ct != "" {
		hr.Header.Set("Content-Type", ct)
	}
	for k, v := range r.hdr {
		hr.Header.Set(k, v)
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(hr)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(b)
}

func TestAuthAndAPI(t *testing.T) {
	ts, _ := setup(t)
	if r, _ := do(t, ts, req{path: "/healthz", noKey: true}); r.StatusCode != 200 {
		t.Fatal("healthz", r.StatusCode)
	}
	if r, _ := do(t, ts, req{path: "/api/me", user: me, noKey: true}); r.StatusCode != 403 {
		t.Fatal("no key", r.StatusCode)
	}
	if r, _ := do(t, ts, req{path: "/api/me"}); r.StatusCode != 401 {
		t.Fatal("no user", r.StatusCode)
	}
	// home-screen assets work without a user (the manifest is fetched without cookies), but still need the key
	if r, b := do(t, ts, req{path: "/static/manifest.webmanifest"}); r.StatusCode != 200 || !strings.Contains(b, `"display":"standalone"`) {
		t.Fatal("manifest", r.StatusCode, b)
	}
	if r, _ := do(t, ts, req{path: "/static/apple-touch-icon.png"}); r.StatusCode != 200 {
		t.Fatal("touch icon", r.StatusCode)
	}
	if r, _ := do(t, ts, req{path: "/static/manifest.webmanifest", noKey: true}); r.StatusCode != 403 {
		t.Fatal("manifest without key", r.StatusCode)
	}
	if r, _ := do(t, ts, req{path: "/api/me", user: "other@example.com"}); r.StatusCode != 401 {
		t.Fatal("foreign user", r.StatusCode)
	}
	if r, _ := do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"site","name":"Home"}`, noCSRF: true}); r.StatusCode != 403 {
		t.Fatal("csrf", r.StatusCode)
	}
	r, body := do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"site","name":"Home"}`})
	if r.StatusCode != 201 {
		t.Fatal(r.StatusCode, body)
	}
	if r, b := do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"box","name":"Box","parent_id":1}`}); r.StatusCode != 400 {
		t.Fatal("box directly in a site accepted", b)
	}
	do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"place","name":"Room","parent_id":1}`})
	_, body = do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"box","name":"Box","parent_id":2,"code":"K3"}`})
	if !strings.Contains(body, `"code":"K3"`) {
		t.Fatal(body)
	}
	if r, _ := do(t, ts, req{path: "/c/k3", user: me}); r.StatusCode != 302 || r.Header.Get("Location") != "/#/e/3" {
		t.Fatal("code redirect", r.StatusCode, r.Header.Get("Location"))
	}
	if r, _ := do(t, ts, req{path: "/c/nope", user: me}); r.Header.Get("Location") != "/#/code/nope" {
		t.Fatal("unknown code redirect", r.Header.Get("Location"))
	}
	if r, b := do(t, ts, req{path: "/labels/3.png", user: me}); r.StatusCode != 200 || !strings.HasPrefix(b, "\x89PNG") {
		t.Fatal("label", r.StatusCode)
	}
	if r, _ := do(t, ts, req{path: "/labels/1.png", user: me}); r.StatusCode != 400 {
		t.Fatal("label without code", r.StatusCode)
	}
	if r, b := do(t, ts, req{path: "/labels.lbx?ids=3", user: me}); r.StatusCode != 200 || !strings.HasPrefix(b, "PK") {
		t.Fatal("lbx", r.StatusCode)
	}
	_, body = do(t, ts, req{path: "/api/entries/3", user: me})
	var f store.Full
	_ = json.Unmarshal([]byte(body), &f)
	if f.Name != "Box" || len(f.Path) != 2 || f.History[0].Actor != me {
		t.Fatalf("%+v", f)
	}
}

func TestOAuthAndMCP(t *testing.T) {
	ts, st := setup(t)
	do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"site","name":"Home"}`})
	do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"place","name":"Room","parent_id":1}`})
	do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"item","name":"USB-C Ladekabel","parent_id":2}`})

	// unauthenticated MCP → 401 with metadata pointer
	r, _ := do(t, ts, req{method: "POST", path: "/mcp", body: `{}`, noCSRF: true})
	if r.StatusCode != 401 || !strings.Contains(r.Header.Get("WWW-Authenticate"), "https://inv.example.com/.well-known/oauth-protected-resource") {
		t.Fatal("mcp 401", r.StatusCode, r.Header.Get("WWW-Authenticate"))
	}
	if r, _ := do(t, ts, req{path: "/.well-known/oauth-authorization-server"}); r.StatusCode != 200 {
		t.Fatal("meta", r.StatusCode)
	}
	// registration: foreign redirect refused
	if r, _ := do(t, ts, req{method: "POST", path: "/register", body: `{"redirect_uris":["https://evil.example/cb"]}`}); r.StatusCode != 400 {
		t.Fatal("evil redirect", r.StatusCode)
	}
	cb := "https://claude.ai/api/mcp/auth_callback"
	_, body := do(t, ts, req{method: "POST", path: "/register", body: `{"redirect_uris":["` + cb + `"],"client_name":"Claude"}`})
	var reg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.Unmarshal([]byte(body), &reg)

	verifier := strings.Repeat("v", 50)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	q := url.Values{"client_id": {reg.ClientID}, "redirect_uri": {cb}, "response_type": {"code"},
		"code_challenge": {challenge}, "code_challenge_method": {"S256"}, "state": {"xyz"}}
	// consent page needs the SSO user
	if r, _ := do(t, ts, req{path: "/authorize?" + q.Encode()}); r.StatusCode != 401 {
		t.Fatal("authorize without user", r.StatusCode)
	}
	_, page := do(t, ts, req{path: "/authorize?" + q.Encode(), user: me})
	m := regexp.MustCompile(`name="nonce" value="([^"]+)"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatal("no nonce in", page)
	}
	q.Set("nonce", m[1])
	q.Set("decision", "allow")
	r, _ = do(t, ts, req{method: "POST", path: "/authorize", user: me, body: q.Encode(), ctype: "application/x-www-form-urlencoded",
		hdr: map[string]string{"Origin": "https://inv.example.com"}})
	loc, _ := url.Parse(r.Header.Get("Location"))
	if r.StatusCode != 303 || loc.Query().Get("state") != "xyz" || loc.Query().Get("code") == "" {
		t.Fatal("authorize redirect", r.StatusCode, r.Header.Get("Location"))
	}
	code := loc.Query().Get("code")
	tok := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {reg.ClientID}, "redirect_uri": {cb}, "code_verifier": {"wrong" + verifier}}
	if r, _ := do(t, ts, req{method: "POST", path: "/token", body: tok.Encode(), ctype: "application/x-www-form-urlencoded"}); r.StatusCode != 400 {
		t.Fatal("bad verifier accepted")
	}
	// the code was consumed by the failed attempt → get a new one
	_, page = do(t, ts, req{path: "/authorize?" + q.Encode(), user: me})
	q.Set("nonce", regexp.MustCompile(`name="nonce" value="([^"]+)"`).FindStringSubmatch(page)[1])
	r, _ = do(t, ts, req{method: "POST", path: "/authorize", user: me, body: q.Encode(), ctype: "application/x-www-form-urlencoded"})
	loc, _ = url.Parse(r.Header.Get("Location"))
	tok.Set("code", loc.Query().Get("code"))
	tok.Set("code_verifier", verifier)
	r, body = do(t, ts, req{method: "POST", path: "/token", body: tok.Encode(), ctype: "application/x-www-form-urlencoded"})
	var tr struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
	}
	_ = json.Unmarshal([]byte(body), &tr)
	if r.StatusCode != 200 || tr.Access == "" {
		t.Fatal("token", r.StatusCode, body)
	}
	bearer := map[string]string{"Authorization": "Bearer " + tr.Access}
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`})
	if !strings.Contains(body, `"protocolVersion":"2025-06-18"`) {
		t.Fatal(body)
	}
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`})
	if !strings.Contains(body, "search_inventory") {
		t.Fatal(body)
	}
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"search_inventory","arguments":{"query":"kabel"}}}`})
	if !strings.Contains(body, "USB-C Ladekabel") || !strings.Contains(body, `Home`) {
		t.Fatal(body)
	}
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"box","name":"Cables","parent":"2","properties":{"color":"red"}}}}`})
	if !strings.Contains(body, `W-0001`) {
		t.Fatal(body)
	}
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"move_entry","arguments":{"entry":"3","to":"W-0001"}}}`})
	if !strings.Contains(body, "Home › Room › Cables (W-0001)") {
		t.Fatal(body)
	}
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"delete_entry","arguments":{"entry":"W-0001"}}}`})
	if !strings.Contains(body, `"isError":true`) {
		t.Fatal("non-empty delete", body)
	}
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"get_entry","arguments":{"entry":"3"}}}`})
	if !strings.Contains(body, "mcp:Claude ("+me+")") {
		t.Fatal("actor in history", body)
	}
	// standards: without a query only names per family, with one the full entries
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"list_standards","arguments":{}}}`})
	if !strings.Contains(body, "known_unused") || strings.Contains(body, "Diodenbuchse") || len(body) > 40000 {
		t.Fatal("compact standards list", len(body))
	}
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"list_standards","arguments":{"query":"midi"}}}`})
	if !strings.Contains(body, "MIDI (DIN 5-pol)") || !strings.Contains(body, "Diodenbuchse") {
		t.Fatal("standards query", body)
	}
	// loose stock + merging through MCP
	for i, c := range []struct{ call, want string }{
		{`{"name":"add_entry","arguments":{"kind":"item","name":"Cinch cable","parent":"2","bulk":true}}`, `"added"`},
		{`{"name":"search_inventory","arguments":{"query":"Cinch"}}`, `"many": true`},
		{`{"name":"add_entry","arguments":{"kind":"item","name":"Cinch cable red","parent":"2","quantity":2}}`, `"added"`},
	} {
		_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`, 40+i, c.call)})
		if !strings.Contains(strings.ReplaceAll(body, `\"`, `"`), c.want) || strings.Contains(body, `"isError":true`) {
			t.Fatal(c.call, body)
		}
	}
	var stock, red int64
	for _, h := range func() []store.Hit { hs, _ := st.Search("Cinch", "", 10); return hs }() {
		if h.Bulk {
			stock = h.ID
		} else {
			red = h.ID
		}
	}
	_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: fmt.Sprintf(`{"jsonrpc":"2.0","id":50,"method":"tools/call","params":{"name":"merge_entry","arguments":{"entry":"%d","into":"%d"}}}`, red, stock)})
	if !strings.Contains(body, "now many") || !strings.Contains(body, `type \"Cinch cable red\" deleted`) {
		t.Fatal("merge", body)
	}
	// the bag: start, take entry 3, see where it came from, put it back
	for i, c := range []struct{ call, want string }{
		{`{"name":"bag_start","arguments":{"project":"Gig"}}`, "packing the bag for Gig"},
		{`{"name":"bag_add","arguments":{"entry":"3"}}`, "is in the bag now"},
		{`{"name":"bag_list","arguments":{}}`, `came_from`},
		{`{"name":"bag_return","arguments":{}}`, "the bag is empty, packing ended"},
	} {
		_, body = do(t, ts, req{method: "POST", path: "/mcp", hdr: bearer, body: fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":%s}`, 20+i, c.call)})
		if !strings.Contains(body, c.want) || strings.Contains(body, `"isError":true`) {
			t.Fatal(c.call, body)
		}
	}
	// refresh rotation
	rf := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {tr.Refresh}, "client_id": {reg.ClientID}}
	if r, _ := do(t, ts, req{method: "POST", path: "/token", body: rf.Encode(), ctype: "application/x-www-form-urlencoded"}); r.StatusCode != 200 {
		t.Fatal("refresh")
	}
	if r, _ := do(t, ts, req{method: "POST", path: "/token", body: rf.Encode(), ctype: "application/x-www-form-urlencoded"}); r.StatusCode != 400 {
		t.Fatal("refresh reuse accepted")
	}
}

func TestAPITokens(t *testing.T) {
	ts, _ := setup(t)
	do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"site","name":"Home"}`})
	do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"place","name":"Room","parent_id":1}`})
	if r, _ := do(t, ts, req{method: "POST", path: "/api/tokens", body: `{"name":"x","scope":"read"}`}); r.StatusCode != 401 {
		t.Fatal("token created without a user", r.StatusCode)
	}
	if r, _ := do(t, ts, req{method: "POST", path: "/api/tokens", user: me, body: `{"name":"x","scope":"admin"}`}); r.StatusCode != 400 {
		t.Fatal("bad scope accepted", r.StatusCode)
	}
	mkTok := func(scope string) (string, string) {
		_, body := do(t, ts, req{method: "POST", path: "/api/tokens", user: me, body: `{"name":"agent ` + scope + `","scope":"` + scope + `"}`})
		var x struct{ ID, Token string }
		_ = json.Unmarshal([]byte(body), &x)
		if !strings.HasPrefix(x.Token, "wht_") {
			t.Fatal("no token in", body)
		}
		return x.ID, x.Token
	}
	_, ro := mkTok("read")
	rwID, rw := mkTok("write")
	call := func(tok, payload string) (int, string) {
		r, b := do(t, ts, req{method: "POST", path: "/mcp", hdr: map[string]string{"Authorization": "Bearer " + tok}, body: payload})
		return r.StatusCode, b
	}
	_, body := call(ro, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var lst struct {
		Result struct {
			Tools []struct{ Name string } `json:"tools"`
		} `json:"result"`
	}
	_ = json.Unmarshal([]byte(body), &lst)
	if len(lst.Result.Tools) != 16 {
		t.Fatalf("read-only tools = %d: %s", len(lst.Result.Tools), body)
	}
	for _, tl := range lst.Result.Tools {
		if !readTools[tl.Name] {
			t.Errorf("write tool %s listed for read-only token", tl.Name)
		}
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"item","name":"x","parent":"2"}}}`)
	if !strings.Contains(body, "read-only") || !strings.Contains(body, `"isError":true`) {
		t.Fatal("write call with read-only token not refused", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_locations","arguments":{}}}`)
	if !strings.Contains(body, "Room") {
		t.Fatal(body)
	}
	_, body = call(rw, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"item","name":"Lamp","parent":"2"}}}`)
	if !strings.Contains(body, `added`) || strings.Contains(body, `"isError":true`) {
		t.Fatal(body)
	}
	// ports + chain search through MCP
	call(rw, `{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"item","name":"USB-C to HDMI","parent":"2","ports":[{"standard":"usb typ c","side":"socket"},{"standard":"HDMI","side":"plug"}]}}}`)
	_, body = call(ro, `{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"find_connection","arguments":{"from_standard":"USB-C","from_side":"plug","to_standard":"HDMI","to_side":"socket"}}}`)
	if !strings.Contains(body, "USB-C to HDMI") || !strings.Contains(body, "Option 1") {
		t.Fatal("find_connection", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"what_fits","arguments":{"standard":"HDMI","side":"socket"}}}`)
	if !strings.Contains(body, "USB-C to HDMI") {
		t.Fatal("what_fits", body)
	}
	if r, b := do(t, ts, req{path: "/api/connect?from_standard=USB-C&from_side=plug&to_standard=HDMI&to_side=socket", user: me}); r.StatusCode != 200 || !strings.Contains(b, "USB-C to HDMI") {
		t.Fatal("api connect", b)
	}
	// in use + lent: still in the chain, with a hint
	call(rw, `{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"set_in_use","arguments":{"entry":"4","in_use":true,"note":"office monitor"}}}`)
	_, body = call(ro, `{"jsonrpc":"2.0","id":14,"method":"tools/call","params":{"name":"find_connection","arguments":{"from_standard":"USB-C","from_side":"plug","to_standard":"HDMI","to_side":"socket"}}}`)
	if !strings.Contains(body, "IN USE (office monitor)") {
		t.Fatal("in-use hint", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"lend","arguments":{"entry":"4","to":"Max"}}}`)
	if !strings.Contains(body, "read-only") {
		t.Fatal("lend with read token", body)
	}
	call(rw, `{"jsonrpc":"2.0","id":15,"method":"tools/call","params":{"name":"set_in_use","arguments":{"entry":"4","in_use":false}}}`) // in use and lent exclude each other
	_, body = call(rw, `{"jsonrpc":"2.0","id":16,"method":"tools/call","params":{"name":"lend","arguments":{"entry":"4","to":"Max","due":"2099-01-01"}}}`)
	if !strings.Contains(body, "loan_id") {
		t.Fatal("lend", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":17,"method":"tools/call","params":{"name":"list_loans","arguments":{}}}`)
	if !strings.Contains(body, "Max") || !strings.Contains(body, "2099-01-01") {
		t.Fatal("list_loans", body)
	}
	_, body = call(rw, `{"jsonrpc":"2.0","id":18,"method":"tools/call","params":{"name":"return_item","arguments":{"entry":"4"}}}`)
	if !strings.Contains(body, "returned") {
		t.Fatal("return_item", body)
	}
	if r, b := do(t, ts, req{path: "/api/loans", user: me}); r.StatusCode != 200 || strings.TrimSpace(b) != "[]" {
		t.Fatal("loans after return", b)
	}
	// types: two items of one type via MCP, found by description
	call(rw, `{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"item","type":"Raspberry Pi 5","label":"home server","parent":"2","description":"single board computer"}}}`)
	_, body = call(rw, `{"jsonrpc":"2.0","id":21,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"item","type":"raspberry pi 5","parent":"2"}}}`)
	if !strings.Contains(body, "added") {
		t.Fatal("second pi", body)
	}
	_, body = call(rw, `{"jsonrpc":"2.0","id":24,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"item","type":"Raspberry Pi 5","parent":"2","in_use":true,"in_use_note":"print server"}}}`)
	if !strings.Contains(body, `\"in_use\": true`) {
		t.Fatal("add_entry in use", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":22,"method":"tools/call","params":{"name":"search_types","arguments":{"query":"board computer"}}}`)
	if !strings.Contains(body, "Raspberry Pi 5") || !strings.Contains(body, `\"items\": 3`) {
		t.Fatal("search_types", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":23,"method":"tools/call","params":{"name":"get_type","arguments":{"type":"Raspberry Pi 5"}}}`)
	if !strings.Contains(body, "home server") {
		t.Fatal("get_type", body)
	}
	if r, b := do(t, ts, req{path: "/api/types?q=raspbery", user: me}); r.StatusCode != 200 || !strings.Contains(b, "Raspberry Pi 5") {
		t.Fatal("api types", b)
	}
	// projects: use for a new project, see it from the project side; lending to "me" = the built-in project
	_, body = call(rw, `{"jsonrpc":"2.0","id":30,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"item","type":"Soldering iron","parent":"2"}}}`)
	_, body = call(rw, `{"jsonrpc":"2.0","id":31,"method":"tools/call","params":{"name":"set_in_use","arguments":{"entry":"8","in_use":true,"project":"Synth build","note":"bench"}}}`)
	if strings.Contains(body, `"isError":true`) {
		// entries are resolved by id or code, not name – find the id
		_, sb := call(ro, `{"jsonrpc":"2.0","id":32,"method":"tools/call","params":{"name":"search_inventory","arguments":{"query":"soldering"}}}`)
		t.Fatal("set_in_use by name is not supported; search said:", sb)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":33,"method":"tools/call","params":{"name":"get_project","arguments":{"project":"synth build"}}}`)
	if !strings.Contains(body, "Soldering iron") || !strings.Contains(body, "in_use_now") {
		t.Fatal("get_project", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":34,"method":"tools/call","params":{"name":"list_projects","arguments":{}}}`)
	if !strings.Contains(body, "Synth build") || !strings.Contains(body, `\"builtin\": true`) {
		t.Fatal("list_projects", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":35,"method":"tools/call","params":{"name":"finish_project","arguments":{"project":"synth build"}}}`)
	if !strings.Contains(body, "read-only") {
		t.Fatal("finish_project with read token", body)
	}
	// accessories
	call(rw, `{"jsonrpc":"2.0","id":40,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"item","name":"Label printer","parent":"2"}}}`)
	call(rw, `{"jsonrpc":"2.0","id":41,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"item","name":"USB mini cable","parent":"2"}}}`)
	_, body = call(ro, `{"jsonrpc":"2.0","id":42,"method":"tools/call","params":{"name":"attach_accessory","arguments":{"entry":"10","to":"9"}}}`)
	if !strings.Contains(body, "read-only") {
		t.Fatal("attach with read token", body)
	}
	_, body = call(rw, `{"jsonrpc":"2.0","id":43,"method":"tools/call","params":{"name":"attach_accessory","arguments":{"entry":"10","to":"9"}}}`)
	if !strings.Contains(body, "now belongs to") {
		t.Fatal("attach", body)
	}
	_, body = call(rw, `{"jsonrpc":"2.0","id":44,"method":"tools/call","params":{"name":"lend","arguments":{"entry":"9","to":"Max"}}}`)
	if !strings.Contains(body, `accessories_along`) || !strings.Contains(body, "USB mini cable") {
		t.Fatal("lend with accessories", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":45,"method":"tools/call","params":{"name":"get_entry","arguments":{"entry":"10"}}}`)
	if !strings.Contains(body, `belongs_to`) || !strings.Contains(body, "Label printer") {
		t.Fatal("get_entry accessory", body)
	}
	_, body = call(rw, `{"jsonrpc":"2.0","id":46,"method":"tools/call","params":{"name":"take_out_accessory","arguments":{"entry":"10"}}}`)
	if !strings.Contains(body, "needs a new place") {
		t.Fatal("take out without a place", body)
	}
	call(rw, `{"jsonrpc":"2.0","id":48,"method":"tools/call","params":{"name":"add_entry","arguments":{"kind":"box","name":"Drawer","parent":"2"}}}`)
	_, body = call(rw, `{"jsonrpc":"2.0","id":49,"method":"tools/call","params":{"name":"take_out_accessory","arguments":{"entry":"10","to":"11"}}}`)
	if !strings.Contains(body, "taken out") {
		t.Fatal("take out", body)
	}
	_, body = call(ro, `{"jsonrpc":"2.0","id":47,"method":"tools/call","params":{"name":"get_entry","arguments":{"entry":"9"}}}`)
	if !strings.Contains(body, `\"attached\": false`) && !strings.Contains(body, `\"attached\":false`) {
		t.Fatal("get_entry main", body)
	}
	_, body = do(t, ts, req{path: "/api/entries/3", user: me})
	if !strings.Contains(body, `"actor":"token:agent write"`) {
		t.Fatal("actor", body)
	}
	// tokens are for /mcp only, never the web UI or API
	if r, _ := do(t, ts, req{path: "/api/me", hdr: map[string]string{"Authorization": "Bearer " + rw}}); r.StatusCode != 401 {
		t.Fatal("token accepted for the API", r.StatusCode)
	}
	_, body = do(t, ts, req{path: "/api/tokens", user: me})
	if strings.Contains(body, "wht_") || !strings.Contains(body, `"last_used"`) {
		t.Fatal("token list", body)
	}
	do(t, ts, req{method: "DELETE", path: "/api/tokens/" + rwID, user: me})
	if code, _ := call(rw, `{"jsonrpc":"2.0","id":5,"method":"ping"}`); code != 401 {
		t.Fatal("revoked token still works", code)
	}
	if code, _ := call("wht_made-up", `{"jsonrpc":"2.0","id":6,"method":"ping"}`); code != 401 {
		t.Fatal("unknown token accepted", code)
	}
}

// TestAccessoryAPI covers attaching from the accessory's own page (POST /api/entries/{cable}/attach) incl. the
// refusals the UI must show, take-out and creating an item as an accessory.
func TestAccessoryAPI(t *testing.T) {
	ts, _ := setup(t)
	post := func(path, body string) (int, string) {
		r, b := do(t, ts, req{method: "POST", path: path, user: me, body: body})
		return r.StatusCode, b
	}
	post("/api/entries", `{"kind":"site","name":"Home"}`)                          // 1
	post("/api/entries", `{"kind":"place","name":"Office","parent_id":1}`)         // 2
	post("/api/entries", `{"kind":"box","name":"Box","parent_id":2,"code":"B12"}`) // 3
	post("/api/entries", `{"kind":"item","name":"Label printer","parent_id":2}`)   // 4
	post("/api/entries", `{"kind":"item","name":"USB mini cable","parent_id":3}`)  // 5
	post("/api/entries", `{"kind":"item","name":"Spare cable","parent_id":3}`)     // 6
	if c, b := post("/api/entries/5/attach", `{"to":4}`); c != 200 || !strings.Contains(b, `"goes_with":4`) || !strings.Contains(b, `"parent_id":2`) || !strings.Contains(b, `"attached":true`) {
		t.Fatal("attach from the cable's page", c, b)
	}
	// accessories can have accessories: the spare cable belongs to the cable, lands with the printer
	if c, b := post("/api/entries/6/attach", `{"to":5}`); c != 200 || !strings.Contains(b, `"goes_with":5`) || !strings.Contains(b, `"parent_id":2`) {
		t.Fatal("attach to an accessory", c, b)
	}
	// refusals come back as 400 with a message the dialog shows
	if c, b := post("/api/entries/4/attach", `{"to":6}`); c != 400 || !strings.Contains(b, "loop") {
		t.Fatal("loop", c, b)
	}
	if c, b := post("/api/entries/3/attach", `{"to":4}`); c != 400 || !strings.Contains(b, "only items") {
		t.Fatal("box attached", c, b)
	}
	if c, b := post("/api/entries/5/take-out", `{"code":"B12"}`); c != 200 || !strings.Contains(b, `"attached":false`) || !strings.Contains(b, `"parent_id":3`) {
		t.Fatal("take out into a box by code", c, b)
	}
	if _, b := do(t, ts, req{path: "/api/entries/6", user: me}); !strings.Contains(b, `"parent_id":3`) || !strings.Contains(b, `"belongs_chain":[`) {
		t.Fatal("nested accessory did not go along / no chain", b)
	}
	if c, b := post("/api/entries", `{"kind":"item","name":"Power adapter","goes_with":4}`); c != 201 || !strings.Contains(b, `"parent_id":2`) {
		t.Fatal("create as accessory", c, b)
	}
	_, b := do(t, ts, req{path: "/api/entries/4", user: me})
	if !strings.Contains(b, `"accessories":[`) || !strings.Contains(b, "USB mini cable") || !strings.Contains(b, "Power adapter") {
		t.Fatal("main item accessories", b)
	}
	// the main item is in use: attaching joins by default, join_use=false declines; take-out needs a place
	if c, b := post("/api/entries/4/uses", `{"project":"Labels","with_accessories":false}`); c != 201 {
		t.Fatal("use", c, b)
	}
	if c, b := post("/api/entries/6/attach", `{"to":4,"join_use":false}`); c != 200 || strings.Contains(b, `"joined"`) || strings.Contains(b, `"in_use":true`) {
		t.Fatal("attach declined", c, b)
	}
	if c, b := post("/api/entries/5/attach", `{"to":4}`); c != 200 || !strings.Contains(b, `"joined":["in use for Labels"]`) {
		t.Fatal("attach joined", c, b)
	}
	if c, b := post("/api/entries", `{"kind":"item","name":"Charger","goes_with":4}`); c != 201 || !strings.Contains(b, `"joined":["in use for Labels"]`) {
		t.Fatal("create joined", c, b)
	}
	if c, b := post("/api/entries/5/take-out", `{}`); c != 400 || !strings.Contains(b, "needs a new place") {
		t.Fatal("take out without place", c, b)
	}
	// a double submit of the same create returns the first entry instead of making a second one
	_, b1 := do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"item","name":"Twice","parent_id":2}`})
	r2, b2 := do(t, ts, req{method: "POST", path: "/api/entries", user: me, body: `{"kind":"item","name":"Twice","parent_id":2}`})
	var e1, e2 store.Entry
	_ = json.Unmarshal([]byte(b1), &e1)
	_ = json.Unmarshal([]byte(b2), &e2)
	if e1.ID == 0 || e1.ID != e2.ID || r2.Header.Get("X-Wohin-Duplicate") != "1" {
		t.Fatal("double submit created twice", b1, b2)
	}
	// regression guard for the UI: a dialog's close listener must ignore the close event of the dialog shown before
	// (opening a picker from the "More…" menu once ended the picker before anything was picked)
	_, js := do(t, ts, req{path: "/static/app.js", user: me})
	if strings.Count(js, "addEventListener('close'") != 1 || !strings.Contains(js, "function onDialogClosed") {
		t.Fatal("app.js must use onDialogClosed for close listeners")
	}
	// port standards get wohin's own suggestions (used ones first), not the browser's datalist (poor on phones)
	if strings.Contains(js, "list: 'std") || strings.Count(js, "stdField(") < 4 {
		t.Fatal("port standard inputs must use stdField")
	}
	// requests from buttons show a busy state and lock their panel/dialog
	if !strings.Contains(js, "function busyStart(") || !strings.Contains(js, "busyStart()") {
		t.Fatal("app.js must mark buttons busy while their request runs")
	}
	// history: forms and deleted pages leave through leaveTo (back or replace), never by pushing a new entry
	if !strings.Contains(js, "function leaveTo(") || strings.Contains(js, "location.hash = '#/e/' + id") || strings.Contains(js, "location.hash = '#/types'") {
		t.Fatal("app.js must leave forms / deleted pages with leaveTo")
	}
	// standards carry descriptions (which end is which side), shown under the field and in the suggestions
	if !strings.Contains(js, "class: 'stdinfo'") || !strings.Contains(js, "x.description") {
		t.Fatal("app.js must show standard descriptions")
	}
	if _, sd := do(t, ts, req{path: "/api/standards", user: me}); !strings.Contains(sd, "C14 = Eingang am Gerät") {
		t.Fatal("IEC description missing")
	}
	// the suggestions come from /api/standards with use counts and aliases
	_, sj := do(t, ts, req{path: "/api/standards", user: me})
	if !strings.Contains(sj, `"uses":`) || !strings.Contains(sj, `"aliases":`) {
		t.Fatal("standards for suggestions", sj[:200])
	}
}

func TestMoveQuantityAPI(t *testing.T) {
	ts, _ := setup(t)
	post := func(path, body string) (int, string) {
		r, b := do(t, ts, req{method: "POST", path: path, user: me, body: body})
		return r.StatusCode, b
	}
	post("/api/entries", `{"kind":"site","name":"Home"}`)                                   // 1
	post("/api/entries", `{"kind":"place","name":"Office","parent_id":1}`)                  // 2
	post("/api/entries", `{"kind":"place","name":"Living room","parent_id":1,"code":"LR"}`) // 3
	post("/api/entries", `{"kind":"item","name":"Smart plug","parent_id":2,"quantity":6}`)  // 4
	c, b := post("/api/entries/4/move-quantity", `{"quantity":2,"code":"LR","in_use":true,"project":"Lights"}`)
	if c != 200 || !strings.Contains(b, `"merged":false`) || !strings.Contains(b, `"source_empty":false`) || !strings.Contains(b, `"quantity":4`) {
		t.Fatal("move quantity", c, b)
	}
	if c, b := post("/api/entries/4/move-quantity", `{"quantity":9,"to":3}`); c != 400 || !strings.Contains(b, "free") {
		t.Fatal("too many", c, b)
	}
}

// Package namer asks a vision language model what is on a photo. The model runs in a separate worker
// ("wohin worker": Claude Code in headless mode, no tools) so the server itself never holds the model's credentials;
// the server talks to it over HTTP with a bearer token.
package namer

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Request is one question about one image (JPEG).
type Request struct {
	System string          `json:"system"`
	Prompt string          `json:"prompt"`
	Image  string          `json:"image"`  // base64 JPEG
	Schema json.RawMessage `json:"schema"` // JSON schema of the answer
}

// Result is the model's structured answer.
type Result struct {
	JSON    json.RawMessage `json:"json"`
	Model   string          `json:"model,omitempty"`
	Seconds float64         `json:"seconds"`
	Error   string          `json:"error,omitempty"`
}

// ---------- server side: client of the worker

// Client calls a worker.
type Client struct {
	URL   string // e.g. http://wohin-worker:8090
	Token string
	HTTP  *http.Client
}

// Run sends one request and waits for the answer.
func (c *Client) Run(ctx context.Context, r Request) (Result, error) {
	var res Result
	b, _ := json.Marshal(r)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.URL, "/")+"/run", bytes.NewReader(b))
	if err != nil {
		return res, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 2 * time.Minute}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err := json.Unmarshal(body, &res); err != nil {
		return res, fmt.Errorf("worker: HTTP %d: %s", resp.StatusCode, clip(string(body), 200))
	}
	if res.Error != "" {
		return res, errors.New(res.Error)
	}
	if resp.StatusCode != http.StatusOK {
		return res, fmt.Errorf("worker: HTTP %d", resp.StatusCode)
	}
	return res, nil
}

// ---------- worker side

// Worker answers requests with the Claude Code CLI.
type Worker struct {
	Token   string // bearer token the server sends
	Bin     string // default "claude"
	Model   string // default "opus"
	Timeout time.Duration
	Log     *slog.Logger
	slots   chan struct{}
}

// Handler serves POST /run (one request at a time, one more may wait) and GET /healthz.
func (w *Worker) Handler() http.Handler {
	if w.slots == nil {
		w.slots = make(chan struct{}, 1)
	}
	if w.Log == nil {
		w.Log = slog.Default()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(rw http.ResponseWriter, r *http.Request) { _, _ = rw.Write([]byte("ok")) })
	mux.HandleFunc("POST /run", func(rw http.ResponseWriter, r *http.Request) {
		auth := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if w.Token == "" || subtle.ConstantTimeCompare([]byte(auth), []byte(w.Token)) != 1 {
			writeJSON(rw, http.StatusUnauthorized, Result{Error: "unauthorized"})
			return
		}
		var req Request
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req); err != nil || req.Image == "" || req.Prompt == "" {
			writeJSON(rw, http.StatusBadRequest, Result{Error: "bad request"})
			return
		}
		select {
		case w.slots <- struct{}{}:
		case <-time.After(30 * time.Second):
			writeJSON(rw, http.StatusServiceUnavailable, Result{Error: "busy – try again"})
			return
		case <-r.Context().Done():
			return
		}
		defer func() { <-w.slots }()
		start := time.Now()
		res, err := w.Run(r.Context(), req)
		res.Seconds = time.Since(start).Seconds()
		if err != nil {
			w.Log.Warn("request failed", "err", err, "seconds", res.Seconds)
			res.Error = err.Error()
			writeJSON(rw, http.StatusBadGateway, res)
			return
		}
		w.Log.Info("answered", "model", res.Model, "seconds", res.Seconds)
		writeJSON(rw, http.StatusOK, res)
	})
	return mux
}

func writeJSON(rw http.ResponseWriter, code int, v any) {
	rw.Header().Set("Content-Type", "application/json")
	rw.WriteHeader(code)
	_ = json.NewEncoder(rw).Encode(v)
}

// claudeEnv: only what the CLI needs.
func claudeEnv(home string) []string {
	env := []string{"HOME=" + home, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8",
		"DISABLE_TELEMETRY=1", "DISABLE_ERROR_REPORTING=1", "DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		"CLAUDE_CODE_SKIP_PROMPT_HISTORY=1", "DISABLE_BUG_COMMAND=1"}
	for _, k := range []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "USER", "TMPDIR", "HTTPS_PROXY", "NO_PROXY"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// Run sends the image and prompt to Claude Code in headless mode: no tools, no MCP servers, no settings, no session
// kept, an empty working directory. The image goes in as a content block of the user message (stream-json input).
func (w *Worker) Run(ctx context.Context, r Request) (Result, error) {
	bin, model := w.Bin, w.Model
	if bin == "" {
		bin = "claude"
	}
	if model == "" {
		model = "opus"
	}
	to := w.Timeout
	if to <= 0 {
		to = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, to)
	defer cancel()
	if _, err := base64.StdEncoding.DecodeString(r.Image); err != nil {
		return Result{}, errors.New("image is not base64")
	}
	work, err := os.MkdirTemp("", "wohin-worker-")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(work)
	home := work
	if os.Getenv("CLAUDE_CODE_OAUTH_TOKEN") == "" && os.Getenv("ANTHROPIC_API_KEY") == "" {
		home = os.Getenv("HOME") // the CLI's own login (a developer machine)
	}
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
		"--tools", "", "--strict-mcp-config", "--mcp-config", `{"mcpServers":{}}`, "--setting-sources", "",
		"--disable-slash-commands", "--no-session-persistence", "--model", model, "--effort", "low"}
	if r.System != "" {
		args = append(args, "--system-prompt", r.System)
	}
	if len(r.Schema) > 0 {
		args = append(args, "--json-schema", string(r.Schema))
	}
	msg, _ := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/jpeg", "data": r.Image}},
		map[string]any{"type": "text", "text": r.Prompt},
	}}})
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = work
	cmd.Env = claudeEnv(home)
	cmd.Stdin = bytes.NewReader(append(msg, '\n'))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	// the last "result" line carries the answer
	var res struct {
		Type       string                     `json:"type"`
		Result     string                     `json:"result"`
		IsError    bool                       `json:"is_error"`
		Structured json.RawMessage            `json:"structured_output"`
		ModelUsage map[string]json.RawMessage `json:"modelUsage"`
	}
	found := false
	sc := bufio.NewScanner(&stdout)
	sc.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for sc.Scan() {
		var line struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Type == "result" {
			if json.Unmarshal(sc.Bytes(), &res) == nil {
				found = true
			}
		}
	}
	if !found {
		msg := strings.TrimSpace(stderr.String())
		if runErr == nil {
			runErr = errors.New("no result")
		}
		return Result{}, fmt.Errorf("claude: %v: %s", runErr, clip(msg, 300))
	}
	if res.IsError {
		return Result{}, fmt.Errorf("claude: %s", clip(strings.TrimSpace(res.Result), 300))
	}
	out := Result{Model: model}
	for m := range res.ModelUsage {
		out.Model = m
	}
	if len(res.Structured) > 0 && string(res.Structured) != "null" {
		out.JSON = res.Structured
	} else {
		out.JSON = json.RawMessage(extractJSON(res.Result))
	}
	if !json.Valid(out.JSON) {
		return out, fmt.Errorf("claude: answer is not JSON: %s", clip(res.Result, 200))
	}
	return out, nil
}

// extractJSON takes the outermost {...} of a text answer.
func extractJSON(s string) string {
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j < i {
		return ""
	}
	return s[i : j+1]
}

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

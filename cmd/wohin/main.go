// Command wohin is a personal inventory: what you own and where it is.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/yniverz/wohin/internal/namer"
	"github.com/yniverz/wohin/internal/server"
	"github.com/yniverz/wohin/internal/store"
)

var version = "dev"

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func main() {
	listen := env("WOHIN_LISTEN", ":8080")
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			addr := listen
			if strings.HasPrefix(addr, ":") {
				addr = "127.0.0.1" + addr
			}
			c := &http.Client{Timeout: 4 * time.Second}
			resp, err := c.Get("http://" + addr + "/healthz")
			if err != nil || resp.StatusCode != 200 {
				os.Exit(1)
			}
			os.Exit(0)
		case "version":
			fmt.Println(version)
			return
		case "worker":
			runWorker()
			return
		default:
			fmt.Fprintln(os.Stderr, "usage: wohin [healthcheck|version|worker]")
			os.Exit(2)
		}
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	digits, _ := strconv.Atoi(env("WOHIN_CODE_DIGITS", "4"))
	st, err := store.Open(store.Config{Dir: env("WOHIN_DATA", "./data"), CodePrefix: env("WOHIN_CODE_PREFIX", "W-"), CodeDigits: digits})
	if err != nil {
		log.Error("open store", "err", err)
		os.Exit(1)
	}
	defer st.Close()
	users := map[string]bool{}
	for _, u := range strings.Split(os.Getenv("WOHIN_USERS"), ",") {
		if u = strings.ToLower(strings.TrimSpace(u)); u != "" {
			users[u] = true
		}
	}
	cfg := server.Config{
		Title:      env("WOHIN_TITLE", "wohin"),
		Version:    version,
		ProxyKey:   os.Getenv("WOHIN_PROXY_KEY"),
		UserHeader: os.Getenv("WOHIN_USER_HEADER"),
		Users:      users,
		PublicURL:  os.Getenv("WOHIN_PUBLIC_URL"),
	}
	if u := os.Getenv("WOHIN_NAMER_URL"); u != "" {
		if os.Getenv("WOHIN_NAMER_TOKEN") == "" {
			log.Error("WOHIN_NAMER_URL needs WOHIN_NAMER_TOKEN")
			os.Exit(1)
		}
		cfg.Namer = &namer.Client{URL: u, Token: os.Getenv("WOHIN_NAMER_TOKEN")}
	}
	if cfg.UserHeader != "" && cfg.ProxyKey == "" {
		log.Error("WOHIN_USER_HEADER needs WOHIN_PROXY_KEY – otherwise anyone could claim to be anyone")
		os.Exit(1)
	}
	if cfg.UserHeader == "" {
		log.Warn("single-user mode: no sign-in (set WOHIN_USER_HEADER + WOHIN_PROXY_KEY behind an authenticating proxy)")
	}
	srv := &http.Server{Addr: listen, Handler: server.New(cfg, st, log).Handler(), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 2 * time.Minute, WriteTimeout: 2 * time.Minute, IdleTimeout: 2 * time.Minute}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	log.Info("wohin listening", "addr", listen, "version", version)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("listen", "err", err)
		os.Exit(1)
	}
}

// runWorker serves the name-from-photo worker: Claude Code in headless mode behind a bearer token.
// Env: WOHIN_WORKER_TOKEN (required), WOHIN_WORKER_LISTEN (:8090), WOHIN_WORKER_MODEL (opus),
// CLAUDE_CODE_OAUTH_TOKEN (`claude setup-token`) or ANTHROPIC_API_KEY for the CLI.
func runWorker() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	w := &namer.Worker{Token: os.Getenv("WOHIN_WORKER_TOKEN"), Model: env("WOHIN_WORKER_MODEL", "opus"), Log: log}
	if w.Token == "" {
		log.Error("WOHIN_WORKER_TOKEN is required")
		os.Exit(1)
	}
	addr := env("WOHIN_WORKER_LISTEN", ":8090")
	srv := &http.Server{Addr: addr, Handler: w.Handler(), ReadHeaderTimeout: 10 * time.Second, WriteTimeout: 3 * time.Minute}
	log.Info("wohin worker listening", "addr", addr, "model", w.Model, "version", version)
	if err := srv.ListenAndServe(); err != nil {
		log.Error("listen", "err", err)
		os.Exit(1)
	}
}

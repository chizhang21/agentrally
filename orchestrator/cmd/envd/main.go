package main

import (
	"agentrally/orchestrator/internal/envd"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
func run() error {
	if os.Geteuid() == 0 {
		return errors.New("agentrally-envd requires a non-root UID")
	}
	cfg := envd.Config{Home: "/tmp/e2b", Env: os.Environ(), RequireExecutionContext: true}
	var err error
	cfg.Deadline, err = time.Parse(time.RFC3339, os.Getenv("AGENTRALLY_ENVD_DEADLINE"))
	if err != nil || !time.Now().Before(cfg.Deadline) {
		return errors.New("a future AGENTRALLY_ENVD_DEADLINE is required")
	}
	if v := os.Getenv("AGENTRALLY_ENVD_LIMITS"); v != "" {
		if err := json.Unmarshal([]byte(v), &cfg.Limits); err != nil {
			return errors.New("invalid daemon limits")
		}
	}
	// Trusted execution probes update the native deadline; expiration stays terminal.
	daemon, err := envd.New(cfg)
	if err != nil {
		return err
	}
	defer daemon.Close()
	if err = daemon.ReapOrphans(); err != nil {
		return err
	}
	p := new(http.Protocols)
	p.SetHTTP1(true)
	p.SetUnencryptedHTTP2(true)
	server := &http.Server{Addr: ":49983", Handler: daemon.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second, Protocols: p}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() { <-ctx.Done(); _ = daemon.Close(); _ = server.Close() }()
	err = server.ListenAndServe()
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

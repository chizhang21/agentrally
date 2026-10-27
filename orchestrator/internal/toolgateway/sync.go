package toolgateway

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

type SyncConfig struct {
	ControlURL, ControlToken, Path, Listen, StatsURL string
	Interval                                         time.Duration
}

// Sync is intentionally limited to an upstream configuration file and metrics.
// It never receives Kubernetes credentials or modifies execution resources.
func Sync(ctx context.Context, cfg SyncConfig, once bool) error {
	if cfg.Interval == 0 {
		cfg.Interval = 5 * time.Second
	}
	if cfg.Path == "" || cfg.ControlURL == "" || len(cfg.ControlToken) < 32 {
		return errors.New("gateway sync requires private control URL, credential and configuration path")
	}
	client := &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{Proxy: nil, ResponseHeaderTimeout: 10 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var synced atomic.Int64
	var previous [32]byte
	refresh := func() error {
		req, err := http.NewRequestWithContext(ctx, "GET", privateURL(cfg.ControlURL, "/config"), nil)
		if err != nil {
			return err
		}
		req.Header.Set("X-AgentRally-Gateway-Control", cfg.ControlToken)
		resp, err := client.Do(req)
		if err != nil {
			return errors.New("gateway control connection unavailable")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return errors.New("gateway configuration rejected")
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
		if err != nil {
			return err
		}
		if len(data) > 4<<20 || !json.Valid(data) {
			return errors.New("invalid gateway configuration response")
		}
		digest := sha256.Sum256(data)
		if digest != previous {
			if err = os.MkdirAll(filepath.Dir(cfg.Path), 0700); err != nil {
				return err
			}
			file, err := os.CreateTemp(filepath.Dir(cfg.Path), ".gateway-*")
			if err != nil {
				return err
			}
			name := file.Name()
			defer os.Remove(name)
			if _, err = file.Write(data); err != nil {
				file.Close()
				return err
			}
			if err = file.Close(); err != nil {
				return err
			}
			if err = os.Rename(name, cfg.Path); err != nil {
				return err
			}
			previous = digest
		}
		synced.Store(time.Now().Unix())
		return nil
	}
	if once {
		return refresh()
	}
	if cfg.Listen == "" {
		cfg.Listen = ":8081"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if synced.Load() == 0 || time.Since(time.Unix(synced.Load(), 0)) > 30*time.Second {
			http.Error(w, "Gateway configuration stale", 503)
			return
		}
		w.WriteHeader(200)
	})
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-AgentRally-Gateway-Control")), []byte(cfg.ControlToken)) != 1 {
			http.Error(w, "Control credential required", 401)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), "GET", cfg.StatsURL, nil)
		if err != nil {
			http.Error(w, "Metrics unavailable", 503)
			return
		}
		resp, err := client.Do(req)
		if err != nil {
			http.Error(w, "Metrics unavailable", 503)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			http.Error(w, "Metrics unavailable", 503)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		io.Copy(w, io.LimitReader(resp.Body, 8<<20))
	})
	server := &http.Server{Addr: cfg.Listen, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second}
	go func() { <-ctx.Done(); server.Close() }()
	loopCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		ticker := time.NewTicker(cfg.Interval)
		defer ticker.Stop()
		for {
			if err := refresh(); err != nil {
				slog.Warn("tool gateway configuration refresh failed")
			}
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

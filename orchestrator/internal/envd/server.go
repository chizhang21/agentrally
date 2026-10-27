// Package envd implements the deliberately bounded E2B execution subset inside
// the agent container. It has no Kubernetes client or platform credential.
package envd

import (
	"agentrally/orchestrator/internal/execution"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	fs "agentrally/orchestrator/internal/envdpb/filesystem/filesystemconnect"
	ps "agentrally/orchestrator/internal/envdpb/process/processconnect"
	"connectrpc.com/connect"
)

type Limits struct {
	MaxProcesses           int   `json:"maxProcesses"`
	MaxStreams             int   `json:"maxStreams"`
	MaxProcessSeconds      int   `json:"maxProcessSeconds"`
	MaxFileBytes           int64 `json:"maxFileBytes"`
	MaxProcessOutputBytes  int64 `json:"maxProcessOutputBytes"`
	MaxRetainedOutputBytes int64 `json:"maxRetainedOutputBytes"`
}

func DefaultLimits() Limits { return Limits{16, 16, 300, 16 << 20, 16 << 20, 64 << 20} }
func (l *Limits) Validate() error {
	d := DefaultLimits()
	if l.MaxProcesses == 0 {
		l.MaxProcesses = d.MaxProcesses
	}
	if l.MaxStreams == 0 {
		l.MaxStreams = d.MaxStreams
	}
	if l.MaxProcessSeconds == 0 {
		l.MaxProcessSeconds = d.MaxProcessSeconds
	}
	if l.MaxFileBytes == 0 {
		l.MaxFileBytes = d.MaxFileBytes
	}
	if l.MaxProcessOutputBytes == 0 {
		l.MaxProcessOutputBytes = d.MaxProcessOutputBytes
	}
	if l.MaxRetainedOutputBytes == 0 {
		l.MaxRetainedOutputBytes = d.MaxRetainedOutputBytes
	}
	if l.MaxProcesses < 1 || l.MaxProcesses > d.MaxProcesses || l.MaxStreams < 1 || l.MaxStreams > d.MaxStreams || l.MaxProcessSeconds < 1 || l.MaxProcessSeconds > d.MaxProcessSeconds || l.MaxFileBytes < 1 || l.MaxFileBytes > d.MaxFileBytes || l.MaxProcessOutputBytes < 1 || l.MaxProcessOutputBytes > d.MaxProcessOutputBytes || l.MaxRetainedOutputBytes < 1 || l.MaxRetainedOutputBytes > d.MaxRetainedOutputBytes {
		return errors.New("invalid daemon limits")
	}
	return nil
}

type Config struct {
	Home                    string
	Env                     []string
	Limits                  Limits
	Deadline                time.Time
	RequireExecutionContext bool
}
type Server struct {
	ps.UnimplementedProcessHandler
	fs.UnimplementedFilesystemHandler
	cfg                Config
	mu                 sync.Mutex
	processes          map[uint32]*process
	retained           int64
	streams            chan struct{}
	ctx                context.Context
	cancel             context.CancelFunc
	spool              string
	closeOnce          sync.Once
	deadline           time.Time
	deadlineGeneration int64
	deadlineTimer      *time.Timer
}

func New(cfg Config) (*Server, error) {
	if cfg.Home == "" {
		cfg.Home = "/tmp/e2b"
	}
	var err error
	cfg.Home, err = filepath.Abs(cfg.Home)
	if err != nil {
		return nil, err
	}
	if err = cfg.Limits.Validate(); err != nil {
		return nil, err
	}
	if err = os.MkdirAll(cfg.Home, 0700); err != nil {
		return nil, err
	}
	info, err := os.Stat(cfg.Home)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("HOME must be a private directory")
	}
	spool, err := os.MkdirTemp("", "agentrally-envd-spool-")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())

	s := &Server{cfg: cfg, ctx: ctx, cancel: cancel, processes: map[uint32]*process{}, streams: make(chan struct{}, cfg.Limits.MaxStreams), spool: spool, deadline: cfg.Deadline}
	s.mu.Lock()
	s.scheduleDeadlineLocked()
	s.mu.Unlock()
	go func() {
		<-ctx.Done()
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, p := range s.processes {
			p.kill()
		}
	}()
	return s, nil
}
func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		s.cancel()
		s.mu.Lock()
		if s.deadlineTimer != nil {
			s.deadlineTimer.Stop()
		}
		all := make([]*process, 0, len(s.processes))
		for _, p := range s.processes {
			p.kill()
			all = append(all, p)
		}
		s.mu.Unlock()
		end := time.Now().Add(3 * time.Second)
		for _, p := range all {
			for {
				p.mu.Lock()
				done := p.done
				p.mu.Unlock()
				if done || time.Now().After(end) {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
		// Unlink private spools; existing attachments either finish or observe an error.
		_ = os.RemoveAll(s.spool)
	})
	return nil
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	opts := []connect.HandlerOption{connect.WithReadMaxBytes(1 << 20), connect.WithSendMaxBytes(1 << 20)}
	mux.Handle(ps.NewProcessHandler(s, opts...))
	mux.Handle(fs.NewFilesystemHandler(s, opts...))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if s.ctx.Err() != nil {
			http.Error(w, "Execution expired", 410)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /files", s.download)
	mux.HandleFunc("POST /files", s.upload)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.RequireExecutionContext && r.URL.Path != "/health" && (r.Header.Get(execution.DeadlineHeader) == "" || r.Header.Get(execution.GenerationHeader) == "") {
			s.fail(w, r, connect.CodePermissionDenied, "Trusted execution context required")
			return
		}
		if err := s.deadlineHeaders(r.Header); err != nil {
			s.fail(w, r, connect.CodeNotFound, "Execution deadline is invalid or expired")
			return
		}
		if r.Header.Get("Authorization") != "" {
			u, p, ok := r.BasicAuth()
			if !ok || u != "user" || p != "" {
				s.fail(w, r, connect.CodePermissionDenied, "Only user is supported")
				return
			}
		}
		if s.ctx.Err() != nil {
			s.fail(w, r, connect.CodeNotFound, "Execution expired")
			return
		}
		switch r.URL.Path {
		case "/health", "/files":
		default:
			if !AllowedRPC(r.URL.Path) {
				s.fail(w, r, connect.CodeUnimplemented, "Operation is not supported")
				return
			}
		}
		if r.URL.Path == "/files" {
			release, err := s.streamSlot()
			if err != nil {
				s.fail(w, r, connect.CodeResourceExhausted, "Stream limit exceeded")
				return
			}
			defer release()
		}
		merged, cancel := context.WithCancel(r.Context())
		stop := context.AfterFunc(s.ctx, cancel)
		defer stop()
		defer cancel()
		r = r.WithContext(merged)
		w, r, finish := execution.BoundIO(w, r)
		defer finish()
		mux.ServeHTTP(w, r)
	})
}
func AllowedRPC(path string) bool {
	switch path {
	case "/process.Process/Start", "/process.Process/Connect", "/process.Process/List", "/process.Process/SendSignal", "/process.Process/SendInput", "/process.Process/CloseStdin", "/filesystem.Filesystem/Stat", "/filesystem.Filesystem/MakeDir", "/filesystem.Filesystem/Move", "/filesystem.Filesystem/ListDir", "/filesystem.Filesystem/Remove":
		return true
	}
	return false
}
func (s *Server) fail(w http.ResponseWriter, r *http.Request, code connect.Code, msg string) {
	if strings.HasPrefix(r.URL.Path, "/process.") || strings.HasPrefix(r.URL.Path, "/filesystem.") {
		_ = connect.NewErrorWriter().Write(w, r, connect.NewError(code, errors.New(msg)))
		return
	}
	status := 500
	switch code {
	case connect.CodePermissionDenied:
		status = 403
	case connect.CodeNotFound:
		status = 404
	case connect.CodeResourceExhausted:
		status = 413
	case connect.CodeInvalidArgument:
		status = 400
	case connect.CodeUnimplemented:
		status = 501
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"code":` + strconv.Itoa(status) + `,"message":` + strconv.Quote(msg) + `}`))
}
func (s *Server) path(p string) (string, error) {
	if p == "" {
		return "", connect.NewError(connect.CodeInvalidArgument, errors.New("Path is required"))
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(s.cfg.Home, p)
	}
	return filepath.Clean(p), nil
}
func fileError(err error) error {
	if err == nil {
		return nil
	}
	code := connect.CodeInternal
	switch {
	case errors.Is(err, os.ErrNotExist):
		code = connect.CodeNotFound
	case errors.Is(err, os.ErrExist):
		code = connect.CodeAlreadyExists
	case errors.Is(err, os.ErrPermission):
		code = connect.CodePermissionDenied
	}
	return connect.NewError(code, errors.New("File operation failed"))
}

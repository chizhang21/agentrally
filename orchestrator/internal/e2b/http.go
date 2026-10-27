package e2b

import (
	"agentrally/orchestrator/internal/execution"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"agentrally/orchestrator/internal/envd"
	"connectrpc.com/connect"
)

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v2/sandboxes", func(w http.ResponseWriter, r *http.Request) {
		a, err := s.Authenticate(r.Context(), r.Header.Get("X-API-Key"))
		if err != nil {
			wireError(w, r, err)
			return
		}
		recordScope(r.Context(), a, nil)
		var in CreateRequest
		if err = decodeBody(w, r, &in); err != nil {
			wireError(w, r, err)
			return
		}
		out, err := s.Create(r.Context(), a, in, r.Header.Get("Idempotency-Key"))
		if err != nil {
			wireError(w, r, err)
			return
		}
		wireJSON(w, 201, out)
	})
	auth := func(fn func(http.ResponseWriter, *http.Request, Access)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			a, err := s.Authenticate(r.Context(), r.Header.Get("X-API-Key"))
			if err != nil {
				wireError(w, r, err)
				return
			}
			recordScope(r.Context(), a, nil)
			if err = s.Rate(r.Context(), a); err != nil {
				wireError(w, r, err)
				return
			}
			fn(w, r, a)
		}
	}
	mux.HandleFunc("GET /sandboxes/{id}", auth(func(w http.ResponseWriter, r *http.Request, a Access) {
		out, err := s.Inspect(r.Context(), a, r.PathValue("id"))
		if err != nil {
			wireError(w, r, err)
			return
		}
		wireJSON(w, 200, out)
	}))
	mux.HandleFunc("GET /v2/sandboxes", auth(func(w http.ResponseWriter, r *http.Request, a Access) {
		out, next, total, err := s.List(r.Context(), a, r.URL.Query())
		if err != nil {
			wireError(w, r, err)
			return
		}
		w.Header().Set("X-Total-Running", strconv.Itoa(total))
		if next != "" {
			w.Header().Set("X-Next-Token", next)
		}
		wireJSON(w, 200, out)
	}))
	mux.HandleFunc("POST /v2/sandboxes/{id}/connect", auth(func(w http.ResponseWriter, r *http.Request, a Access) {
		var in struct {
			Timeout *int  `json:"timeout,omitempty"`
			Memory  *bool `json:"memory,omitempty"`
		}
		if err := decodeBody(w, r, &in); err != nil {
			wireError(w, r, err)
			return
		}
		out, err := s.Connect(r.Context(), a, r.PathValue("id"), in.Timeout, in.Memory)
		if err != nil {
			wireError(w, r, err)
			return
		}
		wireJSON(w, 200, out)
	}))
	mux.HandleFunc("POST /sandboxes/{id}/timeout", auth(func(w http.ResponseWriter, r *http.Request, a Access) {
		var in struct {
			Timeout int `json:"timeout"`
		}
		if err := decodeBody(w, r, &in); err != nil {
			wireError(w, r, err)
			return
		}
		if err := s.SetTimeout(r.Context(), a, r.PathValue("id"), in.Timeout); err != nil {
			wireError(w, r, err)
			return
		}
		w.WriteHeader(204)
	}))
	mux.HandleFunc("DELETE /sandboxes/{id}", auth(func(w http.ResponseWriter, r *http.Request, a Access) {
		if err := s.Kill(r.Context(), a, r.PathValue("id")); err != nil {
			wireError(w, r, err)
			return
		}
		w.WriteHeader(204)
	}))
	unsupported := auth(func(w http.ResponseWriter, r *http.Request, a Access) {
		wireError(w, r, failure(501, "feature_not_supported", "Operation is not supported"))
	})
	for _, path := range []string{"POST /sandboxes/{id}/pause", "POST /sandboxes/{id}/resume", "POST /sandboxes/{id}/snapshots", "POST /v2/sandboxes/{id}/fork", "GET /sandboxes/{id}/metrics"} {
		mux.HandleFunc(path, unsupported)
	}
	mux.HandleFunc("GET /health", s.data)
	mux.HandleFunc("GET /files", s.data)
	mux.HandleFunc("POST /files", s.data)
	mux.HandleFunc("/process.Process/{method}", s.data)
	mux.HandleFunc("/filesystem.Filesystem/{method}", s.data)
	return s.measure(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			http.NotFound(w, r)
			return
		}
		if _, pattern := mux.Handler(r); pattern == "" {
			wireError(w, r, failure(404, "not_found", "Endpoint not found"))
			return
		}
		mux.ServeHTTP(w, r)
	}))
}
func (s *Service) data(w http.ResponseWriter, r *http.Request) {
	value, id, port := r.Header.Get("X-Access-Token"), r.Header.Get("E2b-Sandbox-Id"), r.Header.Get("E2b-Sandbox-Port")
	a, v, err := s.DataAccess(r.Context(), value, id, port)
	if err != nil {
		wireError(w, r, err)
		return
	}
	recordScope(r.Context(), a, v)
	if r.Header.Get("Authorization") != "" {
		u, p, ok := r.BasicAuth()
		if !ok || u != "user" || p != "" {
			wireError(w, r, failure(403, "unsupported_user", "Only user is supported"))
			return
		}
	}
	if r.URL.Path != "/files" && r.URL.Path != "/health" && (r.Method != "POST" || !envd.AllowedRPC(r.URL.Path)) {
		wireError(w, r, failure(501, "feature_not_supported", "Operation is not supported"))
		return
	}
	if user := r.URL.Query().Get("username"); user != "" && user != "user" {
		wireError(w, r, failure(403, "unsupported_user", "Only user is supported"))
		return
	}
	for key := range r.URL.Query() {
		if key != "path" && key != "username" {
			wireError(w, r, failure(501, "feature_not_supported", "File option is not supported"))
			return
		}
	}
	if err = s.Rate(r.Context(), a); err != nil {
		wireError(w, r, err)
		return
	}
	ctx, stop := execution.Lease(r.Context(), func(ctx context.Context) error { _, _, err := s.DataAccess(ctx, value, id, port); return err })
	defer stop()
	ctx, end := context.WithTimeout(ctx, 300*time.Second)
	defer end()
	limit := int64(1 << 20)
	if r.URL.Path == "/files" && r.Method == "POST" {
		limit = 32 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	w, r, finish := execution.BoundIO(w, r.WithContext(ctx))
	defer finish()
	s.Metrics.ActiveStreams.Add(1)
	defer s.Metrics.ActiveStreams.Add(-1)
	s.Native.Clusters[v.ClusterID].Execution.Proxy(w, r, target(v))
}
func decodeBody(w http.ResponseWriter, r *http.Request, out any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	if err := strictJSON(r.Body, out); err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			return failure(413, "payload_too_large", "Request body too large")
		}
		return failure(400, "invalid_request", "Invalid JSON request")
	}
	return nil
}
func wireJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func wireError(w http.ResponseWriter, r *http.Request, err error) {
	var e *Error
	if !errors.As(err, &e) {
		e = &Error{Status: 500, Code: "internal_error", Message: "Unable to complete request"}
	}
	if strings.HasPrefix(r.URL.Path, "/process.Process/") || strings.HasPrefix(r.URL.Path, "/filesystem.Filesystem/") {
		code := connect.CodeInternal
		switch e.Status {
		case 400:
			code = connect.CodeInvalidArgument
		case 401:
			code = connect.CodeUnauthenticated
		case 403:
			code = connect.CodePermissionDenied
		case 404:
			code = connect.CodeNotFound
		case 409:
			code = connect.CodeFailedPrecondition
		case 413, 429:
			code = connect.CodeResourceExhausted
		case 501:
			code = connect.CodeUnimplemented
		case 503:
			code = connect.CodeUnavailable
		case 504:
			code = connect.CodeDeadlineExceeded
		}
		_ = connect.NewErrorWriter().Write(w, r, connect.NewError(code, errors.New(e.Message)))
		return
	}
	if e.Status == 429 {
		w.Header().Set("Retry-After", "1")
	}
	wireJSON(w, e.Status, map[string]any{"code": e.Status, "message": e.Message, "error_code": e.Code})
}

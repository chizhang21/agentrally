package e2b

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type observationMetric struct {
	Count   int64
	Seconds float64
	Bytes   int64
}
type Metrics struct {
	mu              sync.Mutex
	operations      map[string]observationMetric
	ActiveStreams   atomic.Int64
	ReconcileErrors atomic.Int64
}

func (m *Metrics) observe(operation, result string, elapsed time.Duration, bytes int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.operations == nil {
		m.operations = map[string]observationMetric{}
	}
	key := operation + "/" + result
	v := m.operations[key]
	v.Count++
	v.Seconds += elapsed.Seconds()
	v.Bytes += bytes
	m.operations[key] = v
}
func operation(r *http.Request) string {
	p := r.URL.Path
	switch {
	case p == "/v2/sandboxes" && r.Method == "POST":
		return "create"
	case p == "/v2/sandboxes":
		return "list"
	case strings.HasSuffix(p, "/connect"):
		return "connect"
	case strings.HasSuffix(p, "/timeout"):
		return "timeout"
	case strings.HasPrefix(p, "/sandboxes/") && r.Method == "DELETE":
		return "kill"
	case strings.HasPrefix(p, "/sandboxes/") && r.Method == "GET":
		return "inspect"
	case p == "/health":
		return "health"
	case p == "/files":
		return "files"
	case strings.HasPrefix(p, "/process.Process/"):
		return "process"
	case strings.HasPrefix(p, "/filesystem.Filesystem/"):
		return "filesystem"
	}
	return "unsupported"
}

type observedWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *observedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *observedWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *observedWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	n, err := w.ResponseWriter.Write(p)
	w.bytes += int64(n)
	return n, err
}
func (w *observedWriter) Flush() { _ = http.NewResponseController(w.ResponseWriter).Flush() }
func (s *Service) measure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		r = r.WithContext(context.WithValue(r.Context(), auditKey{}, &auditScope{}))
		writer := &observedWriter{ResponseWriter: w}
		result := "success"
		defer func() {
			recovered := recover()
			if recovered != nil || r.Context().Err() != nil {
				result = "aborted"
			} else if writer.status >= 500 {
				result = "server_error"
			} else if writer.status == 401 || writer.status == 403 {
				result = "auth_denied"
			} else if writer.status >= 400 {
				result = "client_error"
			}
			s.Metrics.observe(operation(r), result, time.Since(started), writer.bytes)
			s.audit(r.Context(), operation(r), result, writer.status, time.Since(started), writer.bytes)
			if recovered != nil {
				panic(recovered)
			}
		}()
		next.ServeHTTP(writer, r)
	})
}

// WriteMetrics is exposed only by the authenticated platform-admin endpoint.
func (s *Service) WriteMetrics(ctx context.Context, w io.Writer) error {
	s.Metrics.mu.Lock()
	for key, v := range s.Metrics.operations {
		op, result, _ := strings.Cut(key, "/")
		fmt.Fprintf(w, "agentrally_e2b_requests_total{operation=%q,result=%q} %d\n", op, result, v.Count)
		fmt.Fprintf(w, "agentrally_e2b_request_duration_seconds_sum{operation=%q,result=%q} %g\n", op, result, v.Seconds)
		fmt.Fprintf(w, "agentrally_e2b_response_bytes_total{operation=%q,result=%q} %d\n", op, result, v.Bytes)
	}
	s.Metrics.mu.Unlock()
	fmt.Fprintf(w, "agentrally_e2b_active_streams %d\nagentrally_e2b_reconcile_errors_total %d\n", s.Metrics.ActiveStreams.Load(), s.Metrics.ReconcileErrors.Load())
	all, err := s.Repository.E2BSandboxes(ctx, "")
	if err != nil {
		return err
	}
	counts := map[string]int{"Reserved": 0, "Creating": 0, "Ready": 0, "Deleting": 0}
	oldest := float64(0)
	for _, v := range all {
		if _, ok := counts[v.State]; ok {
			counts[v.State]++
		}
		if v.State == "Deleting" {
			since := v.CreatedAt
			if v.DeletingAt != nil {
				since = *v.DeletingAt
			}
			age := time.Since(since).Seconds()
			oldest = max(age, oldest)
		}
	}
	for _, state := range []string{"Reserved", "Creating", "Ready", "Deleting"} {
		fmt.Fprintf(w, "agentrally_e2b_slots{state=%q} %d\n", state, counts[state])
	}
	fmt.Fprintf(w, "agentrally_e2b_oldest_cleanup_age_seconds %g\n", oldest)
	return nil
}

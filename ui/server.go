package ui

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
)

// NewHandler serves the console and proxies only the public Orchestrator API.
// Authentication, origin checks and authorization remain in the Orchestrator.
func NewHandler(orchestratorURL string) (http.Handler, error) {
	return newHandler(orchestratorURL, http.DefaultTransport.(*http.Transport).Clone())
}

func newHandler(orchestratorURL string, transport http.RoundTripper) (http.Handler, error) {
	upstream, err := url.Parse(strings.TrimSuffix(orchestratorURL, "/"))
	if err != nil || upstream == nil || upstream.Hostname() == "" || upstream.User != nil || upstream.Path != "" || upstream.RawQuery != "" || upstream.Fragment != "" || (upstream.Scheme != "http" && upstream.Scheme != "https") {
		return nil, fmt.Errorf("AGENTRALLY_ORCHESTRATOR_URL must be an absolute HTTP(S) origin without a path")
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(upstream)
			// SetURL selects the upstream Host. Preserve Origin for the backend's
			// configured auth.publicURL check; do not trust forwarded headers.
		},
		Transport: transport,
		// Forward event streams immediately. No response timeout: Agent access
		// can wait for a cold start or keep a WebSocket open.
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if r.Context().Err() != nil {
				return
			}
			log.Printf("Orchestrator connection failed: %v", err)
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusBadGateway)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "ORCHESTRATOR_UNAVAILABLE", "message": "Unable to reach Orchestrator"}})
		},
	}
	pages := Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/healthz" || r.URL.Path == "/livez":
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			if r.Method == http.MethodGet {
				_, _ = w.Write([]byte("{\"status\":\"ok\"}\n"))
			}
		case r.URL.Path == "/v1" || strings.HasPrefix(r.URL.Path, "/v1/"):
			// Let the backend reject an incomplete request (for example 408)
			// without first draining the client's unfinished request body.
			_ = http.NewResponseController(w).EnableFullDuplex()
			proxy.ServeHTTP(w, r)
		default:
			pages.ServeHTTP(w, r)
		}
	}), nil
}

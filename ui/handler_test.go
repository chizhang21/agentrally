package ui

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNativeConsoleAssetsAndDeepLinks(t *testing.T) {
	h := Handler()
	for _, path := range []string{"/", "/instances", "/definitions?cluster=east", "/tool-gateways", "/authentication", "/sdk-access", "/sdk-access/11111111-1111-4111-8111-111111111111", "/overview", "/agent-groups", "/clusters/east", "/clusters/east/instances", "/clusters/east/definitions", "/clusters/east/events", "/clusters/east/capabilities", "/clusters/east/agent-groups/demo", "/clusters/east/agent-groups/demo/definitions", "/clusters/east/agent-groups/demo/pvcs", "/clusters/east/agent-groups/demo/tool-gateway", "/clusters/east/agent-groups/demo/instances/agent.one", "/clusters/east/agent-groups/demo/definitions/agent.one", "/users", "/password"} {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("GET", path, nil))
		if out.Code != 200 || !strings.Contains(out.Body.String(), `id="platform-nav"`) {
			t.Fatal(path, out.Code)
		}
	}
	for _, path := range []string{"/missing.js", "/operations", "/agent-groups/old-id", "/clusters/east/agent-groups/demo/collaboration", "/v1/unknown", "/internal/unknown", "/unknown"} {
		out := httptest.NewRecorder()
		h.ServeHTTP(out, httptest.NewRequest("GET", path, nil))
		if out.Code != 404 {
			t.Fatal(path, out.Code)
		}
	}
}

func TestUIProxiesNativePublicAPIWithAuthAndNoInternalRoutes(t *testing.T) {
	count := 0
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		count++
		if r.URL.Host != "backend.example" || r.Header.Get("Origin") != "https://console.example" || r.Header.Get("X-CSRF-Token") != "csrf" || r.Header.Get("Authorization") != "Bearer token" {
			t.Error("upstream or authentication headers lost")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"items":[]}`))}, nil
	})
	h, err := newHandler("https://backend.example", transport)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/v1/clusters/east/agent-groups", nil)
	req.Header.Set("Origin", "https://console.example")
	req.Header.Set("X-CSRF-Token", "csrf")
	req.Header.Set("Authorization", "Bearer token")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 200 || count != 1 {
		t.Fatal(out.Code, count)
	}
	out = httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "/internal/v1/spokes/register", nil))
	if out.Code != 404 || count != 1 {
		t.Fatal("internal path proxied", out.Code, count)
	}
	h, _ = newHandler("https://backend.example", roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("unavailable") }))
	out = httptest.NewRecorder()
	h.ServeHTTP(out, httptest.NewRequest("GET", "/v1/clusters", nil))
	if out.Code != 502 || !strings.Contains(out.Body.String(), "ORCHESTRATOR_UNAVAILABLE") {
		t.Fatal(out.Code, out.Body.String())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

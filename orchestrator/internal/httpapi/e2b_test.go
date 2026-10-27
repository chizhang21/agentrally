package httpapi

import (
	"agentrally/orchestrator/internal/e2b"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestE2BManagementAndCredentialBoundaries(t *testing.T) {
	for _, admin := range []bool{false, true} {
		f := fixtureNative(t, admin)
		compat, err := e2b.New(f.server.Store.Repository, f.server.Clusters, nil, "https://sdk.example:443", false)
		if err != nil {
			t.Fatal(err)
		}
		compat.Enabled = true // No valid key or native write is exercised here.
		f.server.E2B = compat
		f.handler = f.server.Handler()
		expected := 403
		if admin {
			expected = 200
		}
		for _, path := range []string{"/v1/e2b/bindings", "/v1/e2b/metrics"} {
			if got := f.request("GET", path, "", ""); got.Code != expected {
				t.Fatalf("admin=%v %s: %d", admin, path, got.Code)
			}
		}
		for _, test := range []struct {
			origin, path, token, key, grant string
			status                          int
		}{
			{"https://SDK.example", "/v2/sandboxes", f.token, "", "", 401},
			{"https://sdk.example:443", "/v1/users", f.token, "", "", 404},
			{"https://native.example", "/v1/users", "", "ae2bk_private", "", 401},
			{"https://sdk.example", "/health", "", "", "ae2bk_private", 401},
			{"https://sdk.example", "/v2/sandboxes", "", "ae2bd_private", "", 401},
		} {
			r := httptest.NewRequest("GET", test.origin+test.path, strings.NewReader(""))
			if test.token != "" {
				r.Header.Set("Authorization", "Bearer "+test.token)
			}
			r.Header.Set("X-API-Key", test.key)
			r.Header.Set("X-Access-Token", test.grant)
			w := httptest.NewRecorder()
			f.handler.ServeHTTP(w, r)
			if w.Code != test.status {
				t.Fatalf("%s %s: %d", test.origin, test.path, w.Code)
			}
		}
	}
}

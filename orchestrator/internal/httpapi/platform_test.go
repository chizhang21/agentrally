package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/e2b"
	"agentrally/orchestrator/internal/toolgateway"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlatformConfigurationPermissionsAndCredentialBoundary(t *testing.T) {
	for _, admin := range []bool{false, true} {
		f := fixtureNative(t, admin)
		f.server.ToolGateway = &toolgateway.Service{Config: toolgateway.Config{Enabled: true, PublicURL: "https://tools.example", ControlURL: "http://private-control:8082", ControlToken: "private-control-credential"}}
		compat, err := e2b.New(f.server.Store.Repository, f.server.Clusters, nil, "https://sdk.example", false)
		if err != nil {
			t.Fatal(err)
		}
		compat.Profiles = map[string]e2b.Profile{"approved-b": {}, "approved-a": {}}
		f.server.E2B = compat
		f.handler = f.server.Handler()
		anonymous := httptest.NewRecorder()
		f.handler.ServeHTTP(anonymous, httptest.NewRequest("GET", "/v1/platform/config", nil))
		if anonymous.Code != 401 {
			t.Fatal("installation status exposed anonymously", anonymous.Code)
		}
		got := f.request("GET", "/v1/platform/config", "", "")
		var value api.PlatformConfig
		if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &value) != nil || !value.ToolGateway.Enabled || value.ToolGateway.PublicURL != "https://tools.example" || value.E2B.Enabled {
			t.Fatal("incorrect installed capability state", got.Code, got.Body.String())
		}
		if got.Header().Get("Cache-Control") != "no-store" || strings.Contains(got.Body.String(), "private-control") {
			t.Fatal("private control configuration exposed or cached")
		}
		if value.E2B.PublicURL != "" {
			t.Fatal("disabled execution advertised a usable SDK endpoint")
		}
		if admin && strings.Join(value.E2BProfiles, ",") != "approved-a,approved-b" || !admin && len(value.E2BProfiles) != 0 {
			t.Fatal("approved runtime profile visibility does not follow administrator permission")
		}
		if len(f.client.Actions()) != 0 {
			t.Fatal("installation status must not query execution resources")
		}
	}
}

package httpapi

import (
	"agentrally/orchestrator/internal/connector"
	"agentrally/orchestrator/internal/metadata"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestConnectorCredentialIssuanceAuthorizationAndRevocation(t *testing.T) {
	f := fixtureNative(t, true)
	f.server.Connector = connector.New(f.server.Store.Repository.(*metadata.Database))
	f.server.Connector.Register("east")
	f.server.Connector.Register("west")
	f.handler = f.server.Handler()
	base := "/v1/clusters/east/connector-tokens"
	issued := f.request("POST", base, `{"name":"operator-primary"}`, "")
	if issued.Code != 201 {
		t.Fatal("administrator could not issue Connector token", issued.Code, issued.Body.String())
	}
	var result struct {
		Token      string `json:"token"`
		Credential struct {
			ID string `json:"id"`
		} `json:"credential"`
	}
	if err := json.Unmarshal(issued.Body.Bytes(), &result); err != nil || result.Token == "" || result.Credential.ID == "" {
		t.Fatal("invalid one-time token response", err)
	}
	listed := f.request("GET", base, "", "")
	if listed.Code != 200 || strings.Contains(listed.Body.String(), result.Token) || strings.Contains(listed.Body.String(), "token_hash") {
		t.Fatal("token value leaked through list", listed.Code, listed.Body.String())
	}
	post := func(cluster, bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/internal/connectors/"+cluster+"/responses", strings.NewReader(`{"id":"unknown","status":200,"body":{}}`))
		req.Header.Set("Authorization", "Bearer "+bearer)
		out := httptest.NewRecorder()
		f.handler.ServeHTTP(out, req)
		return out
	}
	if out := post("west", result.Token); out.Code != 401 {
		t.Fatal("cross-cluster Connector token accepted", out.Code)
	}
	if out := post("east", result.Token); out.Code != 409 {
		t.Fatal("unknown operation response acknowledged", out.Code)
	}
	if out := f.request("DELETE", base+"/"+result.Credential.ID, "", ""); out.Code != 204 {
		t.Fatal("token could not be revoked", out.Code)
	}
	if out := post("east", result.Token); out.Code != 401 {
		t.Fatal("revoked Connector token accepted", out.Code)
	}

	member := fixtureNative(t, false)
	if out := member.request("GET", "/v1/clusters/east/capabilities", "", ""); out.Code != 403 {
		t.Fatal("non-administrator read cluster inventory", out.Code)
	}
	member.server.Connector = connector.New(member.server.Store.Repository.(*metadata.Database))
	member.server.Connector.Register("east")
	member.handler = member.server.Handler()
	if out := member.request("POST", "/v1/clusters/east/connector-enrollments", "", ""); out.Code != 403 {
		t.Fatal("non-administrator issued an enrollment invitation", out.Code)
	}
	if out := member.request("POST", base, `{"name":"unauthorized"}`, ""); out.Code != 403 {
		t.Fatal("non-administrator issued Connector token", out.Code)
	}
}

func TestConnectorStorageOutageDoesNotRejectValidCredentials(t *testing.T) {
	f := fixtureNative(t, true)
	db := f.server.Store.Repository.(*metadata.Database)
	f.server.Connector = connector.New(db)
	f.server.Connector.Register("east")
	handler := f.server.Handler()
	token, _, err := f.server.Connector.IssueToken(t.Context(), "east", "operator")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for method, path := range map[string]string{"GET": "requests", "POST": "responses"} {
		req := httptest.NewRequest(method, "/internal/connectors/east/"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s during storage outage returned %d", path, out.Code)
		}
	}
}

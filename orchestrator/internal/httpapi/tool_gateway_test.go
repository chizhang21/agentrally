package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/nativeapp"
	"agentrally/orchestrator/internal/toolgateway"
	"context"
	"encoding/json"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestToolGatewayAuthorizesCallsSeparatelyAndFencesConfiguration(t *testing.T) {
	f := fixtureNative(t, true)
	ns, e := nativeapp.Namespace(context.Background(), f.client, f.group)
	if e != nil {
		t.Fatal(e)
	}
	ns.SetUID("namespace-uid")
	if _, e = f.client.Resource(nativeapp.Namespaces).Update(context.Background(), ns, metav1.UpdateOptions{}); e != nil {
		t.Fatal(e)
	}
	service, err := toolgateway.New(f.server.Store.Repository, f.server.Clusters, toolgateway.Config{Enabled: true, ControlToken: strings.Repeat("c", 40), PublicURL: "https://tools.example", ControlURL: "http://backend:8082", DataURL: "http://gateway:3000", AdminURL: "http://gateway:8081", AllowedOrigins: []string{"https://mcp.example"}})
	if err != nil {
		t.Fatal(err)
	}
	f.server.ToolGateway = service
	f.handler = f.server.Handler()
	base := "/v1/clusters/east/agent-groups/demo/tool-gateway"
	request := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+f.token)
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, r)
		return w
	}
	w := request("PUT", base, `{"version":0,"enabled":true,"targets":[{"name":"tickets","url":"https://mcp.example/mcp","allowedTools":["search"]}]}`)
	if w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	var saved struct {
		Group api.ToolGatewayGroup `json:"group"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	w = request("PUT", base, `{"version":0,"enabled":true,"targets":[]}`)
	if w.Code != 409 {
		t.Fatalf("lost update accepted: %d", w.Code)
	}
	w = request("POST", base+"/keys", `{"name":"agent"}`)
	if w.Code != 201 {
		t.Fatalf("key: %d %s", w.Code, w.Body.String())
	}
	var issued struct {
		Key        string             `json:"key"`
		Credential api.ToolGatewayKey `json:"credential"`
	}
	json.Unmarshal(w.Body.Bytes(), &issued)
	check := func(bearer string, version int64) *httptest.ResponseRecorder {
		body, _ := json.Marshal(toolgateway.Check{GroupID: saved.Group.ID, Version: version, Mode: "invoke", Method: "tools/list"})
		r := httptest.NewRequest("POST", "/authorize", strings.NewReader(string(body)))
		r.Header.Set("X-AgentRally-Gateway-Control", strings.Repeat("c", 40))
		r.Header.Set("Authorization", "Bearer "+bearer)
		w := httptest.NewRecorder()
		service.InternalHandler().ServeHTTP(w, r)
		return w
	}
	if w = check(f.token, 1); w.Code != 401 {
		t.Fatalf("management session accepted: %d", w.Code)
	}
	if w = check(issued.Key, 1); w.Code != 200 || !strings.Contains(w.Body.String(), "tickets_search") {
		t.Fatalf("invoke: %d %s", w.Code, w.Body.String())
	}
	if w = check(issued.Key, 0); w.Code != 409 {
		t.Fatalf("stale configuration accepted: %d", w.Code)
	}
	w = request("GET", base+"/keys", "")
	if strings.Contains(w.Body.String(), issued.Key) || strings.Contains(w.Body.String(), `"hash"`) {
		t.Fatal("credential leaked")
	}
	w = request("DELETE", base+"/keys/"+issued.Credential.ID, "")
	if w.Code != 204 {
		t.Fatalf("revoke: %d", w.Code)
	}
	if w = check(issued.Key, 1); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked key accepted: %d", w.Code)
	}
}

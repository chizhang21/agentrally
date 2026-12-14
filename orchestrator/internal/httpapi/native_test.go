package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/auth"
	"agentrally/orchestrator/internal/clusters"
	"agentrally/orchestrator/internal/connector"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/store"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	ktesting "k8s.io/client-go/testing"
)

type nativeFixture struct {
	server   *Server
	handler  http.Handler
	client   *dynamicfake.FakeDynamicClient
	group    *unstructured.Unstructured
	workload *unstructured.Unstructured
	token    string
	user     api.User
}

func fixtureNative(t *testing.T, admin bool) *nativeFixture {
	t.Helper()
	ctx := context.Background()
	db, err := metadata.Open(ctx, metadata.Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	accounts := &auth.Service{Repository: db}
	// Native authorization needs a real session. Avoid repeating production
	// bootstrap and registration costs for every resource fixture.
	credentials := api.Credentials{Username: "member", Password: "native-fixture-password"}
	if admin {
		credentials.Username = "admin"
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(credentials.Password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	id, err := api.NewID()
	if err != nil {
		t.Fatal(err)
	}
	user := api.User{ID: id, Username: credentials.Username, PlatformAdmin: admin}
	if err := db.CreateUser(ctx, metadata.User{Profile: user, PasswordHash: string(hash)}); err != nil {
		t.Fatal(err)
	}
	login, err := accounts.Login(ctx, credentials)
	if err != nil {
		t.Fatal(err)
	}
	group := newResource("AgentGroup", "demo", "", map[string]any{"namespace": "agentrally-demo"})
	group.SetUID(types.UID("group-uid"))
	group.SetResourceVersion("10")
	group.Object["status"] = map[string]any{"namespace": "agentrally-demo"}
	namespace := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": "agentrally-demo"}}}
	controller := true
	namespace.SetOwnerReferences([]metav1.OwnerReference{{APIVersion: group.GetAPIVersion(), Kind: group.GetKind(), Name: group.GetName(), UID: group.GetUID(), Controller: &controller}})
	workload := newResource("AgentInstance", "agent", "agentrally-demo", map[string]any{"agentGroupRef": map[string]any{"name": "demo"}, "operatingMode": "Running", "definitionRef": map[string]any{"name": "definition"}})
	workload.SetUID("workload-uid")
	workload.SetResourceVersion("20")
	secret := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret", "metadata": map[string]any{"name": "model", "namespace": "agentrally-demo", "annotations": map[string]any{"kubectl.kubernetes.io/last-applied-configuration": "sensitive-annotation"}}, "data": map[string]any{"token": "sensitive-value"}, "type": "Opaque"}}
	kinds := map[schema.GroupVersionResource]string{groupGVR: "AgentGroupList", definitionGVR: "AgentDefinitionList", instanceGVR: "AgentInstanceList", capabilitiesGVR: "CapabilityDiscoveryList", {Version: "v1", Resource: "secrets"}: "SecretList", {Version: "v1", Resource: "persistentvolumeclaims"}: "PersistentVolumeClaimList"}
	definition := newResource("AgentDefinition", "definition", "agentrally-demo", map[string]any{"agentGroupRef": map[string]any{"name": "demo"}, "template": "generic", "container": map[string]any{"image": "example/agent:v1"}})
	definition.SetUID("definition-uid")
	definition.SetResourceVersion("30")
	client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), kinds, group, namespace, definition, workload, secret)
	registry := clusters.Registry{"east": {Summary: api.Cluster{ID: "east", Name: "East"}, Client: client}, "west": {Summary: api.Cluster{ID: "west", Name: "West"}, Client: dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), kinds, group.DeepCopy())}}
	st := &store.Store{Repository: db}
	if err := st.Init(ctx); err != nil {
		t.Fatal(err)
	}
	record, err := st.EnsureGroup(ctx, "east", group.GetName(), string(group.GetUID()), login.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !admin {
		record.Spec.Members[login.User.ID] = api.RoleMember
		if err := db.SaveRecord(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	server := &Server{Store: st, Auth: accounts, Clusters: registry}
	return &nativeFixture{server: server, handler: server.Handler(), client: client, group: group, workload: workload, token: login.Token, user: login.User}
}
func (f *nativeFixture) request(method, path, body, match string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+f.token)
	if match != "" {
		req.Header.Set("If-Match", match)
	}
	out := httptest.NewRecorder()
	f.handler.ServeHTTP(out, req)
	return out
}

const nativeBase = "/v1/clusters/east/agent-groups/demo"

func TestNativeGroupsFenceClusterAndRecreatedUID(t *testing.T) {
	f := fixtureNative(t, false)
	if got := f.request("GET", nativeBase, "", ""); got.Code != 200 {
		t.Fatal(got.Code, got.Body.String())
	}
	if got := f.request("GET", strings.Replace(nativeBase, "east", "west", 1), "", ""); got.Code != 403 {
		t.Fatal("cross-cluster grants leaked", got.Code)
	}
	changed := f.group.DeepCopy()
	changed.SetUID("replacement-uid")
	if _, err := f.client.Resource(groupGVR).Update(context.Background(), changed, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := f.request("GET", nativeBase, "", ""); got.Code != 403 {
		t.Fatal("same-name replacement inherited grants", got.Code)
	}
	if got := f.request("GET", "/v1/clusters/east/agent-groups", "", ""); got.Code != 200 || strings.Contains(got.Body.String(), "demo") {
		t.Fatal("unauthorized group listed", got.Body.String())
	}
}
func TestNativeWorkloadBindingConcurrencyAndSecretRedaction(t *testing.T) {
	f := fixtureNative(t, false)
	wrong := `{"name":"other","spec":{"agentGroupRef":{"name":"another"},"template":"generic","runtime":{"image":"example/agent:v1"}}}`
	if got := f.request("POST", nativeBase+"/workloads", wrong, ""); got.Code != 422 {
		t.Fatal("wrong group accepted", got.Code)
	}
	if got := f.request("PUT", nativeBase+"/workloads/agent", `{"spec":{"agentGroupRef":{"name":"demo"}}}`, ""); got.Code != 428 {
		t.Fatal("missing concurrency version accepted", got.Code)
	}
	if got := f.request("PUT", nativeBase+"/workloads/agent", `{"resourceVersion":"old","spec":{"agentGroupRef":{"name":"demo"},"definitionRef":{"name":"definition"}}}`, ""); got.Code != 409 {
		t.Fatal("stale write accepted", got.Code)
	}
	body := `{"resourceVersion":"20","spec":{"agentGroupRef":{"name":"demo"},"operatingMode":"Suspended","definitionRef":{"name":"definition"}}}`
	if got := f.request("PUT", nativeBase+"/workloads/agent", body, ""); got.Code != 200 {
		t.Fatal(got.Code, got.Body.String())
	}
	obj, err := f.client.Resource(instanceGVR).Namespace("agentrally-demo").Get(context.Background(), "agent", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	mode, _, _ := unstructured.NestedString(obj.Object, "spec", "operatingMode")
	if mode != "Suspended" {
		t.Fatal("native operatingMode not updated")
	}
	refs := f.request("GET", nativeBase+"/secrets", "", "")
	if refs.Code != 200 || !strings.Contains(refs.Body.String(), "model") || strings.Contains(refs.Body.String(), "token") || strings.Contains(refs.Body.String(), "sensitive") {
		t.Fatal("secret value or annotation leaked", refs.Body.String())
	}
	if got := f.request("PUT", nativeBase, `{"resourceVersion":"10","spec":{"namespace":"agentrally-demo"}}`, ""); got.Code != 403 {
		t.Fatal("Member changed group policy", got.Code)
	}
}
func TestNativeNamespaceOwnershipAndDeletePreconditions(t *testing.T) {
	f := fixtureNative(t, true)
	if got := f.request("DELETE", nativeBase+"/workloads/agent", "", ""); got.Code != 428 {
		t.Fatal("unguarded delete accepted", got.Code)
	}
	if got := f.request("DELETE", nativeBase+"/workloads/agent", "", "old"); got.Code != 409 {
		t.Fatal("stale delete accepted", got.Code)
	}
	checked := false
	f.client.PrependReactor("delete", "agentinstances", func(action ktesting.Action) (bool, runtime.Object, error) {
		options := action.(ktesting.DeleteAction).GetDeleteOptions()
		if options.Preconditions == nil || options.Preconditions.UID == nil || *options.Preconditions.UID != "workload-uid" || options.Preconditions.ResourceVersion == nil || *options.Preconditions.ResourceVersion != "20" {
			t.Fatal("delete lost preconditions", options)
		}
		checked = true
		return false, nil, nil
	})
	if got := f.request("DELETE", nativeBase+"/workloads/agent", "", `"20"`); got.Code != 202 || !checked {
		t.Fatal("delete not accepted", got.Code)
	}
	namespace, err := f.client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}).Get(context.Background(), "agentrally-demo", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	namespace.SetOwnerReferences(nil)
	if _, err := f.client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}).Update(context.Background(), namespace, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := f.request("GET", nativeBase+"/secrets", "", ""); got.Code != 409 {
		t.Fatal("foreign namespace was accessed", got.Code)
	}
}
func TestNativeGroupCreationBindsCreatorAndRemovedRoutes(t *testing.T) {
	f := fixtureNative(t, false)
	f.client.PrependReactor("create", "agentgroups", func(action ktesting.Action) (bool, runtime.Object, error) {
		obj := action.(ktesting.CreateAction).GetObject().(*unstructured.Unstructured)
		obj.SetUID("new-group-uid")
		obj.SetResourceVersion("1")
		return false, nil, nil
	})
	out := f.request("POST", "/v1/clusters/east/agent-groups", `{"name":"new-group","spec":{}}`, "")
	if out.Code != 201 {
		t.Fatal(out.Code, out.Body.String())
	}
	var view struct {
		Role api.AgentGroupRole `json:"role"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &view); err != nil || view.Role != api.RoleOwner {
		t.Fatal("creator not bound as Owner", out.Body.String())
	}
	for _, path := range []string{"/internal/v1/spokes/register", "/v1/operator-enrollments", "/v1/operations", "/v1/agent-groups"} {
		if got := f.request("GET", path, "", ""); got.Code != 404 {
			t.Fatal("removed route retained", path, got.Code)
		}
	}
}

type unavailableGroupGrants struct{ metadata.Repository }

func (unavailableGroupGrants) Transaction(context.Context, func(metadata.Repository) error) error {
	return errors.New("group grant storage unavailable")
}

func TestNativeGroupCreationRollbackPreservesConcurrentChanges(t *testing.T) {
	for _, state := range []string{"unchanged", "updated", "recreated"} {
		t.Run(state, func(t *testing.T) {
			f := fixtureNative(t, false)
			f.server.Store.Repository = unavailableGroupGrants{f.server.Store.Repository}
			f.client.PrependReactor("create", "agentgroups", func(action ktesting.Action) (bool, runtime.Object, error) {
				created := action.(ktesting.CreateAction).GetObject().(*unstructured.Unstructured).DeepCopy()
				created.SetUID("created-uid")
				created.SetResourceVersion("1")
				current := created.DeepCopy()
				if state != "unchanged" {
					current.SetResourceVersion("2")
					current.SetLabels(map[string]string{"updated-by": "gitops"})
				}
				if state == "recreated" {
					current.SetUID("replacement-uid")
				}
				return true, created, f.client.Tracker().Create(groupGVR, current, "")
			})
			// The fake client does not enforce Kubernetes delete preconditions.
			f.client.PrependReactor("delete", "agentgroups", func(action ktesting.Action) (bool, runtime.Object, error) {
				deletion := action.(ktesting.DeleteAction)
				obj, err := f.client.Tracker().Get(groupGVR, "", deletion.GetName())
				if err != nil {
					return true, nil, err
				}
				current := obj.(*unstructured.Unstructured)
				preconditions := deletion.GetDeleteOptions().Preconditions
				if preconditions != nil && (preconditions.UID != nil && *preconditions.UID != current.GetUID() || preconditions.ResourceVersion != nil && *preconditions.ResourceVersion != current.GetResourceVersion()) {
					return true, nil, apierrors.NewConflict(groupGVR.GroupResource(), current.GetName(), errors.New("delete precondition failed"))
				}
				return false, nil, nil
			})
			response := f.request("POST", "/v1/clusters/east/agent-groups", `{"name":"created","spec":{}}`, "")
			if response.Code != 500 {
				t.Fatalf("grant failure: %d %s", response.Code, response.Body.String())
			}
			obj, err := f.client.Tracker().Get(groupGVR, "", "created")
			if state == "unchanged" {
				if !apierrors.IsNotFound(err) {
					t.Fatalf("unchanged creation was not rolled back: %v", err)
				}
			} else if err != nil || obj.(*unstructured.Unstructured).GetLabels()["updated-by"] != "gitops" {
				t.Fatalf("rollback deleted another writer's resource: %v", err)
			}
		})
	}
}

func TestNativeGroupNamespaceDefaultsAndImmutability(t *testing.T) {
	f := fixtureNative(t, true)
	group := f.group.DeepCopy()
	delete(group.Object["spec"].(map[string]any), "namespace")
	if _, err := f.client.Resource(groupGVR).Update(context.Background(), group, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	// Read the namespace reported by the Operator, including for generated names.
	if got := f.request("GET", nativeBase+"/workloads", "", ""); got.Code != 200 || !strings.Contains(got.Body.String(), "agent") {
		t.Fatal("generated group namespace was not used", got.Code, got.Body.String())
	}
	if got := f.request("PUT", nativeBase, `{"resourceVersion":"10","spec":{"podSecurity":"Restricted"}}`, ""); got.Code != 200 {
		t.Fatal("default namespace prevented a policy update", got.Code, got.Body.String())
	}
	if got := f.request("PUT", nativeBase, `{"resourceVersion":"10","spec":{"namespace":"agentrally-demo"}}`, ""); got.Code != 422 {
		t.Fatal("namespace was added after creation", got.Code)
	}
	delete(group.Object, "status")
	if _, err := f.client.Resource(groupGVR).Update(context.Background(), group, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := f.request("POST", nativeBase+"/secrets", `{"name":"credentials","data":{"token":"value"}}`, ""); got.Code != 409 {
		t.Fatal("unobserved namespace was used", got.Code)
	}
	for _, spec := range []string{`{"namespace":"other"}`, `{"namespace":""}`, `{"namespace":null}`, `{"namespace":42}`} {
		got := f.request("POST", "/v1/clusters/east/agent-groups", `{"name":"invalid","spec":`+spec+`}`, "")
		if got.Code != 400 {
			t.Fatal("invalid explicit namespace was accepted", spec, got.Code)
		}
	}
}

func TestNativeCookieWritesStillRequireCSRFAndTrustedOrigin(t *testing.T) {
	f := fixtureNative(t, false)
	login, err := f.server.Auth.Authenticate(context.Background(), f.token)
	if err != nil {
		t.Fatal(err)
	}
	for _, example := range []struct {
		csrf, origin string
		want         int
	}{
		{"", "", 403}, {login.CSRFToken, "https://untrusted.example", 403},
		{login.CSRFToken, "", 200},
	} {
		req := httptest.NewRequest("PUT", nativeBase+"/workloads/agent", strings.NewReader(`{"resourceVersion":"20","spec":{"agentGroupRef":{"name":"demo"},"operatingMode":"Suspended","definitionRef":{"name":"definition"}}}`))
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: f.token})
		req.Header.Set("X-CSRF-Token", example.csrf)
		req.Header.Set("Origin", example.origin)
		out := httptest.NewRecorder()
		f.handler.ServeHTTP(out, req)
		if out.Code != example.want {
			t.Fatal(example, out.Code, out.Body.String())
		}
	}
}

func TestNativeEnvironmentVariablesPreserveSecretReferences(t *testing.T) {
	f := fixtureNative(t, false)
	f.client.PrependReactor("get", "secrets", func(action ktesting.Action) (bool, runtime.Object, error) {
		t.Fatal("workload writes must not resolve Secret values")
		return false, nil, nil
	})
	env := []any{
		map[string]any{"name": "MODE", "value": "production"},
		map[string]any{"name": "API_TOKEN", "valueFrom": map[string]any{"secretKeyRef": map[string]any{"name": "model", "key": "token"}}},
	}
	spec := map[string]any{"agentGroupRef": map[string]any{"name": "demo"}, "template": "generic", "container": map[string]any{"image": "example/agent:v1", "env": env}}
	body, _ := json.Marshal(map[string]any{"name": "configured", "spec": spec})
	if got := f.request("POST", nativeBase+"/definitions", string(body), ""); got.Code != 201 || strings.Contains(got.Body.String(), "sensitive-value") {
		t.Fatal(got.Code, got.Body.String())
	}
	obj, err := f.client.Resource(definitionGVR).Namespace("agentrally-demo").Get(context.Background(), "configured", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	stored, _, _ := unstructured.NestedSlice(obj.Object, "spec", "container", "env")
	encoded, _ := json.Marshal(stored)
	expected, _ := json.Marshal(env)
	if string(encoded) != string(expected) {
		t.Fatal("native env changed", string(encoded))
	}
	// The same contract carries edits; no secret values are substituted into it.
	spec["container"].(map[string]any)["image"] = "example/agent:v2"
	body, _ = json.Marshal(map[string]any{"resourceVersion": "30", "spec": spec})
	if got := f.request("PUT", nativeBase+"/definitions/definition", string(body), ""); got.Code != 200 || !strings.Contains(got.Body.String(), "secretKeyRef") || strings.Contains(got.Body.String(), "sensitive-value") {
		t.Fatal(got.Code, got.Body.String())
	}
}

func TestNativeSecretCreationIsWriteOnlyAndNamespaceBound(t *testing.T) {
	f := fixtureNative(t, false)
	secretGVR := schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
	value := "credential-only-for-this-test"
	body, _ := json.Marshal(api.SecretCreate{Name: "app-credentials", Data: map[string]string{"token": value, "other": "second-value"}})
	response := f.request("POST", nativeBase+"/secrets", string(body), "")
	if response.Code != 201 || strings.Contains(response.Body.String(), value) || strings.Contains(response.Body.String(), base64.StdEncoding.EncodeToString([]byte(value))) || strings.Contains(response.Body.String(), "\"data\"") || !strings.Contains(response.Body.String(), "token") {
		t.Fatal(response.Code, response.Body.String())
	}
	obj, err := f.client.Resource(secretGVR).Namespace("agentrally-demo").Get(context.Background(), "app-credentials", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _, _ := unstructured.NestedString(obj.Object, "data", "token")
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || string(decoded) != value {
		t.Fatal("Secret credential was not sent intact to Kubernetes")
	}
	if got := f.request("GET", nativeBase+"/secrets", "", ""); got.Code != 200 || strings.Contains(got.Body.String(), value) || strings.Contains(got.Body.String(), encoded) {
		t.Fatal("inventory leaked secret", got.Code, got.Body.String())
	}
	if got := f.request("POST", nativeBase+"/secrets", string(body), ""); got.Code != 409 || strings.Contains(got.Body.String(), value) {
		t.Fatal("existing Secret was overwritten or leaked", got.Code, got.Body.String())
	}
	registryValue := `{"auths":{"registry.example.com":{"username":"robot","password":"registry-only-password"}}}`
	registryBody, _ := json.Marshal(api.SecretCreate{Name: "registry-credentials", Type: "kubernetes.io/dockerconfigjson", Data: map[string]string{".dockerconfigjson": registryValue}})
	if got := f.request("POST", nativeBase+"/secrets", string(registryBody), ""); got.Code != 201 || strings.Contains(got.Body.String(), "registry-only-password") {
		t.Fatal("registry Secret was rejected or leaked", got.Code, got.Body.String())
	}
	registry, err := f.client.Resource(secretGVR).Namespace("agentrally-demo").Get(context.Background(), "registry-credentials", metav1.GetOptions{})
	if err != nil || registry.Object["type"] != "kubernetes.io/dockerconfigjson" {
		t.Fatal("registry Secret type was not preserved", err)
	}
	if got := f.request("POST", nativeBase+"/secrets", `{"name":"invalid-registry","type":"kubernetes.io/dockerconfigjson","data":{"token":"value"}}`, ""); got.Code != 422 {
		t.Fatal("invalid registry Secret accepted", got.Code)
	}
	for _, invalid := range []string{`{"name":"new","data":{}}`, `{"name":"bad name","data":{"token":"value"}}`, `{"name":"new","data":{"bad/key":"value"}}`} {
		got := f.request("POST", nativeBase+"/secrets", invalid, "")
		if got.Code != 400 && got.Code != 422 {
			t.Fatal("invalid Secret accepted", got.Code)
		}
	}
	foreign := strings.Replace(nativeBase, "east", "west", 1)
	if got := f.request("POST", foreign+"/secrets", string(body), ""); got.Code != 403 {
		t.Fatal("cross-cluster Secret write allowed", got.Code)
	}
	namespace, _ := f.client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}).Get(context.Background(), "agentrally-demo", metav1.GetOptions{})
	namespace.SetOwnerReferences(nil)
	_, err = f.client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}).Update(context.Background(), namespace, metav1.UpdateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.request("POST", nativeBase+"/secrets", string(body), ""); got.Code != 409 {
		t.Fatal("foreign namespace Secret write allowed", got.Code)
	}
}

func TestNativeSecretDeletionRequiresCreationRecordAndExactVersion(t *testing.T) {
	f := fixtureNative(t, true)
	ctx := context.Background()
	db := f.server.Store.Repository.(*metadata.Database)
	f.server.Connector = connector.New(db)
	path := nativeBase + "/secrets/model"
	secretGVR := schema.GroupVersionResource{Version: "v1", Resource: "secrets"}
	resources := f.client.Resource(secretGVR).Namespace("agentrally-demo")
	secret, err := resources.Get(ctx, "model", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	secret.SetResourceVersion("1")
	if _, err := resources.Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := f.request("DELETE", path, "", "1"); got.Code != 403 {
		t.Fatal("external Secret deletion was accepted", got.Code)
	}
	id, err := api.NewID()
	if err != nil {
		t.Fatal(err)
	}
	secret.SetAnnotations(map[string]string{"arally.io/connector-operation-id": id})
	secret.SetUID("secret-uid")
	if _, err := resources.Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := f.request("DELETE", path, "", "1"); got.Code != 403 {
		t.Fatal("forged creation marker was accepted", got.Code)
	}
	if err := db.CreateConnectorOperation(ctx, metadata.ConnectorOperation{ID: id, ClusterID: "west", Method: "POST", Resource: "secrets", Target: "agentrally-demo/model", State: "Responded"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateConnectorOperation(ctx, "west", id, "Responded", 201); err != nil {
		t.Fatal(err)
	}
	if got := f.request("DELETE", path, "", "1"); got.Code != 403 {
		t.Fatal("other cluster's creation record was accepted", got.Code)
	}
	// Move the marker to a correctly scoped, delivered creation record.
	ownedID, err := api.NewID()
	if err != nil {
		t.Fatal(err)
	}
	secret.SetAnnotations(map[string]string{"arally.io/connector-operation-id": ownedID})
	if _, err := resources.Update(ctx, secret, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateConnectorOperation(ctx, metadata.ConnectorOperation{ID: ownedID, ClusterID: "east", Method: "POST", Resource: "secrets", Target: "agentrally-demo/model", State: "Responded"}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateConnectorOperation(ctx, "east", ownedID, "Responded", 201); err != nil {
		t.Fatal(err)
	}
	if got := f.request("DELETE", path, "", ""); got.Code != 428 {
		t.Fatal("unguarded Secret deletion was accepted", got.Code)
	}
	if got := f.request("DELETE", path, "", "old"); got.Code != 409 {
		t.Fatal("stale Secret deletion was accepted", got.Code)
	}
	checked := false
	f.client.PrependReactor("delete", "secrets", func(action ktesting.Action) (bool, runtime.Object, error) {
		options := action.(ktesting.DeleteAction).GetDeleteOptions()
		if options.Preconditions == nil || options.Preconditions.UID == nil || *options.Preconditions.UID != "secret-uid" || options.Preconditions.ResourceVersion == nil || *options.Preconditions.ResourceVersion != "1" {
			t.Fatal("Secret deletion lost UID/resourceVersion preconditions", options)
		}
		checked = true
		return false, nil, nil
	})
	if got := f.request("DELETE", path, "", "1"); got.Code != 202 || !checked {
		t.Fatal("owned Secret deletion failed", got.Code)
	}
}

func TestDefinitionsAndInstancesHaveSeparateGroupScopedContracts(t *testing.T) {
	f := fixtureNative(t, false)
	ctx := context.Background()
	if got := f.request("GET", nativeBase+"/definitions", "", ""); got.Code != 200 || !strings.Contains(got.Body.String(), "AgentDefinition") {
		t.Fatal(got.Code, got.Body.String())
	}
	body := `{"name":"second","spec":{"agentGroupRef":{"name":"demo"},"definitionRef":{"name":"definition"},"operatingMode":"Suspended"}}`
	if got := f.request("POST", nativeBase+"/instances", body, ""); got.Code != 201 {
		t.Fatal(got.Code, got.Body.String())
	}
	obj, err := f.client.Resource(instanceGVR).Namespace("agentrally-demo").Get(ctx, "second", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if obj.GetKind() != "AgentInstance" {
		t.Fatal(obj.GetKind())
	}
	foreign := newResource("AgentDefinition", "foreign", "agentrally-demo", map[string]any{"agentGroupRef": map[string]any{"name": "other"}, "template": "generic", "container": map[string]any{"image": "image:v1"}})
	if _, err = f.client.Resource(definitionGVR).Namespace("agentrally-demo").Create(ctx, foreign, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	body = strings.Replace(body, `"definition"`, `"foreign"`, 1)
	if got := f.request("POST", nativeBase+"/instances", body, ""); got.Code != 409 {
		t.Fatal("cross-Group definition accepted", got.Code, got.Body.String())
	}
	if got := f.request("GET", nativeBase+"/definitions/foreign", "", ""); got.Code != 404 {
		t.Fatal("foreign definition exposed", got.Code)
	}
	if got := f.request("POST", nativeBase+"/instances", `{"name":"old","spec":{"agentGroupRef":{"name":"demo"},"template":"generic","runtime":{"image":"image:v1"}}}`, ""); got.Code != 422 {
		t.Fatal("removed inline definition accepted", got.Code)
	}
}

func TestPersistentGroupNamespaceRequiresPinnedUID(t *testing.T) {
	f := fixtureNative(t, true)
	ctx := context.Background()
	group, err := f.client.Resource(groupGVR).Get(ctx, "demo", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	group.Object["spec"].(map[string]any)["persistentWorkspaces"] = true
	nsResource := f.client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"})
	ns, err := nsResource.Get(ctx, "agentrally-demo", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	ns.SetOwnerReferences(nil)
	ns.SetUID("pinned-namespace")
	if _, err = nsResource.Update(ctx, ns, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"", "foreign", "pinned-namespace"} {
		group.Object["status"].(map[string]any)["namespaceUID"] = uid
		if _, err = f.client.Resource(groupGVR).Update(ctx, group, metav1.UpdateOptions{}); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/instances", "/secrets", "/pvcs"} {
			got := f.request("GET", nativeBase+path, "", "")
			if uid == "pinned-namespace" && got.Code != 200 {
				t.Fatalf("pinned persistent namespace rejected: %s %d", path, got.Code)
			}
			if uid != "pinned-namespace" && got.Code != 409 {
				t.Fatalf("unpinned namespace accessed: %s %d", path, got.Code)
			}
		}
	}
	ns.SetOwnerReferences([]metav1.OwnerReference{{APIVersion: "v1", Kind: "ConfigMap", Name: "foreign", UID: "foreign-owner"}})
	if _, err = nsResource.Update(ctx, ns, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := f.request("GET", nativeBase+"/secrets", "", ""); got.Code != 409 {
		t.Fatal("persistent namespace with an owner was accessed", got.Code)
	}
}

package e2b

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/clusters"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/nativeapp"
	"agentrally/orchestrator/internal/store"
	"agentrally/orchestrator/internal/testutil"
	"context"
	"encoding/json"
	"errors"
	"golang.org/x/crypto/bcrypt"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kt "k8s.io/client-go/testing"
)

func readyFixture(obj *unstructured.Unstructured) {
	prior, _, _ := unstructured.NestedMap(obj.Object, "status", "definition")
	conditions := []any{}
	for _, typ := range []string{"Ready", "Available", "ConfigurationApplied"} {
		conditions = append(conditions, map[string]any{"type": typ, "status": "True", "observedGeneration": obj.GetGeneration()})
	}
	obj.Object["status"] = map[string]any{"namespace": "agents-e2b", "conditions": conditions, "podName": "agent-pod", "podUID": "pod-uid", "desiredRevision": "revision", "appliedRevision": "revision"}
	if prior != nil {
		obj.Object["status"].(map[string]any)["definition"] = prior
	}
}
func fixture(t *testing.T, max int) (*Service, *metadata.Database, *dynamicfake.FakeDynamicClient, Access) {
	s, db, client, a, _ := fixtureConfig(t, max)
	return s, db, client, a
}
func fixtureConfig(t *testing.T, max int) (*Service, *metadata.Database, *dynamicfake.FakeDynamicClient, Access, metadata.Config) {
	t.Helper()
	ctx := context.Background()
	db, config := testutil.DatabaseConfig(t)
	var err error

	userID, _ := api.NewID()
	user := api.User{ID: userID, Username: "e2b-user"}
	passwordHash, _ := bcrypt.GenerateFromPassword([]byte("fixture-password"), bcrypt.MinCost)
	if err = db.CreateUser(ctx, metadata.User{Profile: user, PasswordHash: string(passwordHash)}); err != nil {
		t.Fatal(err)
	}
	group := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "arally.io/v1alpha1", "kind": "AgentGroup", "metadata": map[string]any{"name": "e2b", "uid": "group-uid", "generation": int64(1)}}}
	readyFixture(group)
	ns := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Namespace", "metadata": map[string]any{"name": "agents-e2b", "uid": "namespace-uid"}}}
	yes := true
	ns.SetOwnerReferences([]metav1.OwnerReference{{APIVersion: "arally.io/v1alpha1", Kind: "AgentGroup", Name: "e2b", UID: "group-uid", Controller: &yes}})
	client := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), map[schema.GroupVersionResource]string{nativeapp.Groups: "AgentGroupList", nativeapp.Instances: "AgentInstanceList", nativeapp.Definitions: "AgentDefinitionList", nativeapp.Namespaces: "NamespaceList"}, group, ns)
	client.PrependReactor("create", "agentdefinitions", func(action kt.Action) (bool, runtime.Object, error) {
		v := action.(kt.CreateAction).GetObject().(*unstructured.Unstructured)
		id, _ := api.NewID()
		v.SetUID(types.UID(id))
		v.SetResourceVersion("1")
		v.SetGeneration(1)
		readyFixture(v)
		v.Object["status"].(map[string]any)["currentRevision"] = strings.Repeat("a", 64)
		return false, nil, nil
	})
	client.PrependReactor("create", "agentinstances", func(action kt.Action) (bool, runtime.Object, error) {
		v := action.(kt.CreateAction).GetObject().(*unstructured.Unstructured)
		id, _ := api.NewID()
		v.SetUID(types.UID(id))
		v.SetResourceVersion("1")
		v.SetGeneration(1)
		readyFixture(v)
		rawDefinition, err := client.Tracker().Get(nativeapp.Definitions, v.GetNamespace(), v.GetName())
		if err != nil {
			return true, nil, err
		}
		definition := rawDefinition.(*unstructured.Unstructured)
		v.Object["status"].(map[string]any)["definition"] = map[string]any{"name": definition.GetName(), "uid": string(definition.GetUID()), "revision": strings.Repeat("a", 64)}
		return false, nil, nil
	})
	client.PrependReactor("update", "agentinstances", func(action kt.Action) (bool, runtime.Object, error) {
		v := action.(kt.UpdateAction).GetObject().(*unstructured.Unstructured)
		v.SetGeneration(v.GetGeneration() + 1)
		v.SetResourceVersion(v.GetResourceVersion() + "1")
		readyFixture(v)
		rawDefinition, err := client.Tracker().Get(nativeapp.Definitions, v.GetNamespace(), v.GetName())
		if err != nil {
			return true, nil, err
		}
		definition := rawDefinition.(*unstructured.Unstructured)
		v.Object["status"].(map[string]any)["definition"] = map[string]any{"name": definition.GetName(), "uid": string(definition.GetUID()), "revision": strings.Repeat("a", 64)}
		return false, nil, nil
	})
	if err = (&store.Store{Repository: db}).Init(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = (&store.Store{Repository: db}).EnsureGroup(ctx, "test", "e2b", "group-uid", userID); err != nil {
		t.Fatal(err)
	}
	reg := clusters.Registry{"test": &clusters.Cluster{Summary: api.Cluster{ID: "test"}, Client: client, Execution: fixtureExecution{}}}
	p := Profile{ID: "base-python-v1", Security: Security{Profile: "Restricted"}, Advertised: Advertised{1, 512, 1024}, Runtime: Runtime{Image: "example.test/runtime@sha256:" + strings.Repeat("a", 64), Command: []string{"/usr/local/bin/agentrally-envd"}, ReadinessProbe: &core.Probe{ProbeHandler: core.ProbeHandler{HTTPGet: &core.HTTPGetAction{Path: "/health"}}}}}
	p.Runtime.ReadinessProbe.HTTPGet.Port.IntVal = 49983
	p.Runtime.Resources.Requests = core.ResourceList{core.ResourceCPU: resource.MustParse("250m"), core.ResourceMemory: resource.MustParse("256Mi"), core.ResourceEphemeralStorage: resource.MustParse("128Mi")}
	p.Runtime.Resources.Limits = core.ResourceList{core.ResourceCPU: resource.MustParse("1"), core.ResourceMemory: resource.MustParse("512Mi"), core.ResourceEphemeralStorage: resource.MustParse("1Gi")}
	if err = p.Validate(); err != nil {
		t.Fatal(err)
	}
	svc, err := New(db, reg, map[string]Profile{p.ID: p}, "https://sdk.example.test", true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := svc.CreateBinding(ctx, api.E2BBindingCreate{Name: "test", ClusterID: "test", AgentGroupName: "e2b", AgentGroupUID: "group-uid", PrincipalUserID: userID, TemplateAliases: map[string]string{"base": p.ID}, Limits: api.E2BLimits{MaxSandboxes: max}})
	if err != nil {
		t.Fatal(err)
	}
	state := "Active"
	b, err = svc.UpdateBinding(ctx, b.ID, api.E2BBindingUpdate{Version: b.Version, State: &state})
	if err != nil {
		t.Fatal(err)
	}
	value, _, err := svc.IssueKey(ctx, b.ID, api.E2BKeyCreate{Name: "test"})
	if err != nil {
		t.Fatal(err)
	}
	access, err := svc.Authenticate(ctx, value)
	if err != nil {
		t.Fatal(err)
	}
	return svc, db, client, access, config
}
func status(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

func TestDisabledExecutionBlocksNewAccessAndPreservesRevocation(t *testing.T) {
	s, db, client, a := fixture(t, 3)
	s.Enabled = false
	ctx := context.Background()
	client.ClearActions()
	if _, err := s.CreateBinding(ctx, api.E2BBindingCreate{}); status(err) != 503 {
		t.Fatalf("disabled execution admitted binding creation: %v", err)
	}
	active := "Active"
	if _, err := s.UpdateBinding(ctx, a.Binding.ID, api.E2BBindingUpdate{Version: a.Binding.Version, State: &active}); status(err) != 503 {
		t.Fatalf("disabled execution admitted activation: %v", err)
	}
	if _, _, err := s.IssueKey(ctx, a.Binding.ID, api.E2BKeyCreate{Name: "new"}); status(err) != 503 {
		t.Fatalf("disabled execution issued a credential: %v", err)
	}
	if len(client.Actions()) != 0 {
		t.Fatal("disabled admission reached the managed cluster")
	}
	if err := s.RevokeKey(ctx, a.Binding.ID, a.Key.ID); err != nil {
		t.Fatal("existing credential could not be revoked", err)
	}
	keys, err := db.E2BKeys(ctx, a.Binding.ID)
	if err != nil || len(keys) != 1 || keys[0].RevokedAt == nil {
		t.Fatal("disabled execution lost existing credential metadata", err)
	}
}

func TestEnabledCompatibilityRequiresExecutionAccess(t *testing.T) {
	s, db, _, _ := fixture(t, 3)
	s.Native.Clusters["test"].Execution = nil
	if _, err := New(db, s.Native.Clusters, s.Profiles, "https://sdk.example", true); err == nil || !strings.Contains(err.Error(), "execution access") {
		t.Fatalf("missing execution access was not explained: %v", err)
	}
}
func TestLifecycleScopeRotationAndIdempotency(t *testing.T) {
	s, db, _, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base", EnvVars: map[string]string{"PRIVATE_INPUT": "never-store-this-value"}}, "same-operation")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.DataAccess(ctx, box.EnvdAccessToken, box.SandboxID, "49983"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.DataAccess(ctx, box.EnvdAccessToken, "another-id", "49983"); status(err) != 401 {
		t.Fatalf("foreign route accepted: %v", err)
	}
	same, err := s.Create(ctx, a, CreateRequest{TemplateID: "base", EnvVars: map[string]string{"PRIVATE_INPUT": "never-store-this-value"}}, "same-operation")
	if err != nil || same.SandboxID != box.SandboxID || same.EnvdAccessToken == box.EnvdAccessToken {
		t.Fatalf("idempotency: %+v %v", same, err)
	}
	if _, err = s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "same-operation"); status(err) != 409 {
		t.Fatalf("changed request: %v", err)
	}
	if _, err = s.Create(ctx, a, CreateRequest{TemplateID: "base"}, ""); status(err) != 429 {
		t.Fatalf("shared slots: %v", err)
	}
	alias, _ := db.E2BSandbox(ctx, box.SandboxID)
	raw, _ := json.Marshal(alias)
	if strings.Contains(string(raw), "never-store-this-value") {
		t.Fatal("caller environment persisted")
	}
	rotated, key, err := s.IssueKey(ctx, a.Binding.ID, api.E2BKeyCreate{Name: "rotated"})
	if err != nil {
		t.Fatal(err)
	}
	newAccess, err := s.Authenticate(ctx, rotated)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RevokeKey(ctx, a.Binding.ID, a.Key.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.DataAccess(ctx, box.EnvdAccessToken, box.SandboxID, "49983"); status(err) != 401 {
		t.Fatalf("revoked grant: %v", err)
	}
	if key.ID == a.Key.ID {
		t.Fatal("key reused")
	}
	connected, err := s.Connect(ctx, newAccess, box.SandboxID, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.DataAccess(ctx, connected.EnvdAccessToken, box.SandboxID, "49983"); err != nil {
		t.Fatal(err)
	}
	if err = s.Kill(ctx, newAccess, box.SandboxID); err != nil {
		t.Fatal(err)
	}
	if err = s.Kill(ctx, newAccess, box.SandboxID); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileOne(ctx, box.SandboxID); err != nil {
		t.Fatal(err)
	}
	alias, _ = db.E2BSandbox(ctx, box.SandboxID)
	if alias.State != "Deleted" {
		t.Fatal(alias.State)
	}
	if _, _, err = s.DataAccess(ctx, connected.EnvdAccessToken, box.SandboxID, "49983"); status(err) != 404 {
		t.Fatalf("deleted execution accepted: %v", err)
	}
}
func TestConcurrentBindingAdmissionAcrossReplicas(t *testing.T) {
	s, db, _, a := fixture(t, 2)
	other := *s
	other.ReplicaID = "other-replica"
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			svc := s
			if i%2 == 1 {
				svc = &other
			}
			_, err := svc.Create(context.Background(), a, CreateRequest{TemplateID: "base"}, "")
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	success := 0
	for err := range errs {
		if err == nil {
			success++
		} else if status(err) != 429 && status(err) != 409 {
			t.Fatalf("%v: %v", err, errors.Unwrap(err))
		}
	}
	if success != 2 {
		t.Fatalf("successful creates=%d", success)
	}
	all, _ := db.E2BSandboxes(context.Background(), a.Binding.ID)
	if len(all) != 2 {
		t.Fatalf("reserved %d slots", len(all))
	}
}
func TestUnsupportedRequestsHaveNoNativeSideEffects(t *testing.T) {
	s, db, client, a := fixture(t, 2)
	before := len(client.Actions())
	for _, in := range []CreateRequest{{TemplateID: "base", AutoPause: true}, {TemplateID: "base", Network: map[string]json.RawMessage{"deny": json.RawMessage(`true`)}}, {TemplateID: "base", AllowInternetAccess: new(bool)}} {
		if _, err := s.Create(context.Background(), a, in, ""); status(err) != 501 {
			t.Fatal(err)
		}
	}
	if len(client.Actions()) != before {
		t.Fatal("unsupported create reached Kubernetes")
	}
	all, _ := db.E2BSandboxes(context.Background(), "")
	if len(all) != 0 {
		t.Fatal("unsupported create reserved a slot")
	}
}
func TestCleanupSurvivesDisabledUserAndRevokedKey(t *testing.T) {
	s, db, _, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	u, err := db.User(ctx, "e2b-user")
	if err != nil {
		t.Fatal(err)
	}
	u.Profile.Disabled = true
	if err = db.UpdateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	if err = s.RevokeKey(ctx, a.Binding.ID, a.Key.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.markDeleting(ctx, box.SandboxID, "test"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err = s.reconcileOne(ctx, box.SandboxID); err != nil {
			t.Fatal(err)
		}
	}
	v, _ := db.E2BSandbox(ctx, box.SandboxID)
	if v.State != "Deleted" {
		t.Fatalf("cleanup stranded: %s", v.State)
	}
}
func TestTimeoutExpiryCannotResurrect(t *testing.T) {
	s, db, _, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetTimeout(ctx, a, box.SandboxID, 60); err != nil {
		t.Fatal(err)
	}
	v, _ := db.E2BSandbox(ctx, box.SandboxID)
	v.Deadline = time.Now().Add(-time.Second)
	if err = db.SaveE2BSandbox(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err = s.SetTimeout(ctx, a, box.SandboxID, 300); status(err) != 404 {
		t.Fatalf("expired timeout accepted: %v", err)
	}
	if err = s.Kill(ctx, a, box.SandboxID); err != nil {
		t.Fatal(err)
	}
}

func TestSDKHealthUsesAuthorizedExecution(t *testing.T) {
	s, _, _, a := fixture(t, 1)
	box, err := s.Create(context.Background(), a, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "https://sdk.example.test/health", nil)
	r.Header.Set("X-Access-Token", box.EnvdAccessToken)
	r.Header.Set("E2b-Sandbox-Id", box.SandboxID)
	r.Header.Set("E2b-Sandbox-Port", "49983")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatalf("SDK health proxy: %d %s", w.Code, w.Body.String())
	}
}

func TestUnknownCreateRetainsSlotUntilPositiveCleanup(t *testing.T) {
	s, db, client, a := fixture(t, 1)
	ctx := context.Background()
	client.PrependReactor("create", "agentinstances", func(kt.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewTimeoutError("synthetic ambiguous create", 1)
	})
	if _, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, ""); status(err) != 504 {
		t.Fatalf("ambiguous create: %v", err)
	}
	all, err := db.E2BSandboxes(ctx, a.Binding.ID)
	if err != nil || len(all) != 1 {
		t.Fatal(err)
	}
	v := all[0]
	if err = s.reconcileOne(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	current, _ := db.E2BSandbox(ctx, v.ID)
	if current.State != "Deleting" {
		t.Fatal("a single 404 released an ambiguous slot")
	}
	if _, err = s.Create(ctx, a, CreateRequest{TemplateID: "base"}, ""); status(err) != 429 {
		t.Fatalf("ambiguous slot reused: %v", err)
	}
	obj := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "arally.io/v1alpha1", "kind": "AgentInstance", "spec": nativeSpec(&v)}}
	obj.SetName(v.ID)
	obj.SetNamespace(v.Namespace)
	obj.SetUID("late-owned-uid")
	obj.SetResourceVersion("1")
	obj.SetAnnotations(annotations(&v))
	if err = client.Tracker().Add(obj); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileOne(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	current, _ = db.E2BSandbox(ctx, v.ID)
	if current.ClaimUID != "late-owned-uid" {
		t.Fatal("positive cleanup identity was lost")
	}
	if err = s.reconcileOne(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	current, _ = db.E2BSandbox(ctx, v.ID)
	if current.State != "Deleted" {
		t.Fatal("confirmed cleanup did not release slot")
	}
}
func TestRestoredCredentialsAreRevokedAndBindingsDisabled(t *testing.T) {
	s, db, _, a := fixture(t, 1)
	ctx := context.Background()
	value, key, err := s.IssueKey(ctx, a.Binding.ID, api.E2BKeyCreate{Name: "backup-key"})
	if err != nil {
		t.Fatal(err)
	}
	access, err := s.Authenticate(ctx, value)
	if err != nil {
		t.Fatal(err)
	}
	box, err := s.Create(ctx, access, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := metadata.Export(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RevokeKey(ctx, a.Binding.ID, key.ID); err != nil {
		t.Fatal(err)
	}
	restored := testutil.Database(t)
	if err = metadata.Import(ctx, restored, snapshot); err != nil {
		t.Fatal(err)
	}
	replacement, err := New(restored, s.Native.Clusters, s.Profiles, s.PublicURL.String(), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = replacement.Authenticate(ctx, value); status(err) != 401 {
		t.Fatalf("backup resurrected a key: %v", err)
	}
	if _, _, err = replacement.DataAccess(ctx, box.EnvdAccessToken, box.SandboxID, "49983"); status(err) != 401 {
		t.Fatalf("backup resurrected a grant: %v", err)
	}
	b, _ := restored.E2BBinding(ctx, a.Binding.ID)
	if b.State != "Disabled" {
		t.Fatal("restore reopened admission")
	}
}

func finishCleanup(t *testing.T, s *Service, id string) {
	t.Helper()
	for i := 0; i < 5; i++ {
		if err := s.reconcileOne(context.Background(), id); err != nil {
			t.Fatal(err)
		}
		v, err := s.Repository.E2BSandbox(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if v.Terminal() {
			return
		}
	}
	t.Fatal("owned Definition and Instance cleanup did not finish")
}

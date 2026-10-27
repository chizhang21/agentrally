package e2b

import (
	"agentrally/orchestrator/internal/nativeapp"
	"context"
	"errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	kt "k8s.io/client-go/testing"
	"testing"
	"time"
)

func TestSDKUsesPublishedDefinitionAndCleansBothExactIdentities(t *testing.T) {
	s, db, client, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base", EnvVars: map[string]string{"GREETING": "$(whoami)"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := db.E2BSandbox(ctx, box.SandboxID)
	definition, err := client.Resource(nativeapp.Definitions).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	instance, err := client.Resource(nativeapp.Instances).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if definition.GetKind() != "AgentDefinition" || string(definition.GetUID()) != v.DefinitionUID || len(v.DefinitionRevision) != 64 {
		t.Fatal("definition identity not recorded")
	}
	if _, ok, _ := unstructured.NestedFieldNoCopy(instance.Object, "spec", "container"); ok {
		t.Fatal("container config leaked into instance")
	}
	if revision, _, _ := unstructured.NestedString(instance.Object, "spec", "revision"); revision != v.DefinitionRevision {
		t.Fatal("revision not pinned")
	}
	env, _, _ := unstructured.NestedSlice(definition.Object, "spec", "container", "env")
	found := false
	for _, raw := range env {
		e := raw.(map[string]any)
		if e["name"] == "GREETING" {
			found = e["value"] == "$$(whoami)"
		}
	}
	if !found {
		t.Fatal("SDK env not safely stored in its Definition")
	}
	if err = s.Kill(ctx, a, v.ID); err != nil {
		t.Fatal(err)
	}
	finishCleanup(t, s, v.ID)
	defs, err := client.Resource(nativeapp.Definitions).Namespace(v.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil || len(defs.Items) != 0 {
		t.Fatal("Definition leaked", err)
	}
}
func TestDefinitionOutageDoesNotDeleteLiveSDKExecution(t *testing.T) {
	s, db, client, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	client.PrependReactor("get", "agentdefinitions", func(kt.Action) (bool, runtime.Object, error) { return true, nil, errors.New("temporary API outage") })
	v, _ := db.E2BSandbox(ctx, box.SandboxID)
	v.LeaseUntil = time.Time{}
	if err = db.SaveE2BSandbox(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileOne(ctx, v.ID); err == nil {
		t.Fatal("outage hidden")
	}
	v, _ = db.E2BSandbox(ctx, v.ID)
	if v.State != "Ready" {
		t.Fatal("read outage destroyed execution", v.State)
	}
}
func TestCleanupNeverDeletesDefinitionWithReusedName(t *testing.T) {
	s, db, client, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := db.E2BSandbox(ctx, box.SandboxID)
	definition, err := client.Resource(nativeapp.Definitions).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	definition.SetUID("replacement-definition")
	if err = client.Tracker().Update(nativeapp.Definitions, definition, v.Namespace); err != nil {
		t.Fatal(err)
	}
	if err = s.markDeleting(ctx, v.ID, "test"); err != nil {
		t.Fatal(err)
	}
	finishCleanup(t, s, v.ID)
	remaining, err := client.Resource(nativeapp.Definitions).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
	if err != nil || remaining.GetUID() != "replacement-definition" {
		t.Fatal("replacement deleted", err)
	}
}

func TestLegacyKindCleanupCannotTouchSameNamedNewInstance(t *testing.T) {
	s, db, client, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := db.E2BSandbox(ctx, box.SandboxID)
	legacy := *v
	legacy.NativeKind = ""
	legacy.DefinitionUID = ""
	legacy.DefinitionRevision = ""
	result, err := s.Native.CleanupOwnedInstance(ctx, legacy)
	if err != nil || !result.Absent {
		t.Fatal(result, err)
	}
	if _, err = client.Resource(nativeapp.Instances).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{}); err != nil {
		t.Fatal("legacy cleanup touched new Instance", err)
	}
	if _, err = client.Resource(nativeapp.Definitions).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{}); err != nil {
		t.Fatal("legacy cleanup touched new Definition", err)
	}
}

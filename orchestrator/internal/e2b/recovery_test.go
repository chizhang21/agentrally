package e2b

import (
	"agentrally/orchestrator/internal/nativeapp"
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	kt "k8s.io/client-go/testing"
)

func TestRecoveryAndCleanupWithoutExecutionTransport(t *testing.T) {
	s, db, client, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	before, err := db.E2BSandbox(ctx, box.SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	s.Enabled = false
	s.Native.Clusters["test"].Execution = nil
	s.Reconcile(ctx)
	after, err := db.E2BSandbox(ctx, box.SandboxID)
	if err != nil || after.State != "Ready" || after.PodUID != before.PodUID || after.ContainerID != before.ContainerID {
		t.Fatal("removing execution access changed an accepted execution", err)
	}
	if _, err = client.Resource(nativeapp.Instances).Namespace(before.Namespace).Get(ctx, before.ID, metav1.GetOptions{}); err != nil {
		t.Fatal("removing execution access deleted the native instance", err)
	}
	if err = s.markDeleting(ctx, box.SandboxID, "test_cleanup"); err != nil {
		t.Fatal(err)
	}
	finishCleanup(t, s, box.SandboxID)
	final, err := db.E2BSandbox(ctx, box.SandboxID)
	if err != nil || !final.Terminal() {
		t.Fatal("owned cleanup required an execution transport", err)
	}
}

func TestAcceptedDeadlineSurvivesReadinessTimeout(t *testing.T) {
	s, db, client, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	client.PrependReactor("update", "agentinstances", func(action kt.Action) (bool, runtime.Object, error) {
		obj := action.(kt.UpdateAction).GetObject().(*unstructured.Unstructured)
		obj.SetGeneration(obj.GetGeneration() + 1)
		obj.SetResourceVersion("pending-generation")
		err := client.Tracker().Update(nativeapp.Instances, obj, obj.GetNamespace())
		return true, obj, err
	})
	bounded, stop := context.WithTimeout(ctx, 80*time.Millisecond)
	err = s.SetTimeout(bounded, a, box.SandboxID, 600)
	stop()
	if status(err) != 504 {
		t.Fatalf("stale readiness acknowledged: %v", err)
	}
	v, err := db.E2BSandbox(ctx, box.SandboxID)
	if err != nil || v.State != "Ready" || v.PendingDeadline == nil || !v.Deadline.Equal(*v.PendingDeadline) {
		t.Fatalf("accepted deadline lost: %+v %v", v, err)
	}
	claim, err := client.Resource(nativeapp.Instances).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	readyFixture(claim)
	if err = client.Tracker().Update(nativeapp.Instances, claim, v.Namespace); err != nil {
		t.Fatal(err)
	}
	v.LeaseUntil = time.Time{}
	if err = db.SaveE2BSandbox(ctx, v); err != nil {
		t.Fatal(err)
	}
	if err = s.reconcileOne(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	recovered, _ := db.E2BSandbox(ctx, v.ID)
	if recovered.PendingDeadline != nil || recovered.State != "Ready" || recovered.PodUID != v.PodUID || recovered.ContainerID != v.ContainerID {
		t.Fatalf("pending update did not recover same execution: %+v", recovered)
	}
}

func TestCleanupNeverDeletesSameNameClaimReplacement(t *testing.T) {
	s, db, client, a := fixture(t, 1)
	ctx := context.Background()
	box, err := s.Create(ctx, a, CreateRequest{TemplateID: "base"}, "")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := db.E2BSandbox(ctx, box.SandboxID)
	claim, err := client.Resource(nativeapp.Instances).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	claim.SetUID("replacement-uid")
	if err = client.Tracker().Update(nativeapp.Instances, claim, v.Namespace); err != nil {
		t.Fatal(err)
	}
	if err = s.Kill(ctx, a, v.ID); err != nil {
		t.Fatal(err)
	}
	remaining, err := client.Resource(nativeapp.Instances).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
	if err != nil || remaining.GetUID() != "replacement-uid" {
		t.Fatal("cleanup deleted replacement", err)
	}
	finishCleanup(t, s, v.ID)
	v, _ = db.E2BSandbox(ctx, v.ID)
	if !v.Terminal() {
		t.Fatalf("original UID slot was not released: %s", v.State)
	}
}

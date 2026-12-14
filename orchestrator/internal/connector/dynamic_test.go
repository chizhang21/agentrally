package connector

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

func TestDynamicClientUsesVerifiedScopeAndMetadataOnlyReferences(t *testing.T) {
	b := testBroker(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bearer, _, err := b.IssueToken(ctx, "east", "primary")
	if err != nil {
		t.Fatal(err)
	}
	seen := make(chan Request, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			req, err := b.Poll(ctx, "east", bearer)
			if err != nil || req == nil {
				continue
			}
			seen <- *req
			body := `{}`
			status := 200
			switch {
			case req.Resource == "agentgroups" && req.Name == "":
				body = `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadataList","items":[{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"name":"demo","uid":"group-uid"}}]}`
			case req.Resource == "agentgroups":
				body = `{"apiVersion":"arally.io/v1alpha1","kind":"AgentGroup","metadata":{"name":"demo","uid":"group-uid"},"status":{"namespace":"agentrally-demo"}}`
			case req.Resource == "namespaces":
				body = `{"metadata":{"name":"agentrally-demo","uid":"namespace-uid"},"group":{"groupName":"demo","groupUID":"group-uid","namespaceUID":"namespace-uid"}}`
			case req.Resource == "secrets" && req.Method == "POST":
				status = 201
				body = `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"name":"provider","namespace":"agentrally-demo","uid":"secret-uid","resourceVersion":"42","annotations":{"arally.io/connector-operation-id":"` + req.ID + `"}}}`
			case req.Resource == "secrets" && req.Method == "DELETE":
				status = 202
				body = `{"apiVersion":"v1","kind":"Status","status":"Success","code":202}`
			case req.Resource == "secrets" && req.Name == "malformed":
				body = `{"apiVersion":"v1","kind":"Secret","metadata":{"name":"malformed"},"data":{"token":"c2Vuc2l0aXZl"}}`
			case req.Resource == "secrets" && req.Name != "":
				body = `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"name":"provider","namespace":"agentrally-demo","uid":"secret-uid","resourceVersion":"42"}}`
			case req.Resource == "secrets":
				body = `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadataList","items":[{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"name":"provider","namespace":"agentrally-demo","uid":"secret-uid","resourceVersion":"42"}}]}`
			}
			_ = b.Acknowledge(ctx, "east", Response{ID: req.ID, Status: status, Body: json.RawMessage(body)})
		}
	}()
	deadline := time.After(time.Second)
	for !b.Online("east") {
		select {
		case <-deadline:
			t.Fatal("worker did not poll")
		case <-time.After(time.Millisecond):
		}
	}
	client := &DynamicClient{Broker: b, ClusterID: "east"}
	namespace, err := client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}).Get(ctx, "agentrally-demo", metav1.GetOptions{})
	if err != nil || namespace.GetName() != "agentrally-demo" || namespace.GetUID() != "namespace-uid" || namespace.Object["group"] == nil {
		t.Fatal("Operator Namespace identity projection was not decoded", err)
	}
	resource := client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).Namespace("agentrally-demo")
	secret := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret", "type": "Opaque", "data": map[string]any{"token": "c2Vuc2l0aXZl"}}}
	secret.SetName("provider")
	secret.SetNamespace("agentrally-demo")
	created, err := resource.Create(ctx, secret, metav1.CreateOptions{})
	if err != nil || created.GetKind() != "PartialObjectMetadata" || created.Object["data"] != nil {
		t.Fatal("Secret creation did not return metadata only", err)
	}
	list, err := resource.List(ctx, metav1.ListOptions{})
	if err != nil || len(list.Items) != 1 || list.Items[0].Object["data"] != nil {
		t.Fatal("Secret list did not return metadata only", err)
	}
	if _, err := resource.Get(ctx, "malformed", metav1.GetOptions{}); err == nil || !strings.Contains(err.Error(), "non-metadata") {
		t.Fatal("full Secret response was accepted", err)
	}
	uid, rv := types.UID("secret-uid"), "42"
	if err := resource.Delete(ctx, "provider", metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &rv}}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).List(ctx, metav1.ListOptions{}); !errors.Is(err, ErrUnsupported) {
		t.Fatal("unscoped Secret inventory accepted", err)
	}
	cancel()
	<-done
	close(seen)
	for req := range seen {
		if req.Resource != "secrets" {
			continue
		}
		if req.Scope == nil || req.Scope.GroupName != "demo" || req.Scope.GroupUID != "group-uid" || req.Scope.NamespaceUID != "namespace-uid" || req.Namespace != "agentrally-demo" {
			t.Fatal("namespaced request lacked exact verified identity", req)
		}
		if req.Method == "DELETE" {
			var options metav1.DeleteOptions
			if err := json.Unmarshal(req.Body, &options); err != nil || options.Preconditions == nil || options.Preconditions.UID == nil || *options.Preconditions.UID != uid || options.Preconditions.ResourceVersion == nil || *options.Preconditions.ResourceVersion != rv {
				t.Fatal("delete lost UID/resourceVersion preconditions", err)
			}
		}
	}
}

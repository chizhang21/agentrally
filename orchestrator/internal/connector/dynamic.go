package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/dynamic"
)

var ErrUnsupported = errors.New("operation is not supported by Operator Connector")

type DynamicClient struct {
	Broker    *Broker
	ClusterID string
}

var _ dynamic.Interface = (*DynamicClient)(nil)

func (c *DynamicClient) Resource(gvr schema.GroupVersionResource) dynamic.NamespaceableResourceInterface {
	return resourceClient{client: c, resource: gvr.Resource}
}

type resourceClient struct {
	client   *DynamicClient
	resource string
	ns       string
}

var _ dynamic.NamespaceableResourceInterface = resourceClient{}

func (r resourceClient) Namespace(ns string) dynamic.ResourceInterface { r.ns = ns; return r }

func (c *DynamicClient) request(ctx context.Context, req Request) (json.RawMessage, error) {
	response, err := c.Broker.Execute(ctx, c.ClusterID, req)
	if err != nil {
		return nil, err
	}
	if response.Status < 200 || response.Status >= 300 {
		var status metav1.Status
		if json.Unmarshal(response.Body, &status) == nil && status.Kind == "Status" {
			return nil, &apierrors.StatusError{ErrStatus: status}
		}
		return nil, fmt.Errorf("Operator Connector returned status %d", response.Status)
	}
	return response.Body, nil
}

func (c *DynamicClient) groupMetadata(ctx context.Context) ([]unstructured.Unstructured, error) {
	out := []unstructured.Unstructured{}
	continuation := ""
	for {
		body, err := c.request(ctx, Request{Method: http.MethodGet, Resource: "agentgroups", Limit: 500, Continue: continuation})
		if err != nil {
			return nil, err
		}
		var page unstructured.UnstructuredList
		if err := json.Unmarshal(body, &page); err != nil || page.GetAPIVersion() != "meta.k8s.io/v1" || page.GetKind() != "PartialObjectMetadataList" {
			return nil, errors.New("invalid AgentGroup metadata response")
		}
		out = append(out, page.Items...)
		continuation = page.GetContinue()
		if continuation == "" {
			return out, nil
		}
	}
}

func (c *DynamicClient) group(ctx context.Context, name string) (*unstructured.Unstructured, error) {
	metadata, err := c.groupMetadata(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range metadata {
		if item.GetName() == name {
			return c.groupByUID(ctx, item)
		}
	}
	return nil, apierrors.NewNotFound(schema.GroupResource{Group: "arally.io", Resource: "agentgroups"}, name)
}

func (c *DynamicClient) groupByUID(ctx context.Context, item unstructured.Unstructured) (*unstructured.Unstructured, error) {
	body, err := c.request(ctx, Request{Method: http.MethodGet, Resource: "agentgroups", Name: item.GetName(),
		Scope: &Scope{GroupName: item.GetName(), GroupUID: string(item.GetUID())}})
	if err != nil {
		return nil, err
	}
	var object unstructured.Unstructured
	if err := json.Unmarshal(body, &object); err != nil || object.GetUID() != item.GetUID() {
		return nil, errors.New("AgentGroup identity changed")
	}
	return &object, nil
}

func (c *DynamicClient) groupForNamespace(ctx context.Context, namespace string) (*unstructured.Unstructured, error) {
	items, err := c.groupMetadata(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		group, err := c.groupByUID(ctx, item)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		ns, _, _ := unstructured.NestedString(group.Object, "status", "namespace")
		if ns == namespace {
			return group, nil
		}
	}
	return nil, apierrors.NewNotFound(schema.GroupResource{Resource: "namespaces"}, namespace)
}

func (c *DynamicClient) namespaceScope(ctx context.Context, group *unstructured.Unstructured) (*Scope, string, error) {
	ns, _, _ := unstructured.NestedString(group.Object, "status", "namespace")
	if ns == "" {
		return nil, "", apierrors.NewNotFound(schema.GroupResource{Resource: "namespaces"}, group.GetName())
	}
	scope := &Scope{GroupName: group.GetName(), GroupUID: string(group.GetUID())}
	body, err := c.request(ctx, Request{Method: http.MethodGet, Resource: "namespaces", Name: ns, Scope: scope})
	if err != nil {
		return nil, "", err
	}
	var result struct {
		Metadata struct{ Name, UID string } `json:"metadata"`
		Group    Scope                      `json:"group"`
	}
	if json.Unmarshal(body, &result) != nil || result.Metadata.Name != ns || result.Metadata.UID == "" || result.Group.GroupUID != scope.GroupUID || result.Group.GroupName != scope.GroupName || result.Group.NamespaceUID != result.Metadata.UID {
		return nil, "", errors.New("invalid Namespace identity response")
	}
	scope.NamespaceUID = result.Metadata.UID
	return scope, ns, nil
}

func (r resourceClient) scoped(ctx context.Context, method, name string, object *unstructured.Unstructured) (Request, error) {
	req := Request{Method: method, Resource: r.resource, Namespace: r.ns, Name: name}
	switch r.resource {
	case "capabilitydiscoveries", "connectorcapabilities":
		if r.ns != "" || method != http.MethodGet {
			return req, ErrUnsupported
		}
	case "agentgroups":
		if r.ns != "" {
			return req, ErrUnsupported
		}
		if method == http.MethodGet && name == "" {
			return req, nil
		}
		if method == http.MethodPost {
			if object == nil || object.GetName() == "" {
				return req, ErrUnsupported
			}
			req.Scope = &Scope{GroupName: object.GetName()}
			return req, nil
		}
		group, err := r.client.group(ctx, name)
		if err != nil {
			return req, err
		}
		req.Scope = &Scope{GroupName: name, GroupUID: string(group.GetUID())}
	case "namespaces":
		if method != http.MethodGet || name == "" || r.ns != "" {
			return req, ErrUnsupported
		}
		group, err := r.client.groupForNamespace(ctx, name)
		if err != nil {
			return req, err
		}
		req.Scope = &Scope{GroupName: group.GetName(), GroupUID: string(group.GetUID())}
	case "agentdefinitions", "agentinstances", "secrets", "configmaps", "persistentvolumeclaims":
		if r.ns == "" {
			return req, ErrUnsupported
		}
		group, err := r.client.groupForNamespace(ctx, r.ns)
		if err != nil {
			return req, err
		}
		scope, namespace, err := r.client.namespaceScope(ctx, group)
		if err != nil {
			return req, err
		}
		if namespace != r.ns {
			return req, errors.New("Namespace identity changed")
		}
		req.Scope = scope
	default:
		return req, ErrUnsupported
	}
	return req, nil
}

func (r resourceClient) send(ctx context.Context, method, name string, obj *unstructured.Unstructured, body any, limit int64, continuation string) (json.RawMessage, error) {
	req, err := r.scoped(ctx, method, name, obj)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Body, err = json.Marshal(body)
		if err != nil {
			return nil, err
		}
	}
	req.Limit, req.Continue = limit, continuation
	return r.client.request(ctx, req)
}

func (r resourceClient) Create(ctx context.Context, obj *unstructured.Unstructured, _ metav1.CreateOptions, subresources ...string) (*unstructured.Unstructured, error) {
	if len(subresources) != 0 {
		return nil, ErrUnsupported
	}
	body, err := r.send(ctx, http.MethodPost, "", obj, obj, 0, "")
	created, err := decodeObject(body, err)
	if err == nil && metadataOnly(r.resource) {
		err = validateMetadataObject(created)
	}
	return created, err
}
func (r resourceClient) Update(ctx context.Context, obj *unstructured.Unstructured, _ metav1.UpdateOptions, subresources ...string) (*unstructured.Unstructured, error) {
	if len(subresources) != 0 {
		return nil, ErrUnsupported
	}
	body, err := r.send(ctx, http.MethodPut, obj.GetName(), obj, obj, 0, "")
	return decodeObject(body, err)
}
func (r resourceClient) UpdateStatus(context.Context, *unstructured.Unstructured, metav1.UpdateOptions) (*unstructured.Unstructured, error) {
	return nil, ErrUnsupported
}
func (r resourceClient) Delete(ctx context.Context, name string, options metav1.DeleteOptions, subresources ...string) error {
	if len(subresources) != 0 {
		return ErrUnsupported
	}
	_, err := r.send(ctx, http.MethodDelete, name, nil, options, 0, "")
	return err
}
func (r resourceClient) DeleteCollection(context.Context, metav1.DeleteOptions, metav1.ListOptions) error {
	return ErrUnsupported
}
func (r resourceClient) Get(ctx context.Context, name string, _ metav1.GetOptions, subresources ...string) (*unstructured.Unstructured, error) {
	if len(subresources) != 0 {
		return nil, ErrUnsupported
	}
	body, err := r.send(ctx, http.MethodGet, name, nil, nil, 0, "")
	if r.resource == "namespaces" {
		return decodeNamespaceProjection(body, err)
	}
	obj, err := decodeObject(body, err)
	if err == nil && metadataOnly(r.resource) {
		err = validateMetadataObject(obj)
	}
	return obj, err
}

func decodeNamespaceProjection(body json.RawMessage, err error) (*unstructured.Unstructured, error) {
	if err != nil {
		return nil, err
	}
	var projection struct {
		Metadata struct {
			Name              string       `json:"name"`
			UID               string       `json:"uid"`
			ResourceVersion   string       `json:"resourceVersion"`
			DeletionTimestamp *metav1.Time `json:"deletionTimestamp"`
		} `json:"metadata"`
		Group Scope `json:"group"`
	}
	if json.Unmarshal(body, &projection) != nil || projection.Metadata.Name == "" || projection.Metadata.UID == "" || projection.Group.GroupName == "" || projection.Group.GroupUID == "" || projection.Group.NamespaceUID != projection.Metadata.UID {
		return nil, errors.New("invalid Namespace identity response")
	}
	metadata := map[string]any{"name": projection.Metadata.Name, "uid": projection.Metadata.UID, "resourceVersion": projection.Metadata.ResourceVersion}
	if projection.Metadata.DeletionTimestamp != nil {
		metadata["deletionTimestamp"] = projection.Metadata.DeletionTimestamp.Format(time.RFC3339)
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"metadata": metadata,
		"group":    map[string]any{"groupName": projection.Group.GroupName, "groupUID": projection.Group.GroupUID, "namespaceUID": projection.Group.NamespaceUID},
	}}, nil
}
func (r resourceClient) List(ctx context.Context, opts metav1.ListOptions) (*unstructured.UnstructuredList, error) {
	if opts.LabelSelector != "" || opts.FieldSelector != "" || opts.ResourceVersion != "" || opts.Watch {
		return nil, ErrUnsupported
	}
	if r.resource == "agentgroups" {
		items, err := r.client.groupMetadata(ctx)
		if err != nil {
			return nil, err
		}
		out := &unstructured.UnstructuredList{Items: []unstructured.Unstructured{}}
		out.SetAPIVersion("arally.io/v1alpha1")
		out.SetKind("AgentGroupList")
		for _, item := range items {
			group, err := r.client.groupByUID(ctx, item)
			if apierrors.IsNotFound(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			out.Items = append(out.Items, *group)
		}
		return out, nil
	}
	body, err := r.send(ctx, http.MethodGet, "", nil, nil, opts.Limit, opts.Continue)
	if err != nil {
		return nil, err
	}
	var list unstructured.UnstructuredList
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, err
	}
	if metadataOnly(r.resource) {
		if list.GetAPIVersion() != "meta.k8s.io/v1" || list.GetKind() != "PartialObjectMetadataList" {
			return nil, errors.New("Operator Connector returned non-metadata inventory")
		}
		for i := range list.Items {
			if err := validateMetadataObject(&list.Items[i]); err != nil {
				return nil, err
			}
		}
	}
	return &list, nil
}

func metadataOnly(resource string) bool { return resource == "secrets" || resource == "configmaps" }

func validateMetadataObject(obj *unstructured.Unstructured) error {
	if obj.GetAPIVersion() != "meta.k8s.io/v1" || obj.GetKind() != "PartialObjectMetadata" {
		return errors.New("Operator Connector returned non-metadata object")
	}
	for key := range obj.Object {
		if key != "apiVersion" && key != "kind" && key != "metadata" {
			return errors.New("Operator Connector returned unexpected object content")
		}
	}
	return nil
}
func (r resourceClient) Watch(context.Context, metav1.ListOptions) (watch.Interface, error) {
	return nil, ErrUnsupported
}
func (r resourceClient) Patch(context.Context, string, types.PatchType, []byte, metav1.PatchOptions, ...string) (*unstructured.Unstructured, error) {
	return nil, ErrUnsupported
}
func (r resourceClient) Apply(context.Context, string, *unstructured.Unstructured, metav1.ApplyOptions, ...string) (*unstructured.Unstructured, error) {
	return nil, ErrUnsupported
}
func (r resourceClient) ApplyStatus(context.Context, string, *unstructured.Unstructured, metav1.ApplyOptions) (*unstructured.Unstructured, error) {
	return nil, ErrUnsupported
}

func decodeObject(body json.RawMessage, err error) (*unstructured.Unstructured, error) {
	if err != nil {
		return nil, err
	}
	var obj unstructured.Unstructured
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, err
	}
	return &obj, nil
}

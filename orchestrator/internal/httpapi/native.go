package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/clusters"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/nativeapp"
	"agentrally/orchestrator/internal/store"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/client-go/dynamic"
)

var groupGVR = schema.GroupVersionResource{Group: "arally.io", Version: "v1alpha1", Resource: "agentgroups"}
var instanceGVR = schema.GroupVersionResource{Group: "arally.io", Version: "v1alpha1", Resource: "agentinstances"}
var capabilitiesGVR = schema.GroupVersionResource{Group: "arally.io", Version: "v1alpha1", Resource: "clustercapabilities"}

func (s *Server) cluster(w http.ResponseWriter, r *http.Request) *clusters.Cluster {
	c := s.Clusters[r.PathValue("clusterId")]
	if c == nil {
		fail(w, 404, "RESOURCE_NOT_FOUND", "Cluster is not configured")
	}
	return c
}
func (s *Server) listClusters(w http.ResponseWriter, r *http.Request) {
	clients := s.Clusters.Sorted()
	items := make([]api.Cluster, len(clients))
	var wait sync.WaitGroup
	for i, c := range clients {
		if s.Connector != nil {
			items[i] = c.Summary
			if s.Connector.Online(c.Summary.ID) {
				items[i].ConnectionState = "Online"
			} else {
				items[i].ConnectionState, items[i].Reason = "Unavailable", "Operator Connector is offline"
			}
			continue
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			items[i] = c.Summary
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			_, err := c.Client.Resource(capabilitiesGVR).List(ctx, metav1.ListOptions{Limit: 1})
			items[i].ConnectionState = "Online"
			if err != nil {
				items[i].ConnectionState = "Unavailable"
				items[i].Reason = "Cluster API or ClusterCapabilities is unavailable"
			}
		}()
	}
	wait.Wait()
	reply(w, 200, map[string]any{"items": items})
}
func listAll(ctx context.Context, resources dynamic.ResourceInterface) (*unstructured.UnstructuredList, error) {
	out := &unstructured.UnstructuredList{Items: []unstructured.Unstructured{}}
	options := metav1.ListOptions{Limit: 500}
	for {
		page, err := resources.List(ctx, options)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, page.Items...)
		options.Continue = page.GetContinue()
		if options.Continue == "" {
			return out, nil
		}
	}
}
func (s *Server) capabilities(w http.ResponseWriter, r *http.Request) {
	c := s.cluster(w, r)
	if c == nil {
		return
	}
	out, err := listAll(r.Context(), c.Client.Resource(capabilitiesGVR))
	if err != nil {
		problem(w, err)
		return
	}
	reply(w, 200, map[string]any{"items": out.Items})
}
func groupView(cluster string, obj *unstructured.Unstructured, role api.AgentGroupRole) map[string]any {
	id := store.MembershipID(cluster, string(obj.GetUID()))
	obj = obj.DeepCopy()
	obj.SetManagedFields(nil)
	return map[string]any{"resource": obj, "role": role, "membershipId": id}
}
func (s *Server) listGroups(w http.ResponseWriter, r *http.Request) {
	c := s.cluster(w, r)
	if c == nil {
		return
	}
	list, err := listAll(r.Context(), c.Client.Resource(groupGVR))
	if err != nil {
		problem(w, err)
		return
	}
	items := []any{}
	for _, obj := range list.Items {
		role, err := nativeapp.Role(r.Context(), s.Store.Repository, current(r), c.Summary.ID, string(obj.GetUID()))
		if errors.Is(err, store.ErrForbidden) {
			continue
		}
		if err != nil {
			problem(w, err)
			return
		}
		items = append(items, groupView(c.Summary.ID, &obj, role))
	}
	reply(w, 200, map[string]any{"items": items})
}
func resourceInput(w http.ResponseWriter, r *http.Request, create bool) (api.ResourceInput, map[string]any, bool) {
	var in api.ResourceInput
	if decode(w, r, &in, 2<<20) != nil || len(in.Spec) == 0 {
		fail(w, 400, "INVALID_REQUEST", "A native spec is required")
		return in, nil, false
	}
	var spec map[string]any
	if json.Unmarshal(in.Spec, &spec) != nil || spec == nil {
		fail(w, 400, "INVALID_REQUEST", "spec must be an object")
		return in, nil, false
	}
	if create && len(validation.IsDNS1123Subdomain(in.Name)) != 0 {
		fail(w, 400, "INVALID_REQUEST", "A Kubernetes resource name is required")
		return in, nil, false
	}
	if !create && in.ResourceVersion == "" {
		fail(w, 428, "PRECONDITION_REQUIRED", "resourceVersion is required")
		return in, nil, false
	}
	return in, spec, true
}
func newResource(kind, name, namespace string, spec map[string]any) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "arally.io/v1alpha1", "kind": kind, "spec": spec}}
	obj.SetName(name)
	if namespace != "" {
		obj.SetNamespace(namespace)
	}
	return obj
}
func accepted(w http.ResponseWriter, status int, obj *unstructured.Unstructured) {
	obj = obj.DeepCopy()
	obj.SetManagedFields(nil)
	w.Header().Set("ETag", strconv.Quote(obj.GetResourceVersion()))
	reply(w, status, map[string]any{"resource": obj})
}
func (s *Server) createGroup(w http.ResponseWriter, r *http.Request) {
	c := s.cluster(w, r)
	if c == nil {
		return
	}
	in, spec, ok := resourceInput(w, r, true)
	if !ok {
		return
	}
	if value, present := spec["namespace"]; present {
		ns, ok := value.(string)
		// This prefix belongs to the compatibility-pinned Operator CRD contract.
		if !ok || len(validation.IsDNS1123Label(ns)) != 0 || !strings.HasPrefix(ns, "agentrally-") {
			fail(w, 400, "INVALID_REQUEST", "spec.namespace must be a Kubernetes namespace name starting with agentrally-")
			return
		}
	}
	obj, err := c.Client.Resource(groupGVR).Create(r.Context(), newResource("AgentGroup", in.Name, "", spec), metav1.CreateOptions{FieldValidation: "Strict"})
	if err != nil {
		problem(w, err)
		return
	}
	if _, err = s.Store.EnsureGroup(r.Context(), c.Summary.ID, obj.GetName(), string(obj.GetUID()), current(r).ID); err != nil {
		// Roll back only the unchanged creation. Preserve concurrent updates and
		// replacements; Kubernetes/Core retain their normal finalizer semantics.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		defer cancel()
		uid, rv := obj.GetUID(), obj.GetResourceVersion()
		_ = c.Client.Resource(groupGVR).Delete(ctx, obj.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &rv}})
		problem(w, err)
		return
	}
	role, err := nativeapp.Role(r.Context(), s.Store.Repository, current(r), c.Summary.ID, string(obj.GetUID()))
	if err != nil {
		problem(w, err)
		return
	}
	reply(w, 201, groupView(c.Summary.ID, obj, role))
}
func (s *Server) authorizedGroup(w http.ResponseWriter, r *http.Request) (*clusters.Cluster, *unstructured.Unstructured, api.AgentGroupRole) {
	c := s.cluster(w, r)
	if c == nil {
		return nil, nil, ""
	}
	name := r.PathValue("groupName")
	if len(validation.IsDNS1123Subdomain(name)) != 0 {
		fail(w, 400, "INVALID_REQUEST", "Invalid AgentGroup name")
		return nil, nil, ""
	}
	obj, err := c.Client.Resource(groupGVR).Get(r.Context(), name, metav1.GetOptions{})
	if err != nil {
		problem(w, err)
		return nil, nil, ""
	}
	role, err := nativeapp.Role(r.Context(), s.Store.Repository, current(r), c.Summary.ID, string(obj.GetUID()))
	if err != nil {
		problem(w, err)
		return nil, nil, ""
	}
	return c, obj, role
}
func (s *Server) groupRequest(w http.ResponseWriter, r *http.Request) {
	c, obj, role := s.authorizedGroup(w, r)
	if c == nil {
		return
	}
	if readOnly(r.Method) {
		reply(w, 200, groupView(c.Summary.ID, obj, role))
		return
	}
	if role != api.RoleOwner {
		problem(w, store.ErrForbidden)
		return
	}
	if r.Method == http.MethodDelete {
		deleteResource(w, r, c.Client.Resource(groupGVR), obj)
		return
	}
	in, spec, ok := resourceInput(w, r, false)
	if !ok {
		return
	}
	ns, exists, _ := unstructured.NestedString(obj.Object, "spec", "namespace")
	value, present := spec["namespace"]
	if exists != present || (present && value != ns) {
		fail(w, 422, "INVALID_RESOURCE", "AgentGroup namespace is immutable")
		return
	}
	updateResource(w, r, c.Client.Resource(groupGVR), obj, in, spec)
}
func replacement(w http.ResponseWriter, r *http.Request, obj *unstructured.Unstructured, in api.ResourceInput, spec map[string]any) *unstructured.Unstructured {
	if in.ResourceVersion != obj.GetResourceVersion() {
		problem(w, metadata.ErrConflict)
		return nil
	}
	if in.Name != "" && in.Name != obj.GetName() {
		fail(w, 422, "INVALID_RESOURCE", "Resource name is immutable")
		return nil
	}
	obj = obj.DeepCopy()
	obj.Object["spec"] = spec
	obj.SetResourceVersion(in.ResourceVersion)
	return obj
}
func updateResource(w http.ResponseWriter, r *http.Request, resources dynamic.ResourceInterface, obj *unstructured.Unstructured, in api.ResourceInput, spec map[string]any) {
	obj = replacement(w, r, obj, in, spec)
	if obj == nil {
		return
	}
	out, err := resources.Update(r.Context(), obj, metav1.UpdateOptions{FieldValidation: "Strict"})
	if err != nil {
		problem(w, err)
		return
	}
	accepted(w, 200, out)
}
func deletionVersion(w http.ResponseWriter, r *http.Request, obj *unstructured.Unstructured) string {
	rv := r.Header.Get("If-Match")
	if strings.HasPrefix(rv, "\"") {
		value, err := strconv.Unquote(rv)
		if err != nil {
			fail(w, 400, "INVALID_REQUEST", "Invalid If-Match")
			return ""
		}
		rv = value
	}
	if rv == "" {
		fail(w, 428, "PRECONDITION_REQUIRED", "If-Match resourceVersion is required")
		return ""
	}
	if rv != obj.GetResourceVersion() {
		problem(w, metadata.ErrConflict)
		return ""
	}
	return rv
}
func deleteResource(w http.ResponseWriter, r *http.Request, resources dynamic.ResourceInterface, obj *unstructured.Unstructured) {
	rv := deletionVersion(w, r, obj)
	if rv == "" {
		return
	}
	uid := obj.GetUID()
	err := resources.Delete(r.Context(), obj.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &rv}})
	if err != nil {
		problem(w, err)
		return
	}
	reply(w, 202, map[string]string{"state": "Deleting"})
}
func groupNamespace(w http.ResponseWriter, r *http.Request, c *clusters.Cluster, group *unstructured.Unstructured) string {
	obj, err := nativeapp.Namespace(r.Context(), c.Client, group)
	if err != nil {
		if errors.Is(err, nativeapp.ErrIdentity) || errors.Is(err, nativeapp.ErrNotReady) {
			fail(w, 409, "GROUP_NOT_READY", "Group has no ready owned namespace")
		} else {
			problem(w, err)
		}
		return ""
	}
	return obj.GetName()
}
func (s *Server) memberRequest(w http.ResponseWriter, r *http.Request) {
	c, obj, role := s.authorizedGroup(w, r)
	if c == nil {
		return
	}
	if !readOnly(r.Method) && role != api.RoleOwner {
		problem(w, store.ErrForbidden)
		return
	}
	id := store.MembershipID(c.Summary.ID, string(obj.GetUID()))
	if current(r).PlatformAdmin {
		if _, err := s.Store.EnsureGroup(r.Context(), c.Summary.ID, obj.GetName(), string(obj.GetUID()), ""); err != nil {
			problem(w, err)
			return
		}
	}
	parts := []string{"members"}
	if user := r.PathValue("username"); user != "" {
		parts = append(parts, user)
	}
	s.members(w, r, id, parts)
}
func belongs(obj, group *unstructured.Unstructured) bool {
	name, _, _ := unstructured.NestedString(obj.Object, "spec", "agentGroupRef", "name")
	return name == group.GetName()
}

var definitionGVR = schema.GroupVersionResource{Group: "arally.io", Version: "v1alpha1", Resource: "agentdefinitions"}

func (s *Server) definitionRequest(w http.ResponseWriter, r *http.Request) {
	s.groupResourceRequest(w, r, definitionGVR, "AgentDefinition")
}
func (s *Server) instanceRequest(w http.ResponseWriter, r *http.Request) {
	s.groupResourceRequest(w, r, instanceGVR, "AgentInstance")
}
func (s *Server) groupResourceRequest(w http.ResponseWriter, r *http.Request, gvr schema.GroupVersionResource, kind string) {
	c, group, _ := s.authorizedGroup(w, r)
	if c == nil {
		return
	}
	if !readOnly(r.Method) && group.GetDeletionTimestamp() != nil {
		fail(w, 409, "GROUP_DELETING", "AgentGroup is deleting")
		return
	}
	ns := groupNamespace(w, r, c, group)
	if ns == "" {
		return
	}
	resources := c.Client.Resource(gvr).Namespace(ns)
	name := r.PathValue("name")
	if name == "" && readOnly(r.Method) {
		list, err := listAll(r.Context(), resources)
		if err != nil {
			problem(w, err)
			return
		}
		items := []any{}
		for _, obj := range list.Items {
			if belongs(&obj, group) {
				obj.SetManagedFields(nil)
				items = append(items, map[string]any{"resource": &obj})
			}
		}
		reply(w, 200, map[string]any{"items": items})
		return
	}
	var obj *unstructured.Unstructured
	if name != "" {
		if len(validation.IsDNS1123Subdomain(name)) != 0 {
			fail(w, 400, "INVALID_REQUEST", "Invalid workload name")
			return
		}
		var err error
		obj, err = resources.Get(r.Context(), name, metav1.GetOptions{})
		if err != nil {
			problem(w, err)
			return
		}
		if !belongs(obj, group) {
			problem(w, metadata.ErrNotFound)
			return
		}
	}
	if obj != nil && readOnly(r.Method) {
		accepted(w, 200, obj)
		return
	}
	if r.Method == http.MethodDelete {
		deleteResource(w, r, resources, obj)
		return
	}
	create := r.Method == http.MethodPost
	in, spec, ok := resourceInput(w, r, create)
	if !ok {
		return
	}
	ref, _ := spec["agentGroupRef"].(map[string]any)
	if ref == nil || ref["name"] != group.GetName() {
		fail(w, 422, "INVALID_RESOURCE", "agentGroupRef.name must match the selected AgentGroup")
		return
	}
	if !create && in.ResourceVersion != obj.GetResourceVersion() {
		problem(w, metadata.ErrConflict)
		return
	}
	definitionChanged := create
	if !create {
		oldDefinition, _, _ := unstructured.NestedString(obj.Object, "spec", "definitionRef", "name")
		newDefinition, _, _ := unstructured.NestedString(spec, "definitionRef", "name")
		definitionChanged = oldDefinition != newDefinition
	}
	if kind == "AgentInstance" && definitionChanged {
		app := nativeapp.Application{Repository: s.Store.Repository, Clusters: s.Clusters}
		scope := nativeapp.GroupRef{ClusterID: c.Summary.ID, Name: group.GetName(), UID: string(group.GetUID()), Namespace: ns}
		if err := app.ValidateDefinition(r.Context(), scope, spec); err != nil {
			problem(w, err)
			return
		}
	}
	if create {
		out, err := resources.Create(r.Context(), newResource(kind, in.Name, ns, spec), metav1.CreateOptions{FieldValidation: "Strict"})
		if err != nil {
			problem(w, err)
			return
		}
		accepted(w, 201, out)
		return
	}
	updateResource(w, r, resources, obj, in, spec)
}

func (s *Server) references(w http.ResponseWriter, r *http.Request) {
	c, group, _ := s.authorizedGroup(w, r)
	if c == nil {
		return
	}
	ns := groupNamespace(w, r, c, group)
	if ns == "" {
		return
	}
	resource := "secrets"
	if strings.HasSuffix(r.URL.Path, "/pvcs") {
		resource = "persistentvolumeclaims"
	}
	list, err := listAll(r.Context(), c.Client.Resource(schema.GroupVersionResource{Version: "v1", Resource: resource}).Namespace(ns))
	if err != nil {
		problem(w, err)
		return
	}
	items := []any{}
	for _, obj := range list.Items {
		item := map[string]any{"name": obj.GetName(), "uid": obj.GetUID(), "resourceVersion": obj.GetResourceVersion(), "deleting": obj.GetDeletionTimestamp() != nil}
		if resource == "secrets" {
			item = secretReference(&obj)
			managed, err := s.createdSecret(r.Context(), c.Summary.ID, ns, &obj)
			if err != nil {
				problem(w, err)
				return
			}
			item["managed"] = managed
		} else {
			item["spec"] = obj.Object["spec"]
			item["status"] = obj.Object["status"]
		}
		items = append(items, item)
	}
	reply(w, 200, map[string]any{"items": items})
}

func secretReference(obj *unstructured.Unstructured) map[string]any {
	return map[string]any{"name": obj.GetName(), "uid": obj.GetUID(), "resourceVersion": obj.GetResourceVersion(), "deleting": obj.GetDeletionTimestamp() != nil}
}

func (s *Server) createdSecret(ctx context.Context, clusterID, namespace string, obj *unstructured.Unstructured) (bool, error) {
	if s.Connector == nil || obj.GetNamespace() != namespace || obj.GetName() == "" || obj.GetUID() == "" || obj.GetResourceVersion() == "" {
		return false, nil
	}
	id := obj.GetAnnotations()["arally.io/connector-operation-id"]
	if !api.ValidID(id) {
		return false, nil
	}
	return s.Connector.Store.CreatedSecretOperation(ctx, clusterID, namespace, obj.GetName(), id)
}

func (s *Server) createSecret(w http.ResponseWriter, r *http.Request) {
	c, group, _ := s.authorizedGroup(w, r)
	if c == nil {
		return
	}
	ns := groupNamespace(w, r, c, group)
	if ns == "" {
		return
	}
	if group.GetDeletionTimestamp() != nil {
		fail(w, 409, "CONFLICT", "AgentGroup is deleting")
		return
	}
	var input api.SecretCreate
	if decode(w, r, &input, 2<<20) != nil || len(validation.IsDNS1123Subdomain(input.Name)) != 0 || len(input.Data) == 0 {
		fail(w, 400, "INVALID_REQUEST", "Secret requires a Kubernetes name and at least one key")
		return
	}
	if input.Type == "" {
		input.Type = "Opaque"
	}
	if input.Type != "Opaque" && input.Type != "kubernetes.io/dockerconfigjson" {
		fail(w, 422, "INVALID_RESOURCE", "Secret type is unsupported")
		return
	}
	if input.Type == "kubernetes.io/dockerconfigjson" && (len(input.Data) != 1 || !json.Valid([]byte(input.Data[".dockerconfigjson"]))) {
		fail(w, 422, "INVALID_RESOURCE", "Registry Secret requires one valid .dockerconfigjson entry")
		return
	}
	data := map[string]any{}
	size := 0
	for key, value := range input.Data {
		size += len(value)
		if len(validation.IsConfigMapKey(key)) != 0 || size > 1<<20 {
			fail(w, 422, "INVALID_RESOURCE", "Secret keys are invalid or data exceeds 1 MiB")
			return
		}
		data[key] = base64.StdEncoding.EncodeToString([]byte(value))
	}
	obj := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "Secret", "type": input.Type, "data": data}}
	obj.SetName(input.Name)
	obj.SetNamespace(ns)
	created, err := c.Client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).Namespace(ns).Create(r.Context(), obj, metav1.CreateOptions{FieldValidation: "Strict"})
	if err != nil {
		problem(w, err)
		return
	}
	out := secretReference(created)
	managed, err := s.createdSecret(r.Context(), c.Summary.ID, ns, created)
	if err != nil {
		problem(w, err)
		return
	}
	out["managed"] = managed
	keys := make([]string, 0, len(input.Data))
	for key := range input.Data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out["keys"] = keys // The UI already supplied these names; no Secret value is read back.
	out["type"] = input.Type
	reply(w, 201, out)
}

func (s *Server) deleteSecret(w http.ResponseWriter, r *http.Request) {
	c, group, role := s.authorizedGroup(w, r)
	if c == nil {
		return
	}
	if role != api.RoleOwner {
		problem(w, store.ErrForbidden)
		return
	}
	if group.GetDeletionTimestamp() != nil {
		fail(w, 409, "GROUP_DELETING", "AgentGroup is deleting")
		return
	}
	name := r.PathValue("name")
	if len(validation.IsDNS1123Subdomain(name)) != 0 {
		fail(w, 400, "INVALID_REQUEST", "Invalid Secret name")
		return
	}
	ns := groupNamespace(w, r, c, group)
	if ns == "" {
		return
	}
	resources := c.Client.Resource(schema.GroupVersionResource{Version: "v1", Resource: "secrets"}).Namespace(ns)
	obj, err := resources.Get(r.Context(), name, metav1.GetOptions{})
	if err != nil {
		problem(w, err)
		return
	}
	managed, err := s.createdSecret(r.Context(), c.Summary.ID, ns, obj)
	if err != nil {
		problem(w, err)
		return
	}
	if !managed {
		problem(w, store.ErrForbidden)
		return
	}
	if obj.GetDeletionTimestamp() != nil {
		fail(w, 409, "CONFLICT", "Secret is already deleting")
		return
	}
	deleteResource(w, r, resources, obj)
}

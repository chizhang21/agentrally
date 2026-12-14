// Package nativeapp owns the policy shared by native HTTP and adapters. It uses
// typed principals and exact resource identities, never synthetic HTTP sessions.
package nativeapp

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/clusters"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/store"
	"context"
	"errors"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
)

var Groups = schema.GroupVersionResource{Group: "arally.io", Version: "v1alpha1", Resource: "agentgroups"}
var Instances = schema.GroupVersionResource{Group: "arally.io", Version: "v1alpha1", Resource: "agentinstances"}
var Definitions = schema.GroupVersionResource{Group: "arally.io", Version: "v1alpha1", Resource: "agentdefinitions"}
var Namespaces = schema.GroupVersionResource{Version: "v1", Resource: "namespaces"}
var ErrIdentity = errors.New("native resource identity changed")
var ErrNotReady = errors.New("native resource is not ready")

type Principal struct{ User api.User }
type GroupRef struct{ ClusterID, Name, UID, Namespace, NamespaceUID string }
type InstanceRef struct {
	Group     GroupRef
	Name, UID string
}
type Application struct {
	Repository metadata.Repository
	Clusters   clusters.Registry
}

func Role(ctx context.Context, repo metadata.Repository, user api.User, cluster, uid string) (api.AgentGroupRole, error) {
	if user.Disabled || user.MustChangePassword {
		return "", store.ErrForbidden
	}
	if user.PlatformAdmin {
		return api.RoleOwner, nil
	}
	grant, err := repo.Record(ctx, "agentGroup", store.MembershipID(cluster, uid))
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return "", store.ErrForbidden
		}
		return "", err
	}
	role := grant.Spec.Members[user.ID]
	if !role.Valid() {
		return "", store.ErrForbidden
	}
	return role, nil
}
func Namespace(ctx context.Context, client dynamic.Interface, group *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	ns, _, _ := unstructured.NestedString(group.Object, "status", "namespace")
	if ns == "" {
		return nil, ErrNotReady
	}
	obj, err := client.Resource(Namespaces).Get(ctx, ns, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	if obj.GetDeletionTimestamp() != nil {
		return nil, ErrNotReady
	}
	// Connector returns a verified Group/Namespace identity projection. The
	// ownerReference is intentionally omitted from that restricted response.
	if verified, ok, _ := unstructured.NestedMap(obj.Object, "group"); ok {
		groupName, _ := verified["groupName"].(string)
		groupUID, _ := verified["groupUID"].(string)
		namespaceUID, _ := verified["namespaceUID"].(string)
		if groupName != group.GetName() || groupUID != string(group.GetUID()) || namespaceUID != string(obj.GetUID()) || obj.GetName() != ns {
			return nil, ErrIdentity
		}
		if persistent, _, _ := unstructured.NestedBool(group.Object, "spec", "persistentWorkspaces"); persistent {
			pinnedUID, _, _ := unstructured.NestedString(group.Object, "status", "namespaceUID")
			if pinnedUID == "" {
				return nil, ErrNotReady
			}
			if pinnedUID != namespaceUID {
				return nil, ErrIdentity
			}
		}
		return obj, nil
	}
	persistent, _, _ := unstructured.NestedBool(group.Object, "spec", "persistentWorkspaces")
	if persistent {
		uid, _, _ := unstructured.NestedString(group.Object, "status", "namespaceUID")
		if uid == "" {
			return nil, ErrNotReady
		}
		if uid != string(obj.GetUID()) || len(obj.GetOwnerReferences()) != 0 {
			return nil, ErrIdentity
		}
		return obj, nil
	}
	for _, owner := range obj.GetOwnerReferences() {
		if owner.UID == group.GetUID() && owner.Name == group.GetName() && owner.Kind == "AgentGroup" && owner.APIVersion == "arally.io/v1alpha1" && owner.Controller != nil && *owner.Controller {
			return obj, nil
		}
	}
	return nil, ErrIdentity
}
func (a *Application) AuthorizeGroup(ctx context.Context, p Principal, ref GroupRef) (*unstructured.Unstructured, GroupRef, api.AgentGroupRole, error) {
	c := a.Clusters[ref.ClusterID]
	if c == nil {
		return nil, ref, "", store.ErrUnavailable
	}
	group, err := c.Client.Resource(Groups).Get(ctx, ref.Name, metav1.GetOptions{})
	if err != nil {
		return nil, ref, "", err
	}
	if ref.UID != "" && ref.UID != string(group.GetUID()) {
		return nil, ref, "", ErrIdentity
	}
	role, err := Role(ctx, a.Repository, p.User, ref.ClusterID, string(group.GetUID()))
	if err != nil {
		return nil, ref, "", err
	}
	ns, err := Namespace(ctx, c.Client, group)
	if err != nil {
		return nil, ref, "", err
	}
	if ref.Namespace != "" && ref.Namespace != ns.GetName() || ref.NamespaceUID != "" && ref.NamespaceUID != string(ns.GetUID()) {
		return nil, ref, "", ErrIdentity
	}
	ref.UID = string(group.GetUID())
	ref.Namespace = ns.GetName()
	ref.NamespaceUID = string(ns.GetUID())
	return group, ref, role, nil
}
func (a *Application) GetInstance(ctx context.Context, p Principal, ref InstanceRef) (*unstructured.Unstructured, error) {
	_, group, _, err := a.AuthorizeGroup(ctx, p, ref.Group)
	if err != nil {
		return nil, err
	}
	obj, err := a.Clusters[group.ClusterID].Client.Resource(Instances).Namespace(group.Namespace).Get(ctx, ref.Name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	if ref.UID != "" && ref.UID != string(obj.GetUID()) {
		return nil, ErrIdentity
	}
	name, _, _ := unstructured.NestedString(obj.Object, "spec", "agentGroupRef", "name")
	if name != group.Name {
		return nil, ErrIdentity
	}
	return obj, nil
}
func (a *Application) CreateInstance(ctx context.Context, p Principal, ref GroupRef, name string, spec map[string]any, trustedAnnotations map[string]string) (*unstructured.Unstructured, error) {
	group, resolved, _, err := a.AuthorizeGroup(ctx, p, ref)
	if err != nil {
		return nil, err
	}
	if group.GetDeletionTimestamp() != nil {
		return nil, ErrNotReady
	}
	if claimGroup, _, _ := unstructured.NestedString(spec, "agentGroupRef", "name"); claimGroup != group.GetName() {
		return nil, ErrIdentity
	}
	if err := a.ValidateDefinition(ctx, resolved, spec); err != nil {
		return nil, err
	}
	obj := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "arally.io/v1alpha1", "kind": "AgentInstance", "spec": spec}}
	obj.SetName(name)
	obj.SetNamespace(resolved.Namespace)
	obj.SetAnnotations(trustedAnnotations)
	return a.Clusters[ref.ClusterID].Client.Resource(Instances).Namespace(resolved.Namespace).Create(ctx, obj, metav1.CreateOptions{FieldValidation: "Strict"})
}

// ValidateDefinition prevents references to a different Group in the same namespace.
func (a *Application) ValidateDefinition(ctx context.Context, group GroupRef, spec map[string]any) error {
	name, _, _ := unstructured.NestedString(spec, "definitionRef", "name")
	if name == "" {
		return apierrors.NewBadRequest("definitionRef.name is required")
	}
	obj, err := a.Clusters[group.ClusterID].Client.Resource(Definitions).Namespace(group.Namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	owner, _, _ := unstructured.NestedString(obj.Object, "spec", "agentGroupRef", "name")
	if owner != group.Name {
		return ErrIdentity
	}
	if obj.GetDeletionTimestamp() != nil {
		return ErrNotReady
	}
	return nil
}
func (a *Application) CreateDefinition(ctx context.Context, p Principal, ref GroupRef, name string, spec map[string]any, annotations map[string]string) (*unstructured.Unstructured, error) {
	group, resolved, _, err := a.AuthorizeGroup(ctx, p, ref)
	if err != nil {
		return nil, err
	}
	if group.GetDeletionTimestamp() != nil {
		return nil, ErrNotReady
	}
	owner, _, _ := unstructured.NestedString(spec, "agentGroupRef", "name")
	if owner != group.GetName() {
		return nil, ErrIdentity
	}
	obj := &unstructured.Unstructured{Object: map[string]any{"apiVersion": "arally.io/v1alpha1", "kind": "AgentDefinition", "spec": spec}}
	obj.SetName(name)
	obj.SetNamespace(resolved.Namespace)
	obj.SetAnnotations(annotations)
	return a.Clusters[ref.ClusterID].Client.Resource(Definitions).Namespace(resolved.Namespace).Create(ctx, obj, metav1.CreateOptions{FieldValidation: "Strict"})
}
func (a *Application) UpdateInstance(ctx context.Context, p Principal, ref InstanceRef, obj *unstructured.Unstructured) (*unstructured.Unstructured, error) {
	current, err := a.GetInstance(ctx, p, ref)
	if err != nil {
		return nil, err
	}
	if obj.GetUID() != current.GetUID() || obj.GetResourceVersion() != current.GetResourceVersion() {
		return nil, metadata.ErrConflict
	}
	return a.Clusters[ref.Group.ClusterID].Client.Resource(Instances).Namespace(ref.Group.Namespace).Update(ctx, obj, metav1.UpdateOptions{FieldValidation: "Strict"})
}
func deleteExact(ctx context.Context, resources dynamic.ResourceInterface, obj *unstructured.Unstructured) error {
	uid, rv := obj.GetUID(), obj.GetResourceVersion()
	policy := metav1.DeletePropagationForeground
	return resources.Delete(ctx, obj.GetName(), metav1.DeleteOptions{Preconditions: &metav1.Preconditions{UID: &uid, ResourceVersion: &rv}, PropagationPolicy: &policy})
}

// CleanupOwnedInstance is deletion-only and independent of a caller's credentials.
// Missing Groups do not authorize deletion or prove the namespace is gone.
type CleanupResult struct {
	Absent        bool
	NamespaceGone bool
	ClaimUID      string
	DefinitionUID string
}

func (a *Application) CleanupOwnedInstance(ctx context.Context, s metadata.E2BSandbox) (CleanupResult, error) {
	var result CleanupResult
	c := a.Clusters[s.ClusterID]
	if c == nil {
		return result, store.ErrUnavailable
	}
	ns, err := c.Client.Resource(Namespaces).Get(ctx, s.Namespace, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return CleanupResult{Absent: true, NamespaceGone: true}, nil
	}
	if err != nil {
		return result, err
	}
	if string(ns.GetUID()) != s.NamespaceUID {
		return CleanupResult{Absent: true, NamespaceGone: true}, nil
	}
	owned := false
	for _, o := range ns.GetOwnerReferences() {
		if string(o.UID) == s.GroupUID && o.Name == s.GroupName && o.Kind == "AgentGroup" && o.APIVersion == "arally.io/v1alpha1" && o.Controller != nil && *o.Controller {
			owned = true
		}
	}
	if !owned {
		return result, ErrIdentity
	}
	gvr := Instances
	if s.NativeKind != "" && s.NativeKind != "AgentInstance" {
		return result, ErrIdentity
	}
	if s.NativeKind == "" {
		gvr = schema.GroupVersionResource{Group: "arally.io", Version: "v1alpha1", Resource: "agentclaims"}
	}
	resources := c.Client.Resource(gvr).Namespace(s.Namespace)
	obj, err := resources.Get(ctx, s.ID, metav1.GetOptions{})
	if err != nil && !apierrors.IsNotFound(err) {
		return result, err
	}
	if err == nil && (s.ClaimUID == "" || string(obj.GetUID()) == s.ClaimUID) {
		if !OwnedInstance(obj, s) {
			return result, ErrIdentity
		}
		result.ClaimUID = string(obj.GetUID())
		return result, deleteExact(ctx, resources, obj)
	}
	if s.NativeKind != "AgentInstance" {
		result.Absent = true
		return result, nil
	}
	definitions := c.Client.Resource(Definitions).Namespace(s.Namespace)
	definition, err := definitions.Get(ctx, s.ID, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		result.Absent = true
		return result, nil
	}
	if err != nil {
		return result, err
	}
	if s.DefinitionUID != "" && string(definition.GetUID()) != s.DefinitionUID {
		result.Absent = true
		return result, nil
	}
	if !OwnedInstance(definition, s) {
		return result, ErrIdentity
	}
	result.DefinitionUID = string(definition.GetUID())
	return result, deleteExact(ctx, definitions, definition)
}

func OwnedInstance(obj *unstructured.Unstructured, s metadata.E2BSandbox) bool {
	a := obj.GetAnnotations()
	group, _, _ := unstructured.NestedString(obj.Object, "spec", "agentGroupRef", "name")
	return group == s.GroupName && a["arally.io/e2b-binding-id"] == s.BindingID && a["arally.io/e2b-sandbox-id"] == s.ID && a["arally.io/e2b-operation-id"] == s.OperationID && a["arally.io/e2b-profile-hash"] == s.ProfileHash
}
func Ready(obj *unstructured.Unstructured, types ...string) bool {
	if obj.GetDeletionTimestamp() != nil {
		return false
	}
	conditions, _, _ := unstructured.NestedSlice(obj.Object, "status", "conditions")
	for _, typ := range types {
		found := false
		for _, raw := range conditions {
			c, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			generation, _, _ := unstructured.NestedInt64(c, "observedGeneration")
			if c["type"] == typ && c["status"] == "True" && generation == obj.GetGeneration() {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func ExecutionReady(obj *unstructured.Unstructured, now time.Time) bool {
	if !Ready(obj, "Ready", "Available", "ConfigurationApplied") {
		return false
	}
	mode, _, _ := unstructured.NestedString(obj.Object, "spec", "operatingMode")
	if mode != "" && mode != "Running" {
		return false
	}
	shutdown, _, _ := unstructured.NestedString(obj.Object, "spec", "lifecycle", "shutdownTime")
	deadline, err := time.Parse(time.RFC3339, shutdown)
	if err != nil || !now.Before(deadline) {
		return false
	}
	desired, _, _ := unstructured.NestedString(obj.Object, "status", "desiredRevision")
	applied, _, _ := unstructured.NestedString(obj.Object, "status", "appliedRevision")
	return desired != "" && desired == applied
}

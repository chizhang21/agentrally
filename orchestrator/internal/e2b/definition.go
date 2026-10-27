package e2b

import (
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/nativeapp"
	"context"
	"errors"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"time"
)

// SDK environment is sandbox-specific, so each sandbox owns its immutable
// published Definition. It is reclaimed only after its Instance is gone.
func (s *Service) createDefinition(ctx context.Context, a Access, v *metadata.E2BSandbox, p Profile, env map[string]string) error {
	obj, err := s.Native.CreateDefinition(ctx, a.Principal, claimRef(v).Group, v.ID, nativeDefinitionSpec(v, p, env), annotations(v))
	if err != nil {
		return err
	}
	v.DefinitionUID = string(obj.GetUID())
	v.DefinitionFingerprint = fingerprint(obj)
	if err = s.Repository.SaveE2BSandbox(ctx, v); err != nil {
		return err
	}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		obj, err = s.Native.Clusters[v.ClusterID].Client.Resource(nativeapp.Definitions).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
		if err == nil {
			if string(obj.GetUID()) != v.DefinitionUID || !nativeapp.OwnedInstance(obj, *v) || fingerprint(obj) != v.DefinitionFingerprint {
				return errors.New("definition identity changed")
			}
			revision, _, _ := unstructured.NestedString(obj.Object, "status", "currentRevision")
			if nativeapp.Ready(obj, "Ready") && len(revision) == 64 {
				v.DefinitionRevision = revision
				return s.Repository.SaveE2BSandbox(ctx, v)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
func (s *Service) definitionMatches(ctx context.Context, v *metadata.E2BSandbox, instance *unstructured.Unstructured) bool {
	return s.definitionError(ctx, v, instance) == nil
}
func (s *Service) definitionError(ctx context.Context, v *metadata.E2BSandbox, instance *unstructured.Unstructured) error {
	uid, _, _ := unstructured.NestedString(instance.Object, "status", "definition", "uid")
	revision, _, _ := unstructured.NestedString(instance.Object, "status", "definition", "revision")
	name, _, _ := unstructured.NestedString(instance.Object, "status", "definition", "name")
	if uid != v.DefinitionUID || revision != v.DefinitionRevision || name != v.ID || v.DefinitionUID == "" || v.DefinitionRevision == "" {
		return nativeapp.ErrIdentity
	}
	definition, err := s.Native.Clusters[v.ClusterID].Client.Resource(nativeapp.Definitions).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return nativeapp.ErrIdentity
	}
	if err != nil {
		return err
	}
	if definition.GetDeletionTimestamp() != nil || string(definition.GetUID()) != v.DefinitionUID || !nativeapp.OwnedInstance(definition, *v) || fingerprint(definition) != v.DefinitionFingerprint {
		return nativeapp.ErrIdentity
	}
	return nil
}

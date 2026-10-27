package e2b

import (
	"agentrally/orchestrator/internal/execution"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/nativeapp"
	"context"
	"errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Run always runs, including when SDK admission is disabled.
func (s *Service) Run(ctx context.Context) {
	s.Reconcile(ctx)
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	collector := time.NewTicker(time.Minute)
	defer collector.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Reconcile(ctx)
		case <-collector.C:
			bounded, stop := context.WithTimeout(ctx, 5*time.Second)
			if err := s.Repository.CollectE2B(bounded, time.Now().UTC()); err != nil {
				s.Metrics.ReconcileErrors.Add(1)
			}
			stop()
		}
	}
}
func (s *Service) Reconcile(ctx context.Context) {
	all, err := s.Repository.E2BSandboxes(ctx, "")
	if err != nil {
		s.Metrics.ReconcileErrors.Add(1)
		return
	}
	var jobs sync.WaitGroup
	slots := make(chan struct{}, 100)
	for _, v := range all {
		if v.Terminal() {
			continue
		}
		jobs.Add(1)
		go func(id string) {
			defer jobs.Done()
			bounded, stop := context.WithTimeout(ctx, 3*time.Second)
			defer stop()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-bounded.Done():
				s.Metrics.ReconcileErrors.Add(1)
				return
			}
			if err := s.reconcileOne(bounded, id); err != nil {
				s.Metrics.ReconcileErrors.Add(1)
			}
		}(v.ID)
	}
	jobs.Wait()
}
func (s *Service) reconcileOne(ctx context.Context, id string) error {
	var v *metadata.E2BSandbox
	skip := false
	err := s.transaction(ctx, func(r metadata.Repository) error {
		current, e := r.E2BSandbox(ctx, id)
		if e != nil {
			return e
		}
		if current.Terminal() {
			skip = true
			return nil
		}
		now := time.Now().UTC()
		if current.LeaseUntil.After(now) {
			skip = true
			return nil
		}
		current.LeaseOwner = s.ReplicaID
		current.LeaseUntil = now.Add(5 * time.Second)
		if e = r.SaveE2BSandbox(ctx, current); e != nil {
			return e
		}
		v = current
		return nil
	})
	if err != nil || skip {
		return err
	}
	defer func() {
		release, stop := context.WithTimeout(context.Background(), 2*time.Second)
		defer stop()
		_ = s.transaction(release, func(r metadata.Repository) error {
			current, e := r.E2BSandbox(release, id)
			if e != nil {
				return e
			}
			if current.LeaseOwner != s.ReplicaID {
				return nil
			}
			current.LeaseOwner = ""
			current.LeaseUntil = time.Time{}
			return r.SaveE2BSandbox(release, current)
		})
	}()
	if v.NativeKind != "AgentInstance" || v.State == "Reserved" || v.State == "Creating" || !time.Now().Before(v.Deadline) {
		v.State = "Deleting"
		if v.DeletingAt == nil {
			now := time.Now().UTC()
			v.DeletingAt = &now
		}
		v.PendingDeadline = nil
		if v.Diagnostic == "" {
			v.Diagnostic = "interrupted_create_or_expiry"
		}
		if err = s.Repository.SaveE2BSandbox(ctx, v); err != nil {
			return err
		}
	}
	if v.State == "Deleting" {
		result, e := s.Native.CleanupOwnedInstance(ctx, *v)
		if v.ClaimUID == "" && result.ClaimUID != "" {
			v.ClaimUID = result.ClaimUID
			if saveErr := s.Repository.SaveE2BSandbox(ctx, v); saveErr != nil {
				return saveErr
			}
		}
		if v.DefinitionUID == "" && result.DefinitionUID != "" {
			v.DefinitionUID = result.DefinitionUID
			if saveErr := s.Repository.SaveE2BSandbox(ctx, v); saveErr != nil {
				return saveErr
			}
		}
		if e != nil {
			v.Diagnostic = "cleanup_waiting"
			if v.DeletingAt != nil && time.Since(*v.DeletingAt) > 5*time.Minute {
				v.Diagnostic = "cleanup_over_five_minutes"
			}
			_ = s.Repository.SaveE2BSandbox(ctx, v)
			return e
		}
		if result.Absent {
			op, e := s.Repository.E2BOperation(ctx, v.OperationID)
			if e != nil {
				return e
			}
			// A lost create response may still become visible after a 404. Keep its
			// slot until the original absolute TTL unless an exact UID was observed.
			if op.WriteOutcome == "Unknown" && v.ClaimUID == "" && !result.NamespaceGone && time.Now().Before(v.OriginalDeadline) {
				return nil
			}
			now := time.Now().UTC()
			v.State = "Deleted"
			v.TerminalAt = &now
			v.Diagnostic = ""
			if err = s.Repository.SaveE2BSandbox(ctx, v); err != nil {
				return err
			}
			op.State = "Deleted"
			return s.Repository.SaveE2BOperation(ctx, op)
		}
		return nil
	}
	c := s.Native.Clusters[v.ClusterID]
	if c == nil {
		return errors.New("cluster unavailable")
	}
	obj, err := c.Client.Resource(nativeapp.Instances).Namespace(v.Namespace).Get(ctx, v.ID, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return s.markDeleting(ctx, id, "claim_deleted")
	}
	if err != nil {
		return err
	}
	if string(obj.GetUID()) != v.ClaimUID || !nativeapp.OwnedInstance(obj, *v) || fingerprint(obj) != v.Fingerprint {
		return s.markDeleting(ctx, id, "native_identity_or_configuration_changed")
	}
	if err := s.definitionError(ctx, v, obj); err != nil {
		if errors.Is(err, nativeapp.ErrIdentity) {
			return s.markDeleting(ctx, id, "definition_identity_or_configuration_changed")
		}
		return err
	}
	observedPod, _, _ := unstructured.NestedString(obj.Object, "status", "podUID")
	if observedPod != "" && observedPod != v.PodUID {
		return s.markDeleting(ctx, id, "execution_identity_changed")
	}
	if v.PendingDeadline != nil {
		b, e := s.Repository.E2BBinding(ctx, v.BindingID)
		if e != nil {
			return e
		}
		principal, _, e := s.validateBinding(ctx, b)
		if e != nil {
			return e
		}
		return s.applyDeadline(ctx, principal, v)
	}
	if nativeapp.ExecutionReady(obj, time.Now()) && c.Execution != nil {
		_, _, err = c.Execution.Probe(ctx, target(v))
		if errors.Is(err, execution.ErrIdentity) {
			return s.markDeleting(ctx, id, "execution_identity_changed")
		}
		if err != nil {
			// A rejected pinned identity must never be silently replaced. Read/proxy
			// outages alone do not prove a restart; access remains fail-closed.
			v.Diagnostic = "execution_probe_failed"
			return s.Repository.SaveE2BSandbox(ctx, v)
		}
	}
	return nil
}

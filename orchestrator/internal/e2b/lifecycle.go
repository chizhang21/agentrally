package e2b

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/execution"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/nativeapp"
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type CreateRequest struct {
	TemplateID string            `json:"templateID"`
	Timeout    *int              `json:"timeout,omitempty"`
	Metadata   map[string]string `json:"metadata,omitempty"`
	EnvVars    map[string]string `json:"envVars,omitempty"`
	AutoPause  bool              `json:"autoPause,omitempty"`
	AutoResume *struct {
		Enabled bool `json:"enabled"`
	} `json:"autoResume,omitempty"`
	AutoPauseMemory     json.RawMessage            `json:"autoPauseMemory,omitempty"`
	MCP                 map[string]json.RawMessage `json:"mcp,omitempty"`
	IAM                 map[string]json.RawMessage `json:"iam,omitempty"`
	Network             map[string]json.RawMessage `json:"network,omitempty"`
	VolumeMounts        []json.RawMessage          `json:"volumeMounts,omitempty"`
	AllowInternetAccess *bool                      `json:"allow_internet_access,omitempty"`
}
type Sandbox struct {
	SandboxID       string `json:"sandboxID"`
	TemplateID      string `json:"templateID"`
	ClientID        string `json:"clientID"`
	EnvdVersion     string `json:"envdVersion"`
	EnvdAccessToken string `json:"envdAccessToken"`
	Domain          string `json:"domain"`
}
type Detail struct {
	SandboxID   string            `json:"sandboxID"`
	TemplateID  string            `json:"templateID"`
	ClientID    string            `json:"clientID"`
	EnvdVersion string            `json:"envdVersion"`
	CPUCount    int               `json:"cpuCount"`
	MemoryMB    int               `json:"memoryMB"`
	DiskSizeMB  int               `json:"diskSizeMB"`
	StartedAt   time.Time         `json:"startedAt"`
	EndAt       time.Time         `json:"endAt"`
	State       string            `json:"state"`
	Metadata    map[string]string `json:"metadata"`
}

func interval(b *metadata.E2BBinding, value *int) (int, error) {
	n := b.Limits.DefaultTimeoutSeconds
	if value != nil {
		n = *value
	}
	if n < 1 || n > b.Limits.MaxTimeoutSeconds {
		return 0, failure(400, "invalid_timeout", "Timeout is outside binding limits")
	}
	return n, nil
}
func validateCreate(in CreateRequest) error {
	if in.AutoPause || in.AutoResume != nil && in.AutoResume.Enabled || len(in.MCP) > 0 || len(in.IAM) > 0 || len(in.Network) > 0 || len(in.VolumeMounts) > 0 || in.AllowInternetAccess != nil {
		return failure(501, "feature_not_supported", "Requested feature is not supported")
	}
	if in.TemplateID == "" {
		return failure(400, "invalid_request", "templateID is required")
	}
	m, _ := json.Marshal(in.Metadata)
	e, _ := json.Marshal(in.EnvVars)
	if len(in.Metadata) > 32 || len(m) > 8<<10 || len(in.EnvVars) > 128 || len(e) > 64<<10 {
		return failure(413, "payload_too_large", "Metadata or environment exceeds limit")
	}
	for k := range in.EnvVars {
		if !validEnvName(k) || (strings.HasPrefix(k, "AGENTRALLY_") || strings.HasPrefix(k, "ARALLY_")) {
			return failure(400, "invalid_request", "Invalid or reserved environment name")
		}
	}
	return nil
}
func (s *Service) transaction(ctx context.Context, fn func(metadata.Repository) error) error {
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		err = s.Repository.Transaction(ctx, fn)
		if !errors.Is(err, metadata.ErrConflict) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 10 * time.Millisecond):
		}
	}
	return err
}
func sqlAccess(ctx context.Context, r metadata.Repository, a Access, create bool) (*metadata.E2BBinding, error) {
	key, err := r.E2BKey(ctx, a.Key.ID)
	if err != nil {
		return nil, err
	}
	if key.RevokedAt != nil || key.ExpiresAt != nil && !time.Now().Before(*key.ExpiresAt) {
		return nil, failure(401, "invalid_api_key", "Credential expired or revoked")
	}
	b, err := r.E2BBinding(ctx, a.Binding.ID)
	if err != nil {
		return nil, err
	}
	if b.RetiredAt != nil || b.State != "Active" && b.State != "Draining" {
		return nil, failure(403, "binding_disabled", "Binding is disabled")
	}
	if create && b.State != "Active" {
		return nil, failure(409, "binding_draining", "Binding is draining")
	}
	account, err := r.UserID(ctx, b.PrincipalUserID)
	if err != nil && !errors.Is(err, metadata.ErrNotFound) {
		return nil, err
	}
	user := account.Profile
	if user.ID == "" || user.PlatformAdmin || user.Disabled || user.MustChangePassword {
		return nil, failure(403, "principal_forbidden", "Principal is not permitted")
	}
	if _, err = nativeapp.Role(ctx, r, user, b.ClusterID, b.AgentGroupUID); err != nil {
		return nil, failure(403, "principal_forbidden", "Group membership is required")
	}
	return b, nil
}
func consume(b *metadata.E2BBinding, create bool, now time.Time) error {
	elapsed := max(0., now.Sub(b.RateAt).Seconds())
	b.CreateTokens = min(float64(b.Limits.CreateBurst), b.CreateTokens+elapsed*float64(b.Limits.CreateRatePerMinute)/60)
	b.RequestTokens = min(float64(b.Limits.RequestBurst), b.RequestTokens+elapsed*float64(b.Limits.RequestRatePerMinute)/60)
	b.RateAt = now
	ptr := &b.RequestTokens
	if create {
		ptr = &b.CreateTokens
	}
	if *ptr < 1 {
		return failure(429, "rate_limited", "Binding request rate exceeded")
	}
	*ptr -= 1
	return nil
}
func (s *Service) Rate(ctx context.Context, a Access) error {
	return dep(s.transaction(ctx, func(r metadata.Repository) error {
		b, err := sqlAccess(ctx, r, a, false)
		if err != nil {
			return err
		}
		if err = consume(b, false, time.Now().UTC()); err != nil {
			return err
		}
		return r.SaveE2BBinding(ctx, b)
	}))
}
func (s *Service) reserve(ctx context.Context, a Access, in CreateRequest, p Profile, seconds int, idem string) (*metadata.E2BSandbox, bool, error) {
	raw, _ := json.Marshal(in)
	requestHash := hash(raw)
	idemHash := ""
	if idem != "" {
		if len(idem) > 256 {
			return nil, false, failure(400, "invalid_request", "Idempotency-Key is too long")
		}
		idemHash = hash([]byte(idem))
	}
	var out *metadata.E2BSandbox
	existing := false
	err := s.transaction(ctx, func(r metadata.Repository) error {
		b, err := sqlAccess(ctx, r, a, true)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if err = consume(b, true, now); err != nil {
			return err
		}
		if idemHash != "" {
			op, e := r.E2BIdempotency(ctx, b.ID, idemHash)
			if e == nil {
				if op.RequestHash != requestHash {
					return failure(409, "idempotency_conflict", "Idempotency key has a different request")
				}
				v, e := r.E2BSandbox(ctx, op.SandboxID)
				if e != nil {
					return e
				}
				if v.State != "Ready" || !now.Before(v.Deadline) {
					return failure(409, "idempotency_conflict", "Operation is in progress or terminal")
				}
				out = v
				existing = true
				return r.SaveE2BBinding(ctx, b)
			}
			if !errors.Is(e, metadata.ErrNotFound) {
				return e
			}
		}
		// The binding CAS serializes rate and slot admission across every key/replica.
		if err = r.SaveE2BBinding(ctx, b); err != nil {
			return err
		}
		all, err := r.E2BSandboxes(ctx, b.ID)
		if err != nil {
			return err
		}
		count := 0
		for _, v := range all {
			if !v.Terminal() {
				count++
			}
		}
		if count >= b.Limits.MaxSandboxes {
			return failure(429, "sandbox_limit", "Binding sandbox limit reached")
		}
		id, err := sandboxID()
		if err != nil {
			return err
		}
		operation, err := api.NewID()
		if err != nil {
			return err
		}
		snapshot, profileHash := p.Snapshot()
		deadline := now.Add(time.Duration(seconds) * time.Second).Truncate(time.Second)
		out = &metadata.E2BSandbox{NativeKind: "AgentInstance", ID: id, BindingID: b.ID, OperationID: operation, CreatingKeyID: a.Key.ID, ClusterID: b.ClusterID, GroupName: b.AgentGroupName, GroupUID: b.AgentGroupUID, Namespace: b.Namespace, NamespaceUID: b.NamespaceUID, ProfileID: p.ID, ProfileHash: profileHash, Profile: snapshot, TemplateID: in.TemplateID, Metadata: in.Metadata, State: "Reserved", CreatedAt: now, Deadline: deadline, OriginalDeadline: deadline, LeaseOwner: s.ReplicaID, LeaseUntil: now.Add(50 * time.Second)}
		if out.Metadata == nil {
			out.Metadata = map[string]string{}
		}
		if err = r.CreateE2BSandbox(ctx, out); err != nil {
			if errors.Is(err, metadata.ErrExists) {
				return metadata.ErrConflict
			}
			return err
		}
		return r.CreateE2BOperation(ctx, &metadata.E2BOperation{ID: operation, BindingID: b.ID, IdempotencyHash: idemHash, RequestHash: requestHash, SandboxID: id, State: "Reserved", WriteOutcome: "NotAttempted", RetainUntil: now.Add(24 * time.Hour)})
	})
	return out, existing, dep(err)
}
func nativeDefinitionSpec(v *metadata.E2BSandbox, p Profile, env map[string]string) map[string]any {
	runtime := p.Runtime

	combined := map[string]string{}
	for _, e := range runtime.Env {
		combined[e.Name] = e.Value
	}
	for k, value := range env {
		combined[k] = value
	}
	combined["HOME"] = "/tmp/e2b"
	limits, _ := json.Marshal(p.Limits)
	combined["AGENTRALLY_ENVD_LIMITS"] = string(limits)
	combined["AGENTRALLY_E2B_SANDBOX_ID"] = v.ID
	combined["AGENTRALLY_ENVD_DEADLINE"] = v.Deadline.UTC().Format(time.RFC3339)
	runtime.Env = nil
	keys := []string{}
	for k := range combined {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	raw, _ := json.Marshal(runtime)
	var runtimeMap map[string]any
	_ = json.Unmarshal(raw, &runtimeMap)
	values := []any{}
	for _, k := range keys {
		values = append(values, map[string]any{"name": k, "value": strings.ReplaceAll(combined[k], "$", "$$")})
	}
	runtimeMap["env"] = values
	return map[string]any{"agentGroupRef": map[string]any{"name": v.GroupName}, "template": "generic", "container": runtimeMap, "security": map[string]any{"profile": "Restricted"}}
}
func nativeSpec(v *metadata.E2BSandbox) map[string]any {
	return map[string]any{"agentGroupRef": map[string]any{"name": v.GroupName}, "definitionRef": map[string]any{"name": v.ID}, "revision": v.DefinitionRevision, "operatingMode": "Running", "lifecycle": map[string]any{"shutdownTime": v.Deadline.UTC().Format(time.RFC3339), "shutdownPolicy": "Delete"}}
}
func annotations(v *metadata.E2BSandbox) map[string]string {
	m, _ := json.Marshal(v.Metadata)
	return map[string]string{"arally.io/e2b-binding-id": v.BindingID, "arally.io/e2b-sandbox-id": v.ID, "arally.io/e2b-operation-id": v.OperationID, "arally.io/e2b-profile-hash": v.ProfileHash, "arally.io/e2b-metadata": string(m)}
}
func fingerprint(obj *unstructured.Unstructured) string {
	copy := obj.DeepCopy()
	spec, _, _ := unstructured.NestedMap(copy.Object, "spec")
	if lifecycle, ok := spec["lifecycle"].(map[string]any); ok {
		delete(lifecycle, "shutdownTime")
	}
	data, _ := json.Marshal(spec)
	return hash(data)
}
func target(v *metadata.E2BSandbox) execution.Target {
	return execution.Target{ClusterID: v.ClusterID, GroupUID: v.GroupUID, Namespace: v.Namespace, NamespaceUID: v.NamespaceUID, ClaimName: v.ID, ClaimUID: v.ClaimUID, PodUID: v.PodUID, ContainerID: v.ContainerID}
}
func (s *Service) Create(ctx context.Context, a Access, in CreateRequest, idem string) (Sandbox, error) {
	var empty Sandbox
	if err := validateCreate(in); err != nil {
		return empty, err
	}
	id, ok := a.Binding.TemplateAliases[in.TemplateID]
	if !ok {
		return empty, failure(400, "template_not_mapped", "Template alias is not configured")
	}
	p, ok := s.Profiles[id]
	if !ok {
		return empty, failure(503, "profile_unavailable", "Approved profile unavailable")
	}
	seconds, err := interval(a.Binding, in.Timeout)
	if err != nil {
		return empty, err
	}
	if a.Binding.State != "Active" {
		return empty, failure(409, "binding_draining", "Binding is draining")
	}
	if err = s.executionHealth(ctx, a.Binding); err != nil {
		return empty, err
	}
	v, existing, err := s.reserve(ctx, a, in, p, seconds, idem)
	if err != nil {
		return empty, err
	}
	if existing {
		if _, err = s.live(ctx, a, v.ID, false); err != nil {
			return empty, err
		}
		return s.grant(ctx, a, v)
	}
	recordScope(ctx, a, v)
	ready := false
	defer func() {
		if !ready {
			cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = s.markDeleting(cleanup, v.ID, "create_incomplete")
			_ = s.reconcileOne(cleanup, v.ID)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	ctx, deadlineCancel := context.WithDeadline(ctx, v.Deadline)
	defer deadlineCancel()
	err = s.transaction(ctx, func(r metadata.Repository) error {
		op, e := r.E2BOperation(ctx, v.OperationID)
		if e != nil {
			return e
		}
		op.State = "Creating"
		op.WriteOutcome = "Unknown"
		if e = r.SaveE2BOperation(ctx, op); e != nil {
			return e
		}
		current, e := r.E2BSandbox(ctx, v.ID)
		if e != nil {
			return e
		}
		if current.State != "Reserved" && current.State != "Creating" {
			return metadata.ErrConflict
		}
		current.State = "Creating"
		if e = r.SaveE2BSandbox(ctx, current); e != nil {
			return e
		}
		v = current
		return nil
	})
	if err != nil {
		return empty, failure(504, "sandbox_create_incomplete", "Create could not be completed")
	}
	if err = s.createDefinition(ctx, a, v, p, in.EnvVars); err != nil {
		return empty, failure(504, "sandbox_create_incomplete", "Definition publication did not complete; cleanup is tracked")
	}
	obj, err := s.Native.CreateInstance(ctx, a.Principal, claimRef(v).Group, v.ID, nativeSpec(v), annotations(v))
	if err != nil {
		if apierrors.IsInvalid(err) || apierrors.IsForbidden(err) || apierrors.IsBadRequest(err) {
			_ = s.transaction(context.WithoutCancel(ctx), func(r metadata.Repository) error {
				op, e := r.E2BOperation(context.WithoutCancel(ctx), v.OperationID)
				if e != nil {
					return e
				}
				op.WriteOutcome = "Rejected"
				return r.SaveE2BOperation(context.WithoutCancel(ctx), op)
			})
		}
		return empty, failure(504, "sandbox_create_incomplete", "Native creation did not complete; cleanup is tracked")
	}
	v.ClaimUID = string(obj.GetUID())
	v.Fingerprint = fingerprint(obj)
	if err = s.transaction(ctx, func(r metadata.Repository) error {
		op, e := r.E2BOperation(ctx, v.OperationID)
		if e != nil {
			return e
		}
		op.WriteOutcome = "Accepted"
		if e = r.SaveE2BOperation(ctx, op); e != nil {
			return e
		}
		current, e := r.E2BSandbox(ctx, v.ID)
		if e != nil {
			return e
		}
		if current.State != "Creating" {
			return metadata.ErrConflict
		}
		current.ClaimUID = v.ClaimUID
		current.Fingerprint = v.Fingerprint
		if e = r.SaveE2BSandbox(ctx, current); e != nil {
			return e
		}
		v = current
		return nil
	}); err != nil {
		return empty, failure(504, "sandbox_create_incomplete", "Create acknowledgement incomplete; cleanup is tracked")
	}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		obj, err = s.Native.GetInstance(ctx, a.Principal, claimRef(v))
		if err == nil && nativeapp.OwnedInstance(obj, *v) && fingerprint(obj) == v.Fingerprint && nativeapp.ExecutionReady(obj, time.Now()) && s.definitionMatches(ctx, v, obj) {
			probeCtx, stop := context.WithTimeout(ctx, 3*time.Second)
			pod, container, e := s.probe(probeCtx, v)
			stop()
			if e == nil {
				v.PodUID = pod
				v.ContainerID = container
				now := time.Now().UTC()
				v.FirstReadyAt = &now
				v.State = "Ready"
				v.LeaseUntil = time.Time{}
				v.LeaseOwner = ""
				if e = s.transaction(ctx, func(r metadata.Repository) error {
					current, err := r.E2BSandbox(ctx, v.ID)
					if err != nil {
						return err
					}
					if current.State != "Creating" {
						return metadata.ErrConflict
					}
					current.PodUID = pod
					current.ContainerID = container
					current.FirstReadyAt = &now
					current.State = "Ready"
					current.LeaseUntil = time.Time{}
					current.LeaseOwner = ""
					if err = r.SaveE2BSandbox(ctx, current); err != nil {
						return err
					}
					op, err := r.E2BOperation(ctx, v.OperationID)
					if err != nil {
						return err
					}
					op.State = "Ready"
					if err = r.SaveE2BOperation(ctx, op); err != nil {
						return err
					}
					v = current
					return nil
				}); e != nil {
					check, stop := context.WithTimeout(context.Background(), 2*time.Second)
					persisted, readErr := s.Repository.E2BSandbox(check, v.ID)
					stop()
					if readErr == nil && persisted.State == "Ready" {
						ready = true
					}
					return empty, failure(504, "sandbox_create_incomplete", "Create readiness acknowledgement incomplete")
				}
				ready = true
				response, grantErr := s.grant(ctx, a, v)
				if grantErr != nil {
					return empty, failure(504, "sandbox_create_incomplete", "Sandbox is ready; connect or list to recover")
				}
				return response, nil
			}
		}
		select {
		case <-ctx.Done():
			return empty, failure(504, "sandbox_create_timeout", "Sandbox did not become usable before the deadline; cleanup is tracked")
		case <-tick.C:
		}
	}
}
func (s *Service) grant(ctx context.Context, a Access, v *metadata.E2BSandbox) (Sandbox, error) {
	value, err := token("ae2bd_")
	if err != nil {
		return Sandbox{}, err
	}
	g := &metadata.E2BGrant{Hash: hash([]byte(value)), KeyID: a.Key.ID, BindingID: v.BindingID, SandboxID: v.ID, ClaimUID: v.ClaimUID, PodUID: v.PodUID, ContainerID: v.ContainerID, IssuedAt: time.Now().UTC()}
	if err = s.Repository.CreateE2BGrant(ctx, g); err != nil {
		return Sandbox{}, dep(err)
	}
	return Sandbox{v.ID, v.TemplateID, v.BindingID, "0.5.2", value, s.PublicURL.Hostname()}, nil
}
func (s *Service) live(ctx context.Context, a Access, id string, allowExpired bool) (*metadata.E2BSandbox, error) {
	v, err := s.Repository.E2BSandbox(ctx, id)
	if err != nil {
		return nil, dep(err)
	}
	if v.NativeKind != "AgentInstance" {
		return nil, failure(409, "native_contract_changed", "Sandbox belongs to the previous Operator API; recreate it after migration")
	}
	if v.BindingID != a.Binding.ID || v.Terminal() {
		return nil, failure(404, "sandbox_not_found", "Sandbox not found")
	}
	recordScope(ctx, a, v)
	if allowExpired {
		return v, nil
	}
	if !time.Now().Before(v.Deadline) || v.State == "Deleting" {
		return nil, failure(404, "sandbox_not_found", "Sandbox not found")
	}
	if v.State != "Ready" {
		return nil, failure(409, "sandbox_not_running", "Sandbox is not ready")
	}
	obj, err := s.Native.GetInstance(ctx, a.Principal, claimRef(v))
	if errors.Is(err, nativeapp.ErrIdentity) || apierrors.IsNotFound(err) {
		_ = s.markDeleting(ctx, id, "native_identity_changed")
		return nil, failure(409, "sandbox_not_running", "Execution identity changed")
	}
	if err != nil {
		return nil, dep(err)
	}
	if !nativeapp.OwnedInstance(obj, *v) || fingerprint(obj) != v.Fingerprint {
		_ = s.markDeleting(ctx, id, "native_configuration_changed")
		return nil, failure(409, "configuration_changed", "Native sandbox configuration changed")
	}
	shutdown, _, _ := unstructured.NestedString(obj.Object, "spec", "lifecycle", "shutdownTime")
	nativeDeadline, err := time.Parse(time.RFC3339, shutdown)
	if err != nil || !time.Now().Before(nativeDeadline) {
		return nil, failure(404, "sandbox_not_found", "Sandbox expired")
	}
	if nativeDeadline.Before(v.Deadline) {
		v.Deadline = nativeDeadline
	}
	if err := s.definitionError(ctx, v, obj); err != nil {
		if errors.Is(err, nativeapp.ErrIdentity) {
			return nil, failure(409, "configuration_changed", "Definition binding changed")
		}
		return nil, dep(err)
	}
	if !nativeapp.ExecutionReady(obj, time.Now()) {
		return nil, failure(409, "sandbox_not_running", "Sandbox execution is not ready")
	}
	pod, _, _ := unstructured.NestedString(obj.Object, "status", "podUID")
	if pod != v.PodUID {
		_ = s.markDeleting(ctx, id, "execution_identity_changed")
		return nil, failure(409, "sandbox_not_running", "Execution identity changed")
	}
	probe, stop := context.WithTimeout(ctx, 3*time.Second)
	_, _, probeErr := s.probe(probe, v)
	stop()
	if errors.Is(probeErr, execution.ErrIdentity) {
		_ = s.markDeleting(ctx, id, "execution_identity_changed")
		return nil, failure(409, "sandbox_not_running", "Execution identity changed")
	}
	if probeErr != nil {
		return nil, failure(503, "execution_unavailable", "Execution access unavailable")
	}
	return v, nil
}
func detail(v *metadata.E2BSandbox) (Detail, error) {
	var p Profile
	if err := json.Unmarshal(v.Profile, &p); err != nil {
		return Detail{}, err
	}
	if v.FirstReadyAt == nil {
		return Detail{}, errors.New("sandbox has no readiness time")
	}
	return Detail{v.ID, v.TemplateID, v.BindingID, "0.5.2", p.Advertised.CPUCount, p.Advertised.MemoryMB, p.Advertised.DiskSizeMB, *v.FirstReadyAt, v.Deadline, "running", v.Metadata}, nil
}
func (s *Service) Inspect(ctx context.Context, a Access, id string) (Detail, error) {
	v, err := s.live(ctx, a, id, false)
	if err != nil {
		return Detail{}, err
	}
	return detail(v)
}
func (s *Service) Connect(ctx context.Context, a Access, id string, timeout *int, memory *bool) (Sandbox, error) {
	if memory != nil && !*memory {
		return Sandbox{}, failure(501, "feature_not_supported", "Reboot is not supported")
	}
	v, err := s.live(ctx, a, id, false)
	if err != nil {
		return Sandbox{}, err
	}
	seconds, err := interval(a.Binding, timeout)
	if err != nil {
		return Sandbox{}, err
	}
	deadline := time.Now().UTC().Add(time.Duration(seconds) * time.Second).Truncate(time.Second)
	if deadline.After(v.Deadline) {
		if err = s.setDeadline(ctx, a, id, deadline); err != nil {
			return Sandbox{}, err
		}
		v, err = s.live(ctx, a, id, false)
		if err != nil {
			return Sandbox{}, err
		}
	}
	return s.grant(ctx, a, v)
}
func (s *Service) SetTimeout(ctx context.Context, a Access, id string, timeout int) error {
	seconds, err := interval(a.Binding, &timeout)
	if err != nil {
		return err
	}
	return s.setDeadline(ctx, a, id, time.Now().UTC().Add(time.Duration(seconds)*time.Second).Truncate(time.Second))
}
func (s *Service) setDeadline(ctx context.Context, a Access, id string, deadline time.Time) error {
	v, err := s.live(ctx, a, id, false)
	if err != nil {
		return err
	}
	if a.Binding.State == "Draining" && deadline.After(v.Deadline) {
		return failure(409, "binding_draining", "Draining bindings cannot extend deadlines")
	}
	err = s.transaction(ctx, func(r metadata.Repository) error {
		b, e := sqlAccess(ctx, r, a, false)
		if e != nil {
			return e
		}
		current, e := r.E2BSandbox(ctx, id)
		if e != nil {
			return e
		}
		if current.State != "Ready" || !time.Now().Before(current.Deadline) || current.PendingDeadline != nil || !current.LeaseUntil.Before(time.Now()) {
			return failure(409, "deadline_conflict", "Sandbox is changing or expired")
		}
		if b.State == "Draining" && deadline.After(current.Deadline) {
			return failure(409, "binding_draining", "Binding is draining")
		}
		current.PendingDeadline = &deadline
		current.LeaseOwner = s.ReplicaID
		current.LeaseUntil = time.Now().Add(10 * time.Second)
		if e = r.SaveE2BSandbox(ctx, current); e != nil {
			return e
		}
		v = current
		return nil
	})
	if err != nil {
		return dep(err)
	}
	if err = s.applyDeadline(ctx, a.Principal, v); err != nil {
		return failure(504, "deadline_update_incomplete", "Deadline update is tracked but not acknowledged")
	}
	return nil
}
func (s *Service) applyDeadline(ctx context.Context, p nativeapp.Principal, v *metadata.E2BSandbox) error {
	if v.PendingDeadline == nil {
		return nil
	}
	pending := *v.PendingDeadline
	obj, err := s.Native.GetInstance(ctx, p, claimRef(v))
	if err != nil {
		return err
	}
	if !nativeapp.OwnedInstance(obj, *v) || fingerprint(obj) != v.Fingerprint {
		return nativeapp.ErrIdentity
	}
	// Do not publish an expired extension or resurrect an original expired Claim.
	existing, _, _ := unstructured.NestedString(obj.Object, "spec", "lifecycle", "shutdownTime")
	nativeTime, err := time.Parse(time.RFC3339, existing)
	if err != nil || !time.Now().Before(minTime(v.Deadline, nativeTime)) {
		return nativeapp.ErrNotReady
	}
	if existing != pending.UTC().Format(time.RFC3339) {
		_ = unstructured.SetNestedField(obj.Object, pending.UTC().Format(time.RFC3339), "spec", "lifecycle", "shutdownTime")
		obj, err = s.Native.UpdateInstance(ctx, p, claimRef(v), obj)
		if err != nil {
			return err
		}
	}
	if err = s.transaction(ctx, func(r metadata.Repository) error {
		current, e := r.E2BSandbox(ctx, v.ID)
		if e != nil {
			return e
		}
		if current.State != "Ready" || current.PendingDeadline == nil || !current.PendingDeadline.Equal(pending) {
			return metadata.ErrConflict
		}
		current.Deadline = pending
		return r.SaveE2BSandbox(ctx, current)
	}); err != nil {
		return err
	}
	wait, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		if nativeapp.ExecutionReady(obj, time.Now()) && s.definitionMatches(ctx, v, obj) {
			probe, stop := context.WithTimeout(wait, 2*time.Second)
			pod, container, e := s.probe(probe, v)
			stop()
			if e == nil && pod == v.PodUID && container == v.ContainerID {
				return s.transaction(wait, func(r metadata.Repository) error {
					current, e := r.E2BSandbox(wait, v.ID)
					if e != nil {
						return e
					}
					if current.State != "Ready" || current.PendingDeadline == nil || !current.PendingDeadline.Equal(pending) {
						return metadata.ErrConflict
					}
					current.Deadline = pending
					current.PendingDeadline = nil
					current.LeaseUntil = time.Time{}
					current.LeaseOwner = ""
					return r.SaveE2BSandbox(wait, current)
				})
			}
		}
		select {
		case <-wait.Done():
			return wait.Err()
		case <-tick.C:
		}
		obj, err = s.Native.GetInstance(wait, p, claimRef(v))
		if err != nil {
			return err
		}
	}
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func (s *Service) markDeleting(ctx context.Context, id, diagnostic string) error {
	return s.transaction(ctx, func(r metadata.Repository) error {
		v, err := r.E2BSandbox(ctx, id)
		if err != nil {
			return err
		}
		if v.Terminal() {
			return nil
		}
		v.State = "Deleting"
		if v.DeletingAt == nil {
			now := time.Now().UTC()
			v.DeletingAt = &now
		}
		v.PendingDeadline = nil
		v.Diagnostic = diagnostic
		v.LeaseUntil = time.Time{}
		v.LeaseOwner = ""
		return r.SaveE2BSandbox(ctx, v)
	})
}
func (s *Service) Kill(ctx context.Context, a Access, id string) error {
	v, err := s.live(ctx, a, id, true)
	if err != nil {
		return err
	}
	if err = s.markDeleting(ctx, id, "kill_requested"); err != nil {
		return dep(err)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	_ = s.reconcileOne(cleanup, v.ID)
	return nil
}
func (s *Service) DataAccess(ctx context.Context, value, id, port string) (Access, *metadata.E2BSandbox, error) {
	var empty Access
	if !s.Enabled {
		return empty, nil, failure(503, "feature_disabled", "E2B interface is disabled")
	}
	if !strings.HasPrefix(value, "ae2bd_") || len(value) != 49 {
		return empty, nil, failure(401, "invalid_access_token", "Invalid access token")
	}
	g, err := s.Repository.E2BGrant(ctx, hash([]byte(value)))
	if errors.Is(err, metadata.ErrNotFound) {
		return empty, nil, failure(401, "invalid_access_token", "Invalid access token")
	}
	if err != nil {
		return empty, nil, dep(err)
	}
	if g.RevokedAt != nil || g.SandboxID != id || port != "49983" {
		return empty, nil, failure(401, "invalid_access_token", "Invalid grant routing context")
	}
	k, err := s.Repository.E2BKey(ctx, g.KeyID)
	if err != nil {
		return empty, nil, dep(err)
	}
	a, err := s.keyAccess(ctx, k)
	if err != nil {
		return empty, nil, err
	}
	v, err := s.live(ctx, a, id, false)
	if err != nil {
		return empty, nil, err
	}
	if g.BindingID != v.BindingID || g.ClaimUID != v.ClaimUID || g.PodUID != v.PodUID || g.ContainerID != v.ContainerID {
		return empty, nil, failure(401, "invalid_access_token", "Execution grant no longer valid")
	}
	return a, v, nil
}

package e2b

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/clusters"
	"agentrally/orchestrator/internal/execution"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/nativeapp"
	"agentrally/orchestrator/internal/store"
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type Error struct {
	Status        int
	Code, Message string
	cause         error
}

func (e *Error) Error() string { return e.Code }
func (e *Error) Unwrap() error { return e.cause }
func failure(status int, code, message string) error {
	return &Error{Status: status, Code: code, Message: message}
}
func dep(err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return err
	}
	if errors.Is(err, metadata.ErrConflict) || errors.Is(err, metadata.ErrExists) {
		return failure(409, "conflict", "Resource changed; retry after refresh")
	}
	if errors.Is(err, metadata.ErrNotFound) {
		return failure(404, "not_found", "Resource not found")
	}
	return &Error{Status: 503, Code: "dependency_unavailable", Message: "Dependency unavailable", cause: err}
}

type Service struct {
	Repository metadata.Repository
	Native     *nativeapp.Application
	Profiles   map[string]Profile
	PublicURL  *url.URL
	Enabled    bool
	ReplicaID  string
	Metrics    *Metrics
	Audit      *slog.Logger
}

func New(repo metadata.Repository, registry clusters.Registry, profiles map[string]Profile, origin string, enabled bool) (*Service, error) {
	configured := false
	for _, c := range registry {
		if c.Execution != nil {
			configured = true
		}
	}
	if enabled && !configured {
		return nil, errors.New("E2B execution access is unavailable in this release")
	}
	u, err := url.Parse(origin)
	if (enabled || origin != "") && (err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "") {
		return nil, errors.New("enabled E2B requires HTTPS root public URL and approved profiles")
	}
	if enabled && len(profiles) == 0 {
		return nil, errors.New("enabled E2B requires approved profiles")
	}
	id, err := api.NewID()
	if err != nil {
		return nil, err
	}
	return &Service{repo, &nativeapp.Application{Repository: repo, Clusters: registry}, profiles, u, enabled, id, &Metrics{}, nil}, nil
}

// Authority matches the Host routing boundary, normalizing case and default ports.
func Authority(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.ToLower(u.Host)
	if u.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	}
	if u.Scheme == "http" {
		host = strings.TrimSuffix(host, ":80")
	}
	return host
}
func token(prefix string) (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b[:]), nil
}
func sandboxID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "sbx-" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:])), nil
}
func defaults(l api.E2BLimits) (api.E2BLimits, error) {
	if l.MaxSandboxes == 0 {
		l.MaxSandboxes = 20
	}
	if l.DefaultTimeoutSeconds == 0 {
		l.DefaultTimeoutSeconds = 300
	}
	if l.MaxTimeoutSeconds == 0 {
		l.MaxTimeoutSeconds = 3600
	}
	if l.CreateRatePerMinute == 0 {
		l.CreateRatePerMinute = 60
	}
	if l.CreateBurst == 0 {
		l.CreateBurst = 10
	}
	if l.RequestRatePerMinute == 0 {
		l.RequestRatePerMinute = 300
	}
	if l.RequestBurst == 0 {
		l.RequestBurst = 30
	}
	if l.MaxSandboxes < 1 || l.MaxSandboxes > 100 || l.DefaultTimeoutSeconds < 1 || l.DefaultTimeoutSeconds > l.MaxTimeoutSeconds || l.MaxTimeoutSeconds > 3600 || l.CreateRatePerMinute < 1 || l.CreateRatePerMinute > 60 || l.CreateBurst < 1 || l.CreateBurst > 10 || l.RequestRatePerMinute < 1 || l.RequestRatePerMinute > 300 || l.RequestBurst < 1 || l.RequestBurst > 30 {
		return l, failure(400, "invalid_limits", "Invalid binding limits")
	}
	return l, nil
}
func (s *Service) aliases(aliases map[string]string) error {
	if len(aliases) == 0 {
		return failure(400, "invalid_templates", "At least one template alias is required")
	}
	for alias, id := range aliases {
		if alias == "" || len(alias) > 128 {
			return failure(400, "invalid_templates", "Invalid template alias")
		}
		if _, ok := s.Profiles[id]; !ok {
			return failure(400, "invalid_templates", "Unknown approved profile")
		}
	}
	return nil
}
func groupRef(b *metadata.E2BBinding) nativeapp.GroupRef {
	return nativeapp.GroupRef{ClusterID: b.ClusterID, Name: b.AgentGroupName, UID: b.AgentGroupUID, Namespace: b.Namespace, NamespaceUID: b.NamespaceUID}
}
func claimRef(v *metadata.E2BSandbox) nativeapp.InstanceRef {
	return nativeapp.InstanceRef{Group: nativeapp.GroupRef{ClusterID: v.ClusterID, Name: v.GroupName, UID: v.GroupUID, Namespace: v.Namespace, NamespaceUID: v.NamespaceUID}, Name: v.ID, UID: v.ClaimUID}
}
func (s *Service) validateBinding(ctx context.Context, b *metadata.E2BBinding) (nativeapp.Principal, *unstructured.Unstructured, error) {
	var principal nativeapp.Principal
	user, err := s.Repository.UserID(ctx, b.PrincipalUserID)
	if err != nil && !errors.Is(err, metadata.ErrNotFound) {
		return principal, nil, dep(err)
	}
	principal.User = user.Profile
	if principal.User.ID == "" || principal.User.Disabled || principal.User.MustChangePassword || principal.User.PlatformAdmin {
		return principal, nil, failure(403, "principal_forbidden", "Binding principal is not permitted")
	}
	group, resolved, _, err := s.Native.AuthorizeGroup(ctx, principal, groupRef(b))
	if err != nil {
		if errors.Is(err, nativeapp.ErrIdentity) {
			if b.Version > 0 && b.State != "Invalid" {
				b.State = "Invalid"
				_ = s.Repository.SaveE2BBinding(ctx, b)
			}
			return principal, nil, failure(409, "binding_identity_changed", "Binding native identity changed")
		}
		if errors.Is(err, store.ErrForbidden) {
			return principal, nil, failure(403, "principal_forbidden", "Group membership is required")
		}
		return principal, nil, dep(err)
	}
	prewarm, _, _ := unstructured.NestedInt64(group.Object, "spec", "prewarming", "replicas")
	retention, _, _ := unstructured.NestedInt64(group.Object, "spec", "prewarming", "idleTTLSeconds")
	if prewarm != 0 || retention != 0 {
		return principal, nil, failure(409, "unsupported_group_policy", "E2B requires zero prewarming and idle retention")
	}
	if b.Namespace == "" {
		b.Namespace = resolved.Namespace
		b.NamespaceUID = resolved.NamespaceUID
	}
	return principal, group, nil
}
func (s *Service) executionHealth(ctx context.Context, b *metadata.E2BBinding) error {
	c := s.Native.Clusters[b.ClusterID]
	if c == nil || c.Execution == nil {
		return failure(503, "execution_unavailable", "Execution access is not configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if c.Execution.Health(ctx, b.ClusterID) != nil {
		return failure(503, "execution_unavailable", "Execution access unavailable")
	}
	return nil
}

func (s *Service) probe(ctx context.Context, v *metadata.E2BSandbox) (string, string, error) {
	c := s.Native.Clusters[v.ClusterID]
	if c == nil || c.Execution == nil {
		return "", "", failure(503, "execution_unavailable", "Execution access is not configured")
	}
	return c.Execution.Probe(ctx, target(v))
}

func (s *Service) BindingHealth(ctx context.Context, b *metadata.E2BBinding) api.E2BBindingHealth {
	health := api.E2BBindingHealth{CheckedAt: time.Now().UTC(), Native: "Unavailable", Execution: "Unavailable"}
	bounded, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	_, group, err := s.validateBinding(bounded, b)
	if err == nil && nativeapp.Ready(group, "Ready") {
		health.Native = "Ready"
	}
	if s.executionHealth(bounded, b) == nil {
		health.Execution = "Ready"
	}
	return health
}
func (s *Service) qualify(ctx context.Context, b *metadata.E2BBinding) error {
	c := s.Native.Clusters[b.ClusterID]
	if c == nil || c.Execution == nil {
		return failure(503, "execution_unavailable", "Execution access is not configured")
	}
	ctx, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	if err := c.Execution.Qualify(ctx, execution.Target{BindingID: b.ID, GroupName: b.AgentGroupName, ClusterID: b.ClusterID, GroupUID: b.AgentGroupUID, Namespace: b.Namespace, NamespaceUID: b.NamespaceUID}); err != nil {
		return failure(409, "group_not_dedicated", "Execution access could not verify a dedicated Group")
	}
	return nil
}
func (s *Service) CreateBinding(ctx context.Context, in api.E2BBindingCreate) (*metadata.E2BBinding, error) {
	if !s.Enabled {
		return nil, failure(503, "execution_unavailable", "E2B execution access is unavailable")
	}
	if !api.ValidName(in.Name) || !api.ValidID(in.PrincipalUserID) || in.AgentGroupUID == "" {
		return nil, failure(400, "invalid_binding", "Invalid binding identity")
	}
	limits, err := defaults(in.Limits)
	if err != nil {
		return nil, err
	}
	if err = s.aliases(in.TemplateAliases); err != nil {
		return nil, err
	}
	id, err := api.NewID()
	if err != nil {
		return nil, err
	}
	b := &metadata.E2BBinding{E2BBinding: api.E2BBinding{ID: id, Name: in.Name, ClusterID: in.ClusterID, AgentGroupName: in.AgentGroupName, AgentGroupUID: in.AgentGroupUID, PrincipalUserID: in.PrincipalUserID, TemplateAliases: in.TemplateAliases, Limits: limits, State: "Disabled", CreatedAt: time.Now().UTC()}, CreateTokens: float64(limits.CreateBurst), RequestTokens: float64(limits.RequestBurst), RateAt: time.Now().UTC()}
	_, group, err := s.validateBinding(ctx, b)
	if err != nil {
		return nil, err
	}
	if !nativeapp.Ready(group, "Ready") {
		return nil, failure(409, "group_not_ready", "AgentGroup is not ready")
	}
	if err = s.executionHealth(ctx, b); err != nil {
		return nil, err
	}
	if err = s.qualify(ctx, b); err != nil {
		return nil, err
	}
	claims, err := s.Native.Clusters[b.ClusterID].Client.Resource(nativeapp.Instances).Namespace(b.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, dep(err)
	}
	if len(claims.Items) != 0 {
		return nil, failure(409, "group_not_dedicated", "Use a dedicated AgentGroup without existing Claims")
	}
	if err = s.Repository.CreateE2BBinding(ctx, b); err != nil {
		return nil, dep(err)
	}
	return b, nil
}
func (s *Service) UpdateBinding(ctx context.Context, id string, in api.E2BBindingUpdate) (*metadata.E2BBinding, error) {
	if in.State != nil && *in.State == "Active" && !s.Enabled {
		return nil, failure(503, "execution_unavailable", "E2B execution access is unavailable")
	}
	b, err := s.Repository.E2BBinding(ctx, id)
	if err != nil {
		return nil, dep(err)
	}
	if b.Version != in.Version || b.RetiredAt != nil {
		return nil, failure(409, "conflict", "Binding version changed or retired")
	}
	if in.TemplateAliases != nil {
		if err = s.aliases(*in.TemplateAliases); err != nil {
			return nil, err
		}
		b.TemplateAliases = *in.TemplateAliases
	}
	if in.Limits != nil {
		b.Limits, err = defaults(*in.Limits)
		if err != nil {
			return nil, err
		}
	}
	if in.State != nil {
		switch *in.State {
		case "Active", "Draining", "Disabled":
		default:
			return nil, failure(400, "invalid_state", "Invalid binding state")
		}
		if b.State == "Invalid" {
			return nil, failure(409, "binding_identity_changed", "Invalid bindings cannot adopt replacement identities")
		}
		if *in.State == "Active" {
			_, group, e := s.validateBinding(ctx, b)
			if e != nil {
				return nil, e
			}
			if !nativeapp.Ready(group, "Ready") {
				return nil, failure(409, "group_not_ready", "AgentGroup is not ready")
			}
			if err = s.executionHealth(ctx, b); err != nil {
				return nil, err
			}
		}
		if *in.State == "Active" {
			if err = s.qualify(ctx, b); err != nil {
				return nil, err
			}
		}
		b.State = *in.State
	}
	if err = s.Repository.SaveE2BBinding(ctx, b); err != nil {
		return nil, dep(err)
	}
	return b, nil
}
func (s *Service) Retire(ctx context.Context, id string, version int64) error {
	return dep(s.Repository.Transaction(ctx, func(r metadata.Repository) error {
		b, err := r.E2BBinding(ctx, id)
		if err != nil {
			return err
		}
		if b.Version != version {
			return metadata.ErrConflict
		}
		items, err := r.E2BSandboxes(ctx, id)
		if err != nil {
			return err
		}
		for _, v := range items {
			if !v.Terminal() {
				return failure(409, "binding_in_use", "Binding has nonterminal sandboxes")
			}
		}
		now := time.Now().UTC()
		b.RetiredAt = &now
		b.State = "Disabled"
		if err = r.SaveE2BBinding(ctx, b); err != nil {
			return err
		}
		keys, err := r.E2BKeys(ctx, id)
		if err != nil {
			return err
		}
		for _, k := range keys {
			if k.RevokedAt == nil {
				k.RevokedAt = &now
				if err = r.SaveE2BKey(ctx, &k); err != nil {
					return err
				}
			}
		}
		return nil
	}))
}
func (s *Service) IssueKey(ctx context.Context, id string, in api.E2BKeyCreate) (string, *metadata.E2BKey, error) {
	if !s.Enabled {
		return "", nil, failure(503, "execution_unavailable", "E2B execution access is unavailable")
	}
	if len(in.Name) < 1 || len(in.Name) > 64 || in.ExpiresAt != nil && !in.ExpiresAt.After(time.Now()) {
		return "", nil, failure(400, "invalid_key", "Invalid credential name or expiry")
	}
	if in.ExpiresAt != nil {
		utc := in.ExpiresAt.UTC()
		in.ExpiresAt = &utc
	}
	b, err := s.Repository.E2BBinding(ctx, id)
	if err != nil {
		return "", nil, dep(err)
	}
	if b.RetiredAt != nil || b.State == "Invalid" {
		return "", nil, failure(409, "binding_invalid", "Binding is retired or invalid")
	}
	if _, _, err = s.validateBinding(ctx, b); err != nil {
		return "", nil, err
	}
	value, err := token("ae2bk_")
	if err != nil {
		return "", nil, err
	}
	keyID, err := api.NewID()
	if err != nil {
		return "", nil, err
	}
	k := &metadata.E2BKey{E2BKey: api.E2BKey{ID: keyID, BindingID: id, Name: in.Name, Prefix: value[:12], CreatedAt: time.Now().UTC(), ExpiresAt: in.ExpiresAt}, Hash: hash([]byte(value))}
	if err = s.Repository.CreateE2BKey(ctx, k); err != nil {
		return "", nil, dep(err)
	}
	return value, k, nil
}
func (s *Service) RevokeKey(ctx context.Context, binding, id string) error {
	return dep(s.Repository.Transaction(ctx, func(r metadata.Repository) error {
		k, err := r.E2BKey(ctx, id)
		if err != nil {
			return err
		}
		if k.BindingID != binding {
			return metadata.ErrNotFound
		}
		if k.RevokedAt == nil {
			now := time.Now().UTC()
			k.RevokedAt = &now
			return r.SaveE2BKey(ctx, k)
		}
		return nil
	}))
}

type Access struct {
	Binding   *metadata.E2BBinding
	Key       *metadata.E2BKey
	Principal nativeapp.Principal
}

func (s *Service) keyAccess(ctx context.Context, k *metadata.E2BKey) (Access, error) {
	var out Access
	if k.RevokedAt != nil || k.ExpiresAt != nil && !time.Now().Before(*k.ExpiresAt) {
		return out, failure(401, "invalid_api_key", "Credential expired or revoked")
	}
	b, err := s.Repository.E2BBinding(ctx, k.BindingID)
	if err != nil {
		return out, dep(err)
	}
	if b.RetiredAt != nil || b.State == "Disabled" || b.State == "Invalid" {
		return out, failure(403, "binding_disabled", "Binding is disabled or invalid")
	}
	p, _, err := s.validateBinding(ctx, b)
	if err != nil {
		return out, err
	}
	return Access{b, k, p}, nil
}
func (s *Service) Authenticate(ctx context.Context, value string) (Access, error) {
	if !s.Enabled {
		return Access{}, failure(503, "feature_disabled", "E2B interface is disabled")
	}
	if !strings.HasPrefix(value, "ae2bk_") || len(value) != 49 {
		return Access{}, failure(401, "invalid_api_key", "Invalid API key")
	}
	k, err := s.Repository.E2BKeyHash(ctx, hash([]byte(value)))
	if errors.Is(err, metadata.ErrNotFound) {
		return Access{}, failure(401, "invalid_api_key", "Invalid API key")
	}
	if err != nil {
		return Access{}, dep(err)
	}
	return s.keyAccess(ctx, k)
}

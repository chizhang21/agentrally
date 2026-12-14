// Package toolgateway configures and authorizes upstream agentgateway. It never
// proxies public MCP requests or reconciles native executions.
package toolgateway

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/clusters"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/nativeapp"
	"agentrally/orchestrator/internal/store"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"
)

type Config struct {
	Enabled                                                bool
	PublicURL, ControlURL, DataURL, AdminURL, ControlToken string
	AllowedOrigins                                         []string
	Port                                                   int
}
type Service struct {
	Repository metadata.Repository
	Native     *nativeapp.Application
	Config     Config
	Client     *http.Client
	Vault      *Vault
}
type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string                       { return e.Message }
func failure(status int, code, message string) error { return &Error{status, code, message} }
func hash(value string) string                       { v := sha256.Sum256([]byte(value)); return hex.EncodeToString(v[:]) }
func New(repo metadata.Repository, registry clusters.Registry, cfg Config, vault ...*Vault) (*Service, error) {
	if cfg.Port == 0 {
		cfg.Port = 3000
	}
	if cfg.Enabled {
		u, e := url.Parse(cfg.PublicURL)
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
			return nil, errors.New("tool gateway requires an HTTPS root public URL")
		}
		if len(cfg.ControlToken) < 32 || strings.ContainsAny(cfg.ControlToken, "\r\n") {
			return nil, errors.New("tool gateway requires a control credential of at least 32 bytes")
		}
		for _, value := range []string{cfg.ControlURL, cfg.DataURL, cfg.AdminURL} {
			u, e := url.Parse(value)
			if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") || u.Path != "" && u.Path != "/" {
				return nil, errors.New("invalid tool gateway private URL")
			}
		}
		for _, origin := range cfg.AllowedOrigins {
			u, e := url.Parse(origin)
			if e != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
				return nil, errors.New("tool gateway allowed origins must be exact HTTP(S) origins")
			}
		}
		if cfg.Port < 1024 || cfg.Port > 65535 {
			return nil, errors.New("invalid tool gateway listener port")
		}
	}
	s := &Service{Repository: repo, Native: &nativeapp.Application{Repository: repo, Clusters: registry}, Config: cfg, Client: &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil, ResponseHeaderTimeout: 5 * time.Second}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if len(vault) != 0 {
		s.Vault = vault[0]
	}
	return s, nil
}
func groupRef(g *api.ToolGatewayGroup) nativeapp.GroupRef {
	return nativeapp.GroupRef{ClusterID: g.ClusterID, Name: g.AgentGroupName, UID: g.AgentGroupUID, Namespace: g.Namespace, NamespaceUID: g.NamespaceUID}
}
func (s *Service) live(ctx context.Context, p nativeapp.Principal, g *api.ToolGatewayGroup) error {
	obj, _, _, err := s.Native.AuthorizeGroup(ctx, p, groupRef(g))
	if err != nil {
		return err
	}
	if obj.GetDeletionTimestamp() != nil {
		return nativeapp.ErrNotReady
	}
	return nil
}
func (s *Service) Read(ctx context.Context, p nativeapp.Principal, ref nativeapp.GroupRef) (*api.ToolGatewayGroup, api.AgentGroupRole, error) {
	obj, resolved, role, err := s.Native.AuthorizeGroup(ctx, p, ref)
	if err != nil {
		return nil, "", err
	}
	if obj.GetDeletionTimestamp() != nil {
		return nil, "", nativeapp.ErrNotReady
	}
	if resolved.UID == "" || resolved.NamespaceUID == "" {
		return nil, "", nativeapp.ErrNotReady
	}
	// A recreated namespace starts a fresh protocol binding and calling-key
	// scope even when its parent Group and platform membership still exist.
	id := store.MembershipID(resolved.ClusterID, resolved.UID+"/"+resolved.NamespaceUID)
	g, err := s.Repository.ToolGatewayGroup(ctx, id)
	if errors.Is(err, metadata.ErrNotFound) {
		g = &api.ToolGatewayGroup{ID: id, ClusterID: resolved.ClusterID, AgentGroupName: resolved.Name, AgentGroupUID: resolved.UID, Namespace: resolved.Namespace, NamespaceUID: resolved.NamespaceUID, Targets: []api.ToolTarget{}}
		err = nil
	}
	if err == nil && (g.ClusterID != resolved.ClusterID || g.AgentGroupName != resolved.Name || g.AgentGroupUID != resolved.UID || g.NamespaceUID != resolved.NamespaceUID || g.Namespace != resolved.Namespace) {
		return nil, "", nativeapp.ErrIdentity
	}
	return g, role, err
}
func (s *Service) available() error {
	if !s.Config.Enabled {
		return failure(503, "GATEWAY_DISABLED", "Tool gateway is not enabled for this installation")
	}
	return nil
}
func owner(role api.AgentGroupRole) error {
	if role != api.RoleOwner {
		return store.ErrForbidden
	}
	return nil
}

var toolName = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func (s *Service) Replace(ctx context.Context, p nativeapp.Principal, ref nativeapp.GroupRef, in api.ToolGatewayReplace) (*api.ToolGatewayGroup, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	g, role, err := s.Read(ctx, p, ref)
	if err != nil {
		return nil, err
	}
	if err = owner(role); err != nil {
		return nil, err
	}
	if in.Version != g.Version {
		return nil, metadata.ErrConflict
	}
	if len(in.Targets) > 16 {
		return nil, failure(400, "INVALID_GATEWAY", "At most 16 tool sources are supported")
	}
	oldCredentialIDs := map[string]bool{}
	for _, target := range g.Targets {
		if target.Credential != nil {
			oldCredentialIDs[target.Credential.ID] = true
		}
	}
	createdCredentialIDs := []string{}
	saved := false
	defer func() {
		if saved || s.Vault == nil {
			return
		}
		for _, id := range createdCredentialIDs {
			_ = s.Vault.Repository.DeleteManagedCredential(context.WithoutCancel(ctx), g.ID, id)
		}
	}()
	names := map[string]bool{}
	targets := make([]api.ToolTarget, 0, len(in.Targets))
	for i := range in.Targets {
		t := &in.Targets[i]
		u, e := url.Parse(t.URL)
		if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || !slices.Contains(s.Config.AllowedOrigins, u.Scheme+"://"+u.Host) {
			return nil, failure(400, "INVALID_TARGET", "Tool source must use an administrator-approved origin without URL credentials, query or fragment")
		}
		if len(t.URL) > 2048 || len(t.Name) > 32 || len(validation.IsDNS1123Label(t.Name)) != 0 || names[t.Name] {
			return nil, failure(400, "INVALID_TARGET", "Tool source names must be unique DNS labels of at most 32 characters")
		}
		names[t.Name] = true
		if len(t.AllowedTools) > 128 {
			return nil, failure(400, "INVALID_TARGET", "At most 128 tools per source are supported")
		}
		seen := map[string]bool{}
		for _, name := range t.AllowedTools {
			if !toolName.MatchString(name) || len(t.Name)+1+len(name) > 64 || seen[name] {
				return nil, failure(400, "INVALID_TARGET", "Tool names must be unique and fit the 64 character prefixed name limit")
			}
			seen[name] = true
		}
		if t.AllowedTools == nil {
			t.AllowedTools = []string{}
		}
		var credential *api.ToolCredentialRef
		if t.Credential != nil {
			c := t.Credential
			if c.Type != "bearer" && c.Type != "apiKey" || c.ID != "" && c.Value != "" || c.ID == "" && c.Value == "" || len(c.Value) > 8192 || strings.ContainsAny(c.Value, "\r\n\x00") {
				return nil, failure(400, "INVALID_CREDENTIAL", "Enter a valid bearer or API key credential")
			}
			origin := u.Scheme + "://" + u.Host
			id := c.ID
			if c.Value != "" {
				id, err = s.Vault.Seal(ctx, g.ID, origin, c.Type, c.Value)
				if err == nil {
					createdCredentialIDs = append(createdCredentialIDs, id)
				}
			} else {
				_, err = s.Vault.Open(ctx, id, g.ID, origin, c.Type)
			}
			if err != nil {
				return nil, failure(409, "CREDENTIAL_UNAVAILABLE", "Management credential is unavailable or no longer matches this source")
			}
			credential = &api.ToolCredentialRef{Type: c.Type, ID: id}
		}
		targets = append(targets, api.ToolTarget{Name: t.Name, URL: t.URL, AllowedTools: t.AllowedTools, Credential: credential})
	}
	g.Enabled, g.Targets = in.Enabled, targets
	if g.Targets == nil {
		g.Targets = []api.ToolTarget{}
	}
	if err = s.Repository.SaveToolGatewayGroup(ctx, g); err != nil {
		return nil, err
	}
	saved = true
	for _, target := range g.Targets {
		if target.Credential != nil {
			delete(oldCredentialIDs, target.Credential.ID)
		}
	}
	if s.Vault != nil {
		for id := range oldCredentialIDs {
			_ = s.Vault.Repository.DeleteManagedCredential(context.WithoutCancel(ctx), g.ID, id)
		}
	}
	return g, nil
}
func (s *Service) credentialValue(ctx context.Context, g *api.ToolGatewayGroup, target api.ToolTarget) (string, error) {
	if target.Credential == nil {
		return "", nil
	}
	u, err := url.Parse(target.URL)
	if err != nil {
		return "", failure(409, "INVALID_TARGET", "Tool source URL is invalid")
	}
	value, err := s.Vault.Open(ctx, target.Credential.ID, g.ID, u.Scheme+"://"+u.Host, target.Credential.Type)
	if err != nil {
		return "", failure(409, "CREDENTIAL_UNAVAILABLE", "Management credential is unavailable or no longer matches this source")
	}
	return value, nil
}
func (s *Service) Keys(ctx context.Context, p nativeapp.Principal, ref nativeapp.GroupRef) ([]metadata.ToolGatewayKey, error) {
	g, role, err := s.Read(ctx, p, ref)
	if err != nil {
		return nil, err
	}
	if err = owner(role); err != nil {
		return nil, err
	}
	return s.Repository.ToolGatewayKeys(ctx, g.ID)
}
func (s *Service) IssueKey(ctx context.Context, p nativeapp.Principal, ref nativeapp.GroupRef, in api.ToolGatewayKeyCreate) (string, *metadata.ToolGatewayKey, error) {
	if err := s.available(); err != nil {
		return "", nil, err
	}
	g, role, err := s.Read(ctx, p, ref)
	if err != nil {
		return "", nil, err
	}
	if err = owner(role); err != nil {
		return "", nil, err
	}
	if g.Version == 0 {
		return "", nil, failure(409, "GATEWAY_NOT_CONFIGURED", "Save the tool gateway configuration first")
	}
	if len(in.Name) == 0 || len(in.Name) > 80 {
		return "", nil, failure(400, "INVALID_KEY", "Key name must contain 1 to 80 characters")
	}
	if in.PrincipalUserID == "" {
		in.PrincipalUserID = p.User.ID
	}
	user, err := s.Repository.UserID(ctx, in.PrincipalUserID)
	if err != nil {
		return "", nil, err
	}
	if err = s.live(ctx, nativeapp.Principal{User: user.Profile}, g); err != nil {
		return "", nil, err
	}
	now := time.Now().UTC()
	expires := now.Add(30 * 24 * time.Hour)
	if in.ExpiresAt != nil {
		expires = *in.ExpiresAt
	}
	if !expires.After(now) || expires.After(now.Add(366*24*time.Hour)) {
		return "", nil, failure(400, "INVALID_KEY", "Key expiry must be in the next 366 days")
	}
	id, err := api.NewID()
	if err != nil {
		return "", nil, err
	}
	bytes := make([]byte, 32)
	if _, err = rand.Read(bytes); err != nil {
		return "", nil, err
	}
	value := "argw_" + base64.RawURLEncoding.EncodeToString(bytes)
	k := &metadata.ToolGatewayKey{ToolGatewayKey: api.ToolGatewayKey{ID: id, GroupID: g.ID, Name: in.Name, PrincipalUserID: in.PrincipalUserID, Prefix: value[:12], CreatedAt: now, ExpiresAt: expires}, Hash: hash(value)}
	if err = s.Repository.SaveToolGatewayKey(ctx, k); err != nil {
		return "", nil, err
	}
	return value, k, nil
}
func (s *Service) RevokeKey(ctx context.Context, p nativeapp.Principal, ref nativeapp.GroupRef, id string) error {
	keys, err := s.Keys(ctx, p, ref)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if k.ID == id {
			if k.RevokedAt != nil {
				return nil
			}
			now := time.Now().UTC()
			k.RevokedAt = &now
			return s.Repository.SaveToolGatewayKey(ctx, &k)
		}
	}
	return metadata.ErrNotFound
}
func (s *Service) Endpoint(g *api.ToolGatewayGroup) string {
	return strings.TrimRight(s.Config.PublicURL, "/") + "/mcp/" + g.ID
}

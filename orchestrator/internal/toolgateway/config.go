package toolgateway

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/nativeapp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"net"
	"net/url"
	"strings"
	"time"
)

type object = map[string]any

func literal(s string) string { b, _ := json.Marshal(s); return string(b) }

// Configuration returns a private upstream-native document. Invalid native or
// credential identities remove that group's routes instead of retaining access.
func (s *Service) Configuration(ctx context.Context) ([]byte, error) {
	groups, err := s.Repository.ToolGatewayGroups(ctx)
	if err != nil {
		return nil, err
	}
	routes := []any{}
	unavailable := map[string]bool{}
	if s.Config.Enabled {
		for i := range groups {
			g := &groups[i]
			if unavailable[g.ClusterID] {
				continue
			}
			bounded, cancel := context.WithTimeout(ctx, 2*time.Second)
			items, e := s.groupRoutes(bounded, g)
			cancel()
			if e != nil {
				var networkError net.Error
				if errors.Is(e, context.DeadlineExceeded) || errors.As(e, &networkError) || apierrors.IsUnauthorized(e) || apierrors.IsServiceUnavailable(e) || apierrors.IsTimeout(e) || apierrors.IsServerTimeout(e) {
					unavailable[g.ClusterID] = true
				}
				continue
			}
			routes = append(routes, items...)
		}
	}
	// Never replace a good file with a snapshot truncated by its overall deadline.
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	doc := object{"config": object{"workerThreads": 2, "adminAddr": "127.0.0.1:15000", "statsAddr": "127.0.0.1:15020", "readinessAddr": "0.0.0.0:15021"}, "frontendPolicies": object{"accessLog": object{"remove": []string{"error", "mcp.error.message"}, "add": object{"agentrally.principal": `has(extauthz.subject) ? extauthz.subject : ""`}}}, "binds": []any{object{"port": s.Config.Port, "listeners": []any{object{"name": "agentrally-tools", "routes": routes}}}}}
	return json.Marshal(doc)
}
func (s *Service) groupRoutes(ctx context.Context, g *api.ToolGatewayGroup) ([]any, error) {
	if err := s.live(ctx, nativeapp.Principal{User: api.User{PlatformAdmin: true}}, g); err != nil {
		return nil, err
	}
	targets := []any{}
	for _, t := range g.Targets {
		if !s.allowedTarget(t) {
			return nil, failure(409, "INVALID_TARGET", "Tool source origin is not approved for this installation")
		}
		upstream, _ := url.Parse(t.URL)
		remove := []string{"cookie", "proxy-authorization", "x-agentrally-gateway-control"}
		if t.Credential == nil || t.Credential.Type != "bearer" {
			remove = append(remove, "authorization")
		}
		// Header removal follows authentication; preserve an injected bearer value.
		// Explicit Host also prevents the public listener authority reaching tools.
		policies := object{"requestHeaderModifier": object{"remove": remove, "set": object{"host": upstream.Host}}, "http": object{"requestTimeout": "5m"}}
		if t.Credential != nil {
			value, e := s.secret(ctx, g, t.Credential)
			if e != nil {
				return nil, e
			}
			header, prefix := "Authorization", "Bearer "
			if t.Credential.Type == "apiKey" {
				header, prefix = "X-API-Key", ""
			}
			policies["backendAuth"] = object{"credentials": []any{object{"key": value, "location": object{"header": object{"name": header, "prefix": prefix}}}}}
		}
		targets = append(targets, object{"name": t.Name, "mcp": object{"host": t.URL}, "policies": policies})
	}
	routes := []any{}
	if g.Enabled && len(targets) > 0 {
		routes = append(routes, s.route(g, "invoke", "", "/mcp/"+g.ID, targets))
	}
	for i, t := range g.Targets {
		routes = append(routes, s.route(g, "discover", t.Name, "/_agentrally/discover/"+g.ID+"/"+t.Name, []any{targets[i]}))
	}
	return routes, nil
}

func (s *Service) allowedTarget(t api.ToolTarget) bool {
	u, err := url.Parse(t.URL)
	if err != nil {
		return false
	}
	for _, origin := range s.Config.AllowedOrigins {
		if origin == u.Scheme+"://"+u.Host {
			return true
		}
	}
	return false
}
func (s *Service) route(g *api.ToolGatewayGroup, mode, target, path string, targets []any) object {
	u, _ := url.Parse(s.Config.ControlURL)
	body := fmt.Sprintf(`{"groupId":%s,"version":%d,"mode":%s,"target":%s,"method":mcp.methodName,"toolName":mcp.methodName == "tools/call" ? json(request.body).params.name : "","asyncTask":has(json(request.body).params) && has(json(request.body).params.task)}`, literal(g.ID), g.Version, literal(mode), literal(target))
	check := object{"host": u.Host, "protocol": object{"http": object{"path": literal("/authorize"), "body": body, "addRequestHeaders": object{"x-agentrally-gateway-control": literal(s.Config.ControlToken)}, "metadata": object{"tools": "json(response.body).tools", "discovery": "json(response.body).discovery", "subject": "json(response.body).subject"}}}}
	if u.Scheme == "https" {
		check["policies"] = object{"backendTLS": object{}}
	}
	name := "agentrally-" + g.ID
	if mode != "invoke" {
		name = "discover-" + g.ID + "-" + target
	}
	return object{"name": name, "matches": []any{object{"path": object{"exact": path}}}, "policies": object{
		"extAuthz":         check,
		"mcpAuthorization": object{"rules": []string{`has(mcp.tool) && (extauthz.discovery || mcp.tool.target + "_" + mcp.tool.name in extauthz.tools)`}},
	}, "backends": []any{object{"mcp": object{"statefulMode": "stateless", "prefixMode": "always", "targets": targets}}}}
}

func publicTools(g *api.ToolGatewayGroup) []string {
	out := []string{}
	for _, t := range g.Targets {
		for _, name := range t.AllowedTools {
			out = append(out, t.Name+"_"+name)
		}
	}
	return out
}
func privateURL(base, path string) string { return strings.TrimRight(base, "/") + path }

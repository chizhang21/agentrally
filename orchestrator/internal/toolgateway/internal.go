package toolgateway

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/nativeapp"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

type Check struct {
	GroupID   string `json:"groupId"`
	Version   int64  `json:"version"`
	Mode      string `json:"mode"`
	Target    string `json:"target,omitempty"`
	Method    string `json:"method"`
	AsyncTask bool   `json:"asyncTask"`
	ToolName  string `json:"toolName,omitempty"`
}
type Authorization struct {
	Tools     []string `json:"tools"`
	Discovery bool     `json:"discovery"`
	Subject   string   `json:"subject"`
}

func (s *Service) Check(ctx context.Context, check Check, bearer string) (Authorization, error) {
	denied := Authorization{}
	if err := s.available(); err != nil {
		return denied, err
	}
	g, err := s.Repository.ToolGatewayGroup(ctx, check.GroupID)
	if err != nil {
		return denied, failure(403, "GATEWAY_SCOPE_DENIED", "Gateway scope is unavailable")
	}
	if g.Version != check.Version {
		return denied, failure(409, "GATEWAY_SYNC_PENDING", "Gateway configuration is syncing; retry shortly")
	}
	if check.Mode == "discover" {
		if subtle.ConstantTimeCompare([]byte(bearer), []byte(s.Config.ControlToken)) != 1 {
			return denied, failure(401, "INVALID_KEY", "Calling credential required")
		}
		found := false
		for _, t := range g.Targets {
			if t.Name == check.Target {
				found = true
			}
		}
		if !found {
			return denied, failure(403, "GATEWAY_SCOPE_DENIED", "Tool source is unavailable")
		}
		if check.Method != "tools/list" || check.AsyncTask {
			return denied, failure(403, "METHOD_DENIED", "Only tool discovery is available on this endpoint")
		}
		if err = s.live(ctx, nativeapp.Principal{User: api.User{PlatformAdmin: true}}, g); err != nil {
			return denied, err
		}
		if err = s.validateSources(ctx, g); err != nil {
			return denied, err
		}
		return Authorization{Tools: []string{}, Discovery: true, Subject: "gateway-management"}, nil
	}
	if check.Mode != "invoke" || !g.Enabled {
		return denied, failure(403, "GATEWAY_SCOPE_DENIED", "Gateway access is disabled")
	}
	if !strings.HasPrefix(bearer, "argw_") || len(bearer) > 128 {
		return denied, failure(401, "INVALID_KEY", "Calling credential required")
	}
	key, err := s.Repository.ToolGatewayKey(ctx, hash(bearer))
	if err != nil {
		if errors.Is(err, metadata.ErrNotFound) {
			return denied, failure(401, "INVALID_KEY", "Calling credential is invalid")
		}
		return denied, err
	}
	if key.GroupID != g.ID || key.RevokedAt != nil || !time.Now().Before(key.ExpiresAt) {
		return denied, failure(401, "INVALID_KEY", "Calling credential is invalid, expired or revoked")
	}
	switch check.Method {
	case "initialize", "server/discover", "notifications/initialized", "ping", "tools/list", "tools/call":
	default:
		return denied, failure(403, "METHOD_DENIED", "Only tool discovery and invocation are enabled")
	}
	if check.AsyncTask {
		return denied, failure(403, "METHOD_DENIED", "Asynchronous task execution is not enabled")
	}
	user, err := s.Repository.UserID(ctx, key.PrincipalUserID)
	if err != nil {
		return denied, err
	}
	if err = s.live(ctx, nativeapp.Principal{User: user.Profile}, g); err != nil {
		return denied, err
	}
	if err = s.validateSources(ctx, g); err != nil {
		return denied, err
	}
	tools := publicTools(g)
	if check.Method == "tools/call" && !slices.Contains(tools, check.ToolName) {
		return denied, failure(403, "TOOL_DENIED", "Tool invocation is not allowed")
	}
	return Authorization{Tools: tools, Subject: key.PrincipalUserID}, nil
}

func (s *Service) validateSources(ctx context.Context, g *api.ToolGatewayGroup) error {
	// Fence already-loaded credentials when a Secret is deleted and recreated.
	for _, target := range g.Targets {
		if !s.allowedTarget(target) {
			return failure(403, "GATEWAY_SCOPE_DENIED", "Tool source origin is unavailable")
		}
		if target.Credential != nil {
			if _, err := s.secret(ctx, g, target.Credential); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) InternalHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /config", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		data, err := s.Configuration(ctx)
		if err != nil {
			http.Error(w, "Gateway configuration unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})
	mux.HandleFunc("POST /authorize", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		var in Check
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			http.Error(w, "Invalid authorization request", 400)
			return
		}
		out, err := s.Check(ctx, in, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if err != nil {
			status := 403
			var typed *Error
			if errors.As(err, &typed) {
				status = typed.Status
			}
			http.Error(w, "Gateway access denied", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if s.Config.ControlToken == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-AgentRally-Gateway-Control")), []byte(s.Config.ControlToken)) != 1 {
			http.Error(w, "Control credential required", 401)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/nativeapp"
	"agentrally/orchestrator/internal/toolgateway"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func (s *Server) toolGatewayRoutes(mux *gin.Engine) {
	if s.ToolGateway == nil {
		return
	}
	base := "/v1/clusters/:clusterId/agent-groups/:groupName/tool-gateway"
	get(mux, base, s.toolGatewayRequest)
	mux.PUT(base, httpHandler(s.toolGatewayRequest))
	get(mux, base+"/keys", s.toolGatewayRequest)
	mux.POST(base+"/keys", httpHandler(s.toolGatewayRequest))
	mux.DELETE(base+"/keys/:key", httpHandler(s.toolGatewayRequest))
	get(mux, base+"/metrics", s.toolGatewayRequest)
	mux.POST(base+"/targets/:target/test", httpHandler(s.toolGatewayRequest))
}
func (s *Server) toolGatewayRequest(w http.ResponseWriter, r *http.Request) {
	svc := s.ToolGateway
	p := nativeapp.Principal{User: current(r)}
	ref := nativeapp.GroupRef{ClusterID: r.PathValue("clusterId"), Name: r.PathValue("groupName")}
	w.Header().Set("Cache-Control", "no-store")
	var err error
	switch {
	case strings.HasSuffix(r.URL.Path, "/metrics"):
		var out api.ToolGatewayMetrics
		out, err = svc.Metrics(r.Context(), p, ref)
		if err == nil {
			reply(w, 200, out)
			return
		}
	case r.PathValue("target") != "":
		var out []api.GatewayTool
		out, err = svc.Test(r.Context(), p, ref, r.PathValue("target"))
		if err == nil {
			reply(w, 200, map[string]any{"items": out})
			return
		}
	case strings.HasSuffix(r.URL.Path, "/keys") || r.PathValue("key") != "":
		switch r.Method {
		case "GET", "HEAD":
			keys, e := svc.Keys(r.Context(), p, ref)
			err = e
			if err == nil {
				out := []api.ToolGatewayKey{}
				for _, key := range keys {
					out = append(out, key.ToolGatewayKey)
				}
				reply(w, 200, map[string]any{"items": out})
				return
			}
		case "POST":
			var in api.ToolGatewayKeyCreate
			if decode(w, r, &in, 4096) != nil {
				fail(w, 400, "INVALID_REQUEST", "Invalid gateway key request")
				return
			}
			value, key, e := svc.IssueKey(r.Context(), p, ref, in)
			err = e
			if err == nil {
				reply(w, 201, map[string]any{"key": value, "credential": key.ToolGatewayKey})
				return
			}
		case "DELETE":
			err = svc.RevokeKey(r.Context(), p, ref, r.PathValue("key"))
			if err == nil {
				w.WriteHeader(204)
				return
			}
		}
	default:
		var g *api.ToolGatewayGroup
		if r.Method == "PUT" {
			var in api.ToolGatewayReplace
			if decode(w, r, &in, 128<<10) != nil {
				fail(w, 400, "INVALID_REQUEST", "Invalid gateway configuration")
				return
			}
			g, err = svc.Replace(r.Context(), p, ref, in)
		} else {
			g, _, err = svc.Read(r.Context(), p, ref)
		}
		if err == nil {
			reply(w, 200, map[string]any{"available": svc.Config.Enabled, "group": g, "endpoint": svc.Endpoint(g), "allowedOrigins": svc.Config.AllowedOrigins})
			return
		}
	}
	var typed *toolgateway.Error
	if errors.As(err, &typed) {
		fail(w, typed.Status, typed.Code, typed.Message)
		return
	}
	problem(w, err)
}

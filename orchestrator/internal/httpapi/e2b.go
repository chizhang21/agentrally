package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/e2b"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func (s *Server) e2bRoutes(mux *gin.Engine) {
	if s.E2B == nil {
		return
	}
	get(mux, "/v1/e2b/metrics", func(w http.ResponseWriter, r *http.Request) {
		if !current(r).PlatformAdmin {
			fail(w, 403, "FORBIDDEN", "Platform administrator required")
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		if err := s.E2B.WriteMetrics(r.Context(), w); err != nil {
			return
		}
	})
	mux.Any("/v1/e2b/bindings", httpHandler(s.e2bManagement))
	mux.Any("/v1/e2b/bindings/:binding", httpHandler(s.e2bManagement))
	mux.Any("/v1/e2b/bindings/:binding/keys", httpHandler(s.e2bManagement))
	mux.DELETE("/v1/e2b/bindings/:binding/keys/:key", httpHandler(s.e2bManagement))
}
func (s *Server) e2bManagement(w http.ResponseWriter, r *http.Request) {
	if !current(r).PlatformAdmin {
		fail(w, 403, "FORBIDDEN", "Platform administrator required")
		return
	}
	binding, key := r.PathValue("binding"), r.PathValue("key")
	keys := strings.HasSuffix(r.URL.Path, "/keys") || key != ""
	var err error
	if keys {
		b, e := s.Store.Repository.E2BBinding(r.Context(), binding)
		if e != nil {
			problem(w, e)
			return
		}
		if b.RetiredAt != nil {
			fail(w, 404, "RESOURCE_NOT_FOUND", "Binding retired")
			return
		}
		switch r.Method {
		case "GET":
			values, e := s.Store.Repository.E2BKeys(r.Context(), binding)
			if e != nil {
				problem(w, e)
				return
			}
			out := []api.E2BKey{}
			for _, v := range values {
				out = append(out, v.E2BKey)
			}
			reply(w, 200, map[string]any{"items": out})
			return
		case "POST":
			var in api.E2BKeyCreate
			if decode(w, r, &in, 4096) != nil {
				fail(w, 400, "INVALID_REQUEST", "Invalid key request")
				return
			}
			value, credential, e := s.E2B.IssueKey(r.Context(), binding, in)
			if e != nil {
				err = e
				break
			}
			reply(w, 201, map[string]any{"key": value, "credential": credential.E2BKey})
			return
		case "DELETE":
			err = s.E2B.RevokeKey(r.Context(), binding, key)
			if err == nil {
				w.WriteHeader(204)
				return
			}
		default:
			fail(w, 405, "METHOD_NOT_ALLOWED", "Use GET, POST or DELETE")
			return
		}
	} else {
		switch r.Method {
		case "GET":
			if binding == "" {
				values, e := s.Store.Repository.E2BBindings(r.Context())
				if e != nil {
					problem(w, e)
					return
				}
				out := []api.E2BBinding{}
				for _, v := range values {
					out = append(out, v.E2BBinding)
				}
				reply(w, 200, map[string]any{"items": out})
				return
			}
			value, e := s.Store.Repository.E2BBinding(r.Context(), binding)
			if e != nil {
				problem(w, e)
				return
			}
			health := s.E2B.BindingHealth(r.Context(), value)
			reply(w, 200, map[string]any{"binding": value.E2BBinding, "health": health})
			return
		case "POST":
			if binding != "" {
				fail(w, 405, "METHOD_NOT_ALLOWED", "Use POST on collection")
				return
			}
			var in api.E2BBindingCreate
			if decode(w, r, &in, 128<<10) != nil {
				fail(w, 400, "INVALID_REQUEST", "Invalid binding request")
				return
			}
			value, e := s.E2B.CreateBinding(r.Context(), in)
			if e != nil {
				err = e
				break
			}
			reply(w, 201, map[string]any{"binding": value.E2BBinding})
			return
		case "PATCH":
			var in api.E2BBindingUpdate
			if decode(w, r, &in, 128<<10) != nil {
				fail(w, 400, "INVALID_REQUEST", "Invalid binding update")
				return
			}
			value, e := s.E2B.UpdateBinding(r.Context(), binding, in)
			if e != nil {
				err = e
				break
			}
			reply(w, 200, map[string]any{"binding": value.E2BBinding})
			return
		case "DELETE":
			version, e := strconv.ParseInt(strings.Trim(r.Header.Get("If-Match"), "\""), 10, 64)
			if e != nil || version < 1 {
				fail(w, 428, "PRECONDITION_REQUIRED", "If-Match binding version required")
				return
			}
			err = s.E2B.Retire(r.Context(), binding, version)
			if err == nil {
				w.WriteHeader(204)
				return
			}
		default:
			fail(w, 405, "METHOD_NOT_ALLOWED", "Use GET, POST, PATCH or DELETE")
			return
		}
	}
	var typed *e2b.Error
	if errors.As(err, &typed) {
		fail(w, typed.Status, strings.ToUpper(typed.Code), typed.Message)
		return
	}
	problem(w, err)
}

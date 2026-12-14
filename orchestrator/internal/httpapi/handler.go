package httpapi

import (
	"agentrally/orchestrator/internal/auth"
	"agentrally/orchestrator/internal/clusters"
	"agentrally/orchestrator/internal/connector"
	"agentrally/orchestrator/internal/e2b"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/nativeapp"
	"agentrally/orchestrator/internal/store"
	"agentrally/orchestrator/internal/toolgateway"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

type Server struct {
	Store                         *store.Store
	Clusters                      clusters.Registry
	Connector                     *connector.Broker
	Auth                          *auth.Service
	CookieSecure                  bool
	PublicURL                     string
	APIPublicURL                  string
	ConnectorOperatorChartVersion string
	E2B                           *e2b.Service
	ToolGateway                   *toolgateway.Service
	RegistrationDisabled          bool
}

func (s *Server) Handler() http.Handler {
	mux := newRouter()
	mux.Use(s.accessMiddleware())
	s.connectorRoutes(mux)
	registerDocumentation(mux)
	s.e2bRoutes(mux)
	s.toolGatewayRoutes(mux)
	credentials := s.credentialHandlers()
	mux.POST("/v1/auth/register", credentials, httpHandler(s.registerUser))
	mux.POST("/v1/auth/login", credentials, httpHandler(s.login))
	get(mux, "/v1/auth/config", s.authConfig)
	get(mux, "/v1/platform/config", s.platformConfig)
	mux.GET("/v1/auth/oidc/login", credentials, httpHandler(s.oidcLogin))
	mux.GET("/v1/auth/oidc/callback", credentials, httpHandler(s.oidcCallback))
	mux.POST("/v1/auth/password", credentials, httpHandler(s.changePassword))
	get(mux, "/v1/auth/me", s.me)
	mux.POST("/v1/auth/logout", httpHandler(s.logout))
	get(mux, "/v1/users", s.listUsers)
	mux.POST("/v1/users", credentials, httpHandler(s.createUser))
	mux.PATCH("/v1/users/:username", httpHandler(s.updateUser))
	mux.POST("/v1/users/:username/password", credentials, httpHandler(s.resetPassword))
	get(mux, "/livez", func(w http.ResponseWriter, _ *http.Request) { reply(w, 200, map[string]string{"status": "ok"}) })
	get(mux, "/healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := s.Store.Repository.Ping(ctx); err != nil {
			fail(w, 503, "STORAGE_UNAVAILABLE", "Metadata storage unavailable")
			return
		}
		reply(w, 200, map[string]string{"status": "ok"})
	})
	get(mux, "/v1/clusters", s.listClusters)
	get(mux, "/v1/clusters/:clusterId/capabilities", s.capabilities)
	base := "/v1/clusters/:clusterId/agent-groups"
	get(mux, base, s.listGroups)
	mux.POST(base, httpHandler(s.createGroup))
	base += "/:groupName"
	get(mux, base, s.groupRequest)
	mux.PUT(base, httpHandler(s.groupRequest))
	mux.DELETE(base, httpHandler(s.groupRequest))
	get(mux, base+"/members", s.memberRequest)
	mux.PUT(base+"/members/:username", httpHandler(s.memberRequest))
	mux.DELETE(base+"/members/:username", httpHandler(s.memberRequest))
	for _, entry := range []struct {
		path    string
		handler func(http.ResponseWriter, *http.Request)
	}{
		{"definitions", s.definitionRequest}, {"instances", s.instanceRequest},
		// Existing resource URLs remain an alias for instances, never AgentClaim emulation.
		{"workloads", s.instanceRequest},
	} {
		path := base + "/" + entry.path
		get(mux, path, entry.handler)
		mux.POST(path, httpHandler(entry.handler))
		get(mux, path+"/:name", entry.handler)
		mux.PUT(path+"/:name", httpHandler(entry.handler))
		mux.DELETE(path+"/:name", httpHandler(entry.handler))
	}

	get(mux, base+"/secrets", s.references)
	mux.POST(base+"/secrets", httpHandler(s.createSecret))
	mux.DELETE(base+"/secrets/:name", httpHandler(s.deleteSecret))
	get(mux, base+"/pvcs", s.references)
	native := canonicalRequests(mux)
	if s.E2B == nil || s.E2B.PublicURL == nil || s.E2B.PublicURL.Host == "" {
		return native
	}
	if e2b.Authority(s.E2B.PublicURL.String()) == e2b.Authority(s.PublicURL) || e2b.Authority(s.E2B.PublicURL.String()) == e2b.Authority(s.APIPublicURL) {
		panic("E2B authority must differ from native/UI public authority")
	}
	sdk := s.E2B.Handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if e2b.Authority("https://"+r.Host) == e2b.Authority(s.E2B.PublicURL.String()) {
			sdk.ServeHTTP(w, r)
			return
		}
		native.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, status int, in any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(in)
}
func fail(w http.ResponseWriter, status int, code, message string) {
	reply(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func problem(w http.ResponseWriter, err error) {
	var networkError net.Error
	switch {
	case errors.Is(err, store.ErrForbidden), apierrors.IsForbidden(err):
		fail(w, 403, "FORBIDDEN", "Access denied")
	case errors.Is(err, metadata.ErrNotFound), apierrors.IsNotFound(err):
		fail(w, 404, "RESOURCE_NOT_FOUND", "Resource not found")
	case errors.Is(err, metadata.ErrConflict), errors.Is(err, metadata.ErrExists):
		fail(w, 409, "CONFLICT", err.Error())
	case errors.Is(err, nativeapp.ErrIdentity), errors.Is(err, nativeapp.ErrNotReady), apierrors.IsConflict(err), apierrors.IsAlreadyExists(err):
		fail(w, 409, "CONFLICT", "Resource changed or already exists; refresh and retry")
	case apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		fail(w, 422, "INVALID_RESOURCE", "Resource rejected by Kubernetes; check its native spec")
	case apierrors.IsUnauthorized(err):
		fail(w, 503, "CLUSTER_CREDENTIAL_REJECTED", "Cluster credential was rejected")
	case errors.Is(err, connector.ErrOffline), errors.Is(err, connector.ErrBusy):
		fail(w, 503, "CONNECTOR_OFFLINE", "Operator Connector is unavailable")
	case errors.Is(err, connector.ErrOutcomeUnknown):
		fail(w, 503, "OUTCOME_UNKNOWN", "Operation outcome is unknown; refresh the resource before retrying")
	case errors.Is(err, connector.ErrUnsupported):
		fail(w, 501, "UNSUPPORTED", "Operator Connector does not support this operation")
	case errors.Is(err, store.ErrUnavailable), apierrors.IsTimeout(err), apierrors.IsServerTimeout(err), errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkError):
		fail(w, 503, "CLUSTER_UNAVAILABLE", "Cluster is unavailable")
	default:
		fail(w, 500, "INTERNAL_ERROR", "Unable to complete request")
	}
}
func decode(w http.ResponseWriter, r *http.Request, v any, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return errors.New("unexpected JSON content")
	}
	return nil
}

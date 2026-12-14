package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/connector"
	"agentrally/orchestrator/internal/metadata"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func (s *Server) connectorRoutes(mux *gin.Engine) {
	if s.Connector == nil {
		return
	}
	mux.POST("/internal/connectors/:clusterId/enroll", httpHandler(s.connectorEnroll))
	mux.POST("/v1/clusters/:clusterId/connector-enrollments", httpHandler(s.issueEnrollment))
	mux.GET("/internal/connectors/:clusterId/requests", httpHandler(s.connectorPoll))
	mux.POST("/internal/connectors/:clusterId/responses", httpHandler(s.connectorResponse))
	base := "/v1/clusters/:clusterId/connector-tokens"
	get(mux, base, s.connectorTokens)
	mux.POST(base, httpHandler(s.connectorTokens))
	mux.DELETE(base+"/:tokenId", httpHandler(s.connectorTokens))
}

func (s *Server) issueEnrollment(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !current(r).PlatformAdmin {
		fail(w, 403, "FORBIDDEN", "Administrator access is required")
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		fail(w, 400, "INVALID_REQUEST", "Invitation issuance accepts no query or body")
		return
	}
	cluster := r.PathValue("clusterId")
	if s.Clusters[cluster] == nil {
		problem(w, metadata.ErrNotFound)
		return
	}
	value, expires, err := s.Connector.IssueEnrollment(r.Context(), cluster)
	if errors.Is(err, metadata.ErrConflict) {
		fail(w, 409, "ALREADY_REGISTERED", "Revoke existing runtime credentials before pairing a replacement")
		return
	}
	if err != nil {
		problem(w, err)
		return
	}
	reply(w, 201, map[string]any{"clusterId": cluster, "endpoint": s.APIPublicURL, "operatorChartVersion": s.ConnectorOperatorChartVersion, "token": value, "expiresAt": expires})
}

func (s *Server) connectorEnroll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.RawQuery != "" || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		fail(w, 400, "INVALID_REQUEST", "Enrollment accepts no query or body")
		return
	}
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		fail(w, 401, "UNAUTHENTICATED", "Enrollment credential required")
		return
	}
	value, err := s.Connector.Enroll(r.Context(), r.PathValue("clusterId"), bearer)
	if errors.Is(err, connector.ErrUnauthorized) {
		fail(w, 401, "UNAUTHENTICATED", "Enrollment rejected")
		return
	}
	if err != nil {
		fail(w, 503, "CONNECTOR_UNAVAILABLE", "Enrollment unavailable")
		return
	}
	reply(w, 201, map[string]string{"token": value})
}

func (s *Server) connectorPoll(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		fail(w, 401, "UNAUTHENTICATED", "Connector credential required")
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		fail(w, 400, "INVALID_REQUEST", "Connector poll accepts no query or body")
		return
	}
	req, err := s.Connector.Poll(r.Context(), r.PathValue("clusterId"), bearer)
	if err != nil {
		if errors.Is(err, connector.ErrBusy) {
			fail(w, 409, "CONNECTOR_BUSY", "Another Connector session is active")
		} else if errors.Is(err, connector.ErrUnauthorized) {
			fail(w, 401, "UNAUTHENTICATED", "Connector credential rejected")
		} else if !errors.Is(err, r.Context().Err()) {
			fail(w, 503, "CONNECTOR_UNAVAILABLE", "Connector poll failed")
		}
		return
	}
	if req == nil {
		w.WriteHeader(204)
		return
	}
	reply(w, 200, req)
}

func (s *Server) connectorResponse(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		fail(w, 401, "UNAUTHENTICATED", "Connector credential required")
		return
	}
	if err := s.Connector.Authenticate(r.Context(), r.PathValue("clusterId"), bearer); err != nil {
		if errors.Is(err, connector.ErrUnauthorized) {
			fail(w, 401, "UNAUTHENTICATED", "Connector credential rejected")
		} else {
			fail(w, 503, "CONNECTOR_UNAVAILABLE", "Cannot verify Connector credential")
		}
		return
	}
	var response connector.Response
	if decode(w, r, &response, connector.MaxMessageBytes) != nil {
		fail(w, 400, "INVALID_REQUEST", "Invalid Connector response")
		return
	}
	if err := s.Connector.Acknowledge(r.Context(), r.PathValue("clusterId"), response); err != nil {
		if errors.Is(err, connector.ErrInvalidResponse) {
			fail(w, 400, "INVALID_REQUEST", "Invalid Connector response")
		} else if errors.Is(err, connector.ErrUnexpectedResponse) {
			fail(w, 409, "UNKNOWN_OPERATION", "Connector response does not match a delivered operation")
		} else {
			fail(w, 503, "CONNECTOR_UNAVAILABLE", "Cannot acknowledge Connector response")
		}
		return
	}
	w.WriteHeader(204)
}

func (s *Server) connectorTokens(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !current(r).PlatformAdmin {
		fail(w, 403, "FORBIDDEN", "Administrator access is required")
		return
	}
	id := r.PathValue("clusterId")
	if s.Clusters[id] == nil {
		problem(w, metadata.ErrNotFound)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		items, err := s.Connector.Tokens(r.Context(), id)
		if err != nil {
			problem(w, err)
			return
		}
		reply(w, 200, map[string]any{"items": items})
	case http.MethodPost:
		var in struct {
			Name string `json:"name"`
		}
		if decode(w, r, &in, 4096) != nil {
			fail(w, 400, "INVALID_REQUEST", "Invalid token request")
			return
		}
		value, token, err := s.Connector.IssueToken(r.Context(), id, in.Name)
		if err != nil {
			fail(w, 400, "INVALID_REQUEST", "Invalid token name or storage unavailable")
			return
		}
		reply(w, 201, map[string]any{"token": value, "credential": token})
	case http.MethodDelete:
		if !api.ValidID(r.PathValue("tokenId")) {
			fail(w, 400, "INVALID_REQUEST", "Invalid token ID")
			return
		}
		if err := s.Connector.RevokeToken(r.Context(), id, r.PathValue("tokenId")); err != nil {
			problem(w, err)
			return
		}
		w.WriteHeader(204)
	}
}

package httpapi

import (
	"agentrally/api"
	"net/http"
	"sort"
)

func (s *Server) platformConfig(w http.ResponseWriter, r *http.Request) {
	out := api.PlatformConfig{}
	if s.ToolGateway != nil {
		out.ToolGateway = api.IntegrationStatus{Enabled: s.ToolGateway.Config.Enabled, PublicURL: s.ToolGateway.Config.PublicURL}
	}
	if s.E2B != nil {
		out.E2B.Enabled = s.E2B.Enabled
		if s.E2B.Enabled && s.E2B.PublicURL != nil {
			out.E2B.PublicURL = s.E2B.PublicURL.String()
		}
		if current(r).PlatformAdmin {
			for id := range s.E2B.Profiles {
				out.E2BProfiles = append(out.E2BProfiles, id)
			}
			sort.Strings(out.E2BProfiles)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, http.StatusOK, out)
}

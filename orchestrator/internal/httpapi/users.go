package httpapi

import (
	"agentrally/api"
	"net/http"
)

func (s *Server) authConfig(w http.ResponseWriter, _ *http.Request) {
	reply(w, 200, api.AuthConfig{RegistrationEnabled: !s.RegistrationDisabled, OIDC: s.Auth.OIDCLogin()})
}
func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.Auth.Users(r.Context())
	if err != nil {
		authProblem(w, err)
		return
	}
	reply(w, 200, map[string]any{"items": users})
}
func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var in api.UserCreate
	if decode(w, r, &in, 16384) != nil {
		fail(w, 400, "INVALID_REQUEST", "Invalid user creation request")
		return
	}
	u, err := s.Auth.CreateUser(r.Context(), in)
	if err != nil {
		authProblem(w, err)
		return
	}
	reply(w, 201, u)
}
func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	var in api.UserUpdate
	if decode(w, r, &in, 4096) != nil || in.Disabled == nil {
		fail(w, 400, "INVALID_REQUEST", "disabled is required")
		return
	}
	u, err := s.Auth.SetDisabled(r.Context(), r.PathValue("username"), *in.Disabled)
	if err != nil {
		authProblem(w, err)
		return
	}
	reply(w, 200, u)
}
func (s *Server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in api.PasswordReset
	if decode(w, r, &in, 4096) != nil {
		fail(w, 400, "INVALID_REQUEST", "password is required")
		return
	}
	u, err := s.Auth.ResetPassword(r.Context(), r.PathValue("username"), in.Password)
	if err != nil {
		authProblem(w, err)
		return
	}
	reply(w, 200, u)
}
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in api.PasswordChange
	if decode(w, r, &in, 4096) != nil {
		fail(w, 400, "INVALID_REQUEST", "currentPassword and newPassword are required")
		return
	}
	if err := s.Auth.ChangePassword(r.Context(), current(r).Username, in); err != nil {
		authProblem(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/v1", HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	w.WriteHeader(204)
}

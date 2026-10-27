package httpapi

import (
	"net/http"
	"time"

	"agentrally/orchestrator/internal/auth"
)

const oidcCookie = "agentrally_oidc_state"

func (s *Server) oidcLogin(w http.ResponseWriter, r *http.Request) {
	if s.Auth.OIDC == nil {
		fail(w, 404, "OIDC_DISABLED", "Single sign-on is not configured")
		return
	}
	authorization, browser, err := s.Auth.BeginOIDC(r.Context(), r.URL.Query().Get("next"))
	if err != nil {
		authProblem(w, err)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: browser, Path: "/v1/auth/oidc", HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: int(auth.OIDCAttemptLifetime.Seconds())})
	http.Redirect(w, r, authorization, http.StatusFound)
}

func (s *Server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	if s.Auth.OIDC == nil {
		fail(w, 404, "OIDC_DISABLED", "Single sign-on is not configured")
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: "", Path: "/v1/auth/oidc", HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(1, 0)})
	browser := ""
	if cookie, err := r.Cookie(oidcCookie); err == nil {
		browser = cookie.Value
	}
	code := r.URL.Query().Get("code")
	if r.URL.Query().Get("error") != "" {
		code = ""
	}
	result, next, err := s.Auth.CompleteOIDC(r.Context(), r.URL.Query().Get("state"), browser, code, r.URL.Query().Get("iss"))
	if err != nil {
		http.Redirect(w, r, "/login?error=oidc", http.StatusSeeOther)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: result.Token, Path: "/v1", HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: 12 * 60 * 60, Expires: result.ExpiresAt})
	http.Redirect(w, r, next, http.StatusSeeOther)
}

package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/auth"
	"agentrally/orchestrator/internal/metadata"
	"bytes"
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

const sessionCookie = "agentrally_session"

type identityKey struct{}
type identity struct {
	Result api.LoginResult
	Token  string
}

func current(r *http.Request) api.User {
	v, _ := r.Context().Value(identityKey{}).(identity)
	return v.Result.User
}
func readOnly(method string) bool { return method == "GET" || method == "HEAD" || method == "OPTIONS" }
func authProblem(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, auth.ErrInvalid):
		fail(w, 400, "INVALID_REQUEST", e.Error())
	case errors.Is(e, auth.ErrCurrentPassword):
		fail(w, 400, "INVALID_PASSWORD", e.Error())
	case errors.Is(e, auth.ErrAccountConflict):
		fail(w, 409, "ACCOUNT_CONFLICT", e.Error())
	case errors.Is(e, auth.ErrManagedIdentity):
		fail(w, 400, "EXTERNAL_IDENTITY", e.Error())
	case errors.Is(e, metadata.ErrNotFound):
		fail(w, 404, "USER_NOT_FOUND", "User not found")
	case errors.Is(e, auth.ErrExists):
		fail(w, 409, "USERNAME_EXISTS", e.Error())
	case errors.Is(e, auth.ErrCredentials):
		fail(w, 401, "UNAUTHENTICATED", "Invalid username, password or expired session")
	default:
		problem(w, e)
	}
}

// Browser writes require a matching configured origin. The Host fallback is
// suitable for local HTTP; public deployments should set auth.publicURL.
func (s *Server) sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, e := url.Parse(origin)
	if e != nil || u.Host == "" || u.Path != "" {
		return false
	}
	if s.PublicURL != "" || s.APIPublicURL != "" {
		return origin == s.PublicURL || origin == s.APIPublicURL
	}
	return u.Host == r.Host && (u.Scheme == "https" || u.Scheme == "http")
}
func (s *Server) accessMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			return
		}
		c.Header("Cache-Control", "no-store")
		if s.Auth == nil {
			fail(c.Writer, 503, "AUTH_UNAVAILABLE", "Authentication is not configured")
			c.Abort()
			return
		}
		oidcRedirect := r.Method == http.MethodGet && (r.URL.Path == "/v1/auth/oidc/login" || r.URL.Path == "/v1/auth/oidc/callback")
		if !oidcRedirect && !s.sameOrigin(r) {
			fail(c.Writer, 403, "INVALID_ORIGIN", "Cross-origin management requests are not allowed")
			c.Abort()
			return
		}
		if oidcRedirect || r.URL.Path == "/v1/auth/register" || r.URL.Path == "/v1/auth/login" || r.URL.Path == "/v1/auth/config" {
			return
		}
		token := ""
		bearer := false
		if value := r.Header.Get("Authorization"); value != "" {
			if !strings.HasPrefix(value, "Bearer ") {
				fail(c.Writer, 401, "UNAUTHENTICATED", "Bearer token required")
				c.Abort()
				return
			}
			token = strings.TrimPrefix(value, "Bearer ")
			bearer = true
		} else if cookie, e := r.Cookie(sessionCookie); e == nil {
			token = cookie.Value
		}
		session, e := s.Auth.Authenticate(r.Context(), token)
		if e != nil {
			authProblem(c.Writer, e)
			c.Abort()
			return
		}
		if !bearer && !readOnly(r.Method) && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(session.CSRFToken)) != 1 {
			fail(c.Writer, 403, "CSRF_FAILED", "CSRF token required")
			c.Abort()
			return
		}
		c.Request = r.WithContext(context.WithValue(r.Context(), identityKey{}, identity{Result: session, Token: token}))
		if session.User.MustChangePassword && r.URL.Path != "/v1/auth/password" && r.URL.Path != "/v1/auth/me" && r.URL.Path != "/v1/auth/logout" {
			fail(c.Writer, 403, "PASSWORD_CHANGE_REQUIRED", "Change your initial or reset password before accessing resources")
			c.Abort()
			return
		}
		if (r.URL.Path == "/v1/users" || strings.HasPrefix(r.URL.Path, "/v1/users/")) && !session.User.PlatformAdmin {
			fail(c.Writer, 403, "FORBIDDEN", "Platform administrator required")
			c.Abort()
			return
		}

	}
}
func (s *Server) credentialHandlers() gin.HandlerFunc {
	// One bounded limiter prevents unauthenticated bcrypt work from exhausting the
	// single-process control plane. It does not trust forwarded IP headers.
	limiter := rate.NewLimiter(rate.Every(time.Second), 30)
	var slots = make(chan struct{}, 2)
	return func(c *gin.Context) {
		if !limiter.Allow() {
			fail(c.Writer, 429, "RATE_LIMITED", "Retry authentication later")
			c.Abort()
			return
		}
		// Read bounded credential JSON before acquiring a password-computation
		// slot. A slow anonymous body must not prevent other users from signing in.
		// Keep this deadline local to these endpoints; SDK bodies are streams.
		if c.Request.Method == http.MethodPost {
			controller := http.NewResponseController(c.Writer)
			if err := controller.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
				fail(c.Writer, 500, "INTERNAL_ERROR", "Unable to read credentials")
				c.Abort()
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
			if err != nil {
				c.Request.Close = true
				c.Header("Connection", "close")
				var oversized *http.MaxBytesError
				switch {
				case errors.Is(err, os.ErrDeadlineExceeded):
					fail(c.Writer, 408, "REQUEST_TIMEOUT", "Credential body read timed out")
				case errors.As(err, &oversized):
					fail(c.Writer, 413, "INVALID_REQUEST", "Credential body exceeds 16 KiB")
				default:
					fail(c.Writer, 400, "INVALID_REQUEST", "Unable to read credentials")
				}
				c.Abort()
				return
			}
			_ = controller.SetReadDeadline(time.Time{})
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
			c.Next()
		default:
			fail(c.Writer, 429, "RATE_LIMITED", "Retry authentication later")
			c.Abort()
		}
	}
}
func (s *Server) registerUser(w http.ResponseWriter, r *http.Request) {
	if s.RegistrationDisabled {
		fail(w, 403, "REGISTRATION_DISABLED", "Registration is disabled; ask an administrator to create your account")
		return
	}
	var in api.Credentials
	if decode(w, r, &in, 4096) != nil {
		fail(w, 400, "INVALID_REQUEST", "username and password required")
		return
	}
	user, e := s.Auth.Register(r.Context(), in)
	if e != nil {
		authProblem(w, e)
		return
	}
	reply(w, 201, user)
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in api.Credentials
	if decode(w, r, &in, 4096) != nil {
		fail(w, 400, "INVALID_REQUEST", "username and password required")
		return
	}
	result, e := s.Auth.Login(r.Context(), in)
	if e != nil {
		authProblem(w, e)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: result.Token, Path: "/v1", HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: 12 * 60 * 60, Expires: result.ExpiresAt})
	reply(w, 200, result)
}
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	v := r.Context().Value(identityKey{}).(identity)
	reply(w, 200, v.Result)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	v := r.Context().Value(identityKey{}).(identity)
	if e := s.Auth.Logout(r.Context(), v.Token); e != nil {
		authProblem(w, e)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/v1", HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	w.WriteHeader(204)
}
func (s *Server) members(w http.ResponseWriter, r *http.Request, agentGroup string, parts []string) {
	if len(parts) == 1 && r.Method == "GET" {
		p, e := s.Store.Record(r.Context(), "agentGroup", agentGroup)
		if e != nil {
			problem(w, e)
			return
		}
		users, e := s.Auth.Users(r.Context())
		if e != nil {
			problem(w, e)
			return
		}
		items := []api.AgentGroupMember{}
		for _, u := range users {
			if role := p.Spec.Members[u.ID]; role.Valid() {
				items = append(items, api.AgentGroupMember{User: u, Role: role})
			}
		}
		reply(w, 200, map[string]any{"items": items})
		return
	}
	if len(parts) != 2 || (r.Method != "PUT" && r.Method != "DELETE") {
		fail(w, 405, "METHOD_NOT_ALLOWED", "Use GET, PUT or DELETE for AgentGroup members")
		return
	}
	user, e := s.Auth.User(r.Context(), parts[1])
	if e != nil {
		if errors.Is(e, metadata.ErrNotFound) {
			fail(w, 404, "USER_NOT_FOUND", "Register this user first")
		} else {
			problem(w, e)
		}
		return
	}
	var in api.MemberUpdate
	if r.Method == "PUT" && (decode(w, r, &in, 4096) != nil || !in.Role.Valid()) {
		fail(w, 400, "INVALID_REQUEST", "role must be Owner or Member")
		return
	}
	actor := current(r)
	if e = s.Store.SetMember(r.Context(), agentGroup, actor.ID, user.ID, in.Role, actor.PlatformAdmin); e != nil {
		problem(w, e)
		return
	}
	w.WriteHeader(204)
}

func roleFor(user api.User, agentGroup *metadata.ManagementRecord) api.AgentGroupRole {
	if user.PlatformAdmin {
		return api.RoleOwner
	}
	return agentGroup.Spec.Members[user.ID]
}

package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/auth"
	"agentrally/orchestrator/internal/testutil"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOIDCCallbackCreatesNormalCookieSessionAcrossOrigins(t *testing.T) {
	f := fixtureNative(t, true)
	idp := testutil.NewOIDCFixture(t)
	provider, err := auth.NewOIDCProvider(context.Background(), auth.OIDCConfig{IssuerURL: idp.Server.URL, ClientID: "fixture-client", ClientSecret: "fixture-secret", PublicURL: "https://console.example", CAFile: idp.CAFile, DisplayName: "Company SSO"})
	if err != nil {
		t.Fatal(err)
	}
	f.server.Auth.OIDC = provider
	f.server.CookieSecure = true
	f.server.PublicURL = "https://console.example"
	h := f.server.Handler()
	call := func(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://console.example"+path, nil)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
		r.Header.Set("Origin", idp.Server.URL)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	start := call("/v1/auth/oidc/login?next=%2Fdefinitions%3Fcluster%3Deast", nil)
	if start.Code != 302 {
		t.Fatal("start status", start.Code)
	}
	cookies := start.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != oidcCookie || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatal("invalid state cookie flags")
	}
	q := idp.Authorize(t, start.Header().Get("Location"))
	callback := call("/v1/auth/oidc/callback?"+q.Encode(), cookies[0])
	if callback.Code != 303 || callback.Header().Get("Location") != "/definitions?cluster=east" {
		t.Fatal("callback failed", callback.Code)
	}
	var session *http.Cookie
	for _, cookie := range callback.Result().Cookies() {
		if cookie.Name == sessionCookie {
			session = cookie
		}
	}
	if session == nil || !session.Secure || !session.HttpOnly || session.Path != "/v1" {
		t.Fatal("session cookie missing")
	}
	r := httptest.NewRequest("GET", "https://console.example/v1/auth/me", nil)
	r.AddCookie(session)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var me api.LoginResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &me) != nil || me.User.AuthProvider != "oidc" || me.User.PlatformAdmin || me.CSRFToken == "" {
		t.Fatal("not a normal unprivileged session", w.Code)
	}
	bad := call("/v1/auth/oidc/callback?"+q.Encode(), cookies[0])
	if bad.Code != 303 || bad.Header().Get("Location") != "/login?error=oidc" {
		t.Fatal("callback replay accepted")
	}
	for _, c := range bad.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			t.Fatal("failed callback issued session")
		}
	}
	r = httptest.NewRequest("GET", "https://console.example/v1/auth/config", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "Company SSO") || strings.Contains(w.Body.String(), "fixture-secret") || strings.Contains(w.Body.String(), idp.Server.URL) {
		t.Fatal("unsafe public OIDC config")
	}
	q = url.Values{"state": {q.Get("state")}, "error": {"untrusted-provider-message"}}
	bad = call("/v1/auth/oidc/callback?"+q.Encode(), cookies[0])
	if strings.Contains(bad.Header().Get("Location"), "untrusted-provider-message") {
		t.Fatal("provider response reflected")
	}
}

func TestOIDCRoutesDisabledByDefault(t *testing.T) {
	f := fixtureNative(t, true)
	for _, path := range []string{"/v1/auth/oidc/login", "/v1/auth/oidc/callback"} {
		if w := f.request("GET", path, "", ""); w.Code != 404 {
			t.Fatal("disabled route exposed", path, w.Code)
		}
	}
}

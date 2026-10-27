package auth

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
)

var ErrOIDC = errors.New("single sign-on could not be completed")

const OIDCAttemptLifetime = 10 * time.Minute

type OIDCConfig struct {
	IssuerURL, ClientID, ClientSecret, DisplayName, PublicURL, CAFile string
	Scopes                                                            []string
}

type OIDCProvider struct {
	config   OIDCConfig
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	client   *http.Client
}

func NewOIDCProvider(ctx context.Context, config OIDCConfig) (*OIDCProvider, error) {
	for name, raw := range map[string]string{"issuerURL": config.IssuerURL, "publicURL": config.PublicURL} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (name == "publicURL" && u.Path != "") {
			return nil, fmt.Errorf("OIDC %s must be an absolute HTTPS URL without credentials, query or fragment", name)
		}
	}
	if strings.TrimSpace(config.ClientID) == "" || config.ClientSecret == "" {
		return nil, errors.New("OIDC client ID and client secret are required")
	}
	if config.DisplayName == "" {
		config.DisplayName = "Single sign-on"
	}
	if len(config.DisplayName) > 100 {
		return nil, errors.New("OIDC display name must be at most 100 bytes")
	}
	scopes := []string{oidc.ScopeOpenID}
	for _, scope := range config.Scopes {
		if scope != "" && scope != oidc.ScopeOpenID {
			scopes = append(scopes, scope)
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	if config.CAFile != "" {
		pem, err := os.ReadFile(config.CAFile)
		if err != nil {
			return nil, errors.New("unable to read OIDC CA file")
		}
		roots, err := x509.SystemCertPool()
		if err != nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("OIDC CA file contains no certificate")
		}
		transport.TLSClientConfig.RootCAs = roots
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx = oidc.ClientContext(ctx, client)
	provider, err := oidc.NewProvider(ctx, config.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("OIDC discovery failed: %w", err)
	}
	var discovery struct {
		JWKSURL string   `json:"jwks_uri"`
		Methods []string `json:"token_endpoint_auth_methods_supported"`
		PKCE    []string `json:"code_challenge_methods_supported"`
	}
	if err := provider.Claims(&discovery); err != nil {
		return nil, errors.New("invalid OIDC discovery document")
	}
	endpoint := provider.Endpoint()
	for _, raw := range []string{endpoint.AuthURL, endpoint.TokenURL, discovery.JWKSURL} {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" {
			return nil, errors.New("OIDC discovery endpoints must use HTTPS")
		}
	}
	contains := func(items []string, value string) bool {
		for _, v := range items {
			if v == value {
				return true
			}
		}
		return false
	}
	if len(discovery.PKCE) > 0 && !contains(discovery.PKCE, "S256") {
		return nil, errors.New("OIDC provider must support S256 PKCE")
	}
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	if len(discovery.Methods) > 0 && !contains(discovery.Methods, "client_secret_basic") {
		if !contains(discovery.Methods, "client_secret_post") {
			return nil, errors.New("OIDC provider must support client_secret_basic or client_secret_post")
		}
		endpoint.AuthStyle = oauth2.AuthStyleInParams
	}
	return &OIDCProvider{config: config, oauth: oauth2.Config{ClientID: config.ClientID, ClientSecret: config.ClientSecret, Endpoint: endpoint, RedirectURL: config.PublicURL + "/v1/auth/oidc/callback", Scopes: scopes}, verifier: provider.Verifier(&oidc.Config{ClientID: config.ClientID}), client: client}, nil
}

var returnPath = regexp.MustCompile(`^/(overview|clusters|agent-groups|instances|definitions|tool-gateways|sdk-access|authentication|settings|users)(/[-a-z0-9.]+)*$`)

func safeReturnTo(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "" || u.Scheme != "" || u.RawPath != "" || u.Fragment != "" || (!returnPath.MatchString(u.Path) && u.Path != "/docs/") || strings.ContainsAny(raw, "\\\r\n") {
		return "/overview"
	}
	return u.String()
}

func (s *Service) BeginOIDC(ctx context.Context, next string) (authorizationURL, browserCookie string, err error) {
	if s.OIDC == nil {
		return "", "", ErrOIDC
	}
	state, err := randomToken()
	if err != nil {
		return "", "", err
	}
	browserCookie, err = randomToken()
	if err != nil {
		return "", "", err
	}
	nonce, err := randomToken()
	if err != nil {
		return "", "", err
	}
	verifier := oauth2.GenerateVerifier()
	a := metadata.OIDCAttempt{StateHash: digest(state), BrowserHash: digest(browserCookie), Verifier: verifier, Nonce: nonce, Issuer: s.OIDC.config.IssuerURL, ClientID: s.OIDC.config.ClientID, ReturnTo: safeReturnTo(next), ExpiresAt: time.Now().UTC().Add(OIDCAttemptLifetime)}
	if err := s.Repository.CreateOIDCAttempt(ctx, a); err != nil {
		return "", "", err
	}
	return s.OIDC.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), browserCookie, nil
}

func (s *Service) CompleteOIDC(ctx context.Context, state, browser, code, issuer string) (api.LoginResult, string, error) {
	if s.OIDC == nil || len(state) != 64 || len(browser) != 64 || len(code) > 8192 {
		return api.LoginResult{}, "", ErrOIDC
	}
	a, err := s.Repository.TakeOIDCAttempt(ctx, digest(state), digest(browser), time.Now().UTC())
	if errors.Is(err, metadata.ErrNotFound) {
		return api.LoginResult{}, "", ErrOIDC
	}
	if err != nil {
		return api.LoginResult{}, "", err
	}
	if a.Issuer != s.OIDC.config.IssuerURL || a.ClientID != s.OIDC.config.ClientID || (issuer != "" && issuer != a.Issuer) || code == "" {
		return api.LoginResult{}, "", ErrOIDC
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctx = oidc.ClientContext(ctx, s.OIDC.client)
	token, err := s.OIDC.oauth.Exchange(ctx, code, oauth2.VerifierOption(a.Verifier))
	if err != nil {
		return api.LoginResult{}, "", ErrOIDC
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		return api.LoginResult{}, "", ErrOIDC
	}
	id, err := s.OIDC.verifier.Verify(ctx, raw)
	if err != nil || id.Subject == "" || len(id.Subject) > 255 || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(a.Nonce)) != 1 {
		return api.LoginResult{}, "", ErrOIDC
	}
	var claims struct {
		Username        string `json:"preferred_username"`
		Name            string `json:"name"`
		AuthorizedParty string `json:"azp"`
	}
	if id.Claims(&claims) != nil || (len(id.Audience) > 1 && claims.AuthorizedParty == "") || (claims.AuthorizedParty != "" && claims.AuthorizedParty != s.OIDC.config.ClientID) {
		return api.LoginResult{}, "", ErrOIDC
	}
	if len(claims.Name) > 256 {
		claims.Name = ""
	}
	result, err := s.loginOIDC(ctx, id.Subject, claims.Username, claims.Name)
	return result, safeReturnTo(a.ReturnTo), err
}

var externalName = regexp.MustCompile(`[^a-z0-9]+`)

func (s *Service) loginOIDC(ctx context.Context, subject, preferred, display string) (api.LoginResult, error) {
	issuer := s.OIDC.config.IssuerURL
	prefix := strings.Trim(externalName.ReplaceAllString(strings.ToLower(preferred), "-"), "-")
	if len(prefix) > 16 {
		prefix = prefix[:16]
	}
	if prefix == "" {
		prefix = "oidc"
	}
	username := prefix + "-" + digest(issuer + "\x00" + subject)[:12]
	var result api.LoginResult
	for attempt := 0; attempt < 4; attempt++ {
		err := s.Repository.Transaction(ctx, func(r metadata.Repository) error {
			identity, err := r.OIDCIdentity(ctx, issuer, subject)
			if errors.Is(err, metadata.ErrNotFound) {
				id, err := api.NewID()
				if err != nil {
					return err
				}
				unusable, err := randomToken()
				if err != nil {
					return err
				}
				hash, err := bcrypt.GenerateFromPassword([]byte(unusable), 12)
				if err != nil {
					return err
				}
				u := api.User{ID: id, Username: username, DisplayName: display, AuthProvider: "oidc", CreatedAt: time.Now().UTC()}
				if err := r.CreateUser(ctx, metadata.User{Profile: u, PasswordHash: string(hash)}); err != nil {
					return err
				}
				identity = metadata.OIDCIdentity{Issuer: issuer, Subject: subject, Username: username}
				if err := r.CreateOIDCIdentity(ctx, identity); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
			u, err := r.User(ctx, identity.Username)
			if err != nil {
				return err
			}
			if u.Profile.Disabled || u.Profile.AuthProvider != "oidc" {
				return ErrCredentials
			}
			result, err = loginSession(ctx, r, u.Profile)
			return err
		})
		if !errors.Is(err, metadata.ErrExists) && !errors.Is(err, metadata.ErrConflict) {
			return result, err
		}
	}
	return api.LoginResult{}, metadata.ErrConflict
}

func loginSession(ctx context.Context, repo metadata.Repository, user api.User) (api.LoginResult, error) {
	token, err := randomToken()
	if err != nil {
		return api.LoginResult{}, err
	}
	csrf, err := randomToken()
	if err != nil {
		return api.LoginResult{}, err
	}
	session := metadata.Session{Hash: digest(token), Username: user.Username, CSRFToken: csrf, ExpiresAt: time.Now().UTC().Add(12 * time.Hour).Truncate(time.Second)}
	if err := repo.CreateSession(ctx, session); err != nil {
		return api.LoginResult{}, err
	}
	return api.LoginResult{User: user, Token: token, CSRFToken: csrf, ExpiresAt: session.ExpiresAt}, nil
}

func (s *Service) OIDCLogin() *api.OIDCLogin {
	if s.OIDC == nil {
		return nil
	}
	return &api.OIDCLogin{DisplayName: s.OIDC.config.DisplayName, LoginURL: "/v1/auth/oidc/login"}
}

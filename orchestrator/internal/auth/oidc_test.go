package auth

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/testutil"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func oidcService(t *testing.T) (*Service, *metadata.Database, *testutil.OIDCFixture) {
	t.Helper()
	ctx := context.Background()
	config := metadata.Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "auth.db")}
	if dsn := os.Getenv("AGENTRALLY_AUTH_TEST_POSTGRES_DSN"); dsn != "" {
		connection, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		suffix, _ := randomToken()
		schema := "auth_" + suffix[:16]
		if _, err := connection.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
			t.Fatal(err)
		}
		_ = connection.Close(ctx)
		t.Cleanup(func() {
			c, err := pgx.Connect(context.Background(), dsn)
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close(context.Background())
			if _, err := c.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
				t.Error(err)
			}
		})
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		config = metadata.Config{Type: "postgresql", PostgreSQLDSN: u.String()}
	}
	db, err := metadata.Open(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := testutil.NewOIDCFixture(t)
	p, err := NewOIDCProvider(ctx, OIDCConfig{IssuerURL: f.Server.URL, ClientID: "fixture-client", ClientSecret: "fixture-secret", PublicURL: "https://console.example", CAFile: f.CAFile, Scopes: []string{"profile", "email"}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Service{Repository: db, OIDC: p}
	if err := s.Init(ctx, api.Credentials{Username: "alice", Password: "local-admin-password"}); err != nil {
		t.Fatal(err)
	}
	return s, db, f
}

func TestOIDCSharedStateIdentityAndRevocableSessions(t *testing.T) {
	s, db, f := oidcService(t)
	ctx := context.Background()
	start, browser, err := s.BeginOIDC(ctx, "/clusters/vanilla?tab=groups")
	if err != nil {
		t.Fatal(err)
	}
	q := f.Authorize(t, start)
	other := &Service{Repository: db, OIDC: s.OIDC}
	if _, _, err := other.CompleteOIDC(ctx, q.Get("state"), strings.Repeat("f", 64), q.Get("code"), q.Get("iss")); !errors.Is(err, ErrOIDC) {
		t.Fatal("foreign browser accepted", err)
	}
	if f.TokenCalls.Load() != 0 {
		t.Fatal("invalid browser contacted token endpoint")
	}
	result, next, err := other.CompleteOIDC(ctx, q.Get("state"), browser, q.Get("code"), q.Get("iss"))
	if err != nil {
		t.Fatal(err)
	}
	if next != "/clusters/vanilla?tab=groups" || result.User.Username == "alice" || result.User.PlatformAdmin || result.User.AuthProvider != "oidc" || result.User.MustChangePassword {
		t.Fatalf("unsafe identity mapping: %+v %s", result.User, next)
	}
	if _, err := s.Authenticate(ctx, result.Token); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CompleteOIDC(ctx, q.Get("state"), browser, q.Get("code"), q.Get("iss")); !errors.Is(err, ErrOIDC) {
		t.Fatal("state replay accepted", err)
	}
	if _, err := s.ResetPassword(ctx, result.User.Username, "local-password-override"); !errors.Is(err, ErrManagedIdentity) {
		t.Fatal("external account gained local password", err)
	}
	if _, err := s.SetDisabled(ctx, result.User.Username, true); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Authenticate(ctx, result.Token); !errors.Is(err, ErrCredentials) {
		t.Fatal("disabled session survived", err)
	}
	start, browser, err = s.BeginOIDC(ctx, "//attacker.test")
	if err != nil {
		t.Fatal(err)
	}
	q = f.Authorize(t, start)
	if _, _, err := s.CompleteOIDC(ctx, q.Get("state"), browser, q.Get("code"), q.Get("iss")); !errors.Is(err, ErrCredentials) {
		t.Fatal("disabled identity logged in", err)
	}
	identities, err := db.OIDCIdentities(ctx)
	if err != nil || len(identities) != 1 {
		t.Fatalf("identity duplication: %v %d", err, len(identities))
	}
}

func TestOIDCRejectsInvalidIDTokens(t *testing.T) {
	s, _, f := oidcService(t)
	for name, claims := range map[string]map[string]any{
		"nonce": {"nonce": "foreign"}, "audience": {"aud": "another-client"}, "issuer": {"iss": "https://foreign.example"}, "expiry": {"exp": time.Now().Add(-time.Hour).Unix()}, "subject": {"sub": ""}, "authorized-party": {"azp": "foreign-client"}, "multiple-audiences": {"aud": []string{"fixture-client", "other"}},
	} {
		t.Run(name, func(t *testing.T) {
			f.Overrides = claims
			start, browser, err := s.BeginOIDC(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			q := f.Authorize(t, start)
			if _, _, err := s.CompleteOIDC(context.Background(), q.Get("state"), browser, q.Get("code"), q.Get("iss")); !errors.Is(err, ErrOIDC) {
				t.Fatal("invalid ID token accepted", err)
			}
		})
	}
}

func TestOIDCRestoreKeepsIdentityButNotPendingFlow(t *testing.T) {
	s, db, f := oidcService(t)
	ctx := context.Background()
	id, _ := api.NewID()
	if _, err := db.InitIdentity(ctx, id); err != nil {
		t.Fatal(err)
	}
	start, browser, err := s.BeginOIDC(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	q := f.Authorize(t, start)
	user, _, err := s.CompleteOIDC(ctx, q.Get("state"), browser, q.Get("code"), q.Get("iss"))
	if err != nil {
		t.Fatal(err)
	}
	pending, _, err := s.BeginOIDC(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := metadata.Export(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(snapshot)
	if strings.Contains(string(raw), "verifier") || strings.Contains(string(raw), "fixture-secret") || strings.Contains(string(raw), pending) {
		t.Fatal("pending login or provider credentials exported")
	}
	restored, err := metadata.Open(ctx, metadata.Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "restored.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if err := metadata.Import(ctx, restored, snapshot); err != nil {
		t.Fatal(err)
	}
	identity, err := restored.OIDCIdentity(ctx, f.Server.URL, "subject-1")
	if err != nil || identity.Username != user.User.Username {
		t.Fatal("identity not preserved", err)
	}
}

func TestOIDCReturnPathAndConfiguration(t *testing.T) {
	for _, value := range []string{"/instances?cluster=east&q=worker", "/definitions?cluster=east", "/tool-gateways", "/authentication", "/sdk-access/11111111-1111-4111-8111-111111111111"} {
		if safeReturnTo(value) != value {
			t.Fatal("console return path lost", value)
		}
	}
	for _, value := range []string{"https://attacker.test", "//attacker.test", "/\\attacker.test", "/%2f/attacker.test", "/login", "/overview\r\nLocation: bad"} {
		if safeReturnTo(value) != "/overview" {
			t.Fatal("unsafe redirect", value)
		}
	}
	for _, config := range []OIDCConfig{{}, {IssuerURL: "http://idp.example", PublicURL: "https://console.example", ClientID: "id", ClientSecret: "secret"}, {IssuerURL: "https://idp.example", PublicURL: "https://console.example/path", ClientID: "id", ClientSecret: "secret"}} {
		if _, err := NewOIDCProvider(context.Background(), config); err == nil {
			t.Fatal("invalid OIDC config accepted")
		}
	}
}

func TestOIDCRejectsInvalidSignatureAndIssuerResponse(t *testing.T) {
	s, _, f := oidcService(t)
	ctx := context.Background()
	start, browser, err := s.BeginOIDC(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	q := f.Authorize(t, start)
	if _, _, err := s.CompleteOIDC(ctx, q.Get("state"), browser, q.Get("code"), "https://foreign.example"); !errors.Is(err, ErrOIDC) {
		t.Fatal("issuer response accepted", err)
	}
	if f.TokenCalls.Load() != 0 {
		t.Fatal("foreign issuer reached token endpoint")
	}
	f.InvalidSignature = true
	start, browser, err = s.BeginOIDC(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	q = f.Authorize(t, start)
	if _, _, err := s.CompleteOIDC(ctx, q.Get("state"), browser, q.Get("code"), q.Get("iss")); !errors.Is(err, ErrOIDC) {
		t.Fatal("invalid signature accepted", err)
	}
}

func TestOIDCParallelCallbackConsumesStateExactlyOnce(t *testing.T) {
	s, db, f := oidcService(t)
	ctx := context.Background()
	start, browser, err := s.BeginOIDC(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	q := f.Authorize(t, start)
	var group sync.WaitGroup
	var winners atomic.Int32
	for i := 0; i < 8; i++ {
		group.Go(func() {
			if _, _, err := s.CompleteOIDC(ctx, q.Get("state"), browser, q.Get("code"), q.Get("iss")); err == nil {
				winners.Add(1)
			} else if !errors.Is(err, ErrOIDC) {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if winners.Load() != 1 || f.TokenCalls.Load() != 1 {
		t.Fatal("callback/state was replayed", winners.Load(), f.TokenCalls.Load())
	}
	identities, err := db.OIDCIdentities(ctx)
	if err != nil || len(identities) != 1 {
		t.Fatal("duplicate identity", err)
	}
}

package testutil

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// OIDCFixture is a TLS identity provider with real RSA signatures and S256 enforcement.
type OIDCFixture struct {
	Server           *httptest.Server
	CAFile           string
	Overrides        map[string]any
	TokenCalls       atomic.Int32
	InvalidSignature bool
	mu               sync.Mutex
	issued           map[string]url.Values
	key              *rsa.PrivateKey
}

func NewOIDCFixture(t *testing.T) *OIDCFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &OIDCFixture{key: key, issued: map[string]url.Values{}, Overrides: map[string]any{}}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Server.Close)
	f.CAFile = filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(f.CAFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.Server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *OIDCFixture) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/.well-known/openid-configuration":
		_ = json.NewEncoder(w).Encode(map[string]any{"issuer": f.Server.URL, "authorization_endpoint": f.Server.URL + "/authorize", "token_endpoint": f.Server.URL + "/token", "jwks_uri": f.Server.URL + "/keys", "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"}, "code_challenge_methods_supported": []string{"S256"}})
	case "/keys":
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []any{map[string]any{"kty": "RSA", "alg": "RS256", "kid": "fixture", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(f.key.N.Bytes()), "e": "AQAB"}}})
	case "/authorize":
		q := r.URL.Query()
		if q.Get("client_id") != "fixture-client" || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" || q.Get("nonce") == "" {
			http.Error(w, "invalid authorization request", 400)
			return
		}
		code := rand.Text()
		f.mu.Lock()
		f.issued[code] = q
		f.mu.Unlock()
		u, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "invalid callback", 400)
			return
		}
		query := u.Query()
		query.Set("state", q.Get("state"))
		query.Set("code", code)
		query.Set("iss", f.Server.URL)
		u.RawQuery = query.Encode()
		http.Redirect(w, r, u.String(), http.StatusFound)
	case "/token":
		f.TokenCalls.Add(1)
		if r.Method != "POST" {
			http.Error(w, "POST required", 405)
			return
		}
		_ = r.ParseForm()
		client, secret, ok := r.BasicAuth()
		if !ok || client != "fixture-client" || secret != "fixture-secret" {
			http.Error(w, "client rejected", 401)
			return
		}
		f.mu.Lock()
		q, exists := f.issued[r.Form.Get("code")]
		delete(f.issued, r.Form.Get("code"))
		f.mu.Unlock()
		h := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if !exists || r.Form.Get("grant_type") != "authorization_code" || r.Form.Get("redirect_uri") != q.Get("redirect_uri") || base64.RawURLEncoding.EncodeToString(h[:]) != q.Get("code_challenge") {
			http.Error(w, "code or verifier rejected", 400)
			return
		}
		claims := map[string]any{"iss": f.Server.URL, "sub": "subject-1", "aud": "fixture-client", "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(), "nonce": q.Get("nonce"), "preferred_username": "alice", "name": "Alice Example"}
		for k, v := range f.Overrides {
			claims[k] = v
		}
		head, _ := json.Marshal(map[string]string{"alg": "RS256", "kid": "fixture"})
		body, _ := json.Marshal(claims)
		unsigned := base64.RawURLEncoding.EncodeToString(head) + "." + base64.RawURLEncoding.EncodeToString(body)
		digest := sha256.Sum256([]byte(unsigned))
		signature, _ := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
		if f.InvalidSignature {
			signature[0] ^= 1
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "fixture-access-token", "token_type": "Bearer", "expires_in": 60, "id_token": unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)})
	default:
		http.NotFound(w, r)
	}
}

func (f *OIDCFixture) Authorize(t *testing.T, raw string) url.Values {
	t.Helper()
	client := *f.Server.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	r, err := client.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusFound {
		t.Fatalf("authorization status %d", r.StatusCode)
	}
	u, err := url.Parse(r.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return u.Query()
}

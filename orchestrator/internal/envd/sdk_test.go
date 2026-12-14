package envd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// This fixture establishes protocol/runtime evidence only: it cannot prove
// native admission, Kubernetes readiness, mTLS, or network isolation.
func TestPinnedSDKs(t *testing.T) {
	if os.Getenv("AGENTRALLY_E2B_SDK_TEST") != "1" {
		t.Skip("run make e2b-contract to install and exercise pinned SDKs")
	}
	home := filepath.Join(t.TempDir(), "home")
	daemon, err := New(Config{Home: home, Env: os.Environ()})
	if err != nil {
		t.Fatal(err)
	}
	defer daemon.Close()
	envd := daemon.Handler()
	var mu sync.Mutex
	captures := []map[string]any{}
	capture := func(r *http.Request) map[string]any {
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(io.LimitReader(r.Body, 1<<20))
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		entry := map[string]any{"method": r.Method, "path": r.URL.RequestURI()}
		headers := map[string]string{}
		for _, k := range []string{"X-API-Key", "X-Access-Token", "E2b-Sandbox-Id", "E2b-Sandbox-Port", "Content-Type", "Connect-Protocol-Version", "Authorization"} {
			if v := r.Header.Get(k); v != "" {
				headers[k] = v
			}
		}
		entry["headers"] = headers
		if v := captureBody(r.URL.Path, r.Header.Get("Content-Type"), body); v != nil {
			entry["body"] = v
		}
		mu.Lock()
		captures = append(captures, entry)
		mu.Unlock()
		return entry
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		item := capture(r)
		writer := &captureWriter{ResponseWriter: w}
		w = writer
		defer func() { mu.Lock(); item["response"] = responseCapture(r.URL.Path, writer); mu.Unlock() }()
		if r.URL.Path == "/v2/sandboxes" && r.Method == "GET" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("[]"))
			return
		}
		if r.URL.Path == "/v2/sandboxes" && r.Method == "POST" || strings.HasSuffix(r.URL.Path, "/connect") {
			w.Header().Set("Content-Type", "application/json")
			if !strings.HasSuffix(r.URL.Path, "/connect") {
				w.WriteHeader(201)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sandboxID": "sbx-aaaaaaaaaaaaaaaaaaaaaaaaaa", "templateID": "base", "clientID": "fixture-binding", "envdVersion": "0.5.2", "envdAccessToken": "ae2bd_fixture-not-a-real-secret", "domain": "fixture.invalid"})
			return
		}
		if r.URL.Path == "/sandboxes/sbx-aaaaaaaaaaaaaaaaaaaaaaaaaa" && r.Method == "GET" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"sandboxID": "sbx-aaaaaaaaaaaaaaaaaaaaaaaaaa", "templateID": "base", "clientID": "fixture-binding", "envdVersion": "0.5.2", "cpuCount": 1, "memoryMB": 512, "diskSizeMB": 1024, "startedAt": time.Now().UTC().Format(time.RFC3339Nano), "endAt": time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano), "state": "running", "metadata": map[string]string{}})
			return
		}
		if strings.HasSuffix(r.URL.Path, "/timeout") || r.Method == "DELETE" && strings.HasPrefix(r.URL.Path, "/sandboxes/") {
			w.WriteHeader(204)
			return
		}
		envd.ServeHTTP(w, r)
	}))
	defer server.Close()
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	suite := filepath.Join(root, "tests/e2e/e2b_compat")
	commands := [][]string{{filepath.Join(suite, ".venv/bin/python"), filepath.Join(suite, "python_sdk.py")}, {filepath.Join(suite, "js/node_modules/node/bin/node"), filepath.Join(suite, "js/sdk.mjs")}}
	for _, args := range commands {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Env = append(os.Environ(), "E2B_FIXTURE_LIFECYCLE=1", "E2B_API_URL="+server.URL, "E2B_SANDBOX_URL="+server.URL, "E2B_API_KEY=ae2bk_fixture-not-a-real-secret")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", filepath.Base(args[0]), err, out)
		}
		t.Log(string(out))
	}
	data, err := canonicalCaptures(captures, home)
	if err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join(root, "api/compat/e2b/sdk-captures.json")
	if os.Getenv("AGENTRALLY_E2B_UPDATE_CAPTURES") == "1" {
		if err = os.WriteFile(golden, data, 0644); err != nil {
			t.Fatal(err)
		}
	} else {
		want, e := os.ReadFile(golden)
		if e != nil {
			t.Fatal(e)
		}
		if !bytes.Equal(want, data) {
			actual := filepath.Join(root, ".work/sdk-captures.actual.json")
			if err := os.MkdirAll(filepath.Dir(actual), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(actual, data, 0600); err != nil {
				t.Fatal(err)
			}
			t.Fatal("SDK wire contract changed; review .work/sdk-captures.actual.json and update intentionally")
		}
	}
}

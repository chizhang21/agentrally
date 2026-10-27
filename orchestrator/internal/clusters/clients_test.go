package clusters

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const connection = `apiVersion: v1
kind: Config
current-context: selected
clusters:
- name: cluster
  cluster:
    server: https://kubernetes.example
users:
- name: account
  user:
    token: test-credential-not-public
contexts:
- name: selected
  context:
    cluster: cluster
    user: account
`

func TestStaticMultiClusterConfigDoesNotExposeCredentials(t *testing.T) {
	dir := t.TempDir()
	kubeconfig := filepath.Join(dir, "kubeconfig")
	if err := os.WriteFile(kubeconfig, []byte(connection), 0600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "connections.json")
	configs := []Config{{ID: "east", Name: "East", Kubeconfig: kubeconfig}, {ID: "west", Name: "West", Kubeconfig: kubeconfig, Context: "selected"}}
	data, _ := json.Marshal(configs)
	if err := os.WriteFile(config, data, 0600); err != nil {
		t.Fatal(err)
	}
	clients, err := Load(config)
	if err != nil {
		t.Fatal(err)
	}
	if len(clients) != 2 || clients.Sorted()[0].Summary.ID != "east" {
		t.Fatal("connections not isolated")
	}
	data, _ = json.Marshal(clients.Sorted()[0].Summary)
	if strings.Contains(string(data), "credential") || strings.Contains(string(data), "kubeconfig") {
		t.Fatal("private configuration in summary", string(data))
	}
	configs[1].ID = "east"
	data, _ = json.Marshal(configs)
	_ = os.WriteFile(config, data, 0600)
	if _, err := Load(config); err == nil {
		t.Fatal("duplicate IDs accepted")
	}
}
func TestClusterConfigRejectsCredentialExecutionAndInsecureTransport(t *testing.T) {
	for _, change := range []struct{ name, from, to string }{
		{"exec plugin", "token: test-credential-not-public", "exec: {apiVersion: client.authentication.k8s.io/v1, command: arbitrary-command}"},
		{"token file", "token: test-credential-not-public", "tokenFile: /private/local-file"},
		{"insecure TLS", "server: https://kubernetes.example", "server: https://kubernetes.example\n    insecure-skip-tls-verify: true"},
		{"plain HTTP", "https://kubernetes.example", "http://kubernetes.example"},
		{"external CA file", "server: https://kubernetes.example", "server: https://kubernetes.example\n    certificate-authority: /private/local-file"},
	} {
		t.Run(change.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config")
			_ = os.WriteFile(path, []byte(strings.Replace(connection, change.from, change.to, 1)), 0600)
			if _, err := Connection(path, ""); err == nil {
				t.Fatal("unsafe connection accepted")
			}
		})
	}
}

func TestClusterConfigRejectsRemovedExecutionTransport(t *testing.T) {
	dir := t.TempDir()
	kubeconfig := filepath.Join(dir, "kubeconfig")
	if err := os.WriteFile(kubeconfig, []byte(connection), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal([]map[string]any{{"id": "east", "name": "East", "kubeconfig": kubeconfig, "executionGateway": map[string]string{"url": "https://retired.example"}}})
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "connections.json")
	if err = os.WriteFile(config, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(config); err == nil {
		t.Fatal("retired execution transport configuration was silently accepted")
	}
}

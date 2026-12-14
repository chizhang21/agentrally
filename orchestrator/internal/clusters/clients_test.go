package clusters

import (
	"agentrally/orchestrator/internal/connector"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestClusterConfigContainsOnlyPublicIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "clusters.json")
	write := func(value any) {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write([]Config{{ID: "east", Name: "East"}, {ID: "west", Name: "West"}})
	broker := connector.New(nil)
	registry, err := Load(path, broker)
	if err != nil || len(registry) != 2 || registry.Sorted()[0].Summary.ID != "east" {
		t.Fatalf("cannot load cluster identities: %v", err)
	}
	write([]map[string]string{{"id": "east", "name": "East", "kubeconfig": "/private/kubeconfig"}})
	if _, err := Load(path, connector.New(nil)); err == nil {
		t.Fatal("legacy kubeconfig configuration accepted")
	}
	write([]Config{{ID: "east", Name: "East"}, {ID: "east", Name: "duplicate"}})
	if _, err := Load(path, connector.New(nil)); err == nil {
		t.Fatal("duplicate cluster ID accepted")
	}
}

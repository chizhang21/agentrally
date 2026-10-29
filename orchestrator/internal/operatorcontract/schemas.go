// Package operatorcontract reads the served schemas from the Operator's chart.
package operatorcontract

import (
	"bytes"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"

	"k8s.io/apimachinery/pkg/util/yaml"
)

// Schemas renders the independently released chart and selects the served API
// version explicitly. Helm metadata is excluded from the schema snapshots.
func Schemas(root string) (map[string]map[string]any, error) {
	names := []string{"agentgroups", "agentdefinitions", "agentinstances", "agentworkspaces", "clustercapabilities"}
	args := []string{"template", "agentrally-operator", filepath.Join(root, "chart")}
	for _, name := range names {
		args = append(args, "--show-only", "templates/crds/arally.io_"+name+".yaml")
	}
	raw, err := exec.Command("helm", args...).Output()
	if err != nil {
		return nil, fmt.Errorf("render Operator CRDs with Helm: %w", err)
	}
	out := map[string]map[string]any{}
	decoder := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(raw), 4096)
	for {
		var crd struct {
			Kind string
			Spec struct {
				Group    string
				Names    struct{ Plural string }
				Versions []struct {
					Name   string
					Served bool
					Schema struct {
						OpenAPIV3Schema map[string]any `json:"openAPIV3Schema"`
					}
				}
			}
		}
		if err := decoder.Decode(&crd); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("decode Operator CRD: %w", err)
		}
		if crd.Kind != "CustomResourceDefinition" || crd.Spec.Group != "arally.io" {
			continue
		}
		for _, version := range crd.Spec.Versions {
			if version.Name == "v1alpha1" && version.Served {
				out[crd.Spec.Names.Plural] = version.Schema.OpenAPIV3Schema
			}
		}
	}
	for _, name := range names {
		if len(out[name]) == 0 {
			return nil, fmt.Errorf("Operator chart is missing the served arally.io/v1alpha1 schema for %s", name)
		}
	}
	return out, nil
}

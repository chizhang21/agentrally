package packaging_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestToolGatewayOptionalDeploymentAndPrivateControlPackaging(t *testing.T) {
	defaults := render(t, "demo")
	if defaults["Deployment/demo-tool-gateway"] != nil {
		t.Fatal("tool data plane installed by default")
	}
	if _, ok := containerEnv(t, defaults["Deployment/demo-backend"])["AGENTRALLY_TOOL_GATEWAY_ENABLED"]; ok {
		t.Fatal("tool feature enabled by default")
	}
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../.."))
	data, err := os.ReadFile(filepath.Join(root, "tests/agentgateway.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pin struct {
		Image  string `json:"image"`
		Digest string `json:"imageDigest"`
	}
	if err = json.Unmarshal(data, &pin); err != nil {
		t.Fatal(err)
	}
	expectedImage := pin.Image[:strings.LastIndex(pin.Image, ":")] + "@" + pin.Digest
	for _, openshift := range []bool{false, true} {
		args := []string{"--set", "toolGateway.enabled=true,toolGateway.publicURL=https://tools.example,toolGateway.existingSecret=control,toolGateway.web.hostname=tools.example,toolGateway.web.gatewayName=public,toolGateway.web.gatewayNamespace=network"}
		if openshift {
			args = append(args, "--set", "backend.podSecurityContext.runAsUser=null,backend.podSecurityContext.fsGroup=null,toolGateway.web.route.enabled=true")
		}
		resources := render(t, "demo", args...)
		d := resources["Deployment/demo-tool-gateway"]
		if d == nil {
			t.Fatal("gateway deployment missing")
		}
		pod, _, _ := unstructured.NestedMap(d.Object, "spec", "template", "spec")
		if pod["automountServiceAccountToken"] != false {
			t.Fatal("gateway has Kubernetes credentials")
		}
		if openshift && pod["securityContext"].(map[string]any)["runAsUser"] != nil {
			t.Fatal("gateway forces a UID under OpenShift SCC")
		}
		containers := pod["containers"].([]any)
		if len(containers) != 2 || containers[0].(map[string]any)["image"] != expectedImage {
			t.Fatal("upstream image differs from the tested pin or extra services added")
		}
		volume := pod["volumes"].([]any)[0].(map[string]any)
		if volume["emptyDir"].(map[string]any)["medium"] != "Memory" {
			t.Fatal("credential configuration persisted to disk")
		}
		for _, entry := range containers[1].(map[string]any)["env"].([]any) {
			env := entry.(map[string]any)
			if env["name"] == "AGENTRALLY_TOOL_GATEWAY_CONTROL_TOKEN" && env["valueFrom"] == nil {
				t.Fatal("control credential is a literal")
			}
		}
		if resources["NetworkPolicy/demo-tool-gateway-control"] == nil || resources["NetworkPolicy/demo-tool-gateway"] == nil {
			t.Fatal("private control port policies missing")
		}
		for key, obj := range resources {
			if strings.HasPrefix(key, "ClusterRole/") || strings.HasPrefix(key, "Role/") {
				t.Fatal("gateway installation expands Kubernetes permissions", key)
			}
			if obj.GetName() != "demo-tool-gateway" {
				continue
			}
			if obj.GetKind() == "Route" {
				path, _, _ := unstructured.NestedString(obj.Object, "spec", "path")
				port, _, _ := unstructured.NestedString(obj.Object, "spec", "port", "targetPort")
				if path != "/mcp" || port != "mcp" {
					t.Fatal("private control routes exposed by OpenShift Route")
				}
			}
			if obj.GetKind() == "HTTPRoute" {
				rules, _, _ := unstructured.NestedSlice(obj.Object, "spec", "rules")
				rule := rules[0].(map[string]any)
				match := rule["matches"].([]any)[0].(map[string]any)
				if match["path"].(map[string]any)["value"] != "/mcp" || rule["backendRefs"].([]any)[0].(map[string]any)["port"] != float64(3000) {
					t.Fatal("private control routes exposed by HTTPRoute")
				}
			}
		}
	}
}

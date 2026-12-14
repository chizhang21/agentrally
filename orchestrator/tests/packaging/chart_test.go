package packaging_test

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/yaml"
)

func render(t *testing.T, release string, overrides ...string) map[string]*unstructured.Unstructured {
	return renderChart(t, "charts/agentrally", release, overrides...)
}
func renderChart(t *testing.T, chart, release string, overrides ...string) map[string]*unstructured.Unstructured {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("chart contract checks require Helm")
	}
	_, source, _, _ := runtime.Caller(0)
	root := filepath.Clean(filepath.Join(filepath.Dir(source), "../../.."))
	args := append([]string{"template", release, filepath.Join(root, chart), "-n", "agentrally-system"}, overrides...)
	output, err := exec.Command("helm", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("render: %v: %s", err, output)
	}
	resources := map[string]*unstructured.Unstructured{}
	for _, document := range strings.Split(string(output), "\n---\n") {
		data, err := yaml.YAMLToJSON([]byte(document))
		if err != nil {
			t.Fatal(err)
		}
		obj := &unstructured.Unstructured{}
		if err := json.Unmarshal(data, &obj.Object); err != nil {
			t.Fatal(err)
		}
		if obj.GetKind() == "" {
			continue
		}
		key := obj.GetKind() + "/" + obj.GetName()
		if resources[key] != nil {
			t.Fatalf("colliding resources: %s", key)
		}
		if len(obj.GetName()) > 63 {
			t.Fatalf("resource name too long: %s", key)
		}
		resources[key] = obj
	}
	return resources
}

func containerEnv(t *testing.T, deployment *unstructured.Unstructured) map[string]any {
	t.Helper()
	containers, _, _ := unstructured.NestedSlice(deployment.Object, "spec", "template", "spec", "containers")
	values := map[string]any{}
	for _, item := range containers[0].(map[string]any)["env"].([]any) {
		env := item.(map[string]any)
		if value, ok := env["value"]; ok {
			values[env["name"].(string)] = value
		} else {
			values[env["name"].(string)] = env["valueFrom"]
		}
	}
	return values
}

func TestOIDCInstallationUsesSecretReferenceAndOptionalTrustedCA(t *testing.T) {
	resources := render(t, "demo")
	if _, ok := containerEnv(t, resources["Deployment/demo-backend"])["AGENTRALLY_AUTH_OIDC_ENABLED"]; ok {
		t.Fatal("OIDC enabled by default")
	}
	resources = render(t, "demo", "--set", "backend.auth.publicURL=https://console.example,backend.auth.oidc.enabled=true,backend.auth.oidc.issuerURL=https://identity.example/realm,backend.auth.oidc.clientID=console,backend.auth.oidc.existingSecret=oidc-client,backend.auth.oidc.caSecret=identity-ca")
	d := resources["Deployment/demo-backend"]
	env := containerEnv(t, d)
	if env["AGENTRALLY_AUTH_OIDC_ENABLED"] != "true" || env["AGENTRALLY_AUTH_OIDC_CLIENT_ID"] != "console" || env["AGENTRALLY_AUTH_OIDC_CA_FILE"] != "/etc/agentrally/oidc-ca/ca.crt" {
		t.Fatal("OIDC parameters not wired")
	}
	secret, _ := env["AGENTRALLY_AUTH_OIDC_CLIENT_SECRET"].(map[string]any)
	ref, _, _ := unstructured.NestedStringMap(secret, "secretKeyRef")
	if ref["name"] != "oidc-client" || ref["key"] != "client-secret" {
		t.Fatal("expected OIDC client secret reference")
	}
	volumes, _, _ := unstructured.NestedSlice(d.Object, "spec", "template", "spec", "volumes")
	found := false
	for _, item := range volumes {
		v := item.(map[string]any)
		if v["name"] == "oidc-ca" {
			found = v["secret"].(map[string]any)["secretName"] == "identity-ca"
		}
	}
	if !found {
		t.Fatal("issuer CA Secret missing")
	}
	if _, ok := containerEnv(t, resources["Deployment/demo-ui"])["AGENTRALLY_AUTH_OIDC_CLIENT_SECRET"]; ok {
		t.Fatal("provider credential exposed to UI")
	}
}

func TestPlatformWiresSeparateServicesAndUnifiedImageVersion(t *testing.T) {
	resources := render(t, "demo", "--set", "backend.service.port=9090")
	backend := resources["Deployment/demo-backend"]
	ui := resources["Deployment/demo-ui"]
	if backend == nil || ui == nil {
		t.Fatal("both components must be deployed")
	}
	if got := containerEnv(t, ui)["AGENTRALLY_ORCHESTRATOR_URL"]; got != "http://demo-backend:9090" {
		t.Fatalf("console upstream: %v", got)
	}
	var tags []string
	for _, component := range []string{"backend", "ui"} {
		deployment := resources["Deployment/demo-"+component]
		service := resources["Service/demo-"+component]
		if service == nil {
			t.Fatalf("missing %s Service", component)
		}
		selector, _, _ := unstructured.NestedStringMap(service.Object, "spec", "selector")
		labels, _, _ := unstructured.NestedStringMap(deployment.Object, "spec", "template", "metadata", "labels")
		for key, value := range selector {
			if labels[key] != value {
				t.Fatalf("%s Service selector mismatches Deployment", component)
			}
		}
		containers, _, _ := unstructured.NestedSlice(deployment.Object, "spec", "template", "spec", "containers")
		image := containers[0].(map[string]any)["image"].(string)
		tags = append(tags, strings.Split(image, ":")[1])
	}
	if tags[0] == "" || tags[0] != tags[1] {
		t.Fatalf("different default image versions: %v", tags)
	}
}

func TestBackendOnlyOmitsEveryConsoleResource(t *testing.T) {
	resources := render(t, "demo", "--set", "ui.enabled=false,ui.web.route.enabled=true")
	if resources["Deployment/demo-backend"] == nil {
		t.Fatal("backend absent")
	}
	for _, resource := range resources {
		if strings.HasPrefix(resource.GetName(), "demo-ui") {
			t.Fatalf("disabled console resource: %s", resource.GetKind())
		}
	}
}

func TestOpenShiftAndExternalUpstreamOverrides(t *testing.T) {
	resources := render(t, "demo", "--set", "backend.podSecurityContext.runAsUser=null,backend.podSecurityContext.fsGroup=null,ui.web.route.enabled=true,ui.web.hostname=console.example.com,ui.orchestrator.url=https://api.example.com")
	pod, _, _ := unstructured.NestedMap(resources["Deployment/demo-backend"].Object, "spec", "template", "spec", "securityContext")
	if pod["runAsUser"] != nil || pod["fsGroup"] != nil {
		t.Fatal("OpenShift SCC must assign UID and fsGroup")
	}
	if resources["Route/demo-ui-console"] == nil {
		t.Fatal("console Route absent")
	}
	if got := containerEnv(t, resources["Deployment/demo-ui"])["AGENTRALLY_ORCHESTRATOR_URL"]; got != "https://api.example.com" {
		t.Fatalf("upstream override: %v", got)
	}
}

func TestLongReleaseNamesKeepReferencesAndRetainedResourcesValid(t *testing.T) {
	resources := render(t, strings.Repeat("a", 53), "--set", "backend.clusters[0].id=east,backend.clusters[0].name=East")
	for _, resource := range resources {
		if resource.GetKind() != "Deployment" || !strings.HasSuffix(resource.GetName(), "-ui") {
			continue
		}
		backendName := strings.TrimSuffix(resource.GetName(), "-ui") + "-backend"
		if resources["Service/"+backendName] == nil {
			t.Fatal("backend reference does not resolve")
		}
		if got := containerEnv(t, resource)["AGENTRALLY_ORCHESTRATOR_URL"]; got != "http://"+backendName+":8080" {
			t.Fatalf("long-name upstream: %v", got)
		}
	}
}

func TestUpgradePreservesSelectorsAndMetadataFile(t *testing.T) {
	// Existing installations must keep immutable selectors and the same PVC file,
	// even when the source/chart and default component names change.
	resources := render(t, "existing", "--set", "backend.workloadSelectorName=arally-orchestrator,ui.workloadSelectorName=arally-ui,toolGateway.enabled=true,toolGateway.publicURL=https://tools.example,toolGateway.workloadSelectorName=arally-tool-gateway,backend.storage.sqlite.path=/var/lib/arally/arally.db")
	for component, selector := range map[string]string{"backend": "arally-orchestrator", "ui": "arally-ui", "tool-gateway": "arally-tool-gateway"} {
		d := resources["Deployment/existing-"+component]
		got, _, _ := unstructured.NestedString(d.Object, "spec", "selector", "matchLabels", "app.kubernetes.io/name")
		labels, _, _ := unstructured.NestedStringMap(d.Object, "spec", "template", "metadata", "labels")
		service, _, _ := unstructured.NestedStringMap(resources["Service/existing-"+component].Object, "spec", "selector")
		if got != selector || labels["app.kubernetes.io/name"] != selector || service["app.kubernetes.io/name"] != selector {
			t.Fatalf("%s lost its installed selector", component)
		}
	}
	d := resources["Deployment/existing-backend"]
	if resources["Secret/existing-backend-credential-key"] == nil || containerEnv(t, d)["AGENTRALLY_CREDENTIAL_KEY"] == nil {
		t.Fatal("Tool Gateway is missing its credential encryption key")
	}
	if containerEnv(t, d)["AGENTRALLY_SQLITE_PATH"] != "/var/lib/arally/arally.db" {
		t.Fatal("upgrade changed the configured database file")
	}
	containers, _, _ := unstructured.NestedSlice(d.Object, "spec", "template", "spec", "containers")
	mounts := containers[0].(map[string]any)["volumeMounts"].([]any)
	found := false
	for _, item := range mounts {
		m := item.(map[string]any)
		if m["name"] == "metadata" {
			found = m["mountPath"] == "/var/lib/arally"
		}
	}
	volumes, _, _ := unstructured.NestedSlice(d.Object, "spec", "template", "spec", "volumes")
	claim := ""
	for _, item := range volumes {
		v := item.(map[string]any)
		if v["name"] == "metadata" {
			claim = v["persistentVolumeClaim"].(map[string]any)["claimName"].(string)
		}
	}
	if !found || claim != "existing-backend-metadata" || resources["PersistentVolumeClaim/"+claim] == nil {
		t.Fatal("upgrade detached or replaced the metadata volume")
	}

}

func TestUnavailableSDKAndRemovedClusterTransportAreRejected(t *testing.T) {
	defaults := render(t, "demo")
	if containerEnv(t, defaults["Deployment/demo-backend"])["AGENTRALLY_E2B_ENABLED"] != "false" {
		t.Fatal("SDK execution was advertised as available")
	}
	_, source, _, _ := runtime.Caller(0)
	chart := filepath.Join(filepath.Dir(source), "../../../charts/agentrally")
	for _, override := range []string{"backend.e2b.enabled=true", "backend.clusters[0].id=east,backend.clusters[0].name=East,backend.clusters[0].kubeconfigSecret=connection"} {
		out, err := exec.Command("helm", "template", "demo", chart, "--set", override).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "execution access is unavailable") && !strings.Contains(string(out), "public id/name only") {
			t.Fatalf("unsupported installation accepted: %v %s", err, out)
		}
	}
}

func TestConnectorOnlyClusterConfigurationHasNoKubernetesCredentials(t *testing.T) {
	resources := render(t, "demo", "--set", "backend.clusters[0].id=east,backend.clusters[0].name=East")
	deployment := resources["Deployment/demo-backend"]
	if deployment == nil || resources["ConfigMap/demo-backend-clusters"] == nil {
		t.Fatal("Connector installation resources missing")
	}
	if resources["Secret/demo-backend-credential-key"] != nil || containerEnv(t, deployment)["AGENTRALLY_CREDENTIAL_KEY"] != nil {
		t.Fatal("Connector-only installation provisioned a Tool Gateway key")
	}
	config, _, _ := unstructured.NestedString(resources["ConfigMap/demo-backend-clusters"].Object, "data", "connections.json")
	if config != `[{"id":"east","name":"East"}]` {
		t.Fatalf("cluster configuration contains more than public identity: %s", config)
	}
	containers, _, _ := unstructured.NestedSlice(deployment.Object, "spec", "template", "spec", "containers")
	for _, item := range containers[0].(map[string]any)["volumeMounts"].([]any) {
		if strings.Contains(strings.ToLower(item.(map[string]any)["name"].(string)), "kubeconfig") {
			t.Fatal("backend still mounts execution-cluster kubeconfig")
		}
	}
	for _, item := range resources {
		if item.GetKind() == "ClusterRole" || item.GetKind() == "ClusterRoleBinding" {
			t.Fatal("platform chart grants execution-cluster RBAC")
		}
	}
}

func TestChartRejectsSplitConnectorSessionsAndAmbiguousSwitches(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("chart contract checks require Helm")
	}
	_, source, _, _ := runtime.Caller(0)
	chart := filepath.Join(filepath.Dir(source), "../../../charts/agentrally")
	for _, tc := range []struct{ flag, values, field string }{
		{"--set", "backend.storage.type=postgresql,backend.storage.postgresql.existingSecret=db,backend.replicaCount=2", "replicaCount"},
		{"--set-string", "backend.web.route.enabled=false", "enabled"},
		{"--set-string", "ui.enabled=false", "enabled"},
	} {
		out, err := exec.Command("helm", "template", "demo", chart, tc.flag, tc.values).CombinedOutput()
		if err == nil || !strings.Contains(string(out), tc.field) {
			t.Fatalf("expected rejection of %s: %v %s", tc.values, err, out)
		}
	}
}

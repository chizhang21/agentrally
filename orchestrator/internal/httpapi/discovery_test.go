package httpapi

import (
	"agentrally/api"
	"encoding/json"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestDiscoveryReadsOnlyPublishedKubecanPages(t *testing.T) {
	const path = "/v1/clusters/east/capabilities"
	f := fixtureNative(t, true)
	if out := f.request("GET", path, "", ""); out.Code != 200 || !strings.Contains(out.Body.String(), `"items":[]`) {
		t.Fatal("optional discovery must work without a report", out.Code)
	}
	resources := f.client.Resource(capabilitiesGVR)
	publish := func(name, status string) {
		t.Helper()
		obj := &unstructured.Unstructured{}
		if err := json.Unmarshal([]byte(`{"apiVersion":"kubecan.io/v1alpha1","kind":"CapabilityDiscovery","metadata":{"name":"`+name+`","generation":2},"status":`+status+`}`), obj); err != nil {
			t.Fatal(err)
		}
		if _, err := resources.Create(t.Context(), obj, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	publish("old", `{"facts":{"runtimeClasses":[{"name":"stale"}]}}`)
	publish("cluster", `{"facts":{"runtimeClasses":[{"name":"kata","handler":"kata-qemu"}]},"pages":["index"],"conditions":[{"type":"Ready","observedGeneration":2}]}`)
	publish("index", `{"pages":["storage"]}`)
	publish("storage", `{"fragments":["first","second"]}`)
	fragment := func(name, text string) {
		data, err := json.Marshal(map[string]string{"fragment": text})
		if err != nil {
			t.Fatal(err)
		}
		publish(name, string(data))
	}
	fragment("first", `{"facts":{"storageClasses":[{"name":"fast",`)
	if out := f.request("GET", path, "", ""); out.Code != 503 {
		t.Fatal("missing fragment exposed a partial inventory", out.Code)
	}
	fragment("second", `"provisioner":"csi.test","driverParameters":{"private":"filtered"}}]}}`)

	out := f.request("GET", path, "", "")
	var result struct{ Items []api.CapabilityDiscovery }
	if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &result) != nil || len(result.Items) != 1 {
		t.Fatal("missing current report", out.Code, out.Body.String())
	}
	status := result.Items[0].Status
	if len(status.Conditions) != 1 || len(status.Facts.RuntimeClasses) != 1 || status.Facts.RuntimeClasses[0].Handler != "kata-qemu" ||
		len(status.Facts.StorageClasses) != 1 || status.Facts.StorageClasses[0].Name != "fast" || strings.Contains(out.Body.String(), "filtered") {
		t.Fatal("incorrect inventory projection", out.Body.String())
	}
}

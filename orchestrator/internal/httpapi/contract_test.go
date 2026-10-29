package httpapi

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/operatorcontract"
	"os"
	"reflect"
	"testing"
)

func TestNativeSchemaMatchesOperator(t *testing.T) {
	root := os.Getenv("AGENTRALLY_OPERATOR_DIR")
	if root == "" {
		t.Skip("set AGENTRALLY_OPERATOR_DIR for cross-repository contract validation")
	}
	schemas, err := operatorcontract.Schemas(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"agentgroups", "agentdefinitions", "agentinstances", "agentworkspaces", "clustercapabilities"} {
		t.Run(name, func(t *testing.T) {
			if !reflect.DeepEqual(schemas[name], api.NativeSchema(name)) {
				t.Fatalf("%s documentation schema drifted from Operator; run make sync-operator-schemas AGENTRALLY_OPERATOR_DIR=%s", name, root)
			}
		})
	}
}

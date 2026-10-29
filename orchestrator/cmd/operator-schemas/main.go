// Synchronize native documentation schemas from an explicit Operator checkout.
package main

import (
	"agentrally/orchestrator/internal/operatorcontract"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: operator-schemas OPERATOR_CHECKOUT (run from the platform repository root)")
	}
	schemas, err := operatorcontract.Schemas(os.Args[1])
	if err != nil {
		return err
	}
	for _, name := range []string{"agentgroups", "agentdefinitions", "agentinstances", "agentworkspaces", "clustercapabilities"} {
		data, err := json.MarshalIndent(schemas[name], "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join("api", "schemas", name+".json"), append(data, '\n'), 0644); err != nil {
			return err
		}
		fmt.Println("Updated", name)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

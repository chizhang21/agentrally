package api

import (
	"embed"
	"encoding/json"
)

// These native schemas are extracted from the operator's generated CRDs.
// They are a documentation snapshot, not a second runtime validator.
//
//go:embed schemas/*.json
var nativeSchemas embed.FS

func NativeSchema(resource string) map[string]any {
	data, err := nativeSchemas.ReadFile("schemas/" + resource + ".json")
	if err != nil {
		panic(err)
	}
	var schema map[string]any
	if err = json.Unmarshal(data, &schema); err != nil {
		panic(err)
	}
	return schema
}

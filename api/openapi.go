package api

import (
	"bytes"
	_ "embed"
)

//go:embed openapi.json
var openAPIDocument []byte

// OpenAPIDocument returns the generated public API contract.
func OpenAPIDocument() []byte {
	return bytes.Clone(openAPIDocument)
}

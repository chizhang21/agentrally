package api

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"regexp"
)

var namePattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidName(s string) bool { return namePattern.MatchString(s) }
func ValidID(s string) bool   { return uuidPattern.MatchString(s) }

func NewID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

// ResourceInput changes the native spec; resourceVersion is required for replacement.
type ResourceInput struct {
	Name            string          `json:"name,omitempty"`
	ResourceVersion string          `json:"resourceVersion,omitempty"`
	Spec            json.RawMessage `json:"spec"`
}

type Cluster struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	ConnectionState string `json:"connectionState"`
	Reason          string `json:"reason,omitempty"`
}

// SecretCreate is write-only input. Values are sent to Kubernetes and never
// persisted in platform metadata or included in public read/write responses.
type SecretCreate struct {
	Name string            `json:"name"`
	Type string            `json:"type,omitempty"`
	Data map[string]string `json:"data"`
}

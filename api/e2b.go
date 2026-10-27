package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"
)

// E2BBinding fixes the native isolation identity; keys never change its scope.
type E2BBinding struct {
	ID              string            `json:"id"`
	Version         int64             `json:"version"`
	Name            string            `json:"name"`
	ClusterID       string            `json:"clusterId"`
	AgentGroupName  string            `json:"agentGroupName"`
	AgentGroupUID   string            `json:"agentGroupUID"`
	Namespace       string            `json:"namespace"`
	NamespaceUID    string            `json:"namespaceUID"`
	PrincipalUserID string            `json:"principalUserId"`
	TemplateAliases map[string]string `json:"templateAliases"`
	Limits          E2BLimits         `json:"limits"`
	State           string            `json:"state"`
	CreatedAt       time.Time         `json:"createdAt"`
	RetiredAt       *time.Time        `json:"retiredAt,omitempty"`
}
type E2BLimits struct {
	MaxSandboxes          int `json:"maxSandboxes,omitempty"`
	DefaultTimeoutSeconds int `json:"defaultTimeoutSeconds,omitempty"`
	MaxTimeoutSeconds     int `json:"maxTimeoutSeconds,omitempty"`
	CreateRatePerMinute   int `json:"createRatePerMinute,omitempty"`
	CreateBurst           int `json:"createBurst,omitempty"`
	RequestRatePerMinute  int `json:"requestRatePerMinute,omitempty"`
	RequestBurst          int `json:"requestBurst,omitempty"`
}
type E2BBindingCreate struct {
	Name            string            `json:"name"`
	ClusterID       string            `json:"clusterId"`
	AgentGroupName  string            `json:"agentGroupName"`
	AgentGroupUID   string            `json:"agentGroupUID"`
	PrincipalUserID string            `json:"principalUserId"`
	TemplateAliases map[string]string `json:"templateAliases"`
	Limits          E2BLimits         `json:"limits"`
}
type E2BBindingUpdate struct {
	Version         int64              `json:"version"`
	State           *string            `json:"state,omitempty"`
	TemplateAliases *map[string]string `json:"templateAliases,omitempty"`
	Limits          *E2BLimits         `json:"limits,omitempty"`
}

// Health is a current observation, never a CNI or PIDs qualification claim.
type E2BBindingHealth struct {
	CheckedAt time.Time `json:"checkedAt"`
	Native    string    `json:"native"`
	Execution string    `json:"execution"`
}
type E2BKey struct {
	ID        string     `json:"id"`
	Version   int64      `json:"version"`
	BindingID string     `json:"bindingId"`
	Name      string     `json:"name"`
	Prefix    string     `json:"prefix"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
}
type E2BKeyCreate struct {
	Name      string     `json:"name"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

// Zero is different from an omitted administrator limit: omitted fields default.
func (l *E2BLimits) UnmarshalJSON(data []byte) error {
	type plain E2BLimits
	var value plain
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	var fields map[string]int
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for name, value := range fields {
		if value <= 0 {
			return fmt.Errorf("%s must be positive", name)
		}
	}
	*l = E2BLimits(value)
	return nil
}

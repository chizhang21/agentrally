package api

import "time"

// ToolGatewayGroup is platform configuration, fenced to native isolation UIDs.
type ToolGatewayGroup struct {
	ID             string       `json:"id"`
	Version        int64        `json:"version"`
	ClusterID      string       `json:"clusterId"`
	AgentGroupName string       `json:"agentGroupName"`
	AgentGroupUID  string       `json:"agentGroupUID"`
	Namespace      string       `json:"namespace"`
	NamespaceUID   string       `json:"namespaceUID"`
	Enabled        bool         `json:"enabled"`
	Targets        []ToolTarget `json:"targets"`
}

type ToolTarget struct {
	Name         string             `json:"name"`
	URL          string             `json:"url"`
	AllowedTools []string           `json:"allowedTools"`
	Credential   *ToolCredentialRef `json:"credential,omitempty"`
}

// Credential values are stored only as authenticated ciphertext in the
// Orchestrator management database; this public reference contains no value.
type ToolCredentialRef struct {
	Type string `json:"type"` // bearer | apiKey (X-API-Key)
	ID   string `json:"id"`
}

type ToolCredentialInput struct {
	Type  string `json:"type"`
	ID    string `json:"id,omitempty"`
	Value string `json:"value,omitempty"` // write-only; never copied to ToolTarget
}

type ToolTargetInput struct {
	Name         string               `json:"name"`
	URL          string               `json:"url"`
	AllowedTools []string             `json:"allowedTools"`
	Credential   *ToolCredentialInput `json:"credential,omitempty"`
}

type ToolGatewayReplace struct {
	Version int64             `json:"version"`
	Enabled bool              `json:"enabled"`
	Targets []ToolTargetInput `json:"targets"`
}

type ToolGatewayKey struct {
	ID              string     `json:"id"`
	GroupID         string     `json:"groupId"`
	Name            string     `json:"name"`
	PrincipalUserID string     `json:"principalUserId"`
	Prefix          string     `json:"prefix"`
	CreatedAt       time.Time  `json:"createdAt"`
	ExpiresAt       time.Time  `json:"expiresAt"`
	RevokedAt       *time.Time `json:"revokedAt,omitempty"`
	Version         int64      `json:"version"`
}

type ToolGatewayKeyCreate struct {
	Name            string     `json:"name"`
	PrincipalUserID string     `json:"principalUserId,omitempty"`
	ExpiresAt       *time.Time `json:"expiresAt,omitempty"`
}

type GatewayTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// Metrics are a current per-replica observation, not durable billing counters.
type ToolGatewayMetrics struct {
	Requests   float64   `json:"requests"`
	HTTPErrors float64   `json:"httpErrors"`
	ToolCalls  float64   `json:"toolCalls"`
	Duration   float64   `json:"durationSeconds"`
	CheckedAt  time.Time `json:"checkedAt"`
}

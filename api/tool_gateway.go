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

// Secret values are never part of the public contract or SQL records.
type ToolCredentialRef struct {
	Type       string `json:"type"` // bearer | apiKey (X-API-Key)
	SecretName string `json:"secretName"`
	SecretKey  string `json:"secretKey"`
	SecretUID  string `json:"secretUID,omitempty"`
}

type ToolGatewayReplace struct {
	Version int64        `json:"version"`
	Enabled bool         `json:"enabled"`
	Targets []ToolTarget `json:"targets"`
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

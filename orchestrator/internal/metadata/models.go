// Package metadata persists accounts and exact-UID group permissions.
package metadata

import (
	"agentrally/api"
	"time"
)

type ManagementRecordSpec struct {
	Kind         string                        `json:"kind"`
	ClusterID    string                        `json:"clusterId"`
	AgentGroupID string                        `json:"agentGroupId"`
	Name         string                        `json:"name"`
	UID          string                        `json:"uid"`
	Members      map[string]api.AgentGroupRole `json:"members,omitempty"`
}
type ManagementRecord struct {
	ID        string               `json:"id"`
	Version   int64                `json:"version"`
	CreatedAt time.Time            `json:"createdAt"`
	Spec      ManagementRecordSpec `json:"spec"`
}
type User struct {
	Profile      api.User `json:"profile"`
	PasswordHash string   `json:"passwordHash"`
}
type Session struct {
	Hash      string    `json:"hash"`
	Username  string    `json:"username"`
	CSRFToken string    `json:"csrfToken"`
	ExpiresAt time.Time `json:"expiresAt"`
}

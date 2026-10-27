package metadata

import (
	"agentrally/api"
	"encoding/json"
	"time"
)

type E2BBinding struct {
	api.E2BBinding
	CreateTokens  float64   `json:"createTokens"`
	RequestTokens float64   `json:"requestTokens"`
	RateAt        time.Time `json:"rateAt"`
}
type E2BKey struct {
	api.E2BKey
	Hash string `json:"hash"`
}
type E2BSandbox struct {
	NativeKind            string `json:"nativeKind,omitempty"`
	DefinitionUID         string `json:"definitionUID,omitempty"`
	DefinitionRevision    string `json:"definitionRevision,omitempty"`
	DefinitionFingerprint string `json:"definitionFingerprint,omitempty"`

	ID               string            `json:"id"`
	Version          int64             `json:"version"`
	BindingID        string            `json:"bindingId"`
	OperationID      string            `json:"operationId"`
	CreatingKeyID    string            `json:"creatingKeyId"`
	ClusterID        string            `json:"clusterId"`
	GroupName        string            `json:"groupName"`
	GroupUID         string            `json:"groupUID"`
	Namespace        string            `json:"namespace"`
	NamespaceUID     string            `json:"namespaceUID"`
	ClaimUID         string            `json:"claimUID"`
	ProfileID        string            `json:"profileId"`
	ProfileHash      string            `json:"profileHash"`
	Profile          json.RawMessage   `json:"profile"`
	TemplateID       string            `json:"templateId"`
	Metadata         map[string]string `json:"metadata"`
	Fingerprint      string            `json:"fingerprint"`
	State            string            `json:"state"`
	CreatedAt        time.Time         `json:"createdAt"`
	Deadline         time.Time         `json:"deadline"`
	OriginalDeadline time.Time         `json:"originalDeadline"`
	FirstReadyAt     *time.Time        `json:"firstReadyAt,omitempty"`
	PodUID           string            `json:"podUID"`
	ContainerID      string            `json:"containerID"`
	PendingDeadline  *time.Time        `json:"pendingDeadline,omitempty"`
	DeletingAt       *time.Time        `json:"deletingAt,omitempty"`
	TerminalAt       *time.Time        `json:"terminalAt,omitempty"`
	Diagnostic       string            `json:"diagnostic,omitempty"`
	LeaseOwner       string            `json:"leaseOwner,omitempty"`
	LeaseUntil       time.Time         `json:"leaseUntil"`
}

func (s E2BSandbox) Terminal() bool { return s.State == "Deleted" || s.State == "Failed" }

type E2BGrant struct {
	Hash        string     `json:"hash"`
	Version     int64      `json:"version"`
	KeyID       string     `json:"keyId"`
	BindingID   string     `json:"bindingId"`
	SandboxID   string     `json:"sandboxId"`
	ClaimUID    string     `json:"claimUID"`
	PodUID      string     `json:"podUID"`
	ContainerID string     `json:"containerID"`
	IssuedAt    time.Time  `json:"issuedAt"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
}
type E2BOperation struct {
	ID              string    `json:"id"`
	Version         int64     `json:"version"`
	BindingID       string    `json:"bindingId"`
	IdempotencyHash string    `json:"idempotencyHash,omitempty"`
	RequestHash     string    `json:"requestHash"`
	SandboxID       string    `json:"sandboxId"`
	State           string    `json:"state"`
	WriteOutcome    string    `json:"writeOutcome"`
	RetainUntil     time.Time `json:"retainUntil"`
}

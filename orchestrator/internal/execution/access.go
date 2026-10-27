// Package execution defines bounded execution access and shared stream controls.
package execution

import (
	"context"
	"errors"
	"net/http"
)

var ErrIdentity = errors.New("execution identity changed")

const (
	DeadlineHeader   = "X-AgentRally-Execution-Deadline"
	GenerationHeader = "X-AgentRally-Execution-Generation"
)

type Target struct{ BindingID, GroupName, ClusterID, GroupUID, Namespace, NamespaceUID, ClaimName, ClaimUID, PodUID, ContainerID string }

// Transport is the execution access required by the experimental E2B adapter.
// This release has no production implementation or installation configuration.
type Transport interface {
	Health(context.Context, string) error
	Qualify(context.Context, Target) error
	Probe(context.Context, Target) (string, string, error)
	Proxy(http.ResponseWriter, *http.Request, Target)
}

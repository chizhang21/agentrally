package e2b

import (
	"agentrally/orchestrator/internal/execution"
	"context"
	"net/http"
)

// Domain tests inject execution observations without a network transport.
// End-to-end SDK runtime interoperability is checked separately against envd.
type fixtureExecution struct{}

func (fixtureExecution) Health(context.Context, string) error            { return nil }
func (fixtureExecution) Qualify(context.Context, execution.Target) error { return nil }
func (fixtureExecution) Probe(_ context.Context, t execution.Target) (string, string, error) {
	if t.PodUID != "" && t.PodUID != "pod-uid" || t.ContainerID != "" && t.ContainerID != "container-id" {
		return "", "", execution.ErrIdentity
	}
	return "pod-uid", "container-id", nil
}
func (fixtureExecution) Proxy(w http.ResponseWriter, r *http.Request, t execution.Target) {
	w.WriteHeader(http.StatusNoContent)
}

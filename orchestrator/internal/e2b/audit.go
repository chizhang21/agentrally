package e2b

import (
	"agentrally/orchestrator/internal/metadata"
	"context"
	"log/slog"
	"sync"
	"time"
)

type auditKey struct{}
type auditScope struct {
	mu                                                 sync.Mutex
	PrincipalID, KeyID, BindingID, SandboxID, ClaimUID string
}

func recordScope(ctx context.Context, a Access, v *metadata.E2BSandbox) {
	scope, _ := ctx.Value(auditKey{}).(*auditScope)
	if scope == nil {
		return
	}
	scope.mu.Lock()
	defer scope.mu.Unlock()
	scope.PrincipalID = a.Principal.User.ID
	scope.KeyID = a.Key.ID
	scope.BindingID = a.Binding.ID
	if v != nil {
		scope.SandboxID = v.ID
		scope.ClaimUID = v.ClaimUID
	}
}
func (s *Service) audit(ctx context.Context, operation, result string, status int, elapsed time.Duration, bytes int64) {
	if s.Audit == nil {
		return
	}
	scope, _ := ctx.Value(auditKey{}).(*auditScope)
	fields := []slog.Attr{slog.String("operation", operation), slog.String("result", result), slog.Int("status", status), slog.Duration("duration", elapsed), slog.Int64("responseBytes", bytes)}
	if scope != nil {
		scope.mu.Lock()
		defer scope.mu.Unlock()
		for _, v := range [][2]string{{"principalId", scope.PrincipalID}, {"keyId", scope.KeyID}, {"bindingId", scope.BindingID}, {"sandboxId", scope.SandboxID}, {"claimUID", scope.ClaimUID}} {
			if v[1] != "" {
				fields = append(fields, slog.String(v[0], v[1]))
			}
		}
	}
	s.Audit.LogAttrs(ctx, slog.LevelInfo, "e2b_request", fields...)
}

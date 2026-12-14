package connector

import (
	"agentrally/orchestrator/internal/metadata"
	"context"
	"errors"
	"testing"
	"time"
)

func TestEnrollmentIsSingleUseClusterBoundAndSeparateFromRuntime(t *testing.T) {
	b := testBroker(t)
	ctx := context.Background()
	issue := func() string {
		t.Helper()
		token, _, err := b.IssueEnrollment(ctx, "east")
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	expired := issue()
	if err := b.Store.SetEnrollment(ctx, "east", tokenHash(expired), time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Enroll(ctx, "east", expired); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("expired invitation accepted", err)
	}
	replaced := issue()
	invite := issue()
	if _, err := b.Enroll(ctx, "east", replaced); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("replaced invitation accepted", err)
	}
	if _, err := b.Enroll(ctx, "west", invite); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("cross-cluster invitation accepted", err)
	}
	if err := b.Authenticate(ctx, "east", invite); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("invitation authorized management", err)
	}
	// Two installs racing (including after a lost reply) cannot obtain two credentials.
	type attempt struct {
		token string
		err   error
	}
	// Reuse the pool after revocation so PostgreSQL can race on two open
	// connections, including during explicit recovery from a lost reply.
	for round := range 2 {
		if round > 0 {
			invite = issue()
		}
		results := make(chan attempt, 2)
		for range 2 {
			go func() { v, err := b.Enroll(ctx, "east", invite); results <- attempt{v, err} }()
		}
		var runtime string
		for range 2 {
			r := <-results
			if r.err == nil {
				if runtime != "" {
					t.Fatal("multiple successful exchanges")
				}
				runtime = r.token
			} else if !errors.Is(r.err, ErrUnauthorized) {
				t.Fatal(r.err)
			}
		}
		if runtime == "" || b.Authenticate(ctx, "east", runtime) != nil || b.Authenticate(ctx, "west", runtime) == nil {
			t.Fatal("incorrect runtime binding")
		}
		if _, _, err := b.IssueEnrollment(ctx, "east"); !errors.Is(err, metadata.ErrConflict) {
			t.Fatal("active cluster could be replaced", err)
		}
		tokens, err := b.Tokens(ctx, "east")
		if err != nil || len(tokens) != round+1 {
			t.Fatal("wrong credential count", err)
		}
		for _, token := range tokens {
			if token.RevokedAt == nil {
				if err = b.RevokeToken(ctx, "east", token.ID); err != nil {
					t.Fatal(err)
				}
			}
		}
		if b.Authenticate(ctx, "east", runtime) == nil {
			t.Fatal("revoked runtime accepted")
		}
		if _, err = b.Enroll(ctx, "east", invite); !errors.Is(err, ErrUnauthorized) {
			t.Fatal("old invitation reusable after revocation")
		}
	}
}

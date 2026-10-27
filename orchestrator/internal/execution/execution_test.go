package execution

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestBlockedAuthorizationCannotExtendLease(t *testing.T) {
	start := time.Now()
	ctx, cancel := Lease(context.Background(), func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	defer cancel()
	select {
	case <-ctx.Done():
		if time.Since(start) > 5100*time.Millisecond {
			t.Fatal("authorization lease exceeded five seconds")
		}
	case <-time.After(5200 * time.Millisecond):
		t.Fatal("blocked refresh retained execution access")
	}
}

func TestResponseLimitDoesNotForwardExtraBytes(t *testing.T) {
	body := LimitResponse(io.NopCloser(strings.NewReader("12345")), 4)
	data, err := io.ReadAll(body)
	if err == nil || string(data) != "1234" {
		t.Fatalf("response bound: %q %v", data, err)
	}
}

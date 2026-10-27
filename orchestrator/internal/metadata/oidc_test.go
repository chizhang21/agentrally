package metadata

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestOIDCAttemptIsBoundExpiringAndConsumedOnce(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "state.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC()
	a := OIDCAttempt{StateHash: "state-hash", BrowserHash: "browser-hash", ExpiresAt: now.Add(time.Minute), Verifier: "private-verifier"}
	if err := db.CreateOIDCAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := db.TakeOIDCAttempt(ctx, a.StateHash, "foreign", now); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign browser consumed attempt", err)
	}
	got, err := db.TakeOIDCAttempt(ctx, a.StateHash, a.BrowserHash, now)
	if err != nil || got.Verifier != a.Verifier {
		t.Fatal("own browser lost attempt", err)
	}
	if _, err := db.TakeOIDCAttempt(ctx, a.StateHash, a.BrowserHash, now); !errors.Is(err, ErrNotFound) {
		t.Fatal("replay accepted", err)
	}
	a.ExpiresAt = now.Add(-time.Minute)
	if err := db.CreateOIDCAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := db.TakeOIDCAttempt(ctx, a.StateHash, a.BrowserHash, now); !errors.Is(err, ErrNotFound) {
		t.Fatal("expired attempt accepted", err)
	}
	if err := db.CollectOIDCAttempts(ctx, now); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.q.QueryRowContext(ctx, "SELECT COUNT(*) FROM oidc_login_attempts").Scan(&count); err != nil || count != 0 {
		t.Fatal("expired attempt retained", err)
	}
}

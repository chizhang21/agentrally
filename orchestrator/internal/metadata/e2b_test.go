package metadata

import (
	"agentrally/api"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestE2BSharedAdmissionCASAndIdentity(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "meta.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	b := E2BBinding{E2BBinding: api.E2BBinding{ID: "binding-a", Name: "binding-a", ClusterID: "east", AgentGroupUID: "group-uid", State: "Disabled", CreatedAt: time.Now().UTC()}}
	if err = db.CreateE2BBinding(ctx, &b); err != nil {
		t.Fatal(err)
	}
	duplicate := b
	duplicate.ID = "binding-b"
	duplicate.Name = "binding-b"
	if err = db.CreateE2BBinding(ctx, &duplicate); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate isolation identity: %v", err)
	}
	stale := b
	b.State = "Active"
	if err = db.SaveE2BBinding(ctx, &b); err != nil {
		t.Fatal(err)
	}
	stale.State = "Draining"
	if err = db.SaveE2BBinding(ctx, &stale); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale CAS: %v", err)
	}
	got, err := db.E2BBinding(ctx, b.ID)
	if err != nil || got.Version != b.Version || got.State != "Active" {
		t.Fatalf("snapshot/CAS disagree: %+v %v", got, err)
	}
	if err = db.Transaction(ctx, func(r Repository) error {
		s := E2BSandbox{ID: "sandbox", BindingID: b.ID, State: "Reserved"}
		if err := r.CreateE2BSandbox(ctx, &s); err != nil {
			return err
		}
		return ErrConflict
	}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = db.E2BSandbox(ctx, "sandbox"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reservation leaked from rollback: %v", err)
	}
	now := time.Now().UTC()
	b.RetiredAt = &now
	if err = db.SaveE2BBinding(ctx, &b); err != nil {
		t.Fatal(err)
	}
	if err = db.CreateE2BBinding(ctx, &duplicate); err != nil {
		t.Fatalf("retired identity cannot be replaced: %v", err)
	}
}

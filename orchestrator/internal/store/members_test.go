package store

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestNativeGrantsKeepLastOwnerAndImmutableUID(t *testing.T) {
	ctx := context.Background()
	db, err := metadata.Open(ctx, metadata.Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Store{Repository: db}
	owner, _ := api.NewID()
	member, _ := api.NewID()
	group, err := s.EnsureGroup(ctx, "east", "demo", "uid", owner)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetMember(ctx, group.ID, owner, member, api.RoleMember, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SetMember(ctx, group.ID, owner, owner, "", false); !errors.Is(err, ErrConflict) {
		t.Fatal("last Owner removed", err)
	}
	if err := s.SetMember(ctx, group.ID, member, owner, api.RoleMember, false); !errors.Is(err, ErrForbidden) {
		t.Fatal("Member changed Owner", err)
	}
	changed, err := db.Record(ctx, "agentGroup", group.ID)
	if err != nil {
		t.Fatal(err)
	}
	changed.Spec.UID = "replacement"
	if err := db.SaveRecord(ctx, changed); !errors.Is(err, ErrConflict) {
		t.Fatal("grant rebound to another UID", err)
	}
	recreated, err := s.EnsureGroup(ctx, "east", "demo", "replacement", "")
	if err != nil {
		t.Fatal(err)
	}
	if recreated.ID == group.ID || len(recreated.Spec.Members) != 0 {
		t.Fatal("same-name resource reused permissions")
	}
}

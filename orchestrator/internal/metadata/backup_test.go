package metadata

import (
	"agentrally/api"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestNativeSnapshotRoundTripAndFailedImportRollsBack(t *testing.T) {
	ctx := context.Background()
	open := func(name string) *Database {
		t.Helper()
		db, err := Open(ctx, Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), name)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	source := open("source")
	identity, _ := api.NewID()
	if _, err := source.InitIdentity(ctx, identity); err != nil {
		t.Fatal(err)
	}
	userID, _ := api.NewID()
	hash, err := bcrypt.GenerateFromPassword([]byte("native-backup-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.CreateUser(ctx, User{Profile: api.User{ID: userID, Username: "owner"}, PasswordHash: string(hash)}); err != nil {
		t.Fatal(err)
	}
	id, _ := api.NewID()
	group := &ManagementRecord{ID: id, Spec: ManagementRecordSpec{Kind: "AgentGroup", ClusterID: "east", AgentGroupID: id, Name: "demo", UID: "actual-uid", Members: map[string]api.AgentGroupRole{userID: api.RoleOwner}}}
	if err := source.CreateRecord(ctx, group); err != nil {
		t.Fatal(err)
	}
	gateway := &api.ToolGatewayGroup{ID: id, ClusterID: "east", AgentGroupName: "demo", AgentGroupUID: "actual-uid", Namespace: "agentrally-demo", NamespaceUID: "namespace-uid", Enabled: true, Targets: []api.ToolTarget{{Name: "tickets", URL: "https://mcp.example/mcp", AllowedTools: []string{"search"}}}}
	if err := source.SaveToolGatewayGroup(ctx, gateway); err != nil {
		t.Fatal(err)
	}
	keyID, _ := api.NewID()
	key := &ToolGatewayKey{ToolGatewayKey: api.ToolGatewayKey{ID: keyID, GroupID: id, Name: "agent", PrincipalUserID: userID, CreatedAt: time.Now().UTC(), ExpiresAt: time.Now().Add(time.Hour)}, Hash: strings.Repeat("a", 64)}
	if err := source.SaveToolGatewayKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	snapshot, err := Export(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	restored := open("restored")
	if err := Import(ctx, restored, snapshot); err != nil {
		t.Fatal(err)
	}
	actual, err := restored.Record(ctx, "agentGroup", id)
	if err != nil || actual.Spec.UID != "actual-uid" || actual.Spec.Members[userID] != api.RoleOwner {
		t.Fatal("grant lost during restore", actual, err)
	}
	restoredGateway, err := restored.ToolGatewayGroup(ctx, id)
	if err != nil || restoredGateway.Enabled || len(restoredGateway.Targets) != 1 {
		t.Fatal("gateway restore must retain configuration without enabling access", err)
	}
	restoredKey, err := restored.ToolGatewayKey(ctx, key.Hash)
	if err != nil || restoredKey.RevokedAt == nil {
		t.Fatal("gateway restore resurrected a calling credential", err)
	}
	failed := open("failed")
	snapshot.Sessions = []Session{{Hash: "invalid", Username: "owner", ExpiresAt: time.Now()}}
	if err := Import(ctx, failed, snapshot); err == nil {
		t.Fatal("invalid session accepted")
	}
	users, err := failed.Users(ctx)
	if err != nil || len(users) != 0 {
		t.Fatal("failed import retained accounts", users, err)
	}
	if _, err := failed.Identity(ctx); err != ErrNotFound {
		t.Fatal("failed import retained identity", err)
	}
}

package metadata_test

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
	"agentrally/orchestrator/internal/testutil"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestNativeSnapshotRoundTripAndFailedImportRollsBack(t *testing.T) {
	ctx := context.Background()
	source := testutil.Database(t)
	identity, _ := api.NewID()
	if _, err := source.InitIdentity(ctx, identity); err != nil {
		t.Fatal(err)
	}
	userID, _ := api.NewID()
	hash, err := bcrypt.GenerateFromPassword([]byte("native-backup-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.CreateUser(ctx, metadata.User{Profile: api.User{ID: userID, Username: "owner"}, PasswordHash: string(hash)}); err != nil {
		t.Fatal(err)
	}
	id, _ := api.NewID()
	group := &metadata.ManagementRecord{ID: id, Spec: metadata.ManagementRecordSpec{Kind: "AgentGroup", ClusterID: "east", AgentGroupID: id, Name: "demo", UID: "actual-uid", Members: map[string]api.AgentGroupRole{userID: api.RoleOwner}}}
	if err := source.CreateRecord(ctx, group); err != nil {
		t.Fatal(err)
	}
	gateway := &api.ToolGatewayGroup{ID: id, ClusterID: "east", AgentGroupName: "demo", AgentGroupUID: "actual-uid", Namespace: "agentrally-demo", NamespaceUID: "namespace-uid", Enabled: true, Targets: []api.ToolTarget{{Name: "tickets", URL: "https://mcp.example/mcp", AllowedTools: []string{"search"}}}}
	if err := source.SaveToolGatewayGroup(ctx, gateway); err != nil {
		t.Fatal(err)
	}
	keyID, _ := api.NewID()
	key := &metadata.ToolGatewayKey{ToolGatewayKey: api.ToolGatewayKey{ID: keyID, GroupID: id, Name: "agent", PrincipalUserID: userID, CreatedAt: time.Now().UTC(), ExpiresAt: time.Now().Add(time.Hour)}, Hash: strings.Repeat("a", 64)}
	if err := source.SaveToolGatewayKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	tokenID, _ := api.NewID()
	tokenHash := strings.Repeat("b", 64)
	if err := source.CreateConnectorToken(ctx, metadata.ConnectorToken{ID: tokenID, ClusterID: "east", Name: "operator", Prefix: "arconn_example", Hash: tokenHash, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	credentialID, _ := api.NewID()
	credential := metadata.ManagedCredential{ID: credentialID, GroupID: id, Origin: "https://mcp.example", Kind: "bearer", KeyVersion: 1, Nonce: "nonce", Ciphertext: "ciphertext"}
	if err := source.CreateManagedCredential(ctx, credential); err != nil {
		t.Fatal(err)
	}
	snapshot, err := metadata.Export(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.FormatVersion != 6 || len(snapshot.ConnectorTokens) != 1 || len(snapshot.ManagedCredentials) != 1 {
		t.Fatal("Connector and management credentials missing from snapshot")
	}
	path := filepath.Join(t.TempDir(), "snapshot.json")
	if err := metadata.WriteSnapshot(path, snapshot); err != nil {
		t.Fatal(err)
	}
	snapshot, err = metadata.ReadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	restored := testutil.ManagementDatabase(t)
	if err := metadata.Import(ctx, restored, snapshot); err != nil {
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
	restoredToken, err := restored.ConnectorTokenByHash(ctx, tokenHash)
	if err != nil || restoredToken.RevokedAt == nil {
		t.Fatal("restored Connector token remained active", err)
	}
	restoredCredential, err := restored.ManagedCredential(ctx, credentialID)
	if err != nil || restoredCredential.Ciphertext != credential.Ciphertext || restoredCredential.GroupID != id {
		t.Fatal("encrypted management credential was not restored", err)
	}
	failed := testutil.ManagementDatabase(t)
	snapshot.Sessions = []metadata.Session{{Hash: "invalid", Username: "owner", ExpiresAt: time.Now()}}
	if err := metadata.Import(ctx, failed, snapshot); err == nil {
		t.Fatal("invalid session accepted")
	}
	users, err := failed.Users(ctx)
	if err != nil || len(users) != 0 {
		t.Fatal("failed import retained accounts", users, err)
	}
	if _, err := failed.Identity(ctx); err != metadata.ErrNotFound {
		t.Fatal("failed import retained identity", err)
	}
}

package toolgateway

import (
	"agentrally/orchestrator/internal/metadata"
	"context"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagementCredentialVaultBindsGroupOriginAndType(t *testing.T) {
	ctx := context.Background()
	db, err := metadata.Open(ctx, metadata.Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "metadata.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", 32)))
	vault, err := NewVault(db, key)
	if err != nil {
		t.Fatal(err)
	}
	id, err := vault.Seal(ctx, "group-uid/namespace-uid", "https://mcp.example", "bearer", "private-upstream-token")
	if err != nil {
		t.Fatal(err)
	}
	record, err := db.ManagedCredential(ctx, id)
	if err != nil || strings.Contains(record.Ciphertext, "private-upstream-token") {
		t.Fatal("credential was not stored as ciphertext", err)
	}
	value, err := vault.Open(ctx, id, "group-uid/namespace-uid", "https://mcp.example", "bearer")
	if err != nil || value != "private-upstream-token" {
		t.Fatal("correct binding could not decrypt credential", err)
	}
	for _, binding := range [][3]string{
		{"other-group", "https://mcp.example", "bearer"},
		{"group-uid/namespace-uid", "https://other.example", "bearer"},
		{"group-uid/namespace-uid", "https://mcp.example", "apiKey"},
	} {
		if _, err := vault.Open(ctx, id, binding[0], binding[1], binding[2]); err == nil {
			t.Fatal("credential crossed its authorization binding")
		}
	}
	other, err := NewVault(db, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("z", 32))))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Open(ctx, id, "group-uid/namespace-uid", "https://mcp.example", "bearer"); err == nil {
		t.Fatal("wrong encryption key decrypted credential")
	}
}

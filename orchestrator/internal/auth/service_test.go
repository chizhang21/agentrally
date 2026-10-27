package auth

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
)

func TestPasswordResetRevokesSessionsAndProtectsLastAdministrator(t *testing.T) {
	ctx := context.Background()
	database, err := metadata.Open(ctx, metadata.Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "metadata.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	service := Service{Repository: database}
	credentials := api.Credentials{Username: "admin", Password: "original-test-password"}
	if err := service.Init(ctx, credentials); err != nil {
		t.Fatal(err)
	}
	login, err := service.Login(ctx, credentials)
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := database.Sessions(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].Hash == login.Token {
		t.Fatal("session token was persisted in plaintext")
	}
	if _, err := service.SetDisabled(ctx, "admin", true); !errors.Is(err, ErrAccountConflict) {
		t.Fatalf("last administrator disabled: %v", err)
	}
	if _, err := service.Authenticate(ctx, login.Token); err != nil {
		t.Fatalf("failed disable revoked valid session: %v", err)
	}
	if _, err := service.ResetPassword(ctx, "admin", "replacement-test-password"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, login.Token); !errors.Is(err, ErrCredentials) {
		t.Fatalf("old session survived password reset: %v", err)
	}
	if _, err := service.Login(ctx, credentials); !errors.Is(err, ErrCredentials) {
		t.Fatalf("old password accepted: %v", err)
	}
	credentials.Password = "replacement-test-password"
	result, err := service.Login(ctx, credentials)
	if err != nil || !result.User.MustChangePassword {
		t.Fatalf("reset password flow: %+v %v", result.User, err)
	}
}

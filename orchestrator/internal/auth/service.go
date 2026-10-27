// Package auth owns platform accounts and durable, revocable login sessions.
package auth

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"golang.org/x/crypto/bcrypt"
	"regexp"
	"strings"
	"time"
)

var ErrCredentials = errors.New("invalid username or password")
var ErrInvalid = errors.New("username must be 3-32 lowercase letters, digits, underscores or hyphens; password must be 12-72 bytes")
var ErrExists = errors.New("username already registered")
var ErrCurrentPassword = errors.New("current password is incorrect")
var ErrAccountConflict = errors.New("cannot disable the last enabled platform administrator")
var ErrManagedIdentity = errors.New("passwords for this account are managed by its identity provider")
var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)

type Service struct {
	Repository                     metadata.Repository
	RequireBootstrapPasswordChange bool
	dummy                          []byte
	OIDC                           *OIDCProvider
}

func digest(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }
func randomToken() (string, error) {
	var b [32]byte
	_, e := rand.Read(b[:])
	return hex.EncodeToString(b[:]), e
}
func (s *Service) Init(ctx context.Context, bootstrap api.Credentials) error {
	var err error
	s.dummy, err = bcrypt.GenerateFromPassword([]byte("unusable-random-account-password"), 12)
	if err != nil {
		return err
	}
	if bootstrap.Username == "" && bootstrap.Password == "" {
		return nil
	}
	_, err = s.create(ctx, bootstrap, true, s.RequireBootstrapPasswordChange)
	if errors.Is(err, ErrExists) {
		u, e := s.User(ctx, bootstrap.Username)
		if e != nil {
			return e
		}
		if !u.PlatformAdmin {
			return errors.New("bootstrap username belongs to an ordinary user; choose another username")
		}
		return nil
	}
	return err
}
func (s *Service) Register(ctx context.Context, in api.Credentials) (api.User, error) {
	return s.create(ctx, in, false, false)
}
func (s *Service) CreateUser(ctx context.Context, in api.UserCreate) (api.User, error) {
	return s.create(ctx, api.Credentials{Username: in.Username, Password: in.Password}, in.PlatformAdmin, true)
}
func (s *Service) create(ctx context.Context, in api.Credentials, admin, mustChange bool) (api.User, error) {
	if !usernamePattern.MatchString(in.Username) || len(in.Password) < 12 || len(in.Password) > 72 {
		return api.User{}, ErrInvalid
	}
	if _, err := s.Repository.User(ctx, in.Username); err == nil {
		return api.User{}, ErrExists
	} else if !errors.Is(err, metadata.ErrNotFound) {
		return api.User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), 12)
	if err != nil {
		return api.User{}, err
	}
	id, err := api.NewID()
	if err != nil {
		return api.User{}, err
	}
	u := api.User{ID: id, Username: in.Username, PlatformAdmin: admin, MustChangePassword: mustChange, CreatedAt: time.Now().UTC()}
	err = s.Repository.Transaction(ctx, func(r metadata.Repository) error {
		if err := r.CreateUser(ctx, metadata.User{Profile: u, PasswordHash: string(hash)}); err != nil {
			return err
		}

		return nil
	})
	if errors.Is(err, metadata.ErrExists) {
		return api.User{}, ErrExists
	}
	return u, err
}
func (s *Service) User(ctx context.Context, username string) (api.User, error) {
	u, err := s.Repository.User(ctx, username)
	return u.Profile, err
}
func (s *Service) Users(ctx context.Context) ([]api.User, error) {
	users, err := s.Repository.Users(ctx)
	if err != nil {
		return nil, err
	}
	out := []api.User{}
	for _, u := range users {
		out = append(out, u.Profile)
	}
	return out, nil
}
func (s *Service) Login(ctx context.Context, in api.Credentials) (api.LoginResult, error) {
	if len(in.Password) > 72 || !usernamePattern.MatchString(in.Username) {
		return api.LoginResult{}, ErrCredentials
	}
	var result api.LoginResult
	// A login and a password reset/disable serialize: no stale password can issue
	// a fresh session after all existing sessions have been revoked.
	err := s.Repository.Transaction(ctx, func(r metadata.Repository) error {
		u, err := r.User(ctx, in.Username)
		if errors.Is(err, metadata.ErrNotFound) {
			_ = bcrypt.CompareHashAndPassword(s.dummy, []byte(in.Password))
			return ErrCredentials
		}
		if err != nil {
			return err
		}
		valid := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Password)) == nil
		if !valid || u.Profile.Disabled || u.Profile.AuthProvider != "" {
			return ErrCredentials
		}
		result, err = loginSession(ctx, r, u.Profile)
		return err
	})
	return result, err
}
func (s *Service) Authenticate(ctx context.Context, token string) (api.LoginResult, error) {
	if len(token) != 64 || strings.ContainsAny(token, " \r\n") {
		return api.LoginResult{}, ErrCredentials
	}
	session, err := s.Repository.Session(ctx, digest(token))
	if errors.Is(err, metadata.ErrNotFound) {
		return api.LoginResult{}, ErrCredentials
	}
	if err != nil {
		return api.LoginResult{}, err
	}
	if !time.Now().Before(session.ExpiresAt) {
		return api.LoginResult{}, ErrCredentials
	}
	u, err := s.User(ctx, session.Username)
	if err != nil {
		return api.LoginResult{}, err
	}
	if u.Disabled {
		return api.LoginResult{}, ErrCredentials
	}
	return api.LoginResult{User: u, CSRFToken: session.CSRFToken, ExpiresAt: session.ExpiresAt}, nil
}
func (s *Service) Logout(ctx context.Context, token string) error {
	if len(token) != 64 {
		return ErrCredentials
	}
	return s.Repository.DeleteSession(ctx, digest(token))
}
func (s *Service) Collect(ctx context.Context) error {
	now := time.Now().UTC()
	if err := s.Repository.CollectSessions(ctx, now); err != nil {
		return err
	}
	return s.Repository.CollectOIDCAttempts(ctx, now)
}

// ChangePassword revokes all sessions; the caller signs in again with the new password.
func (s *Service) ChangePassword(ctx context.Context, username string, in api.PasswordChange) error {
	if len(in.NewPassword) < 12 || len(in.NewPassword) > 72 || len(in.CurrentPassword) > 72 {
		return ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.NewPassword), 12)
	if err != nil {
		return err
	}
	return s.Repository.Transaction(ctx, func(r metadata.Repository) error {
		u, err := r.User(ctx, username)
		if err != nil {
			return err
		}
		if u.Profile.AuthProvider != "" {
			return ErrManagedIdentity
		}
		if u.Profile.Disabled {
			return ErrCredentials
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.CurrentPassword)) != nil {
			return ErrCurrentPassword
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.NewPassword)) == nil {
			return errors.Join(ErrInvalid, errors.New("choose a different new password"))
		}
		u.PasswordHash = string(hash)
		u.Profile.MustChangePassword = false
		if err := r.UpdateUser(ctx, u); err != nil {
			return err
		}
		return r.DeleteUserSessions(ctx, username)
	})
}
func (s *Service) ResetPassword(ctx context.Context, username, password string) (api.User, error) {
	return s.resetPassword(ctx, username, password, false)
}

// RecoverAdmin is an offline operation for an existing administrator only.
func (s *Service) RecoverAdmin(ctx context.Context, username, password string) (api.User, error) {
	return s.resetPassword(ctx, username, password, true)
}
func (s *Service) resetPassword(ctx context.Context, username, password string, recoverAdmin bool) (api.User, error) {
	if len(password) < 12 || len(password) > 72 {
		return api.User{}, ErrInvalid
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return api.User{}, err
	}
	var out api.User
	err = s.Repository.Transaction(ctx, func(r metadata.Repository) error {
		u, err := r.User(ctx, username)
		if err != nil {
			return err
		}
		if u.Profile.AuthProvider != "" {
			return ErrManagedIdentity
		}
		if recoverAdmin && !u.Profile.PlatformAdmin {
			return errors.New("admin-reset requires an existing platform administrator")
		}
		u.PasswordHash = string(hash)
		u.Profile.MustChangePassword = true
		if recoverAdmin {
			u.Profile.Disabled = false
		}
		if err := r.UpdateUser(ctx, u); err != nil {
			return err
		}
		if err := r.DeleteUserSessions(ctx, username); err != nil {
			return err
		}
		out = u.Profile
		return nil
	})
	return out, err
}
func (s *Service) SetDisabled(ctx context.Context, username string, disabled bool) (api.User, error) {
	var out api.User
	err := s.Repository.Transaction(ctx, func(r metadata.Repository) error {
		u, err := r.User(ctx, username)
		if err != nil {
			return err
		}
		if disabled && u.Profile.PlatformAdmin && !u.Profile.Disabled {
			users, err := r.Users(ctx)
			if err != nil {
				return err
			}
			admins := 0
			for _, user := range users {
				if user.Profile.PlatformAdmin && !user.Profile.Disabled {
					admins++
				}
			}
			if admins <= 1 {
				return ErrAccountConflict
			}
		}
		u.Profile.Disabled = disabled
		if err := r.UpdateUser(ctx, u); err != nil {
			return err
		}
		if err := r.DeleteUserSessions(ctx, username); err != nil {
			return err
		}
		out = u.Profile
		return nil
	})
	return out, err
}

package metadata

import (
	"agentrally/api"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Snapshot is a portable, sensitive backup. It contains hashes and session CSRF
// values, never plaintext account passwords or bearer tokens.
type Snapshot struct {
	FormatVersion      int                      `json:"formatVersion"`
	Identity           string                   `json:"identity"`
	Records            []ManagementRecord       `json:"records"`
	Users              []User                   `json:"users"`
	Sessions           []Session                `json:"sessions"`
	OIDCIdentities     []OIDCIdentity           `json:"oidcIdentities,omitempty"`
	E2BBindings        []E2BBinding             `json:"e2bBindings,omitempty"`
	E2BKeys            []E2BKey                 `json:"e2bKeys,omitempty"`
	E2BSandboxes       []E2BSandbox             `json:"e2bSandboxes,omitempty"`
	E2BGrants          []E2BGrant               `json:"e2bGrants,omitempty"`
	E2BOperations      []E2BOperation           `json:"e2bOperations,omitempty"`
	ToolGatewayGroups  []api.ToolGatewayGroup   `json:"toolGatewayGroups,omitempty"`
	ToolGatewayKeys    []ToolGatewayKey         `json:"toolGatewayKeys,omitempty"`
	ConnectorTokens    []SnapshotConnectorToken `json:"connectorTokens,omitempty"`
	ManagedCredentials []ManagedCredential      `json:"managedCredentials,omitempty"`
}

// SnapshotConnectorToken keeps hashes in protected backups but never exposes
// them through the administrator's token-list API.
type SnapshotConnectorToken struct {
	ID        string     `json:"id"`
	ClusterID string     `json:"clusterId"`
	Name      string     `json:"name"`
	Prefix    string     `json:"prefix"`
	Hash      string     `json:"hash"`
	CreatedAt time.Time  `json:"createdAt"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
}

func Export(ctx context.Context, repo Repository) (Snapshot, error) {
	out := Snapshot{FormatVersion: 6}
	err := repo.Transaction(ctx, func(r Repository) error {
		var err error
		if out.Identity, err = r.Identity(ctx); err != nil {
			return err
		}
		if out.Records, err = r.Records(ctx, "agentGroup"); err != nil {
			return err
		}
		if out.Users, err = r.Users(ctx); err != nil {
			return err
		}
		if out.OIDCIdentities, err = r.OIDCIdentities(ctx); err != nil {
			return err
		}
		if out.Sessions, err = r.Sessions(ctx); err != nil {
			return err
		}
		if out.E2BBindings, err = r.E2BBindings(ctx); err != nil {
			return err
		}
		for _, b := range out.E2BBindings {
			keys, e := r.E2BKeys(ctx, b.ID)
			if e != nil {
				return e
			}
			out.E2BKeys = append(out.E2BKeys, keys...)
		}
		if out.E2BSandboxes, err = r.E2BSandboxes(ctx, ""); err != nil {
			return err
		}
		if out.E2BGrants, err = r.E2BGrants(ctx); err != nil {
			return err
		}
		if out.E2BOperations, err = r.E2BOperations(ctx); err != nil {
			return err
		}
		if out.ToolGatewayGroups, err = r.ToolGatewayGroups(ctx); err != nil {
			return err
		}
		for _, group := range out.ToolGatewayGroups {
			keys, e := r.ToolGatewayKeys(ctx, group.ID)
			if e != nil {
				return e
			}
			out.ToolGatewayKeys = append(out.ToolGatewayKeys, keys...)
		}
		tokens, err := r.AllConnectorTokens(ctx)
		if err != nil {
			return err
		}
		for _, token := range tokens {
			out.ConnectorTokens = append(out.ConnectorTokens, SnapshotConnectorToken{
				ID: token.ID, ClusterID: token.ClusterID, Name: token.Name, Prefix: token.Prefix,
				Hash: token.Hash, CreatedAt: token.CreatedAt, RevokedAt: token.RevokedAt,
			})
		}
		out.ManagedCredentials, err = r.ManagedCredentials(ctx)
		if err != nil {
			return err
		}
		return nil
	})
	return out, err
}

func Import(ctx context.Context, repo Repository, in Snapshot) error {
	if (in.FormatVersion < 2 || in.FormatVersion > 6) || !api.ValidID(in.Identity) || (in.FormatVersion < 4 && len(in.OIDCIdentities) != 0) || (in.FormatVersion < 5 && (len(in.ToolGatewayGroups) != 0 || len(in.ToolGatewayKeys) != 0)) || (in.FormatVersion < 6 && (len(in.ConnectorTokens) != 0 || len(in.ManagedCredentials) != 0)) {
		return errors.New("invalid native metadata snapshot format or identity")
	}
	return repo.Transaction(ctx, func(r Repository) error {
		if _, err := r.Identity(ctx); !errors.Is(err, ErrNotFound) {
			return errors.New("import requires an empty database")
		}
		users, err := r.Users(ctx)
		if err != nil {
			return err
		}
		groups, err := r.Records(ctx, "agentGroup")
		if err != nil {
			return err
		}
		if len(users) != 0 || len(groups) != 0 {
			return errors.New("import requires an empty database")
		}
		if _, err = r.InitIdentity(ctx, in.Identity); err != nil {
			return err
		}
		for _, u := range in.Users {
			if !api.ValidID(u.Profile.ID) || u.Profile.Username == "" {
				return errors.New("invalid imported user")
			}
			if _, err = bcrypt.Cost([]byte(u.PasswordHash)); err != nil {
				return fmt.Errorf("invalid password hash for user %s", u.Profile.Username)
			}
			if err = r.CreateUser(ctx, u); err != nil {
				return err
			}
		}
		linked := map[string]bool{}
		for _, identity := range in.OIDCIdentities {
			u, err := r.User(ctx, identity.Username)
			if err != nil || u.Profile.AuthProvider != "oidc" || identity.Issuer == "" || identity.Subject == "" {
				return errors.New("invalid imported OIDC identity")
			}
			if err := r.CreateOIDCIdentity(ctx, identity); err != nil {
				return err
			}
			linked[identity.Username] = true
		}
		for _, u := range in.Users {
			if u.Profile.AuthProvider != "" && (u.Profile.AuthProvider != "oidc" || !linked[u.Profile.Username]) {
				return errors.New("external account requires an OIDC identity")
			}
		}
		for _, group := range in.Records {
			group.Version = 0
			if err = r.CreateRecord(ctx, &group); err != nil {
				return err
			}
		}
		// Restores never resurrect E2B credentials. Native sessions keep their existing contract.
		now := time.Now().UTC()
		for _, group := range in.ToolGatewayGroups {
			group.Version, group.Enabled = 0, false
			if err = r.SaveToolGatewayGroup(ctx, &group); err != nil {
				return err
			}
		}
		for _, credential := range in.ManagedCredentials {
			if !api.ValidID(credential.ID) || credential.GroupID == "" || credential.Origin == "" || credential.KeyVersion != 1 {
				return errors.New("invalid imported management credential")
			}
			if err = r.CreateManagedCredential(ctx, credential); err != nil {
				return err
			}
		}
		for _, token := range in.ConnectorTokens {
			if !api.ValidID(token.ID) || token.ClusterID == "" || len(token.Hash) != 64 || token.CreatedAt.IsZero() {
				return errors.New("invalid imported Connector token")
			}
			if err = r.CreateConnectorToken(ctx, ConnectorToken{
				ID: token.ID, ClusterID: token.ClusterID, Name: token.Name, Prefix: token.Prefix,
				Hash: token.Hash, CreatedAt: token.CreatedAt, RevokedAt: &now,
			}); err != nil {
				return err
			}
		}
		for _, key := range in.ToolGatewayKeys {
			key.Version, key.RevokedAt = 0, &now
			if err = r.SaveToolGatewayKey(ctx, &key); err != nil {
				return err
			}
		}
		for _, b := range in.E2BBindings {
			b.State = "Disabled"
			if err = r.CreateE2BBinding(ctx, &b); err != nil {
				return err
			}
		}

		for _, k := range in.E2BKeys {
			k.RevokedAt = &now
			if err = r.CreateE2BKey(ctx, &k); err != nil {
				return err
			}
		}
		for _, v := range in.E2BSandboxes {
			if err = r.CreateE2BSandbox(ctx, &v); err != nil {
				return err
			}
		}
		for _, v := range in.E2BGrants {
			v.RevokedAt = &now
			if err = r.CreateE2BGrant(ctx, &v); err != nil {
				return err
			}
		}
		for _, v := range in.E2BOperations {
			if err = r.CreateE2BOperation(ctx, &v); err != nil {
				return err
			}
		}
		for _, session := range in.Sessions {
			if len(session.Hash) != 64 || session.ExpiresAt.IsZero() {
				return errors.New("invalid imported session")
			}
			if err = r.CreateSession(ctx, session); err != nil {
				return err
			}
		}
		return nil
	})
}

func WriteSnapshot(path string, in Snapshot) error {
	if path == "-" {
		return json.NewEncoder(os.Stdout).Encode(in)
	}
	// O_EXCL avoids overwriting an existing backup or following an existing symlink.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = json.NewEncoder(f).Encode(in); err != nil {
		_ = os.Remove(path)
		return err
	}
	return f.Sync()
}

func ReadSnapshot(path string) (Snapshot, error) {
	var in Snapshot
	var reader io.Reader = os.Stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return in, err
		}
		defer f.Close()
		reader = f
	}
	d := json.NewDecoder(reader)
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		return in, err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return in, errors.New("unexpected content after metadata snapshot")
	}
	return in, nil
}

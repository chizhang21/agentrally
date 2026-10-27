package metadata

import (
	"context"
	"encoding/json"
	"time"
)

type OIDCIdentity struct {
	Issuer   string `json:"issuer"`
	Subject  string `json:"subject"`
	Username string `json:"username"`
}

// Attempts are short-lived secrets; unlike identity bindings they are never backed up.
type OIDCAttempt struct {
	StateHash   string    `json:"stateHash"`
	BrowserHash string    `json:"browserHash"`
	Verifier    string    `json:"verifier"`
	Nonce       string    `json:"nonce"`
	Issuer      string    `json:"issuer"`
	ClientID    string    `json:"clientId"`
	ReturnTo    string    `json:"returnTo"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

func (d *Database) OIDCIdentity(ctx context.Context, issuer, subject string) (OIDCIdentity, error) {
	var v OIDCIdentity
	err := d.q.QueryRowContext(ctx, `SELECT issuer,subject,username FROM oidc_identities WHERE issuer=$1 AND subject=$2`, issuer, subject).Scan(&v.Issuer, &v.Subject, &v.Username)
	return v, dbError(err)
}
func (d *Database) OIDCIdentities(ctx context.Context) ([]OIDCIdentity, error) {
	rows, err := d.q.QueryContext(ctx, `SELECT issuer,subject,username FROM oidc_identities ORDER BY issuer,subject`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OIDCIdentity{}
	for rows.Next() {
		var v OIDCIdentity
		if err := rows.Scan(&v.Issuer, &v.Subject, &v.Username); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (d *Database) CreateOIDCIdentity(ctx context.Context, v OIDCIdentity) error {
	_, err := d.q.ExecContext(ctx, `INSERT INTO oidc_identities(issuer,subject,username) VALUES($1,$2,$3)`, v.Issuer, v.Subject, v.Username)
	return dbError(err)
}
func (d *Database) CreateOIDCAttempt(ctx context.Context, v OIDCAttempt) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = d.q.ExecContext(ctx, `INSERT INTO oidc_login_attempts(state_hash,browser_hash,expires_at,data) VALUES($1,$2,$3,$4)`, v.StateHash, v.BrowserHash, v.ExpiresAt.Unix(), string(raw))
	return dbError(err)
}
func (d *Database) TakeOIDCAttempt(ctx context.Context, state, browser string, now time.Time) (OIDCAttempt, error) {
	var raw string
	err := d.q.QueryRowContext(ctx, `DELETE FROM oidc_login_attempts WHERE state_hash=$1 AND browser_hash=$2 AND expires_at>$3 RETURNING data`, state, browser, now.Unix()).Scan(&raw)
	if err != nil {
		return OIDCAttempt{}, dbError(err)
	}
	var v OIDCAttempt
	err = json.Unmarshal([]byte(raw), &v)
	return v, err
}
func (d *Database) CollectOIDCAttempts(ctx context.Context, now time.Time) error {
	_, err := d.q.ExecContext(ctx, `DELETE FROM oidc_login_attempts WHERE expires_at<=$1`, now.Unix())
	return err
}

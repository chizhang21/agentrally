package metadata

import (
	"context"
	"database/sql"
	"time"
)

// ConnectorToken is safe to return to an administrator; its bearer value is
// shown only by the issuing operation and is never stored here.
type ConnectorToken struct {
	ID        string     `json:"id"`
	ClusterID string     `json:"clusterId"`
	Name      string     `json:"name"`
	Prefix    string     `json:"prefix"`
	CreatedAt time.Time  `json:"createdAt"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
	Hash      string     `json:"-"`
}

func scanConnectorToken(row scanner) (ConnectorToken, error) {
	var token ConnectorToken
	var created int64
	var revoked sql.NullInt64
	if err := row.Scan(&token.ID, &token.ClusterID, &token.Name, &token.Prefix, &token.Hash, &created, &revoked); err != nil {
		return token, dbError(err)
	}
	token.CreatedAt = time.Unix(created, 0).UTC()
	if revoked.Valid {
		t := time.Unix(revoked.Int64, 0).UTC()
		token.RevokedAt = &t
	}
	return token, nil
}

func (d *Database) ConnectorTokens(ctx context.Context, clusterID string) ([]ConnectorToken, error) {
	rows, err := d.q.QueryContext(ctx, `SELECT id,cluster_id,name,prefix,token_hash,created_at,revoked_at FROM connector_tokens WHERE cluster_id=$1 ORDER BY created_at,id`, clusterID)
	return connectorTokens(rows, err)
}

func (d *Database) AllConnectorTokens(ctx context.Context) ([]ConnectorToken, error) {
	rows, err := d.q.QueryContext(ctx, `SELECT id,cluster_id,name,prefix,token_hash,created_at,revoked_at FROM connector_tokens ORDER BY cluster_id,created_at,id`)
	return connectorTokens(rows, err)
}

func connectorTokens(rows *sql.Rows, err error) ([]ConnectorToken, error) {
	if err != nil {
		return nil, dbError(err)
	}
	defer rows.Close()
	out := []ConnectorToken{}
	for rows.Next() {
		token, err := scanConnectorToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, token)
	}
	return out, rows.Err()
}

func (d *Database) ConnectorTokenByHash(ctx context.Context, hash string) (ConnectorToken, error) {
	return scanConnectorToken(d.q.QueryRowContext(ctx, `SELECT id,cluster_id,name,prefix,token_hash,created_at,revoked_at FROM connector_tokens WHERE token_hash=$1`, hash))
}

func (d *Database) CreateConnectorToken(ctx context.Context, token ConnectorToken) error {
	var revoked any
	if token.RevokedAt != nil {
		revoked = token.RevokedAt.Unix()
	}
	_, err := d.q.ExecContext(ctx, `INSERT INTO connector_tokens(id,cluster_id,name,prefix,token_hash,created_at,revoked_at) VALUES($1,$2,$3,$4,$5,$6,$7)`, token.ID, token.ClusterID, token.Name, token.Prefix, token.Hash, token.CreatedAt.Unix(), revoked)
	return dbError(err)
}

func (d *Database) RevokeConnectorToken(ctx context.Context, clusterID, id string) error {
	result, err := d.q.ExecContext(ctx, `UPDATE connector_tokens SET revoked_at=COALESCE(revoked_at,$1) WHERE cluster_id=$2 AND id=$3`, time.Now().UTC().Unix(), clusterID, id)
	if err != nil {
		return dbError(err)
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

type ConnectorOperation struct {
	ID, ClusterID, Method, Resource, Target, RequestHash, State string
	Status                                                      int
}

func (d *Database) CreateConnectorOperation(ctx context.Context, op ConnectorOperation) error {
	now := time.Now().UTC().Unix()
	_, err := d.q.ExecContext(ctx, `INSERT INTO connector_operations(id,cluster_id,method,resource,target,request_hash,state,status,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,0,$8,$8)`, op.ID, op.ClusterID, op.Method, op.Resource, op.Target, op.RequestHash, op.State, now)
	return dbError(err)
}

func (d *Database) UpdateConnectorOperation(ctx context.Context, clusterID, id, state string, status int) error {
	_, err := d.q.ExecContext(ctx, `UPDATE connector_operations SET state=$1,status=$2,updated_at=$3 WHERE cluster_id=$4 AND id=$5`, state, status, time.Now().UTC().Unix(), clusterID, id)
	return dbError(err)
}

func (d *Database) ConnectorOperationState(ctx context.Context, clusterID, id string) (string, error) {
	var state string
	err := d.q.QueryRowContext(ctx, `SELECT state FROM connector_operations WHERE cluster_id=$1 AND id=$2`, clusterID, id).Scan(&state)
	return state, dbError(err)
}

// CreatedSecretOperation ties a marker to a delivered creation request for the
// exact namespace/name. The marker alone does not establish UI ownership.
func (d *Database) CreatedSecretOperation(ctx context.Context, clusterID, namespace, name, id string) (bool, error) {
	var count int
	err := d.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM connector_operations
		WHERE id=$1 AND cluster_id=$2 AND method='POST' AND resource='secrets' AND target=$3
		AND (state IN ('Delivered','Unknown') OR (state='Responded' AND status=201))`,
		id, clusterID, namespace+"/"+name).Scan(&count)
	return count == 1, dbError(err)
}

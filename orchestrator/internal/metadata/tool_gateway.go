package metadata

import (
	"agentrally/api"
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
)

type ToolGatewayKey struct {
	api.ToolGatewayKey
	Hash string `json:"hash"`
}

func scanGatewayGroup(row scanner) (*api.ToolGatewayGroup, error) {
	var data string
	var version int64
	if err := row.Scan(&version, &data); err != nil {
		return nil, dbError(err)
	}
	v := &api.ToolGatewayGroup{}
	if err := json.Unmarshal([]byte(data), v); err != nil {
		return nil, err
	}
	v.Version = version
	return v, nil
}
func (d *Database) ToolGatewayGroup(ctx context.Context, id string) (*api.ToolGatewayGroup, error) {
	return scanGatewayGroup(d.q.QueryRowContext(ctx, `SELECT version,data FROM tool_gateway_groups WHERE id=$1`, id))
}
func (d *Database) ToolGatewayGroups(ctx context.Context) ([]api.ToolGatewayGroup, error) {
	rows, err := d.q.QueryContext(ctx, `SELECT version,data FROM tool_gateway_groups ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.ToolGatewayGroup{}
	for rows.Next() {
		v, e := scanGatewayGroup(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}
func (d *Database) SaveToolGatewayGroup(ctx context.Context, v *api.ToolGatewayGroup) error {
	if !api.ValidID(v.ID) || v.ClusterID == "" || v.AgentGroupName == "" || v.AgentGroupUID == "" || v.Namespace == "" || v.NamespaceUID == "" {
		return errors.New("invalid tool gateway isolation identity")
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if v.Version == 0 {
		_, err = d.q.ExecContext(ctx, `INSERT INTO tool_gateway_groups(id,version,data) VALUES($1,1,$2)`, v.ID, string(data))
	} else {
		var result sql.Result
		result, err = d.q.ExecContext(ctx, `UPDATE tool_gateway_groups SET version=version+1,data=$1 WHERE id=$2 AND version=$3`, string(data), v.ID, v.Version)
		if err == nil {
			n, e := result.RowsAffected()
			if e != nil {
				return e
			}
			if n != 1 {
				return ErrConflict
			}
		}
	}
	if err != nil {
		return dbError(err)
	}
	v.Version++
	return nil
}
func scanGatewayKey(row scanner) (*ToolGatewayKey, error) {
	var data string
	var version int64
	if err := row.Scan(&version, &data); err != nil {
		return nil, dbError(err)
	}
	v := &ToolGatewayKey{}
	if err := json.Unmarshal([]byte(data), v); err != nil {
		return nil, err
	}
	v.Version = version
	return v, nil
}
func (d *Database) ToolGatewayKey(ctx context.Context, hash string) (*ToolGatewayKey, error) {
	return scanGatewayKey(d.q.QueryRowContext(ctx, `SELECT version,data FROM tool_gateway_keys WHERE token_hash=$1`, hash))
}
func (d *Database) ToolGatewayKeys(ctx context.Context, group string) ([]ToolGatewayKey, error) {
	rows, err := d.q.QueryContext(ctx, `SELECT version,data FROM tool_gateway_keys WHERE group_id=$1 ORDER BY id`, group)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ToolGatewayKey{}
	for rows.Next() {
		v, e := scanGatewayKey(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}
func (d *Database) SaveToolGatewayKey(ctx context.Context, v *ToolGatewayKey) error {
	decoded, decodeErr := hex.DecodeString(v.Hash)
	if !api.ValidID(v.ID) || !api.ValidID(v.GroupID) || !api.ValidID(v.PrincipalUserID) || decodeErr != nil || len(decoded) != 32 || v.CreatedAt.IsZero() || !v.ExpiresAt.After(v.CreatedAt) {
		return errors.New("invalid tool gateway calling key")
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if v.Version == 0 {
		_, err = d.q.ExecContext(ctx, `INSERT INTO tool_gateway_keys(id,group_id,token_hash,version,data) VALUES($1,$2,$3,1,$4)`, v.ID, v.GroupID, v.Hash, string(data))
	} else {
		result, e := d.q.ExecContext(ctx, `UPDATE tool_gateway_keys SET data=$1,version=version+1 WHERE id=$2 AND group_id=$3 AND token_hash=$4 AND version=$5`, string(data), v.ID, v.GroupID, v.Hash, v.Version)
		err = e
		if err == nil {
			n, e := result.RowsAffected()
			if e != nil {
				return e
			}
			if n != 1 {
				return ErrConflict
			}
		}
	}
	if err != nil {
		return dbError(err)
	}
	v.Version++
	return nil
}

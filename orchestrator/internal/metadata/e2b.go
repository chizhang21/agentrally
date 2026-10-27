package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// The table names here are fixed by callers in this file, never caller input.
func (d *Database) e2bRead(ctx context.Context, table, column, key string, out any) error {
	var data string
	if err := d.q.QueryRowContext(ctx, `SELECT data FROM `+table+` WHERE `+column+`=$1`, key).Scan(&data); err != nil {
		return dbError(err)
	}
	return json.Unmarshal([]byte(data), out)
}
func e2bList[T any](ctx context.Context, d *Database, table, where string, args ...any) ([]T, error) {
	rows, err := d.q.QueryContext(ctx, `SELECT data FROM `+table+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var data string
		var v T
		if err = rows.Scan(&data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(data), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (d *Database) e2bSave(ctx context.Context, table, id string, version *int64, in any, columns map[string]any) error {
	next := *version + 1
	// Marshaling the next version makes the JSON snapshot agree with the CAS column.
	old := *version
	*version = next
	data, err := json.Marshal(in)
	*version = old
	if err != nil {
		return err
	}
	args := []any{string(data), next, id, old}
	query := `UPDATE ` + table + ` SET data=$1,version=$2`
	for _, col := range []string{"state", "name", "active_identity", "token_hash", "binding_id", "idempotency_hash"} {
		if v, ok := columns[col]; ok {
			args = append(args, v)
			query += fmt.Sprintf(",%s=$%d", col, len(args))
		}
	}
	query += ` WHERE id=$3 AND version=$4`
	result, err := d.q.ExecContext(ctx, query, args...)
	if err != nil {
		return dbError(err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	*version = next
	return nil
}
func (d *Database) E2BBinding(ctx context.Context, id string) (*E2BBinding, error) {
	var v E2BBinding
	err := d.e2bRead(ctx, "e2b_bindings", "id", id, &v)
	return &v, err
}
func (d *Database) E2BBindings(ctx context.Context) ([]E2BBinding, error) {
	return e2bList[E2BBinding](ctx, d, "e2b_bindings", "")
}
func (d *Database) CreateE2BBinding(ctx context.Context, v *E2BBinding) error {
	v.Version = 1
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var identity any = v.ClusterID + "/" + v.AgentGroupUID
	if v.RetiredAt != nil {
		identity = nil
	}
	_, err = d.q.ExecContext(ctx, `INSERT INTO e2b_bindings(id,version,name,active_identity,state,data) VALUES($1,1,$2,$3,$4,$5)`, v.ID, v.Name, identity, v.State, string(data))
	return dbError(err)
}
func (d *Database) SaveE2BBinding(ctx context.Context, v *E2BBinding) error {
	var identity any = v.ClusterID + "/" + v.AgentGroupUID
	if v.RetiredAt != nil {
		identity = nil
	}
	return d.e2bSave(ctx, "e2b_bindings", v.ID, &v.Version, v, map[string]any{"state": v.State, "active_identity": identity})
}
func (d *Database) E2BKey(ctx context.Context, id string) (*E2BKey, error) {
	var v E2BKey
	err := d.e2bRead(ctx, "e2b_keys", "id", id, &v)
	return &v, err
}
func (d *Database) E2BKeyHash(ctx context.Context, hash string) (*E2BKey, error) {
	var v E2BKey
	err := d.e2bRead(ctx, "e2b_keys", "token_hash", hash, &v)
	return &v, err
}
func (d *Database) E2BKeys(ctx context.Context, binding string) ([]E2BKey, error) {
	return e2bList[E2BKey](ctx, d, "e2b_keys", " WHERE binding_id=$1", binding)
}
func (d *Database) CreateE2BKey(ctx context.Context, v *E2BKey) error {
	v.Version = 1
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = d.q.ExecContext(ctx, `INSERT INTO e2b_keys(id,version,binding_id,token_hash,data) VALUES($1,1,$2,$3,$4)`, v.ID, v.BindingID, v.Hash, string(b))
	return dbError(err)
}
func (d *Database) SaveE2BKey(ctx context.Context, v *E2BKey) error {
	return d.e2bSave(ctx, "e2b_keys", v.ID, &v.Version, v, nil)
}
func (d *Database) E2BSandbox(ctx context.Context, id string) (*E2BSandbox, error) {
	var v E2BSandbox
	err := d.e2bRead(ctx, "e2b_sandboxes", "id", id, &v)
	return &v, err
}
func (d *Database) E2BSandboxes(ctx context.Context, binding string) ([]E2BSandbox, error) {
	if binding == "" {
		return e2bList[E2BSandbox](ctx, d, "e2b_sandboxes", "")
	}
	return e2bList[E2BSandbox](ctx, d, "e2b_sandboxes", " WHERE binding_id=$1", binding)
}
func (d *Database) CreateE2BSandbox(ctx context.Context, v *E2BSandbox) error {
	v.Version = 1
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = d.q.ExecContext(ctx, `INSERT INTO e2b_sandboxes(id,version,binding_id,state,data) VALUES($1,1,$2,$3,$4)`, v.ID, v.BindingID, v.State, string(b))
	return dbError(err)
}
func (d *Database) SaveE2BSandbox(ctx context.Context, v *E2BSandbox) error {
	return d.e2bSave(ctx, "e2b_sandboxes", v.ID, &v.Version, v, map[string]any{"state": v.State})
}
func (d *Database) E2BGrant(ctx context.Context, hash string) (*E2BGrant, error) {
	var v E2BGrant
	err := d.e2bRead(ctx, "e2b_grants", "id", hash, &v)
	return &v, err
}
func (d *Database) E2BGrants(ctx context.Context) ([]E2BGrant, error) {
	return e2bList[E2BGrant](ctx, d, "e2b_grants", "")
}
func (d *Database) CreateE2BGrant(ctx context.Context, v *E2BGrant) error {
	v.Version = 1
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = d.q.ExecContext(ctx, `INSERT INTO e2b_grants(id,version,binding_id,data) VALUES($1,1,$2,$3)`, v.Hash, v.BindingID, string(b))
	return dbError(err)
}
func (d *Database) SaveE2BGrant(ctx context.Context, v *E2BGrant) error {
	return d.e2bSave(ctx, "e2b_grants", v.Hash, &v.Version, v, nil)
}
func (d *Database) E2BOperation(ctx context.Context, id string) (*E2BOperation, error) {
	var v E2BOperation
	err := d.e2bRead(ctx, "e2b_operations", "id", id, &v)
	return &v, err
}
func (d *Database) E2BIdempotency(ctx context.Context, binding, hash string) (*E2BOperation, error) {
	var v E2BOperation
	var data string
	err := d.q.QueryRowContext(ctx, `SELECT data FROM e2b_operations WHERE binding_id=$1 AND idempotency_hash=$2`, binding, hash).Scan(&data)
	if err != nil {
		return nil, dbError(err)
	}
	err = json.Unmarshal([]byte(data), &v)
	return &v, err
}
func (d *Database) E2BOperations(ctx context.Context) ([]E2BOperation, error) {
	return e2bList[E2BOperation](ctx, d, "e2b_operations", "")
}
func (d *Database) CreateE2BOperation(ctx context.Context, v *E2BOperation) error {
	v.Version = 1
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	var hash any
	if v.IdempotencyHash != "" {
		hash = v.IdempotencyHash
	}
	_, err = d.q.ExecContext(ctx, `INSERT INTO e2b_operations(id,version,binding_id,idempotency_hash,data) VALUES($1,1,$2,$3,$4)`, v.ID, v.BindingID, hash, string(b))
	return dbError(err)
}
func (d *Database) SaveE2BOperation(ctx context.Context, v *E2BOperation) error {
	return d.e2bSave(ctx, "e2b_operations", v.ID, &v.Version, v, nil)
}

// CollectE2B removes at most 100 expired terminal aliases per transaction.
// Live slots, unknown creates and unexpired idempotency records survive GC.
func (d *Database) CollectE2B(ctx context.Context, now time.Time) error {
	return d.Transaction(ctx, func(repo Repository) error {
		tx := repo.(*Database)
		aliases, err := tx.E2BSandboxes(ctx, "")
		if err != nil {
			return err
		}
		grants, err := tx.E2BGrants(ctx)
		if err != nil {
			return err
		}
		collected := 0
		for _, v := range aliases {
			if !v.Terminal() || v.TerminalAt == nil || now.Sub(*v.TerminalAt) < 24*time.Hour {
				continue
			}
			op, err := tx.E2BOperation(ctx, v.OperationID)
			if err != nil {
				return err
			}
			if op.RetainUntil.After(now) {
				continue
			}
			result, err := tx.q.ExecContext(ctx, `DELETE FROM e2b_sandboxes WHERE id=$1 AND version=$2 AND state IN ('Deleted','Failed')`, v.ID, v.Version)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrConflict
			}
			for _, grant := range grants {
				if grant.SandboxID == v.ID {
					if _, err = tx.q.ExecContext(ctx, `DELETE FROM e2b_grants WHERE id=$1`, grant.Hash); err != nil {
						return err
					}
				}
			}
			if _, err = tx.q.ExecContext(ctx, `DELETE FROM e2b_operations WHERE id=$1 AND version=$2`, op.ID, op.Version); err != nil {
				return err
			}
			collected++
			if collected >= 100 {
				break
			}
		}
		return nil
	})
}

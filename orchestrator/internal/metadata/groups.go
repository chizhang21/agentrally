package metadata

import (
	"agentrally/api"
	"context"
	"encoding/json"
	"errors"
	"time"
)

func scanRecord(row scanner) (*ManagementRecord, error) {
	r := &ManagementRecord{}
	var spec, created string
	if err := row.Scan(&r.ID, &r.Version, &created, &spec); err != nil {
		return nil, dbError(err)
	}
	if err := json.Unmarshal([]byte(spec), &r.Spec); err != nil {
		return nil, err
	}
	var err error
	r.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	return r, err
}
func (d *Database) Record(ctx context.Context, kind, id string) (*ManagementRecord, error) {
	if kind != "agentGroup" {
		return nil, errors.New("only native AgentGroup grants are persisted")
	}
	return scanRecord(d.q.QueryRowContext(ctx, `SELECT id,version,created_at,spec FROM native_agent_groups WHERE id=$1`, id))
}
func (d *Database) Records(ctx context.Context, kind string) ([]ManagementRecord, error) {
	if kind != "agentGroup" {
		return nil, errors.New("only native AgentGroup grants are persisted")
	}
	rows, err := d.q.QueryContext(ctx, `SELECT id,version,created_at,spec FROM native_agent_groups ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ManagementRecord{}
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}
func validRecord(r *ManagementRecord) bool {
	if !api.ValidID(r.ID) || r.Spec.AgentGroupID != r.ID || r.Spec.ClusterID == "" || r.Spec.Name == "" || r.Spec.UID == "" {
		return false
	}
	for user, role := range r.Spec.Members {
		if !api.ValidID(user) || !role.Valid() {
			return false
		}
	}
	return true
}
func (d *Database) CreateRecord(ctx context.Context, r *ManagementRecord) error {
	if !d.inTransaction {
		return d.Transaction(ctx, func(repo Repository) error { return repo.CreateRecord(ctx, r) })
	}
	if !validRecord(r) {
		return errors.New("invalid native group grant")
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	spec, err := json.Marshal(r.Spec)
	if err != nil {
		return err
	}
	_, err = d.q.ExecContext(ctx, `INSERT INTO native_agent_groups(id,version,created_at,spec) VALUES($1,1,$2,$3)`, r.ID, r.CreatedAt.Format(time.RFC3339Nano), string(spec))
	if err == nil {
		r.Version = 1
	}
	return dbError(err)
}
func (d *Database) SaveRecord(ctx context.Context, r *ManagementRecord) error {
	if !d.inTransaction {
		return d.Transaction(ctx, func(repo Repository) error { return repo.SaveRecord(ctx, r) })
	}
	if !validRecord(r) {
		return errors.New("invalid native group grant")
	}
	old, err := d.Record(ctx, "agentGroup", r.ID)
	if err != nil {
		return err
	}
	if old.Spec.ClusterID != r.Spec.ClusterID || old.Spec.Name != r.Spec.Name || old.Spec.UID != r.Spec.UID {
		return ErrConflict
	}
	spec, err := json.Marshal(r.Spec)
	if err != nil {
		return err
	}
	result, err := d.q.ExecContext(ctx, `UPDATE native_agent_groups SET spec=$1,version=version+1 WHERE id=$2 AND version=$3`, string(spec), r.ID, r.Version)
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
	r.Version++
	return nil
}

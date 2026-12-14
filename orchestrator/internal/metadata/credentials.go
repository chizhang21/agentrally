package metadata

import "context"

// ManagedCredential contains authenticated ciphertext, never a plaintext value.
type ManagedCredential struct {
	ID         string `json:"id"`
	GroupID    string `json:"groupId"`
	Origin     string `json:"origin"`
	Kind       string `json:"kind"`
	Nonce      string `json:"nonce"`
	Ciphertext string `json:"ciphertext"`
	KeyVersion int    `json:"keyVersion"`
}

func (d *Database) ManagedCredential(ctx context.Context, id string) (ManagedCredential, error) {
	var c ManagedCredential
	err := d.q.QueryRowContext(ctx, `SELECT id,group_id,origin,kind,key_version,nonce,ciphertext FROM managed_credentials WHERE id=$1`, id).Scan(&c.ID, &c.GroupID, &c.Origin, &c.Kind, &c.KeyVersion, &c.Nonce, &c.Ciphertext)
	return c, dbError(err)
}

func (d *Database) ManagedCredentials(ctx context.Context) ([]ManagedCredential, error) {
	rows, err := d.q.QueryContext(ctx, `SELECT id,group_id,origin,kind,key_version,nonce,ciphertext FROM managed_credentials ORDER BY id`)
	if err != nil {
		return nil, dbError(err)
	}
	defer rows.Close()
	items := []ManagedCredential{}
	for rows.Next() {
		var c ManagedCredential
		if err := rows.Scan(&c.ID, &c.GroupID, &c.Origin, &c.Kind, &c.KeyVersion, &c.Nonce, &c.Ciphertext); err != nil {
			return nil, dbError(err)
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

func (d *Database) CreateManagedCredential(ctx context.Context, c ManagedCredential) error {
	_, err := d.q.ExecContext(ctx, `INSERT INTO managed_credentials(id,group_id,origin,kind,key_version,nonce,ciphertext) VALUES($1,$2,$3,$4,$5,$6,$7)`, c.ID, c.GroupID, c.Origin, c.Kind, c.KeyVersion, c.Nonce, c.Ciphertext)
	return dbError(err)
}

func (d *Database) DeleteManagedCredential(ctx context.Context, groupID, id string) error {
	_, err := d.q.ExecContext(ctx, `DELETE FROM managed_credentials WHERE group_id=$1 AND id=$2`, groupID, id)
	return dbError(err)
}

package metadata

import (
	"context"
	"errors"
	"time"
)

// One pending invitation per configured cluster. Reissuing invalidates its predecessor.
// Enrollment hashes are deliberately excluded from portable backups.
func (d *Database) SetEnrollment(ctx context.Context, cluster, hash string, expires time.Time) error {
	return d.Transaction(ctx, func(repo Repository) error {
		tx := repo.(*Database)
		var count int
		if err := tx.q.QueryRowContext(ctx, "SELECT COUNT(*) FROM connector_tokens WHERE cluster_id=$1 AND revoked_at IS NULL", cluster).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return ErrConflict
		}
		_, err := tx.q.ExecContext(ctx, `INSERT INTO connector_enrollments(cluster_id,token_hash,expires_at) VALUES($1,$2,$3)
    ON CONFLICT(cluster_id) DO UPDATE SET token_hash=excluded.token_hash,expires_at=excluded.expires_at,consumed_at=NULL`, cluster, hash, expires.Unix())
		return err
	})
}

func (d *Database) ExchangeEnrollment(ctx context.Context, hash string, token ConnectorToken) error {
	exchange := func(repo Repository) error {
		tx := repo.(*Database)
		result, err := tx.q.ExecContext(ctx, `UPDATE connector_enrollments SET consumed_at=$1
    WHERE cluster_id=$2 AND token_hash=$3 AND consumed_at IS NULL AND expires_at>$1
    AND NOT EXISTS (SELECT 1 FROM connector_tokens WHERE cluster_id=$2 AND revoked_at IS NULL)`, time.Now().Unix(), token.ClusterID, hash)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		return tx.CreateConnectorToken(ctx, token)
	}
	err := d.Transaction(ctx, exchange)
	// PostgreSQL aborts a concurrent serializable UPDATE before it can
	// observe the winning exchange. Recheck once in a new transaction.
	// Never repeat an exchange after an ambiguous commit or transport error.
	if errors.Is(err, ErrConflict) {
		return d.Transaction(ctx, exchange)
	}
	return err
}

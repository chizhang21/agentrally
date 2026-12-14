package metadata

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"agentrally/api"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"modernc.org/sqlite"
)

type Config struct {
	Type          string
	SQLitePath    string
	PostgreSQLDSN string
}

func ConfigFromEnv() Config {
	t := os.Getenv("AGENTRALLY_STORAGE_TYPE")
	if t == "" {
		t = "sqlite"
	}
	p := os.Getenv("AGENTRALLY_SQLITE_PATH")
	if p == "" {
		p = "/var/lib/agentrally/agentrally.db"
	}
	return Config{Type: t, SQLitePath: p, PostgreSQLDSN: os.Getenv("AGENTRALLY_POSTGRES_DSN")}
}

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Database struct {
	db            *sql.DB
	q             executor
	inTransaction bool
}

func Open(ctx context.Context, cfg Config) (*Database, error) {
	var driver, dsn string
	switch cfg.Type {
	case "sqlite":
		if !filepath.IsAbs(cfg.SQLitePath) {
			return nil, errors.New("SQLite path must be absolute")
		}
		if err := os.MkdirAll(filepath.Dir(cfg.SQLitePath), 0700); err != nil {
			return nil, err
		}
		// Create with restricted permissions before the driver opens the file.
		f, err := os.OpenFile(cfg.SQLitePath, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		_ = f.Close()
		if err = os.Chmod(cfg.SQLitePath, 0600); err != nil {
			return nil, err
		}
		u := url.URL{Scheme: "file", Path: cfg.SQLitePath}
		v := url.Values{}
		for _, pragma := range []string{"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(FULL)", "foreign_keys(ON)"} {
			v.Add("_pragma", pragma)
		}
		u.RawQuery = v.Encode()
		driver, dsn = "sqlite", u.String()
	case "postgresql":
		if cfg.PostgreSQLDSN == "" {
			return nil, errors.New("AGENTRALLY_POSTGRES_DSN is required for PostgreSQL")
		}
		driver, dsn = "pgx", cfg.PostgreSQLDSN
	default:
		return nil, fmt.Errorf("unsupported storage type %q; choose sqlite or postgresql", cfg.Type)
	}
	var db *sql.DB
	var err error
	if cfg.Type == "postgresql" {
		pg, e := pgx.ParseConfig(dsn)
		if e != nil {
			return nil, errors.New("invalid PostgreSQL connection configuration")
		}
		if pg.ConnectTimeout == 0 {
			pg.ConnectTimeout = 5 * time.Second
		}
		db = stdlib.OpenDB(*pg)
	} else {
		db, err = sql.Open(driver, dsn)
	}
	if err != nil {
		return nil, errors.New("invalid database connection configuration")
	}
	if cfg.Type == "sqlite" {
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(10)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(30 * time.Minute)
	}
	r := &Database{db: db, q: db}
	if err = db.PingContext(ctx); err == nil {
		err = r.migrate(ctx)
	}
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize metadata database: %w", err)
	}
	return r, nil
}

func (d *Database) Close() error { return d.db.Close() }
func (d *Database) Ping(ctx context.Context) error {
	if d.inTransaction {
		var one int
		return d.q.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
	}
	return d.db.PingContext(ctx)
}
func (d *Database) Transaction(ctx context.Context, fn func(Repository) error) error {
	if d.inTransaction {
		return errors.New("nested metadata transaction")
	}
	tx, err := d.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = fn(&Database{db: d.db, q: tx, inTransaction: true}); err != nil {
		return dbError(err)
	}
	return dbError(tx.Commit())
}

// Accounts retain their existing SQL contract. Native group grants are stored
// separately from the removed remote management intents.
func (d *Database) migrate(ctx context.Context) error {
	return d.Transaction(ctx, func(repo Repository) error {
		r := repo.(*Database)
		for _, statement := range []string{
			`CREATE TABLE IF NOT EXISTS platform_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS users (username TEXT PRIMARY KEY, id TEXT NOT NULL UNIQUE, profile TEXT NOT NULL, password_hash TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS sessions (token_hash TEXT PRIMARY KEY, username TEXT NOT NULL REFERENCES users(username), csrf_token TEXT NOT NULL, expires_at BIGINT NOT NULL)`,
			`CREATE INDEX IF NOT EXISTS sessions_expiry ON sessions(expires_at)`,
			`CREATE TABLE IF NOT EXISTS oidc_identities (issuer TEXT NOT NULL, subject TEXT NOT NULL, username TEXT NOT NULL UNIQUE REFERENCES users(username), PRIMARY KEY(issuer,subject))`,
			`CREATE TABLE IF NOT EXISTS oidc_login_attempts (state_hash TEXT PRIMARY KEY, browser_hash TEXT NOT NULL, expires_at BIGINT NOT NULL, data TEXT NOT NULL)`,
			`CREATE INDEX IF NOT EXISTS oidc_login_attempts_expiry ON oidc_login_attempts(expires_at)`,
			`CREATE TABLE IF NOT EXISTS native_agent_groups (id TEXT PRIMARY KEY, version BIGINT NOT NULL, created_at TEXT NOT NULL, spec TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS connector_tokens (id TEXT PRIMARY KEY, cluster_id TEXT NOT NULL, name TEXT NOT NULL, prefix TEXT NOT NULL, token_hash TEXT NOT NULL UNIQUE, created_at BIGINT NOT NULL, revoked_at BIGINT)`,
			`CREATE TABLE IF NOT EXISTS connector_enrollments (cluster_id TEXT PRIMARY KEY, token_hash TEXT NOT NULL, expires_at BIGINT NOT NULL, consumed_at BIGINT)`,
			`CREATE INDEX IF NOT EXISTS connector_tokens_cluster ON connector_tokens(cluster_id)`,
			`CREATE TABLE IF NOT EXISTS connector_operations (id TEXT PRIMARY KEY, cluster_id TEXT NOT NULL, method TEXT NOT NULL, resource TEXT NOT NULL, target TEXT NOT NULL, request_hash TEXT NOT NULL, state TEXT NOT NULL, status INTEGER NOT NULL DEFAULT 0, created_at BIGINT NOT NULL, updated_at BIGINT NOT NULL)`,
			`CREATE INDEX IF NOT EXISTS connector_operations_cluster ON connector_operations(cluster_id,created_at)`,
			`CREATE TABLE IF NOT EXISTS managed_credentials (id TEXT PRIMARY KEY, group_id TEXT NOT NULL, origin TEXT NOT NULL, kind TEXT NOT NULL, key_version INTEGER NOT NULL, nonce TEXT NOT NULL, ciphertext TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS tool_gateway_groups (id TEXT PRIMARY KEY, version BIGINT NOT NULL, data TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS tool_gateway_keys (id TEXT PRIMARY KEY, group_id TEXT NOT NULL REFERENCES tool_gateway_groups(id), token_hash TEXT NOT NULL UNIQUE, version BIGINT NOT NULL, data TEXT NOT NULL)`,
			`CREATE INDEX IF NOT EXISTS tool_gateway_keys_group ON tool_gateway_keys(group_id)`,
			`CREATE TABLE IF NOT EXISTS e2b_bindings (id TEXT PRIMARY KEY, version BIGINT NOT NULL, name TEXT NOT NULL UNIQUE, active_identity TEXT UNIQUE, state TEXT NOT NULL, data TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS e2b_keys (id TEXT PRIMARY KEY, version BIGINT NOT NULL, binding_id TEXT NOT NULL REFERENCES e2b_bindings(id), token_hash TEXT NOT NULL UNIQUE, data TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS e2b_sandboxes (id TEXT PRIMARY KEY, version BIGINT NOT NULL, binding_id TEXT NOT NULL REFERENCES e2b_bindings(id), state TEXT NOT NULL, data TEXT NOT NULL)`,
			`CREATE INDEX IF NOT EXISTS e2b_sandboxes_binding ON e2b_sandboxes(binding_id,state)`,
			`CREATE TABLE IF NOT EXISTS e2b_grants (id TEXT PRIMARY KEY, version BIGINT NOT NULL, binding_id TEXT NOT NULL REFERENCES e2b_bindings(id), data TEXT NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS e2b_operations (id TEXT PRIMARY KEY, version BIGINT NOT NULL, binding_id TEXT NOT NULL REFERENCES e2b_bindings(id), idempotency_hash TEXT, data TEXT NOT NULL, UNIQUE(binding_id,idempotency_hash))`,
		} {
			if _, err := r.q.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		return nil
	})
}

func dbError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		if pg.Code == "23505" {
			return ErrExists
		}
		if pg.Code == "40001" || pg.Code == "40P01" {
			return ErrConflict
		}
	}
	var sq *sqlite.Error
	if errors.As(err, &sq) {
		switch sq.Code() {
		case 1555, 2067:
			return ErrExists
		case 5, 6, 517:
			return ErrConflict
		}
	}
	return err
}

func (d *Database) Identity(ctx context.Context) (string, error) {
	var id string
	err := d.q.QueryRowContext(ctx, `SELECT value FROM platform_settings WHERE key='identity'`).Scan(&id)
	return id, dbError(err)
}
func (d *Database) InitIdentity(ctx context.Context, id string) (string, error) {
	if !api.ValidID(id) {
		return "", errors.New("invalid platform identity")
	}
	_, err := d.q.ExecContext(ctx, `INSERT INTO platform_settings(key,value) VALUES('identity',$1) ON CONFLICT(key) DO NOTHING`, id)
	if err != nil {
		return "", dbError(err)
	}
	return d.Identity(ctx)
}

type scanner interface{ Scan(...any) error }

func scanUser(row scanner) (User, error) {
	var u User
	var profile string
	if err := row.Scan(&profile, &u.PasswordHash); err != nil {
		return u, dbError(err)
	}
	err := json.Unmarshal([]byte(profile), &u.Profile)
	return u, err
}
func (d *Database) User(ctx context.Context, username string) (User, error) {
	return scanUser(d.q.QueryRowContext(ctx, `SELECT profile,password_hash FROM users WHERE username=$1`, username))
}
func (d *Database) UserID(ctx context.Context, id string) (User, error) {
	return scanUser(d.q.QueryRowContext(ctx, `SELECT profile,password_hash FROM users WHERE id=$1`, id))
}
func (d *Database) Users(ctx context.Context) ([]User, error) {
	rows, err := d.q.QueryContext(ctx, `SELECT profile,password_hash FROM users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
func (d *Database) CreateUser(ctx context.Context, u User) error {
	profile, err := json.Marshal(u.Profile)
	if err != nil {
		return err
	}
	_, err = d.q.ExecContext(ctx, `INSERT INTO users(username,id,profile,password_hash) VALUES($1,$2,$3,$4)`, u.Profile.Username, u.Profile.ID, string(profile), u.PasswordHash)
	return dbError(err)
}
func scanSession(row scanner) (Session, error) {
	var s Session
	var expires int64
	if err := row.Scan(&s.Hash, &s.Username, &s.CSRFToken, &expires); err != nil {
		return s, dbError(err)
	}
	s.ExpiresAt = time.Unix(expires, 0).UTC()
	return s, nil
}

// Account mutations run inside Repository.Transaction, including session revocation.
func (d *Database) UpdateUser(ctx context.Context, u User) error {
	profile, err := json.Marshal(u.Profile)
	if err != nil {
		return err
	}
	result, err := d.q.ExecContext(ctx, `UPDATE users SET profile=$1,password_hash=$2 WHERE username=$3 AND id=$4`, string(profile), u.PasswordHash, u.Profile.Username, u.Profile.ID)
	if err != nil {
		return dbError(err)
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}
func (d *Database) DeleteUserSessions(ctx context.Context, username string) error {
	_, err := d.q.ExecContext(ctx, `DELETE FROM sessions WHERE username=$1`, username)
	return dbError(err)
}
func (d *Database) Session(ctx context.Context, hash string) (Session, error) {
	return scanSession(d.q.QueryRowContext(ctx, `SELECT token_hash,username,csrf_token,expires_at FROM sessions WHERE token_hash=$1`, hash))
}
func (d *Database) Sessions(ctx context.Context) ([]Session, error) {
	rows, err := d.q.QueryContext(ctx, `SELECT token_hash,username,csrf_token,expires_at FROM sessions ORDER BY token_hash`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
func (d *Database) CreateSession(ctx context.Context, s Session) error {
	_, err := d.q.ExecContext(ctx, `INSERT INTO sessions(token_hash,username,csrf_token,expires_at) VALUES($1,$2,$3,$4)`, s.Hash, s.Username, s.CSRFToken, s.ExpiresAt.Unix())
	return dbError(err)
}
func (d *Database) DeleteSession(ctx context.Context, hash string) error {
	_, err := d.q.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=$1`, hash)
	return err
}
func (d *Database) CollectSessions(ctx context.Context, now time.Time) error {
	_, err := d.q.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= $1`, now.Unix())
	return err
}

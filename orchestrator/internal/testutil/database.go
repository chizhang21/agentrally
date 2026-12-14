// Package testutil contains isolated SQL fixtures shared by integration tests.
package testutil

import (
	"agentrally/orchestrator/internal/metadata"
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentrally/api"
)

func Database(t testing.TB) *metadata.Database { db, _ := DatabaseConfig(t); return db }
func DatabaseConfig(t testing.TB) (*metadata.Database, metadata.Config) {
	t.Helper()
	return openDatabase(t, os.Getenv("AGENTRALLY_E2B_TEST_POSTGRES_DSN"))
}

// ManagementDatabase isolates each test in a new SQLite file or PostgreSQL schema.
func ManagementDatabase(t testing.TB) *metadata.Database {
	t.Helper()
	db, _ := openDatabase(t, os.Getenv("AGENTRALLY_AUTH_TEST_POSTGRES_DSN"))
	return db
}

func openDatabase(t testing.TB, dsn string) (*metadata.Database, metadata.Config) {
	t.Helper()
	ctx := context.Background()
	cfg := metadata.Config{Type: "sqlite", SQLitePath: filepath.Join(t.TempDir(), "metadata.db")}
	if dsn != "" {
		id, err := api.NewID()
		if err != nil {
			t.Fatal(err)
		}
		schema := "ar_test_" + strings.ReplaceAll(id, "-", "")
		admin, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = admin.ExecContext(ctx, `CREATE SCHEMA `+schema); err != nil {
			admin.Close()
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = admin.ExecContext(context.Background(), `DROP SCHEMA `+schema+` CASCADE`)
			_ = admin.Close()
		})
		u, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		cfg = metadata.Config{Type: "postgresql", PostgreSQLDSN: u.String()}
	}
	db, err := metadata.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, cfg
}

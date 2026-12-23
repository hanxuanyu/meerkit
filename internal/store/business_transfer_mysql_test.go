package store

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	mysqlDriver "github.com/go-sql-driver/mysql"
	"meerkit/internal/core"
)

// This opt-in integration test creates and drops only a uniquely named schema.
// The supplied DSN must allow CREATE DATABASE and DROP DATABASE. Its configured
// database is never modified.
func TestBusinessBackupMySQLRoundTrip(t *testing.T) {
	dsn := os.Getenv("MEERKIT_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("set MEERKIT_TEST_MYSQL_DSN to test SQLite/MySQL round trips")
	}
	config, err := mysqlDriver.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.DBName = ""
	admin, err := sql.Open("mysql", config.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	schema := "meerkit_backup_test_" + strings.ReplaceAll(core.NewID(), "-", "")
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE `"+schema+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(cleanup, "DROP DATABASE `"+schema+"`"); err != nil {
			t.Errorf("remove temporary test schema: %v", err)
		}
	}()
	config.DBName = schema
	target, err := Open(ctx, Options{Type: DatabaseMySQL, DSN: config.FormatDSN(), AutoMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	source, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	exerciseBusinessBackup(t, source, target)
	// Verify the reverse direction against a separate, initialized SQLite store.
	snapshot, err := target.ExportBusinessData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	reverse, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer reverse.Close()
	ensureRuntimeRows(t, reverse)
	if _, err := reverse.ImportConfiguration(ctx, snapshotImport(t, snapshot)); err != nil {
		t.Fatal(err)
	}
	restored, err := reverse.ExportBusinessData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertSameBusinessSnapshot(t, snapshot, restored)
}

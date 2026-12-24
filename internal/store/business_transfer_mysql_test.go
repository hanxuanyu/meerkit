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
	config.ClientFoundRows = false
	target, err := Open(ctx, Options{Type: DatabaseMySQL, DSN: config.FormatDSN(), AutoMigrate: true})
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	if err := target.CreateAPIToken(ctx, APIToken{ID: "mysql-before-import", Name: "Before import", Type: "api", TokenHash: "mysql-before-hash", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("API token schema missing from fresh MySQL initialization: %v", err)
	}
	source, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	exerciseBusinessBackup(t, source, target)
	if _, err := target.GetAPIToken(ctx, "mysql-before-import"); err != nil {
		t.Fatal("MySQL restore lost an instance API token", err)
	}
	if err := target.CreateAPIToken(ctx, APIToken{ID: "mysql-after-import", Name: "After import", Type: "api", TokenHash: "mysql-after-hash", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal("MySQL API token creation failed after restore", err)
	}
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
	// Exercise a repeated, unchanged status state using MySQL's default
	// changed-row reporting, along with missing-item transaction rollback.
	exerciseStatusBoardItemAndNotificationEventPersistence(t, target)
}

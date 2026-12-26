package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSchemaMigrationsKeepTokenSchemaInV1(t *testing.T) {
	database, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	migrations := database.schemaMigrations()
	if len(migrations) != 4 || migrations[0].version != 1 || migrations[1].version != 2 || migrations[2].version != 3 || migrations[3].version != 4 {
		t.Fatalf("expected v1 through v4 migrations, got %+v", migrations)
	}
	if migrations[0].name != "initial cross-database schema" {
		t.Fatalf("unexpected initial migration name: %q", migrations[0].name)
	}

	count, err := database.orm.NewSelect().Model((*apiTokenModel)(nil)).Count(context.Background())
	if err != nil {
		t.Fatalf("api_tokens table is not available from v1 schema: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected empty api_tokens table, got %d rows", count)
	}
}

func TestStatusGroupOrderMigration(t *testing.T) {
	ctx := context.Background()
	db, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		"ALTER TABLE monitors DROP COLUMN status_board_order",
		"DELETE FROM meerkit_schema_migrations WHERE version=4",
	} {
		if _, err := db.db.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.addStatusBoardGroupOrder(ctx); err != nil {
		t.Fatal(err)
	}
	var value string
	if err := db.db.QueryRowContext(ctx, "SELECT dflt_value FROM pragma_table_info('monitors') WHERE name='status_board_order'").Scan(&value); err != nil || value != "0" {
		t.Fatalf("default %q %v", value, err)
	}
}

func TestAPITokenInitializationIsIdempotent(t *testing.T) {
	ctx := context.Background()
	database, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	token := APIToken{ID: "initialized-token", Name: "After initialization", Type: "api", TokenHash: "hash", CreatedAt: time.Now().UTC()}
	if err := database.CreateAPIToken(ctx, token); err != nil {
		t.Fatal(err)
	}
	if err := database.createInitialSchema(ctx); err != nil {
		t.Fatal("initial schema creation must be idempotent", err)
	}
	if _, err := database.GetAPIToken(ctx, token.ID); err != nil {
		t.Fatal("existing token was lost", err)
	}
	for _, name := range []string{"idx_api_tokens_name", "idx_api_tokens_type", "idx_api_tokens_expires", "idx_api_tokens_revoked"} {
		if exists, err := database.indexExists(ctx, name); err != nil || !exists {
			t.Fatalf("index %s missing: %v", name, err)
		}
	}
}

func TestStartupDetectsMissingAPITokenTable(t *testing.T) {
	dir := t.TempDir()
	database, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.db.Exec(`DROP TABLE api_tokens`); err != nil {
		database.Close()
		t.Fatal(err)
	}
	database.Close()
	for _, autoMigrate := range []bool{false, true} {
		db, err := Open(context.Background(), Options{DataDir: dir, AutoMigrate: autoMigrate})
		if err == nil {
			db.Close()
			t.Fatal("expected missing token table to fail startup")
		}
		if !strings.Contains(err.Error(), "API token schema is unavailable") {
			t.Fatal(err)
		}
	}
}

func TestStatusVisualizationUpgradesExistingSchema(t *testing.T) {
	database, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	ctx := context.Background()
	if _, err := database.db.ExecContext(ctx, `ALTER TABLE status_board_items DROP COLUMN visualization_json`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.db.ExecContext(ctx, `DELETE FROM meerkit_schema_migrations WHERE version=2`); err != nil {
		t.Fatal(err)
	}
	if err := database.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := database.addStatusVisualization(ctx); err != nil {
		t.Fatal("migration must be idempotent", err)
	}
	var value string
	if err := database.db.QueryRowContext(ctx, `SELECT dflt_value FROM pragma_table_info('status_board_items') WHERE name='visualization_json'`).Scan(&value); err != nil || value != "'{}'" {
		t.Fatalf("default %q %v", value, err)
	}
}

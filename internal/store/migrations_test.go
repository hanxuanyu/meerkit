package store

import (
	"context"
	"testing"
)

func TestSchemaMigrationsKeepTokenSchemaInV1(t *testing.T) {
	database, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	migrations := database.schemaMigrations()
	if len(migrations) != 2 || migrations[0].version != 1 || migrations[1].version != 2 {
		t.Fatalf("expected v1 and v2 migrations, got %+v", migrations)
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

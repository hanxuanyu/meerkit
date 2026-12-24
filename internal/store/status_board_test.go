package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"meerkit/internal/core"
)

func TestUnchangedUpdateAcceptsExistingRow(t *testing.T) {
	ctx := context.Background()
	database, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	now := time.Now().UTC()
	monitor := transferTestMonitor("unchanged-monitor", "Unchanged", core.BuiltInNotificationChannelID, now)
	if err := database.CreateMonitor(ctx, monitor); err != nil {
		t.Fatal(err)
	}
	item := core.StatusBoardItem{ID: "unchanged-item", MonitorID: monitor.ID, RuntimeState: core.StatusItemRuntimeState{Rules: map[string]core.TrendRuleState{}}, CreatedAt: now, UpdatedAt: now}
	if err := database.CreateStatusBoardItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	tx, err := database.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for table, id := range map[string]string{"monitors": monitor.ID, "status_board_items": item.ID} {
		// Emulate MySQL's zero changed rows for an UPDATE of identical values.
		if err := database.requireUpdatedRow(ctx, tx, driver.RowsAffected(0), table, id); err != nil {
			t.Errorf("unchanged %s update rejected: %v", table, err)
		}
		if err := database.requireUpdatedRow(ctx, tx, driver.RowsAffected(0), table, "missing"); err == nil {
			t.Errorf("missing %s row accepted", table)
		}
	}
}

func TestStatusBoardItemAndNotificationEventPersistence(t *testing.T) {
	for _, changedRows := range []bool{false, true} {
		name := "matched rows"
		if changedRows {
			name = "zero changed rows"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			database, err := OpenStore(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			if changedRows {
				options, err := normalizeOptions(Options{DataDir: dir})
				if err != nil {
					t.Fatal(err)
				}
				wrapped := sql.OpenDB(zeroChangedRowsConnector{database.db.Driver(), options.DSN})
				defer wrapped.Close()
				// ORM reads and writes still use the original connection pool. The
				// execution transaction uses a driver that reports zero changed rows.
				database.db = wrapped
			}
			exerciseStatusBoardItemAndNotificationEventPersistence(t, database)
		})
	}
}

type zeroChangedRowsConnector struct {
	driver driver.Driver
	dsn    string
}

func (c zeroChangedRowsConnector) Connect(context.Context) (driver.Conn, error) {
	connection, err := c.driver.Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return zeroChangedRowsConnection{connection}, nil
}

func (c zeroChangedRowsConnector) Driver() driver.Driver { return c.driver }

type zeroChangedRowsConnection struct{ driver.Conn }

func (c zeroChangedRowsConnection) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	result, err := c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
	if err == nil && strings.HasPrefix(query, "UPDATE ") {
		return driver.RowsAffected(0), nil
	}
	return result, err
}

func exerciseStatusBoardItemAndNotificationEventPersistence(t *testing.T, database *Store) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	monitor := core.Monitor{ID: "monitor", Name: "API", ModuleType: "http", ModuleVersion: "1", Schedules: []string{"@hourly"}, Enabled: true, ModuleConfig: json.RawMessage(`{}`), ConditionConfig: json.RawMessage(`{"rules":[]}`), RuntimeState: json.RawMessage(`{}`), CreatedAt: now, UpdatedAt: now}
	if err := database.CreateMonitor(ctx, monitor); err != nil {
		t.Fatal(err)
	}
	item := core.StatusBoardItem{ID: "item", Name: "Latency", MonitorID: monitor.ID, Enabled: true, Source: core.StatusItemSource{Kind: core.StatusSourceResultField, ResultSet: "response", Field: "duration", ValueType: core.StatusValueNumber}, HistoryLimit: 60, SortOrder: 4, GridWidth: 8, RuntimeState: core.StatusItemRuntimeState{EvaluationStartedAt: now, Rules: map[string]core.TrendRuleState{}}, CreatedAt: now, UpdatedAt: now}
	if err := database.CreateStatusBoardItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	loaded, err := database.GetStatusBoardItem(ctx, item.ID)
	if err != nil || loaded.Source.Field != "duration" || loaded.HistoryLimit != 60 || loaded.SortOrder != 4 || loaded.GridWidth != 8 {
		t.Fatalf("loaded=%#v err=%v", loaded, err)
	}
	record := core.MonitorRecord{ID: "record", MonitorID: monitor.ID, ModuleType: "http", ModuleVersion: "1", StartedAt: now, FinishedAt: now, Success: true, ResultSchemaVersion: "1", Result: map[string]any{}, ResultHash: "hash", ConditionState: "false", EventType: "none", NotificationEvents: []core.RecordNotificationEvent{{ID: "event", Source: "status_trend", EventType: "trend_triggered", Deliveries: map[string]core.NotificationDelivery{"channel": {Status: "pending"}}}}}
	state := core.RuntimeState{LastRecordID: record.ID}
	itemState := loaded.RuntimeState
	itemState.Rules["rule"] = core.TrendRuleState{Active: true, LastRecordID: record.ID}
	if err := database.CommitMonitorExecution(ctx, record, monitor.ID, state, map[string]core.StatusItemRuntimeState{item.ID: itemState}); err != nil {
		t.Fatal(err)
	}
	var eventMetadata string
	if err := database.db.QueryRowContext(ctx, `SELECT notification_events_json FROM monitor_records WHERE id=?`, record.ID).Scan(&eventMetadata); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(eventMetadata, "pending") || strings.Contains(eventMetadata, "deliveries") {
		t.Fatalf("record JSON contains delivery state: %s", eventMetadata)
	}
	stored, err := database.GetRecord(ctx, monitor.ID, record.ID)
	if err != nil || len(stored.NotificationEvents) != 1 || stored.NotificationEvents[0].Deliveries["channel"].Status != "pending" {
		t.Fatalf("stored=%#v err=%v", stored, err)
	}
	stored.NotificationEvents[0].Deliveries["channel"] = core.NotificationDelivery{Status: "sent", Attempts: 1}
	if err := database.UpdateRecordNotificationEvents(ctx, record.ID, stored.NotificationEvents); err != nil {
		t.Fatal(err)
	}
	stored, _ = database.GetRecord(ctx, monitor.ID, record.ID)
	if stored.NotificationEvents[0].Deliveries["channel"].Status != "sent" {
		t.Fatalf("events=%#v", stored.NotificationEvents)
	}
	unchangedRecord := record
	unchangedRecord.ID = "unchanged-record"
	unchangedRecord.NotificationEvents = nil
	state.LastRecordID = unchangedRecord.ID
	if err := database.CommitMonitorExecution(ctx, unchangedRecord, monitor.ID, state, map[string]core.StatusItemRuntimeState{item.ID: itemState}); err != nil {
		t.Fatal("unchanged status state must not roll back an observation", err)
	}
	if _, err := database.GetRecord(ctx, monitor.ID, unchangedRecord.ID); err != nil {
		t.Fatal("unchanged status state lost the observation", err)
	}
	rollbackRecord := record
	rollbackRecord.ID = "rollback-record"
	if err := database.CommitMonitorExecution(ctx, rollbackRecord, monitor.ID, state, map[string]core.StatusItemRuntimeState{"missing-item": itemState}); err == nil {
		t.Fatal("expected missing status item to roll back execution")
	}
	if _, err := database.GetRecord(ctx, monitor.ID, rollbackRecord.ID); err == nil {
		t.Fatal("record remained after transaction rollback")
	}
}

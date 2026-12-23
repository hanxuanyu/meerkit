package store

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"meerkit/internal/core"
)

func TestStatusBoardTimeHistory(t *testing.T) {
	database, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	monitor := core.Monitor{ID: "history-monitor", Name: "history", ModuleType: "test", ModuleConfig: json.RawMessage(`{}`), ConditionConfig: json.RawMessage(`{}`), RuntimeState: json.RawMessage(`{}`), CreatedAt: now, UpdatedAt: now}
	if err := database.CreateMonitor(ctx, monitor); err != nil {
		t.Fatal(err)
	}
	for index := 0; index < 220; index++ {
		at := now.Add(time.Duration(index-219) * time.Minute)
		record := core.MonitorRecord{ID: fmt.Sprintf("history-%03d", index), MonitorID: monitor.ID, StartedAt: at, FinishedAt: at, Result: map[string]any{"value": index}}
		if err := database.CommitMonitorExecution(ctx, record, monitor.ID, core.RuntimeState{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name          string
		from, to      time.Time
		points, total int
		sampled       bool
	}{
		{"dense", now.Add(-219 * time.Minute), now, 20, 220, true},
		{"exact", now.Add(-10 * time.Minute), now, 20, 11, false},
		{"old interval", now.Add(-200 * time.Minute), now.Add(-180 * time.Minute), 20, 21, true},
		{"empty", now.Add(-10 * time.Hour), now.Add(-9 * time.Hour), 20, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			records, total, err := database.ListStatusBoardHistory(ctx, monitor.ID, tc.from, tc.to, tc.points)
			if err != nil || total != tc.total || len(records) > tc.points {
				t.Fatalf("%d records total=%d %v", len(records), total, err)
			}
			if !tc.sampled && len(records) != tc.total {
				t.Fatal(len(records))
			}
			for index, record := range records {
				if record.StartedAt.Before(tc.from) || record.StartedAt.After(tc.to) {
					t.Fatal(record)
				}
				if index > 0 && record.StartedAt.Before(records[index-1].StartedAt) {
					t.Fatal("unsorted")
				}
			}
			if len(records) > 0 && (!records[0].StartedAt.Equal(tc.from) || !records[len(records)-1].StartedAt.Equal(tc.to)) {
				t.Fatal("endpoints missing", records[0], records[len(records)-1])
			}
		})
	}
	if _, _, err := database.ListStatusBoardHistory(ctx, monitor.ID, now, now, 500); err == nil {
		t.Fatal("invalid interval accepted")
	}
}

func TestVisualizationPersistenceAndImport(t *testing.T) {
	database, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	monitor := core.Monitor{ID: "monitor-chart", Name: "chart", ModuleType: "test", ModuleConfig: json.RawMessage(`{}`), ConditionConfig: json.RawMessage(`{}`), RuntimeState: json.RawMessage(`{}`), CreatedAt: now, UpdatedAt: now}
	if err := database.CreateMonitor(ctx, monitor); err != nil {
		t.Fatal(err)
	}
	item := core.StatusBoardItem{ID: "chart", Name: "chart", MonitorID: monitor.ID, HistoryLimit: 60, Visualization: core.StatusVisualization{Type: "scatter"}, CreatedAt: now, UpdatedAt: now}
	if err := database.CreateStatusBoardItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	loaded, err := database.GetStatusBoardItem(ctx, item.ID)
	if err != nil || loaded.Visualization.Type != "scatter" {
		t.Fatalf("%+v %v", loaded, err)
	}
	item.Visualization.Type = "area"
	if err := database.UpdateStatusBoardItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	tx, err := database.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	item.Visualization.Type = "line"
	if err := upsertStatusBoardItemTx(ctx, tx, item); err != nil {
		t.Fatal(err)
	}
	item.ID = "imported"
	if err := upsertStatusBoardItemTx(ctx, tx, item); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"chart", "imported"} {
		loaded, err := database.GetStatusBoardItem(ctx, id)
		if err != nil || loaded.Visualization.Type != "line" {
			t.Fatalf("%+v %v", loaded, err)
		}
	}
}

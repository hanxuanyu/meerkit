package statusboard

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"meerkit/internal/core"
	"meerkit/internal/monitor"
	"meerkit/internal/store"
)

type historyRepository struct {
	*store.Store
	calls       map[string]int
	latestCalls []string
}

func (s *historyRepository) LatestStatusBoardRecord(ctx context.Context, id string) (*core.MonitorRecord, error) {
	s.latestCalls = append(s.latestCalls, id)
	return s.Store.LatestStatusBoardRecord(ctx, id)
}

func (s *historyRepository) ListStatusBoardHistory(ctx context.Context, id string, from, to time.Time, points int) ([]core.MonitorRecord, int, error) {
	s.calls[id]++
	return s.Store.ListStatusBoardHistory(ctx, id, from, to, points)
}

func TestTimeSnapshotCachesHistoryAndScopesPublicQueries(t *testing.T) {
	ctx := context.Background()
	database, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	registry := monitor.NewRegistry()
	registry.Register(statusTestModule{})
	repo := &historyRepository{Store: database, calls: map[string]int{}}
	service := NewService(repo, registry, NewHub())
	now := time.Now().UTC().Truncate(time.Second)
	for _, id := range []string{"allowed", "excluded"} {
		value := core.Monitor{ID: id, Name: id, ModuleType: "status-test", ModuleVersion: "1", ModuleConfig: json.RawMessage(`{}`), ConditionConfig: json.RawMessage(`{}`), RuntimeState: json.RawMessage(`{}`), CreatedAt: now, UpdatedAt: now}
		if err := database.CreateMonitor(ctx, value); err != nil {
			t.Fatal(err)
		}
		for _, suffix := range []string{"a", "b"} {
			item := core.StatusBoardItem{ID: id + suffix, Name: suffix, MonitorID: id, Enabled: true, HistoryLimit: 20, Source: core.StatusItemSource{Kind: core.StatusSourceResultField, ResultSet: "response", Field: "duration", ValueType: core.StatusValueNumber}, Visualization: core.StatusVisualization{Type: "line"}, Thresholds: []core.StatusThreshold{{Level: "success", Label: "正常"}}, CreatedAt: now, UpdatedAt: now}
			if suffix == "b" {
				item.HistoryLimit = 60
				item.SortOrder = 1
			}
			if err := service.NormalizeAndValidate(ctx, &item, true); err != nil {
				t.Fatal(err)
			}
			if err := database.CreateStatusBoardItem(ctx, item); err != nil {
				t.Fatal(err)
			}
		}
		for index := 0; index < 80; index++ {
			at := now.Add(time.Duration(index-79) * time.Minute)
			record := core.MonitorRecord{ID: fmt.Sprintf("%s-%03d", id, index), MonitorID: id, StartedAt: at, FinishedAt: at, Result: map[string]any{"response": map[string]any{"duration": float64(index)}}}
			if err := database.CommitMonitorExecution(ctx, record, id, core.RuntimeState{}, nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	window := &core.StatusBoardWindow{From: now.Add(-time.Hour), To: now, MaxPoints: 20}
	snapshot, err := service.SnapshotWindow(ctx, window, &core.StatusBoardShare{MonitorIDs: []string{"allowed"}})
	if err != nil || len(snapshot.Groups) != 1 || len(snapshot.Groups[0].Items) != 2 || repo.calls["allowed"] != 1 || repo.calls["excluded"] != 0 {
		t.Fatalf("%+v calls=%v %v", snapshot, repo.calls, err)
	}
	for _, item := range snapshot.Groups[0].Items {
		if item.SampleCount != 61 || !item.Sampled || len(item.Samples) > 20 || item.Current == nil || *item.Current.Numeric != 79 {
			t.Fatal(item)
		}
	}
	recent, err := service.Snapshot(ctx)
	if err != nil || len(recent.Groups) != 2 || len(recent.Groups[0].Items[0].Samples) != 20 || recent.Window != nil {
		t.Fatalf("%+v %v", recent, err)
	}
	scoped, err := service.SnapshotWindow(ctx, window, &core.StatusBoardShare{ItemIDs: []string{"excludedb"}})
	if err != nil || len(scoped.Groups) != 1 || len(scoped.Groups[0].Items) != 1 || scoped.Groups[0].Items[0].ID != "excludedb" {
		t.Fatalf("%+v %v", scoped, err)
	}
	share := &core.StatusBoardShare{MonitorIDs: []string{"allowed"}}
	latest, err := service.LatestSnapshot(ctx, share, "")
	if err != nil || len(latest.Groups) != 1 || len(latest.Groups[0].Items) != 2 || len(repo.latestCalls) != 1 || repo.latestCalls[0] != "allowed" {
		t.Fatalf("latest calls=%v snapshot=%+v err=%v", repo.latestCalls, latest, err)
	}
	for _, item := range latest.Groups[0].Items {
		if len(item.Samples) != 1 || item.Current == nil || item.Current.RecordID != "allowed-079" {
			t.Fatal(item)
		}
	}
	hidden, err := service.LatestSnapshot(ctx, share, "excludedb")
	if err != nil || len(hidden.Groups) != 0 || len(repo.latestCalls) != 1 {
		t.Fatalf("out-of-scope query: %v %+v %v", repo.latestCalls, hidden, err)
	}
}

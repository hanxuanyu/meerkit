package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"meerkit/internal/core"
	"meerkit/internal/monitor"
	"meerkit/internal/runtimeconfig"
	"meerkit/internal/statusboard"
	"meerkit/internal/store"
)

func TestStatusBoardLatestView(t *testing.T) {
	ctx := t.Context()
	db, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	registry := monitor.NewRegistry()
	registry.Register(apiTestModule{})
	server := &APIServer{store: db, statusBoard: statusboard.NewService(db, registry, nil)}
	now := time.Date(2026, 12, 26, 16, 50, 0, 452832000, time.FixedZone("UTC+8", 8*60*60))
	m := core.Monitor{ID: "account", Name: "Account", ModuleType: "test", ModuleVersion: "1", ModuleConfig: json.RawMessage(`{"secret":"private-config"}`), ConditionConfig: json.RawMessage(`{}`), RuntimeState: json.RawMessage(`{}`), CreatedAt: now, UpdatedAt: now}
	if err := db.CreateMonitor(ctx, m); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"followers_count", "hidden", "overlay", "status", "nickname"} {
		item := core.StatusBoardItem{ID: id, Name: id, MonitorID: m.ID, Enabled: true, HistoryLimit: 60, SortOrder: i, CreatedAt: now, UpdatedAt: now,
			Source:     core.StatusItemSource{Kind: core.StatusSourceResultField, ResultSet: "profile", Field: id, ValueType: core.StatusValueNumber},
			Thresholds: []core.StatusThreshold{{Level: "success", Label: "OK"}}}
		switch id {
		case "overlay":
			item.Visualization.Type = "overlay"
		case "status":
			item.Source = core.StatusItemSource{Kind: core.StatusSourceConditionOverall, ValueType: core.StatusValueBoolean}
		case "nickname":
			item.Source.ValueType = core.StatusValueText
		}
		if err := db.CreateStatusBoardItem(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	share := core.StatusBoardShare{ID: "share", Token: strings.Repeat("a", 43), Name: "Public", ItemIDs: []string{"followers_count", "overlay", "status", "nickname"}, Active: true, CreatedAt: now}
	if err := db.CreateStatusBoardShare(ctx, share); err != nil {
		t.Fatal(err)
	}
	get := func(public bool, query string, want int) string {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		path, handler := "/api/v1/status-board", server.getStatusBoard
		if public {
			path, handler = "/api/v1/public/status-board/"+share.Token, server.getPublicStatusBoardShare
			c.Params = gin.Params{{Key: "token", Value: share.Token}}
		}
		c.Request = httptest.NewRequest(http.MethodGet, path+"?"+query, nil)
		handler(c)
		if w.Code != want || (public && want == 200 && w.Header().Get("Cache-Control") != "no-store") {
			t.Fatalf("%s: %d %s", query, w.Code, w.Body)
		}
		return strings.TrimSpace(w.Body.String())
	}
	const single = "view=latest&item_id=followers_count"
	empty := get(true, single, 200)
	if !strings.Contains(empty, `"value":null`) || strings.Contains(empty, "started_at") {
		t.Fatal(empty)
	}
	for _, id := range []string{"hidden", "overlay", "missing"} {
		if got := get(true, "view=latest&item_id="+id, 200); got != `{"items":[]}` {
			t.Fatal(got)
		}
	}
	commit := func(id string, at time.Time, success bool, profile map[string]any) {
		t.Helper()
		record := core.MonitorRecord{ID: id, MonitorID: m.ID, StartedAt: at, FinishedAt: at.Add(5 * time.Second), Success: success, ConditionState: "false", Result: map[string]any{"profile": profile}}
		if err := db.CommitMonitorExecution(ctx, record, m.ID, core.RuntimeState{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	commit("old", now.Add(-time.Minute), true, map[string]any{"followers_count": 56789})
	commit("new", now, true, map[string]any{"followers_count": 12300, "followers_approximate": true, "nickname": "Demo", "hidden": 123456})
	body := get(true, "view=latest", 200)
	for _, unwanted := range []string{"samples", "groups", "private-config", "hidden", "123456", "overlay", "56789", "thresholds", "visualization"} {
		if strings.Contains(body, unwanted) {
			t.Fatalf("unexpected %s: %s", unwanted, body)
		}
	}
	var values latestStatusBoardResponse
	if err := json.Unmarshal([]byte(body), &values); err != nil || len(values.Items) != 3 {
		t.Fatalf("%v %s", err, body)
	}
	first := values.Items[0]
	if first.Value != float64(12300) || first.Display != "≈ 12300" || !first.Approximate || first.StartedAt == nil || !first.StartedAt.Equal(now) || first.MonitorID != m.ID || values.Items[1].Value != false || values.Items[2].Value != "Demo" {
		t.Fatal(body)
	}
	t.Run("execution start in requested timezone", func(t *testing.T) {
		manager, err := runtimeconfig.New(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		server.runtime = manager
		if _, err := manager.UpdatePath(ctx, "scheduler", "scheduler.timezone", json.RawMessage(`"Asia/Shanghai"`), manager.Version("scheduler")); err != nil {
			t.Fatal(err)
		}
		for _, public := range []bool{false, true} {
			for suffix, want := range map[string]string{
				"":                           "2026-12-26T08:50:00.452832Z",
				"&timezone=UTC":              "2026-12-26T08:50:00.452832Z",
				"&timezone=scheduler":        "2026-12-26T16:50:00.452832+08:00",
				"&timezone=Asia%2FShanghai":  "2026-12-26T16:50:00.452832+08:00",
				"&timezone=America/New_York": "2026-12-26T03:50:00.452832-05:00",
			} {
				result := get(public, single+suffix, 200)
				if !strings.Contains(result, `"started_at":"`+want+`"`) {
					t.Fatalf("public=%v %s: %s", public, suffix, result)
				}
			}
			for _, zone := range []string{"", "Unknown/Zone", "UTC&timezone=Asia/Shanghai"} {
				if got := get(public, single+"&timezone="+zone, 400); !strings.Contains(got, "invalid_timezone") {
					t.Fatal(got)
				}
			}
		}
	})
	if got := get(false, "view=latest&item_id=hidden", 200); !strings.Contains(got, `"value":123456`) || strings.Contains(got, "followers_count") {
		t.Fatal(got)
	}
	if got := get(true, "", 200); !strings.Contains(got, `"samples"`) || !strings.Contains(got, "56789") {
		t.Fatal(got)
	}
	commit("zero", now.Add(time.Minute), true, map[string]any{"followers_count": 0})
	if got := get(true, single, 200); !strings.Contains(got, `"value":0`) {
		t.Fatal(got)
	}
	commit("failed", now.Add(2*time.Minute), false, nil)
	if got := get(true, single, 200); !strings.Contains(got, `"value":null`) || !strings.Contains(got, `"level":"unknown"`) || !strings.Contains(got, "started_at") {
		t.Fatal(got)
	}
	for _, query := range []string{"view=latest&range=1h", "view=latest&from=x", "view=latest&to=x", "view=latest&max_points=1", "view=latest&item_id=", single + "&item_id=other", "item_id=hidden", "view=invalid"} {
		get(true, query, 400)
	}
	if err := db.SetStatusBoardShareActive(ctx, share.ID, false); err != nil {
		t.Fatal(err)
	}
	get(true, single, 404)
}

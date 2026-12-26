package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"meerkit/internal/core"
	"meerkit/internal/monitor"
	"meerkit/internal/statusboard"
	"meerkit/internal/store"
)

func TestOverlayCardPersistenceScopeAndOrder(t *testing.T) {
	ctx := context.Background()
	db, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	registry := monitor.NewRegistry()
	registry.Register(apiTestModule{})
	service := statusboard.NewService(db, registry, statusboard.NewHub())
	server := &APIServer{store: db, modules: registry, statusBoard: service}
	now := time.Now().UTC()
	for _, id := range []string{"main", "other"} {
		m := core.Monitor{ID: id, Name: id, ModuleType: "test", ModuleVersion: "1", ModuleConfig: json.RawMessage(`{}`), ConditionConfig: json.RawMessage(`{}`), RuntimeState: json.RawMessage(`{}`), CreatedAt: now, UpdatedAt: now}
		if err := db.CreateMonitor(ctx, m); err != nil {
			t.Fatal(err)
		}
		item := core.StatusBoardItem{ID: id + "-source", Name: id, MonitorID: id, HistoryLimit: 60, Source: core.StatusItemSource{Kind: core.StatusSourceResultField, ValueType: core.StatusValueNumber}, Visualization: core.StatusVisualization{Type: "line"}, CreatedAt: now, UpdatedAt: now}
		if err := db.CreateStatusBoardItem(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	request := func(method, body string, handler gin.HandlerFunc, status int) []byte {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(method, "/", strings.NewReader(body))
		handler(c)
		c.Writer.WriteHeaderNow()
		if w.Code != status {
			t.Fatalf("got %d: %s", w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	payload := `{"name":"combo","monitor_id":"main","source":{"kind":"overlay"},"grid_width":9,"visualization":{"type":"overlay","normalized":true,"series":[{"id":"main-source","type":"bar"},{"id":"other-source","type":"area"}]}}`
	for _, bad := range []string{strings.Replace(payload, "other-source", "main-source", 1), strings.Replace(payload, "other-source", "absent", 1), strings.Replace(payload, "area", "stat", 1)} {
		request(http.MethodPost, bad, server.createStatusBoardItem, http.StatusBadRequest)
	}
	var card core.StatusBoardItem
	if err := json.Unmarshal(request(http.MethodPost, payload, server.createStatusBoardItem, http.StatusCreated), &card); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, strings.Replace(payload, "other-source", card.ID, 1), server.createStatusBoardItem, http.StatusBadRequest)
	order := `{"monitor_id":"main","item_ids":["` + card.ID + `","main-source"]}`
	request(http.MethodPut, order, server.reorderStatusBoardItems, http.StatusNoContent)
	request(http.MethodPut, `{"monitor_id":"main","item_ids":["main-source","other-source"]}`, server.reorderStatusBoardItems, http.StatusConflict)
	snapshot, err := service.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := snapshot.Groups[0].Items[0]
	if got.ID != card.ID || got.GridWidth != 9 || got.SortOrder != 0 || !got.Visualization.Normalized || len(got.Visualization.Series) != 2 || got.Visualization.Series[1].Type != "area" || got.Current != nil || len(got.Samples) != 0 || snapshot.Groups[0].Items[1].SortOrder != 1 {
		t.Fatalf("bad layout or overlay %+v", snapshot)
	}
	evaluation, err := service.EvaluateExecution(ctx, snapshot.Groups[0].Monitor, core.MonitorRecord{StartedAt: now})
	if err != nil || len(evaluation.ItemStates) != 0 {
		t.Fatalf("unexpected overlay evaluation: %+v %v", evaluation, err)
	}
	scope := core.StatusBoardShare{MonitorIDs: []string{"main"}}
	public := filterPublicStatusBoardSnapshot(snapshot, scope)
	encoded, err := json.Marshal(public)
	if err != nil || strings.Contains(string(encoded), "other-source") || len(public.Groups[0].Items[0].Visualization.Series) != 1 {
		t.Fatalf("wrong share scope: %s %v", encoded, err)
	}
	scope.ItemIDs = []string{"other-source"}
	if len(filterPublicStatusBoardSnapshot(snapshot, scope).Groups[0].Items[0].Visualization.Series) != 2 {
		t.Fatal("missing shared source")
	}
	request(http.MethodPut, `{"monitor_ids":["other","main"]}`, server.reorderStatusBoardGroups, http.StatusNoContent)
	request(http.MethodPut, `{"monitor_ids":[]}`, server.reorderStatusBoardGroups, http.StatusBadRequest)
	for _, invalid := range []string{`["main"]`, `["main","main"]`, `["main","missing"]`} {
		request(http.MethodPut, `{"monitor_ids":`+invalid+`}`, server.reorderStatusBoardGroups, http.StatusConflict)
	}
	// Simulate a concurrent configuration edit using the pre-reorder monitor.
	if err := db.UpdateMonitor(ctx, snapshot.Groups[0].Monitor); err != nil {
		t.Fatal(err)
	}
	reloaded, err := service.Snapshot(ctx)
	if err != nil || len(reloaded.Groups) != 2 || reloaded.Groups[0].Monitor.ID != "other" || reloaded.Groups[1].Monitor.ID != "main" {
		t.Fatalf("group order not saved: %+v %v", reloaded, err)
	}
	if items := reloaded.Groups[1].Items; len(items) != 2 || items[0].ID != card.ID || items[0].GridWidth != 9 || items[1].ID != "main-source" {
		t.Fatalf("group reorder changed cards: %+v", items)
	}
	scoped, err := service.SnapshotWindow(ctx, nil, &scope)
	if err != nil {
		t.Fatal(err)
	}
	shared := filterPublicStatusBoardSnapshot(scoped, scope)
	if len(shared.Groups) != 2 || shared.Groups[0].Monitor.ID != "other" || shared.Groups[1].Monitor.ID != "main" {
		t.Fatalf("wrong share order: %+v", shared)
	}
	if err := db.DeleteStatusBoardItem(ctx, "other-source"); err != nil {
		t.Fatal(err)
	}
	resize := func(c *gin.Context) {
		c.Params = gin.Params{{Key: "id", Value: card.ID}}
		server.updateStatusBoardItem(c)
	}
	request(http.MethodPatch, `{"grid_width":12}`, resize, http.StatusOK)
	request(http.MethodPatch, `{"grid_width":13}`, resize, http.StatusBadRequest)
	request(http.MethodPatch, `{"grid_width":-1}`, resize, http.StatusBadRequest)
	resized, err := db.GetStatusBoardItem(ctx, card.ID)
	if err != nil || resized.GridWidth != 12 || resized.SortOrder != 0 || len(resized.Visualization.Series) != 2 {
		t.Fatalf("resize lost card configuration: %+v %v", resized, err)
	}
	if _, err := service.Snapshot(ctx); err != nil {
		t.Fatal(err)
	}
}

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

func TestStatusBoardChartAPIAndPublicTimeRange(t *testing.T) {
	ctx := context.Background()
	database, err := store.OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	now := time.Now().UTC().Truncate(time.Second)
	registry := monitor.NewRegistry()
	registry.Register(apiTestModule{})
	service := statusboard.NewService(database, registry, statusboard.NewHub())
	server := &APIServer{store: database, modules: registry, statusBoard: service}
	value := core.Monitor{ID: "monitor-chart-api", Name: "chart", ModuleType: "test", ModuleVersion: "1", ModuleConfig: json.RawMessage(`{}`), ConditionConfig: json.RawMessage(`{}`), RuntimeState: json.RawMessage(`{}`), CreatedAt: now, UpdatedAt: now}
	if err := database.CreateMonitor(ctx, value); err != nil {
		t.Fatal(err)
	}
	item := core.StatusBoardItem{ID: "chart-api", Name: "状态", MonitorID: value.ID, Enabled: true, Source: core.StatusItemSource{Kind: core.StatusSourceConditionOverall, ValueType: core.StatusValueBoolean}, HistoryLimit: 60, RuntimeState: core.StatusItemRuntimeState{EvaluationStartedAt: now.Add(-time.Hour), Rules: map[string]core.TrendRuleState{"active": {Active: true}}}, CreatedAt: now, UpdatedAt: now}
	if err := database.CreateStatusBoardItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, params gin.Params, handler func(*gin.Context)) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
		c.Params = params
		handler(c)
		return recorder
	}
	response := request(http.MethodPatch, "/api/v1/status-board/items/"+item.ID, `{"visualization":{"type":"stat"}}`, gin.Params{{Key: "id", Value: item.ID}}, server.updateStatusBoardItem)
	if response.Code != http.StatusOK {
		t.Fatalf("%d %s", response.Code, response.Body.String())
	}
	response = request(http.MethodPatch, "/", `{"grid_width":8,"sort_order":3}`, gin.Params{{Key: "id", Value: item.ID}}, server.updateStatusBoardItem)
	if response.Code != http.StatusOK {
		t.Fatalf("layout update failed: %d %s", response.Code, response.Body.String())
	}
	loaded, err := database.GetStatusBoardItem(ctx, item.ID)
	if err != nil || loaded.Visualization.Type != "stat" || loaded.GridWidth != 8 || loaded.SortOrder != 3 || !loaded.RuntimeState.Rules["active"].Active || !loaded.RuntimeState.EvaluationStartedAt.Equal(item.RuntimeState.EvaluationStartedAt) {
		t.Fatalf("presentation reset runtime: %+v %v", loaded, err)
	}
	response = request(http.MethodPatch, "/", `{"grid_width":0}`, gin.Params{{Key: "id", Value: item.ID}}, server.updateStatusBoardItem)
	if response.Code != http.StatusOK {
		t.Fatalf("automatic layout update failed: %d %s", response.Code, response.Body.String())
	}
	loaded, err = database.GetStatusBoardItem(ctx, item.ID)
	if err != nil || loaded.GridWidth != 0 {
		t.Fatalf("automatic layout was not persisted: %+v %v", loaded, err)
	}
	response = request(http.MethodPatch, "/", `{"visualization":{"type":"line"}}`, gin.Params{{Key: "id", Value: item.ID}}, server.updateStatusBoardItem)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("boolean line chart accepted: %d", response.Code)
	}
	record := core.MonitorRecord{ID: "chart-api-record", MonitorID: value.ID, StartedAt: now.Add(-30 * time.Minute), FinishedAt: now.Add(-30 * time.Minute), ConditionState: "true", Result: map[string]any{}}
	if err := database.CommitMonitorExecution(ctx, record, value.ID, core.RuntimeState{}, nil); err != nil {
		t.Fatal(err)
	}
	response = request(http.MethodGet, "/api/v1/status-board?range=1h", "", nil, server.getStatusBoard)
	var snapshot core.StatusBoardSnapshot
	if err := json.Unmarshal(response.Body.Bytes(), &snapshot); err != nil || response.Code != 200 || snapshot.Window == nil || len(snapshot.Groups) != 1 || snapshot.Groups[0].Items[0].Current == nil || snapshot.Groups[0].Items[0].Current.RecordID != record.ID {
		t.Fatalf("%s %v", response.Body, err)
	}
	token := strings.Repeat("a", 40)
	share := core.StatusBoardShare{ID: "chart-share", Name: "share", Token: token, ItemIDs: []string{item.ID}, Active: true, CreatedAt: now}
	if err := database.CreateStatusBoardShare(ctx, share); err != nil {
		t.Fatal(err)
	}
	response = request(http.MethodPatch, "/", `{"name":"edited share","monitor_ids":["monitor-chart-api"],"item_ids":[]}`, gin.Params{{Key: "id", Value: share.ID}}, server.updateStatusBoardShare)
	if response.Code != http.StatusOK {
		t.Fatalf("share edit failed: %d %s", response.Code, response.Body.String())
	}
	updatedShare, err := database.GetStatusBoardShareByToken(ctx, token)
	if err != nil || updatedShare.Name != "edited share" || len(updatedShare.MonitorIDs) != 1 || updatedShare.MonitorIDs[0] != value.ID {
		t.Fatalf("share link was not updated in place: %+v %v", updatedShare, err)
	}
	response = request(http.MethodGet, "/api/v1/public/status-board/"+token+"?range=1h", "", gin.Params{{Key: "token", Value: token}}, server.getPublicStatusBoardShare)
	var public publicStatusBoardResponse
	if err := json.Unmarshal(response.Body.Bytes(), &public); err != nil || response.Code != 200 || public.Window == nil || len(public.Groups) != 1 || public.Groups[0].Items[0].Visualization.Type != "stat" || len(public.Groups[0].Items[0].Samples) != 1 {
		t.Fatalf("%s %v", response.Body, err)
	}
	response = request(http.MethodGet, "/api/v1/public/status-board/"+token+"?range=1h&timezone=Asia/Shanghai", "", gin.Params{{Key: "token", Value: token}}, server.getPublicStatusBoardShare)
	var localized publicStatusBoardResponse
	if err := json.Unmarshal(response.Body.Bytes(), &localized); err != nil || response.Code != 200 || localized.Window == nil || len(localized.Groups) != 1 || len(localized.Groups[0].Items) != 1 {
		t.Fatalf("%s %v", response.Body, err)
	}
	card := localized.Groups[0].Items[0]
	if card.Current == nil || len(card.Samples) != 1 || !card.Current.StartedAt.Equal(record.StartedAt) || !card.Samples[0].StartedAt.Equal(record.StartedAt) || card.Current.RecordID != record.ID {
		t.Fatalf("timezone changed execution: %s", response.Body)
	}
	for _, timestamp := range []time.Time{localized.GeneratedAt, localized.Window.From, localized.Window.To, card.Current.StartedAt, card.Samples[0].StartedAt} {
		if _, offset := timestamp.Zone(); offset != 8*60*60 {
			t.Fatalf("unexpected offset in %v", timestamp)
		}
	}
	response = request(http.MethodGet, "/api/v1/status-board?range=bad", "", nil, server.getStatusBoard)
	if response.Code != http.StatusBadRequest {
		t.Fatal(response.Code)
	}
}

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"meerkit/internal/core"
	"meerkit/internal/runtimeconfig"
	"meerkit/internal/store"
)

func TestBusinessDataTransfer(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		name := "plain"
		if encrypted {
			name = "encrypted"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			source, err := store.OpenStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer source.Close()
			target, err := store.OpenStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer target.Close()
			manager, err := runtimeconfig.New(ctx, source)
			if err != nil {
				t.Fatal(err)
			}
			targetManager, err := runtimeconfig.New(ctx, target)
			if err != nil {
				t.Fatal(err)
			}
			sourceAPI := &APIServer{store: source, runtime: manager}
			targetAPI := &APIServer{store: target, runtime: targetManager}
			now := time.Now().UTC().Truncate(time.Microsecond)
			monitor := core.Monitor{ID: "source", Name: "粉丝监控", ModuleType: "custom", ModuleVersion: "1", Schedules: []string{"@hourly"}, Enabled: true, ModuleConfig: json.RawMessage(`{}`), ConditionConfig: json.RawMessage(`{"logic":"ALL","rules":[]}`), RuntimeState: json.RawMessage(`{"last_record_id":"record","last_success":true}`), CreatedAt: now, UpdatedAt: now}
			if err := source.CreateMonitor(ctx, monitor); err != nil {
				t.Fatal(err)
			}
			record := core.MonitorRecord{ID: "record", MonitorID: "source", ModuleType: "custom", StartedAt: now, FinishedAt: now, Success: true, Result: map[string]any{"count": json.Number("9007199254740993")}}
			if err := source.AddRecord(ctx, record); err != nil {
				t.Fatal(err)
			}
			delivery := core.NotificationDeliveryRecord{ID: "notice", EventID: "event", ChannelID: core.BuiltInNotificationChannelID, NotifierType: "inapp", Status: "sent", Title: "历史通知", Payload: json.RawMessage(`{"secret":"private-notification-payload"}`), Read: true, ReadAt: &now, CreatedAt: now, UpdatedAt: now}
			if err := source.CreateNotificationDelivery(ctx, delivery); err != nil {
				t.Fatal(err)
			}
			stale := monitor
			stale.ID = "stale"
			if err := target.CreateMonitor(ctx, stale); err != nil {
				t.Fatal(err)
			}
			record.MonitorID = "stale"
			record.ID = "stale-record"
			if err := target.AddRecord(ctx, record); err != nil {
				t.Fatal(err)
			}
			delivery.ID = "stale-notice"
			if err := target.CreateNotificationDelivery(ctx, delivery); err != nil {
				t.Fatal(err)
			}

			requestBody, _ := json.Marshal(map[string]any{"data": true, "encrypted": encrypted, "encryption_key": "backup-password", "encryption_key_confirm": "backup-password"})
			response := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(response)
			c.Request = httptest.NewRequest(http.MethodPost, "/export", bytes.NewReader(requestBody))
			sourceAPI.exportConfiguration(c)
			if response.Code != http.StatusOK {
				t.Fatalf("export=%d %s", response.Code, response.Body.String())
			}
			archive := response.Body.Bytes()
			bundle, err := readConfigBundle(archive)
			if err != nil {
				t.Fatal(err)
			}
			if bundle.Version != businessBundleVersion {
				t.Fatalf("version=%d", bundle.Version)
			}
			payload, err := decodeConfigBundle(bundle, "backup-password")
			if err != nil {
				t.Fatal(err)
			}
			if payload.Data == nil || len(payload.Monitors) != 1 || len(payload.Data.Records) != 1 || len(payload.Data.Deliveries) != 1 {
				t.Fatalf("incomplete business backup: %+v", payload)
			}
			if got := payload.Data.Records[0].Result["count"]; got != json.Number("9007199254740993") {
				t.Fatalf("large metric rounded: %v", got)
			}
			if encrypted && bundle.Data != nil {
				t.Fatal("encrypted backup exposes plaintext")
			}
			if !bytes.Contains(payload.Data.Deliveries[0].Payload, []byte("private-notification-payload")) {
				t.Fatal("notification content lost")
			}
			call := func(preview bool, mode string, confirm bool) *httptest.ResponseRecorder {
				t.Helper()
				path := "/api/v1/system/config/transfer/import"
				if preview {
					path += "/preview"
				}
				request := configImportRequestForTest(t, path, archive, mode, "backup-password", confirm)
				response := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(response)
				c.Request = request
				if preview {
					targetAPI.previewConfigurationImport(c)
				} else {
					targetAPI.importConfiguration(c)
				}
				return response
			}
			if response := call(true, "merge", false); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "replace_required") {
				t.Fatalf("merge accepted: %d %s", response.Code, response.Body.String())
			}
			response = call(true, "replace", false)
			if response.Code != http.StatusOK {
				t.Fatalf("preview=%d %s", response.Code, response.Body.String())
			}
			var preview configImportPreview
			if err := json.Unmarshal(response.Body.Bytes(), &preview); err != nil {
				t.Fatal(err)
			}
			if preview.Summary.Data == nil || preview.Summary.Data.Incoming.Records != 1 || preview.Summary.Data.Deleted.Records != 1 || preview.Summary.Data.Deleted.Deliveries != 1 {
				t.Fatalf("invalid preview: %+v", preview)
			}
			if response := call(false, "replace", false); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "confirmation_required") {
				t.Fatalf("unconfirmed restore accepted: %d %s", response.Code, response.Body.String())
			}
			if _, err := target.GetMonitor(ctx, "stale"); err != nil {
				t.Fatal("unconfirmed import changed target")
			}
			response = call(false, "replace", true)
			if response.Code != http.StatusOK {
				t.Fatalf("restore=%d %s", response.Code, response.Body.String())
			}
			restored, err := target.ExportBusinessData(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(restored.Monitors) != 1 || restored.Monitors[0].ID != "source" || len(restored.Data.Records) != 1 || restored.Data.Records[0].ID != "record" || len(restored.Data.Deliveries) != 1 || restored.Data.Deliveries[0].ID != "notice" {
				t.Fatalf("stale data retained or data not restored: %+v", restored)
			}
			var restoredState, originalState core.RuntimeState
			if err := json.Unmarshal(restored.Monitors[0].RuntimeState, &restoredState); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(monitor.RuntimeState, &originalState); err != nil {
				t.Fatal(err)
			}
			if restoredState != originalState {
				t.Fatalf("runtime state was reset: %s", restored.Monitors[0].RuntimeState)
			}
		})
	}
}

func TestBusinessBundleRequiresAllConfiguration(t *testing.T) {
	bundle := configBundle{Format: configBundleFormat, Version: businessBundleVersion, Data: &configBundleData{Contents: []string{"runtime", "business_data"}, Data: &store.BusinessData{}}}
	if _, err := decodeConfigBundle(bundle, ""); err == nil {
		t.Fatal("incomplete business backup accepted")
	}
	bundle.Data.Contents = []string{"runtime"}
	if _, err := decodeConfigBundle(bundle, ""); err == nil {
		t.Fatal("undeclared data accepted")
	}
}

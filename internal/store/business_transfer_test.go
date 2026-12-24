package store

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"meerkit/internal/core"
)

func seedBusinessBackup(t *testing.T, db *Store, prefix string) {
	t.Helper()
	ctx := context.Background()
	ensureRuntimeRows(t, db)
	now := time.Date(2026, 12, 23, 10, 20, 30, 123456000, time.UTC)
	monitor := transferTestMonitor(prefix+"-monitor", "监控", core.BuiltInNotificationChannelID, now)
	monitor.RuntimeState = json.RawMessage(`{"last_record_id":"` + prefix + `-record","last_success":true,"condition_active":true}`)
	if err := db.CreateMonitor(ctx, monitor); err != nil {
		t.Fatal(err)
	}
	item := core.StatusBoardItem{ID: prefix + "-item", Name: "趋势", MonitorID: monitor.ID, HistoryLimit: 60, Source: core.StatusItemSource{Kind: core.StatusSourceConditionOverall, ValueType: core.StatusValueBoolean}, RuntimeState: core.StatusItemRuntimeState{EvaluationStartedAt: now, Rules: map[string]core.TrendRuleState{}}, CreatedAt: now, UpdatedAt: now}
	if err := db.CreateStatusBoardItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	record := core.MonitorRecord{ID: prefix + "-record", MonitorID: monitor.ID, ModuleType: monitor.ModuleType, ModuleVersion: "1", StartedAt: now, FinishedAt: now.Add(time.Second), Success: true, Result: map[string]any{"followers": json.Number("9007199254740993"), "nested": map[string]any{"text": "中文🙂"}}, ResultHash: "hash", NotificationEvents: []core.RecordNotificationEvent{}}
	if err := db.AddRecord(ctx, record); err != nil {
		t.Fatal(err)
	}
	delivery := core.NotificationDeliveryRecord{ID: prefix + "-delivery", EventID: prefix + "-event", ChannelID: core.BuiltInNotificationChannelID, NotifierType: "inapp", Source: "inapp", MonitorID: monitor.ID, RecordID: record.ID, Title: "粉丝变化🙂", Content: "数据备份", Payload: json.RawMessage(`{"secret":"history-credential"}`), Status: "sent", Read: true, ReadAt: &now, DeliveredAt: &now, CreatedAt: now, UpdatedAt: now}
	if err := db.CreateNotificationDelivery(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDescriptorSnapshot(ctx, core.ModuleDescriptor{Type: monitor.ModuleType, Version: "1", Name: "test", ConfigSchema: map[string]any{}, ResultSchema: map[string]any{}}); err != nil {
		t.Fatal(err)
	}
}

func snapshotImport(t *testing.T, snapshot BusinessSnapshot) ConfigurationImport {
	t.Helper()
	return ConfigurationImport{Runtime: runtimeDomains(t, snapshot.Runtime), Monitors: snapshot.Monitors, NotificationChannels: snapshot.Channels, StatusBoardItems: snapshot.Items, StatusBoardShares: snapshot.Shares, Data: &snapshot.Data, Replace: true}
}

func TestBusinessBackupRoundTripAndRollback(t *testing.T) {
	source, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	target, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	exerciseBusinessBackup(t, source, target)
}

func TestAPITokensAfterImportIntoFreshInstance(t *testing.T) {
	ctx := context.Background()
	source, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	seedBusinessBackup(t, source, "source")
	if err := source.CreateAPIToken(ctx, APIToken{ID: "source-token", Name: "Source API token", Type: "api", TokenHash: "source-hash", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.ExportBusinessData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"merge configuration", "replace configuration", "restore business data"} {
		t.Run(mode, func(t *testing.T) {
			target, err := OpenStore(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer target.Close()
			ensureRuntimeRows(t, target)
			input := snapshotImport(t, snapshot)
			if mode != "restore business data" {
				input.Data = nil
				input.Replace = mode == "replace configuration"
			}
			if _, err := target.ImportConfiguration(ctx, input); err != nil {
				t.Fatal(err)
			}
			if tokens, err := target.ListAPITokens(ctx); err != nil || len(tokens) != 0 {
				t.Fatalf("source tokens must remain instance-local: %v %v", tokens, err)
			}
			token := APIToken{ID: "new-token", Name: "After import", Type: "api", TokenHash: "new-hash", CreatedAt: time.Now().UTC()}
			if err := target.CreateAPIToken(ctx, token); err != nil {
				t.Fatalf("create API token after import: %v", err)
			}
			if got, err := target.GetAPITokenByHash(ctx, token.TokenHash); err != nil || got.ID != token.ID {
				t.Fatalf("read API token after import: %+v %v", got, err)
			}
		})
	}
}

func exerciseBusinessBackup(t *testing.T, source, target *Store) {
	t.Helper()
	ctx := context.Background()
	seedBusinessBackup(t, source, "source")
	seedBusinessBackup(t, target, "target")
	backup, err := source.ExportBusinessData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.ImportConfiguration(ctx, snapshotImport(t, backup)); err != nil {
		t.Fatal(err)
	}
	restored, err := target.ExportBusinessData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertSameBusinessSnapshot(t, backup, restored)
	counts, err := target.CountBusinessData(ctx)
	if err != nil || counts.Records != 1 || counts.Deliveries != 1 || counts.Descriptors != 1 {
		t.Fatalf("counts=%+v, err=%v", counts, err)
	}
	if _, err := target.GetMonitor(ctx, "target-monitor"); !IsNoRows(err) {
		t.Fatalf("old monitor exists: %v", err)
	}
	notification, err := target.GetInAppNotification(ctx, "source-delivery")
	if err != nil || !notification.Read || notification.ReadAt == nil {
		t.Fatalf("notification=%+v, err=%v", notification, err)
	}
	if _, err := target.GetChannel(ctx, core.BuiltInNotificationChannelID); err != nil {
		t.Fatalf("built-in channel lost: %v", err)
	}

	// This error occurs after configuration and data have been deleted and rows
	// have started to be inserted. Every change must roll back together.
	broken := snapshotImport(t, backup)
	broken.StatusBoardItems = append(broken.StatusBoardItems, core.StatusBoardItem{ID: "bad-item", MonitorID: "missing-monitor"})
	if _, err := target.ImportConfiguration(ctx, broken); err == nil {
		t.Fatal("foreign key failure was accepted")
	}
	after, err := target.ExportBusinessData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertSameBusinessSnapshot(t, restored, after)
	versionsBefore, err := target.ListSystemConfigs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Duplicate delivery event/channel pairs must be rejected before mutation.
	broken = snapshotImport(t, backup)
	clone := *broken.Data
	clone.Deliveries = append(append([]core.NotificationDeliveryRecord{}, clone.Deliveries...), clone.Deliveries[0])
	clone.Deliveries[1].ID = "duplicate-pair"
	broken.Data = &clone
	if _, err := target.ImportConfiguration(ctx, broken); err == nil {
		t.Fatal("duplicate event/channel pair accepted")
	}
	versionsAfter, err := target.ListSystemConfigs(ctx)
	if err != nil || !reflect.DeepEqual(versionsBefore, versionsAfter) {
		t.Fatalf("invalid backup changed runtime config: %v", err)
	}
	broken = snapshotImport(t, backup)
	broken.Replace = false
	if _, err := target.ImportConfiguration(ctx, broken); err == nil {
		t.Fatal("history merge accepted")
	}
}

func assertSameBusinessSnapshot(t *testing.T, want, got BusinessSnapshot) {
	t.Helper()
	// Database-independent JSON encoding also compares large numeric metrics,
	// timestamps, runtime state, full notification payloads and Unicode.
	w, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	g, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(w) != string(g) {
		t.Fatalf("backup mismatch\nwant %s\ngot  %s", w, g)
	}
}

func TestEmptyBusinessBackupClearsBusinessTablesAndPreservesInstanceAccess(t *testing.T) {
	ctx := context.Background()
	source, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	ensureRuntimeRows(t, source)
	target, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	seedBusinessBackup(t, target, "existing")
	now := time.Now().UTC()
	session := AdminSession{TokenHash: "target-session", CSRFToken: "csrf", ExpiresAt: now.Add(time.Hour), LastSeenAt: now, CreatedAt: now}
	if err := target.CreateAdminSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	token := APIToken{ID: "target-token", Name: "Instance API token", Type: "api", TokenHash: "hash", CreatedAt: now}
	if err := target.CreateAPIToken(ctx, token); err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.ExportBusinessData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.ImportConfiguration(ctx, snapshotImport(t, snapshot)); err != nil {
		t.Fatal(err)
	}
	restored, err := target.ExportBusinessData(ctx)
	if err != nil {
		t.Fatal(err)
	}
	assertSameBusinessSnapshot(t, snapshot, restored)
	if _, err := target.GetAdminSession(ctx, session.TokenHash); err != nil {
		t.Fatalf("target session removed: %v", err)
	}
	if _, err := target.GetAPIToken(ctx, token.ID); err != nil {
		t.Fatalf("target API token removed: %v", err)
	}
}

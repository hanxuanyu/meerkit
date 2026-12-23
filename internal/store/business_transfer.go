package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/uptrace/bun"
	"meerkit/internal/app"
	"meerkit/internal/core"
)

// BusinessData contains portable application history. It deliberately excludes
// instance-specific credentials, plugin files and database metadata.
type BusinessData struct {
	Records     []core.MonitorRecord              `json:"records"`
	Deliveries  []core.NotificationDeliveryRecord `json:"deliveries"`
	Descriptors []DescriptorSnapshot              `json:"descriptors"`
}

type DescriptorSnapshot struct {
	Descriptor core.ModuleDescriptor `json:"descriptor"`
	CreatedAt  time.Time             `json:"created_at"`
}

type BusinessSnapshot struct {
	Runtime      app.RuntimeConfig
	AdminKeyHash string
	Monitors     []core.Monitor
	Channels     []core.NotificationChannel
	Items        []core.StatusBoardItem
	Shares       []core.StatusBoardShare
	Data         BusinessData
}

// ExportBusinessData reads every collection from one consistent snapshot on
// both SQLite and MySQL. No SQL dump or database-specific values leave here.
func (s *Store) ExportBusinessData(ctx context.Context) (BusinessSnapshot, error) {
	options := &sql.TxOptions{}
	if s.databaseType == DatabaseMySQL {
		options.Isolation = sql.LevelRepeatableRead
		options.ReadOnly = true
	}
	tx, err := s.orm.BeginTx(ctx, options)
	if err != nil {
		return BusinessSnapshot{}, err
	}
	defer tx.Rollback()
	snapshot := BusinessSnapshot{Runtime: app.DefaultRuntimeConfig(), Data: BusinessData{Records: []core.MonitorRecord{}, Deliveries: []core.NotificationDeliveryRecord{}, Descriptors: []DescriptorSnapshot{}}}
	var configs []systemConfigModel
	if err := tx.NewSelect().Model(&configs).Scan(ctx); err != nil {
		return snapshot, err
	}
	domains := map[string]any{app.SystemConfigStorage: &snapshot.Runtime.Storage, app.SystemConfigScheduler: &snapshot.Runtime.Scheduler, app.SystemConfigLogging: &snapshot.Runtime.Logging, app.SystemConfigPlugins: &snapshot.Runtime.Plugins, app.SystemConfigAuth: &snapshot.Runtime.Auth, app.SystemConfigMCP: &snapshot.Runtime.MCP}
	for _, config := range configs {
		if target, ok := domains[config.ConfigType]; ok {
			if err := json.Unmarshal([]byte(config.DataJSON), target); err != nil {
				return snapshot, err
			}
			if config.ConfigType == app.SystemConfigAuth {
				var auth systemAuthConfig
				if err := json.Unmarshal([]byte(config.DataJSON), &auth); err != nil {
					return snapshot, err
				}
				snapshot.AdminKeyHash = auth.AdminKeyHash
			}
		}
	}
	snapshot.Runtime.Auth.AdminKeyHash = ""
	var monitors []monitorModel
	if err := tx.NewSelect().Model(&monitors).OrderExpr("id ASC").Scan(ctx); err != nil {
		return snapshot, err
	}
	for i := range monitors {
		value, err := monitorToDomain(&monitors[i])
		if err != nil {
			return snapshot, err
		}
		snapshot.Monitors = append(snapshot.Monitors, value)
	}
	var channels []notificationChannelModel
	if err := tx.NewSelect().Model(&channels).OrderExpr("id ASC").Scan(ctx); err != nil {
		return snapshot, err
	}
	for i := range channels {
		value := notificationChannelToDomain(&channels[i])
		if !value.BuiltIn {
			snapshot.Channels = append(snapshot.Channels, value)
		}
	}
	var items []statusBoardItemModel
	if err := tx.NewSelect().Model(&items).OrderExpr("id ASC").Scan(ctx); err != nil {
		return snapshot, err
	}
	for i := range items {
		value, err := statusBoardItemToDomain(&items[i])
		if err != nil {
			return snapshot, err
		}
		snapshot.Items = append(snapshot.Items, value)
	}
	var shares []statusBoardShareModel
	if err := tx.NewSelect().Model(&shares).OrderExpr("id ASC").Scan(ctx); err != nil {
		return snapshot, err
	}
	for i := range shares {
		value, err := statusBoardShareToDomain(&shares[i])
		if err != nil {
			return snapshot, err
		}
		snapshot.Shares = append(snapshot.Shares, value)
	}
	var records []monitorRecordModel
	if err := tx.NewSelect().Model(&records).OrderExpr("id ASC").Scan(ctx); err != nil {
		return snapshot, err
	}
	for i := range records {
		value, err := recordToDomain(&records[i])
		if err != nil {
			return snapshot, err
		}
		// Preserve large integers in metrics across a JSON round trip.
		decoder := json.NewDecoder(strings.NewReader(records[i].ResultJSON))
		decoder.UseNumber()
		if err := decoder.Decode(&value.Result); err != nil {
			return snapshot, err
		}
		snapshot.Data.Records = append(snapshot.Data.Records, value)
	}
	var deliveries []notificationDeliveryModel
	if err := tx.NewSelect().Model(&deliveries).OrderExpr("id ASC").Scan(ctx); err != nil {
		return snapshot, err
	}
	for _, d := range deliveries {
		value := core.NotificationDeliveryRecord{ID: d.ID, EventID: d.EventID, Source: d.Source, EventType: d.EventType, StatusItemID: d.StatusItemID, TrendRuleID: d.TrendRuleID, ChannelID: d.ChannelID, NotifierType: d.NotifierType, MonitorID: d.MonitorID, RecordID: d.RecordID, Title: d.Title, Content: d.Content, Payload: json.RawMessage(d.PayloadJSON), Status: d.Status, Attempts: d.Attempts, Message: d.Message, Read: d.IsRead, CreatedAt: time.UnixMicro(d.CreatedAt).UTC(), UpdatedAt: time.UnixMicro(d.UpdatedAt).UTC(), DeliveredAt: fromUnixMicros(d.DeliveredAt), ReadAt: fromUnixMicros(d.ReadAt)}
		snapshot.Data.Deliveries = append(snapshot.Data.Deliveries, value)
	}
	var descriptors []moduleDescriptorSnapshotModel
	if err := tx.NewSelect().Model(&descriptors).OrderExpr("module_type ASC, module_version ASC").Scan(ctx); err != nil {
		return snapshot, err
	}
	for _, d := range descriptors {
		var descriptor core.ModuleDescriptor
		decoder := json.NewDecoder(strings.NewReader(d.DescriptorJSON))
		decoder.UseNumber()
		if err := decoder.Decode(&descriptor); err != nil {
			return snapshot, err
		}
		createdAt, err := time.Parse(time.RFC3339Nano, d.CreatedAt)
		if err != nil {
			return snapshot, err
		}
		snapshot.Data.Descriptors = append(snapshot.Data.Descriptors, DescriptorSnapshot{Descriptor: descriptor, CreatedAt: createdAt})
	}
	return snapshot, tx.Commit()
}

func fromUnixMicros(value *int64) *time.Time {
	if value == nil {
		return nil
	}
	at := time.UnixMicro(*value).UTC()
	return &at
}

func clearBusinessDataTx(ctx context.Context, tx *sql.Tx) error {
	// DELETE is transactional on both supported databases. TRUNCATE would commit
	// implicitly on MySQL and would prevent rollback of a failed restore.
	for _, table := range []string{"notification_deliveries", "monitor_records", "status_board_shares", "status_board_items", "monitors", "module_descriptor_snapshots"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM notification_channels WHERE builtin_key IS NULL")
	return err
}

func (s *Store) importBusinessDataTx(ctx context.Context, tx bun.Tx, data BusinessData) error {
	for _, r := range data.Records {
		if _, err := tx.NewInsert().Model(recordFromDomain(r)).Exec(ctx); err != nil {
			return fmt.Errorf("import record %q: %w", r.ID, err)
		}
	}
	for _, d := range data.Deliveries {
		if _, err := tx.NewInsert().Model(notificationDeliveryFromDomain(d)).Exec(ctx); err != nil {
			return fmt.Errorf("import delivery %q: %w", d.ID, err)
		}
	}
	for _, d := range data.Descriptors {
		model := &moduleDescriptorSnapshotModel{ModuleType: d.Descriptor.Type, ModuleVersion: d.Descriptor.Version, DescriptorJSON: jsonString(d.Descriptor), CreatedAt: timestamp(d.CreatedAt)}
		if _, err := tx.NewInsert().Model(model).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ValidateBusinessData runs before any destructive changes, including for
// direct repository callers. Historical deliveries may refer to deleted
// monitors or channels, because retention is independent of configuration.
func ValidateBusinessData(data BusinessData, monitors []core.Monitor) error {
	ids := map[string]bool{}
	monitorIDs := map[string]bool{}
	for _, m := range monitors {
		monitorIDs[m.ID] = true
		if !json.Valid(m.RuntimeState) {
			return fmt.Errorf("monitor %q has invalid runtime state", m.ID)
		}
	}
	for _, r := range data.Records {
		if r.ID == "" || len(r.ID) > 64 || ids[r.ID] || !monitorIDs[r.MonitorID] || r.StartedAt.IsZero() || r.FinishedAt.IsZero() {
			return fmt.Errorf("invalid or duplicate record %q", r.ID)
		}
		ids[r.ID] = true
	}
	ids = map[string]bool{}
	pairs := map[[2]string]bool{}
	for _, d := range data.Deliveries {
		pair := [2]string{d.EventID, d.ChannelID}
		if d.ID == "" || len(d.ID) > 64 || ids[d.ID] || d.EventID == "" || d.ChannelID == "" || pairs[pair] || d.CreatedAt.IsZero() || d.UpdatedAt.IsZero() || (len(d.Payload) > 0 && !json.Valid(d.Payload)) {
			return fmt.Errorf("invalid or duplicate notification delivery %q", d.ID)
		}
		ids[d.ID] = true
		pairs[pair] = true
	}
	descriptors := map[[2]string]bool{}
	for _, d := range data.Descriptors {
		key := [2]string{d.Descriptor.Type, d.Descriptor.Version}
		if key[0] == "" || key[1] == "" || d.CreatedAt.IsZero() || descriptors[key] {
			return errors.New("invalid or duplicate module descriptor")
		}
		descriptors[key] = true
	}
	return nil
}

// BusinessDataCounts is used for previews without loading all existing history.
type BusinessDataCounts struct {
	Records     int `json:"records"`
	Deliveries  int `json:"deliveries"`
	Descriptors int `json:"descriptors"`
}

func (s *Store) CountBusinessData(ctx context.Context) (BusinessDataCounts, error) {
	var result BusinessDataCounts
	err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM monitor_records), (SELECT COUNT(*) FROM notification_deliveries), (SELECT COUNT(*) FROM module_descriptor_snapshots)`).Scan(&result.Records, &result.Deliveries, &result.Descriptors)
	return result, err
}

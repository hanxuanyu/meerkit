package store

import (
	"context"
	"errors"
	"time"

	"meerkit/internal/core"
)

// ListStatusBoardHistory returns actual records across the whole time interval.
// Dense intervals retain one record per time bucket plus both endpoints. No
// averages or synthetic records are used, keeping execution links meaningful.
func (s *Store) ListStatusBoardHistory(ctx context.Context, monitorID string, from, to time.Time, maxPoints int) ([]core.MonitorRecord, int, error) {
	if from.IsZero() || !to.After(from) || to.Sub(from) > 90*24*time.Hour || maxPoints < 20 || maxPoints > 1000 {
		return nil, 0, errors.New("invalid status board history window")
	}
	start, end := unixMicros(from), unixMicros(to)
	base := s.orm.NewSelect().Model((*monitorRecordModel)(nil)).Where("monitor_id = ? AND started_at >= ? AND started_at <= ?", monitorID, start, end)
	total, err := base.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	models := make([]monitorRecordModel, 0, min(total, maxPoints))
	if total <= maxPoints {
		err = s.orm.NewSelect().Model(&models).Where("monitor_id = ? AND started_at >= ? AND started_at <= ?", monitorID, start, end).OrderExpr("started_at ASC, id ASC").Limit(maxPoints).Scan(ctx)
	} else {
		width := max(int64(1), (end-start)/int64(maxPoints-2)+1)
		// MIN(id) selects an existing execution in each bucket. Endpoints are
		// included explicitly, even when their bucket's representative differs.
		err = s.orm.NewRaw(`SELECT r.* FROM monitor_records AS r JOIN (
			SELECT MIN(id) AS id FROM monitor_records WHERE monitor_id=? AND started_at>=? AND started_at<=?
			GROUP BY FLOOR((started_at - ?) / ?)
			UNION SELECT id FROM (SELECT id FROM monitor_records WHERE monitor_id=? AND started_at>=? AND started_at<=? ORDER BY started_at ASC, id ASC LIMIT 1) AS first_record
			UNION SELECT id FROM (SELECT id FROM monitor_records WHERE monitor_id=? AND started_at>=? AND started_at<=? ORDER BY started_at DESC, id DESC LIMIT 1) AS last_record
		) AS chosen ON r.id=chosen.id ORDER BY r.started_at ASC, r.id ASC LIMIT ?`,
			monitorID, start, end, start, width, monitorID, start, end, monitorID, start, end, maxPoints).Scan(ctx, &models)
	}
	if err != nil {
		return nil, 0, err
	}
	records := make([]core.MonitorRecord, 0, len(models))
	for index := range models {
		record, err := recordToDomain(&models[index])
		if err != nil {
			return nil, 0, err
		}
		records = append(records, record)
	}
	return records, total, nil
}

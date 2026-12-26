package api

import (
	"time"

	"meerkit/internal/core"
)

// The compact view is also served publicly. Only include presentation fields.
type latestStatusBoardItem struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	MonitorID   string     `json:"monitor_id"`
	MonitorName string     `json:"monitor_name"`
	Value       any        `json:"value"`
	Display     string     `json:"display"`
	Unit        string     `json:"unit,omitempty"`
	Level       string     `json:"level"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	Approximate bool       `json:"approximate,omitempty"`
}

type latestStatusBoardResponse struct {
	Items []latestStatusBoardItem `json:"items"`
}

func latestStatusBoardValues(snapshot core.StatusBoardSnapshot) latestStatusBoardResponse {
	response := latestStatusBoardResponse{Items: []latestStatusBoardItem{}}
	for _, group := range snapshot.Groups {
		for _, item := range group.Items {
			value := latestStatusBoardItem{
				ID: item.ID, Name: item.Name, Unit: item.Unit,
				MonitorID: group.Monitor.ID, MonitorName: group.Monitor.Name,
				Display: "暂无记录", Level: core.StatusLevelUnknown,
			}
			if current := item.Current; current != nil {
				value.Display, value.Level = current.Display, current.Level
				value.StartedAt, value.Approximate = &current.StartedAt, current.Approximate
				switch item.Source.ValueType {
				case core.StatusValueNumber:
					if current.Numeric != nil {
						value.Value = *current.Numeric
					}
				case core.StatusValueBoolean:
					if raw, ok := current.RawValue.(bool); ok {
						value.Value = raw
					}
				case core.StatusValueText:
					if raw, ok := current.RawValue.(string); ok {
						value.Value = raw
					}
				}
			}
			response.Items = append(response.Items, value)
		}
	}
	return response
}

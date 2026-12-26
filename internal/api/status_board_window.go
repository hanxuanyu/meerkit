package api

import (
	"errors"
	"net/url"
	"strconv"
	"time"

	"meerkit/internal/core"
)

func parseStatusBoardWindow(query url.Values, now time.Time) (*core.StatusBoardWindow, error) {
	rangeName := query.Get("range")
	if rangeName == "" && query.Get("from") == "" && query.Get("to") == "" {
		return nil, nil
	}
	if rangeName == "recent" {
		if query.Get("from") != "" || query.Get("to") != "" {
			return nil, errors.New("最近执行模式不接受起止时间")
		}
		return nil, nil
	}
	window := &core.StatusBoardWindow{To: now, MaxPoints: 500}
	if raw := query.Get("max_points"); raw != "" {
		points, err := strconv.Atoi(raw)
		if err != nil || points < 20 || points > 1000 {
			return nil, errors.New("max_points 必须在 20 到 1000 之间")
		}
		window.MaxPoints = points
	}
	if rangeName == "custom" || rangeName == "" {
		var err error
		window.From, err = time.Parse(time.RFC3339, query.Get("from"))
		if err != nil {
			return nil, errors.New("from 必须为 RFC 3339 时间")
		}
		window.To, err = time.Parse(time.RFC3339, query.Get("to"))
		if err != nil {
			return nil, errors.New("to 必须为 RFC 3339 时间")
		}
	} else {
		if query.Get("from") != "" || query.Get("to") != "" {
			return nil, errors.New("预设时间范围不能同时指定起止时间")
		}
		durations := map[string]time.Duration{
			"1h": time.Hour, "6h": 6 * time.Hour, "12h": 12 * time.Hour,
			"24h": 24 * time.Hour, "3d": 3 * 24 * time.Hour, "7d": 7 * 24 * time.Hour,
			"14d": 14 * 24 * time.Hour, "30d": 30 * 24 * time.Hour, "90d": 90 * 24 * time.Hour,
		}
		duration, ok := durations[rangeName]
		if !ok {
			return nil, errors.New("不支持的时间范围")
		}
		window.From = window.To.Add(-duration)
	}
	if !window.To.After(window.From) || window.To.Sub(window.From) > 90*24*time.Hour || window.To.After(now.Add(time.Minute)) {
		return nil, errors.New("时间范围必须递增、跨度不超过 90 天，且结束时间不能晚于当前时间")
	}
	return window, nil
}

// A missing timezone preserves the original response, including custom window offsets.
func (a *APIServer) statusBoardLocation(query url.Values) (*time.Location, error) {
	names, ok := query["timezone"]
	if !ok {
		return nil, nil
	}
	if len(names) != 1 || names[0] == "" {
		return nil, errors.New("timezone 需要一个非空的时区名称")
	}
	if names[0] == "scheduler" {
		return a.runtimeSnapshot().SchedulerLocation(), nil
	}
	location, err := time.LoadLocation(names[0])
	if err != nil {
		return nil, errors.New("不支持的 timezone，请使用 UTC、scheduler 或 IANA 时区名称，例如 Asia/Shanghai")
	}
	return location, nil
}

// Only format the response after selecting records. The query interval and the
// instants used by the evaluator must not shift with the requested display zone.
func localizeStatusBoardTimes(snapshot *core.StatusBoardSnapshot, location *time.Location) {
	if window := snapshot.Window; window != nil {
		window.From = window.From.In(location)
		window.To = window.To.In(location)
	}
	for _, group := range snapshot.Groups {
		for _, item := range group.Items {
			for i := range item.Samples {
				sample := &item.Samples[i]
				sample.StartedAt = sample.StartedAt.In(location)
			}
			if item.Current != nil {
				item.Current.StartedAt = item.Current.StartedAt.In(location)
			}
		}
	}
}

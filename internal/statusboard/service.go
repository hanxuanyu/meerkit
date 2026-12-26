package statusboard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"meerkit/internal/core"
	"meerkit/internal/monitor"
	"meerkit/internal/store"
)

type PendingNotification struct {
	Event      core.NotificationEvent
	ChannelIDs []string
}

type ExecutionEvaluation struct {
	ItemStates map[string]core.StatusItemRuntimeState
	Events     []PendingNotification
	Stream     StreamEvent
}

type ConditionSource struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type ResultSource struct {
	ResultSet   string `json:"result_set"`
	ResultLabel string `json:"result_label"`
	Field       string `json:"field"`
	Label       string `json:"label"`
	Type        string `json:"type"`
	Unit        string `json:"unit,omitempty"`
	Path        bool   `json:"path,omitempty"`
}

type Sources struct {
	Conditions []ConditionSource `json:"conditions"`
	Results    []ResultSource    `json:"results"`
}

type Service struct {
	store   store.StatusBoardServiceRepository
	modules *monitor.Registry
	hub     *Hub
}

func NewService(database store.StatusBoardServiceRepository, modules *monitor.Registry, hub *Hub) *Service {
	return &Service{store: database, modules: modules, hub: hub}
}

func (s *Service) Hub() *Hub { return s.hub }

func (s *Service) Publish(event StreamEvent) {
	if s.hub != nil {
		s.hub.Publish(event)
	}
}

func (s *Service) Sources(ctx context.Context, monitorID string) (Sources, error) {
	value, err := s.store.GetMonitor(ctx, monitorID)
	if err != nil {
		return Sources{}, err
	}
	return s.monitorSources(ctx, value)
}

func (s *Service) monitorSources(ctx context.Context, value core.Monitor) (Sources, error) {
	descriptor, err := s.descriptor(ctx, value)
	if err != nil {
		return Sources{}, err
	}
	result := Sources{Conditions: []ConditionSource{{ID: "", Label: "整体条件"}}, Results: []ResultSource{}}
	var config core.ConditionConfig
	_ = json.Unmarshal(value.ConditionConfig, &config)
	for index, rule := range config.Rules {
		result.Conditions = append(result.Conditions, ConditionSource{ID: rule.ID, Label: fmt.Sprintf("条件 %d · %s %s", index+1, rule.Field, rule.Operator)})
	}
	for _, set := range descriptor.ResultSets {
		for _, field := range set.Fields {
			result.Results = append(result.Results, ResultSource{ResultSet: set.Key, ResultLabel: set.Label, Field: field.Name, Label: field.Label, Type: field.Type, Unit: field.Unit, Path: field.Path})
		}
	}
	return result, nil
}

func ValidateGridWidth(width int) error {
	if width < 0 || width > 12 {
		return errors.New("看板网格宽度必须为自动或 1 到 12 列")
	}
	return nil
}

func (s *Service) NormalizeAndValidate(ctx context.Context, item *core.StatusBoardItem, resetRuntime bool) error {
	item.Name = strings.TrimSpace(item.Name)
	if item.Name == "" {
		return errors.New("看板项名称不能为空")
	}
	if item.HistoryLimit == 0 {
		item.HistoryLimit = 60
	}
	if item.HistoryLimit < 20 || item.HistoryLimit > 200 {
		return errors.New("展示执行次数必须在 20 到 200 之间")
	}
	if err := ValidateGridWidth(item.GridWidth); err != nil {
		return err
	}
	if item.SortOrder < 0 {
		return errors.New("看板顺序不能小于 0")
	}
	_, err := s.store.GetMonitor(ctx, item.MonitorID)
	if err != nil {
		return errors.New("监控项不存在")
	}
	if item.Visualization.Type == "overlay" {
		if err := NormalizeVisualization(item); err != nil {
			return err
		}
		items, err := s.store.ListStatusBoardItems(ctx)
		if err != nil {
			return err
		}
		numeric := make(map[string]bool)
		for _, source := range items {
			numeric[source.ID] = source.Visualization.Type != "overlay" && source.Source.ValueType == core.StatusValueNumber
		}
		for _, entry := range item.Visualization.Series {
			if !numeric[entry.ID] {
				return errors.New("叠加卡片只能选择已有的数值看板项，请重新选择指标")
			}
		}
		return nil
	}
	sources, err := s.Sources(ctx, item.MonitorID)
	if err != nil {
		return err
	}
	switch item.Source.Kind {
	case core.StatusSourceConditionOverall:
		item.Source.RuleID, item.Source.ResultSet, item.Source.Field, item.Source.Path, item.Source.ValueType = "", "", "", "", core.StatusValueBoolean
	case core.StatusSourceConditionRule:
		found := false
		for _, source := range sources.Conditions {
			found = found || (source.ID != "" && source.ID == item.Source.RuleID)
		}
		if !found {
			return errors.New("所选条件规则不存在")
		}
		item.Source.ResultSet, item.Source.Field, item.Source.Path, item.Source.ValueType = "", "", "", core.StatusValueBoolean
	case core.StatusSourceResultField:
		var selected *ResultSource
		for index := range sources.Results {
			candidate := &sources.Results[index]
			if candidate.ResultSet == item.Source.ResultSet && candidate.Field == item.Source.Field {
				selected = candidate
				break
			}
		}
		if selected == nil {
			return errors.New("所选结果字段不存在")
		}
		if selected.Path && strings.TrimSpace(item.Source.Path) == "" && !isPrimitiveType(selected.Type) {
			return errors.New("JSON 结果字段必须填写路径")
		}
		if !selected.Path && item.Source.Path != "" {
			return errors.New("所选字段不支持 JSON 路径")
		}
		if primitive := normalizeValueType(selected.Type); primitive != "" {
			item.Source.ValueType = primitive
		}
		if item.Source.ValueType == "" {
			item.Source.ValueType = s.inferValueType(ctx, *item)
		}
		if !validValueType(item.Source.ValueType) {
			return errors.New("结果字段显示类型必须为 boolean、number 或 text")
		}
	default:
		return errors.New("不支持的数据来源")
	}
	if err := NormalizeVisualization(item); err != nil {
		return err
	}
	if item.Source.ValueType == core.StatusValueNumber {
		if len(item.Thresholds) == 0 {
			item.Thresholds = []core.StatusThreshold{{Level: core.StatusLevelSuccess, Label: "正常"}}
		}
		if err := validateThresholds(item.Thresholds); err != nil {
			return err
		}
	} else {
		item.Thresholds = []core.StatusThreshold{}
	}
	if err := normalizeAndValidateValueMappings(&item.Source); err != nil {
		return err
	}
	seenRules := map[string]bool{}
	for index := range item.TrendRules {
		rule := &item.TrendRules[index]
		if rule.ID == "" {
			rule.ID = core.NewID()
		}
		if seenRules[rule.ID] {
			return errors.New("趋势规则 ID 重复")
		}
		seenRules[rule.ID] = true
		if rule.Name == "" {
			rule.Name = fmt.Sprintf("趋势规则 %d", index+1)
		}
		if err := validateTrendRule(*rule, item.Source.ValueType); err != nil {
			return fmt.Errorf("%s: %w", rule.Name, err)
		}
	}
	for _, channelID := range item.NotificationChannelIDs {
		if _, err := s.store.GetChannel(ctx, channelID); err != nil {
			return fmt.Errorf("通知渠道 %s 不存在", channelID)
		}
	}
	if resetRuntime || item.RuntimeState.Rules == nil {
		item.RuntimeState = core.StatusItemRuntimeState{EvaluationStartedAt: time.Now().UTC(), Rules: map[string]core.TrendRuleState{}}
	}
	return nil
}

func (s *Service) inferValueType(ctx context.Context, item core.StatusBoardItem) string {
	records, err := s.store.ListRecords(ctx, item.MonitorID, 20)
	if err != nil {
		return ""
	}
	for _, record := range records {
		value, ok := extractValue(item.Source, record)
		if !ok {
			continue
		}
		switch value.(type) {
		case bool:
			return core.StatusValueBoolean
		case string:
			return core.StatusValueText
		default:
			if _, numberErr := core.NumberValue(value); numberErr == nil {
				return core.StatusValueNumber
			}
		}
	}
	return ""
}

func (s *Service) Snapshot(ctx context.Context) (core.StatusBoardSnapshot, error) {
	return s.SnapshotWindow(ctx, nil, nil)
}

// SnapshotWindow applies the requested time interval before sampling. An optional
// share scope is enforced before querying records to avoid loading other items.
func (s *Service) SnapshotWindow(ctx context.Context, window *core.StatusBoardWindow, scope *core.StatusBoardShare) (core.StatusBoardSnapshot, error) {
	return s.snapshot(ctx, scope, snapshotOptions{window: window})
}

type snapshotOptions struct {
	window *core.StatusBoardWindow
	latest bool
	itemID string
}

// LatestSnapshot applies the same share selection and ordering as SnapshotWindow.
// Overlay cards have no measurements of their own.
func (s *Service) LatestSnapshot(ctx context.Context, scope *core.StatusBoardShare, itemID string) (core.StatusBoardSnapshot, error) {
	return s.snapshot(ctx, scope, snapshotOptions{latest: true, itemID: itemID})
}

func (s *Service) snapshot(ctx context.Context, scope *core.StatusBoardShare, options snapshotOptions) (core.StatusBoardSnapshot, error) {
	window := options.window
	if window != nil {
		if window.From.IsZero() || !window.To.After(window.From) || window.To.Sub(window.From) > 90*24*time.Hour || window.MaxPoints < 20 || window.MaxPoints > 1000 {
			return core.StatusBoardSnapshot{}, errors.New("看板时间范围或采样上限无效")
		}
	}
	items, err := s.store.ListStatusBoardItems(ctx)
	if err != nil {
		return core.StatusBoardSnapshot{}, err
	}
	monitors, err := s.store.ListMonitors(ctx)
	if err != nil {
		return core.StatusBoardSnapshot{}, err
	}
	monitorMap := map[string]core.Monitor{}
	for _, value := range monitors {
		monitorMap[value.ID] = value
	}
	groups := map[string]*core.StatusBoardGroup{}
	type history struct {
		records []core.MonitorRecord
		total   int
	}
	cache := map[string]history{}
	sources := map[string]Sources{}
	for _, item := range items {
		if options.latest && (item.Visualization.Type == "overlay" || (options.itemID != "" && item.ID != options.itemID)) {
			continue
		}
		if scope != nil {
			allowed := false
			for _, id := range scope.MonitorIDs {
				allowed = allowed || id == item.MonitorID
			}
			for _, id := range scope.ItemIDs {
				allowed = allowed || id == item.ID
			}
			if !allowed {
				continue
			}
		}
		monitorValue, ok := monitorMap[item.MonitorID]
		if !ok {
			continue
		}
		group := groups[item.MonitorID]
		if group == nil {
			group = &core.StatusBoardGroup{Monitor: monitorValue, Items: []core.StatusBoardItemView{}}
			groups[item.MonitorID] = group
			sources[item.MonitorID], _ = s.monitorSources(ctx, monitorValue)
		}
		// Overlay cards reuse the visible source cards in this snapshot, including
		// their own sample limits. Never fetch additional records for references.
		if item.Visualization.Type == "overlay" {
			group.Items = append(group.Items, core.StatusBoardItemView{StatusBoardItem: item, SourceLabel: "叠加分析", Samples: []core.StatusSample{}})
			continue
		}
		key := item.MonitorID
		if window == nil && !options.latest {
			key = fmt.Sprintf("%s:%d", item.MonitorID, item.HistoryLimit)
		}
		loaded, cached := cache[key]
		if !cached {
			var loadErr error
			switch {
			case options.latest:
				var latest *core.MonitorRecord
				latest, loadErr = s.store.LatestStatusBoardRecord(ctx, item.MonitorID)
				if latest != nil {
					loaded.records = []core.MonitorRecord{*latest}
					loaded.total = 1
				}
			case window == nil:
				loaded.records, loadErr = s.store.ListRecords(ctx, item.MonitorID, item.HistoryLimit)
				reverseRecords(loaded.records)
				loaded.total = len(loaded.records)
			default:
				loaded.records, loaded.total, loadErr = s.store.ListStatusBoardHistory(ctx, item.MonitorID, window.From, window.To, window.MaxPoints)
			}
			if loadErr != nil {
				return core.StatusBoardSnapshot{}, loadErr
			}
			cache[key] = loaded
		}
		samples := BuildSamples(item, loaded.records)
		if item.Visualization.Type == "" {
			item.Visualization.Type = "status"
		}
		label, unit := sourceDetails(sources[item.MonitorID], item)
		view := core.StatusBoardItemView{
			StatusBoardItem: item, SourceLabel: label, Unit: unit,
			Samples: samples, SampleCount: loaded.total, Sampled: loaded.total > len(samples),
		}
		if len(samples) > 0 {
			view.Current = &samples[len(samples)-1]
		}
		group.Items = append(group.Items, view)
	}
	result := core.StatusBoardSnapshot{Groups: make([]core.StatusBoardGroup, 0, len(groups)), Window: window}
	for _, group := range groups {
		result.Groups = append(result.Groups, *group)
	}
	sort.Slice(result.Groups, func(i, j int) bool {
		a, b := result.Groups[i].Monitor, result.Groups[j].Monitor
		// Untouched boards retain their alphabetical order. New groups follow ranked ones.
		if (a.StatusBoardOrder > 0) != (b.StatusBoardOrder > 0) {
			return a.StatusBoardOrder > 0
		}
		if a.StatusBoardOrder != b.StatusBoardOrder {
			return a.StatusBoardOrder < b.StatusBoardOrder
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return result, nil
}

func NormalizeVisualization(item *core.StatusBoardItem) error {
	if item.Visualization.Type == "" {
		item.Visualization.Type = "status"
	}
	if item.Visualization.Type != "overlay" {
		item.Visualization.Series = nil
		item.Visualization.Normalized = false
	}
	switch item.Visualization.Type {
	case "overlay":
		if len(item.Visualization.Series) < 2 || len(item.Visualization.Series) > 6 {
			return errors.New("叠加卡片需要选择 2 至 6 个数值指标")
		}
		seen := map[string]bool{item.ID: true}
		for _, entry := range item.Visualization.Series {
			if entry.ID == "" || seen[entry.ID] {
				return errors.New("叠加指标不能为空、重复或引用自身")
			}
			seen[entry.ID] = true
			switch entry.Type {
			case "line", "bar", "area":
			default:
				return errors.New("叠加指标仅支持折线、柱状或面积")
			}
		}
		item.Source = core.StatusItemSource{Kind: core.StatusSourceOverlay}
		item.Invert = false
		item.Thresholds, item.TrendRules, item.NotificationChannelIDs = nil, nil, nil
		item.RuntimeState = core.StatusItemRuntimeState{Rules: map[string]core.TrendRuleState{}}
		return nil
	case "status", "stat":
		return nil
	case "line", "smooth", "step", "area", "bar", "scatter":
		if item.Source.ValueType != core.StatusValueNumber {
			return errors.New("折线、平滑曲线、阶梯折线、面积、数值柱状和散点图仅支持数值来源")
		}
		return nil
	default:
		return errors.New("不支持的看板图表类型")
	}
}

func (s *Service) EvaluateExecution(ctx context.Context, monitorValue core.Monitor, record core.MonitorRecord) (ExecutionEvaluation, error) {
	items, err := s.store.ListStatusBoardItemsByMonitor(ctx, monitorValue.ID)
	if err != nil {
		return ExecutionEvaluation{}, err
	}
	result := ExecutionEvaluation{ItemStates: map[string]core.StatusItemRuntimeState{}, Events: []PendingNotification{}, Stream: StreamEvent{Type: "record_created", MonitorID: monitorValue.ID, RecordID: record.ID, Items: []StreamItem{}}}
	for _, item := range items {
		if !item.Enabled || item.Visualization.Type == "overlay" {
			continue
		}
		maxWindow := 1
		for _, rule := range item.TrendRules {
			if rule.Window > maxWindow {
				maxWindow = rule.Window
			}
		}
		previous, loadErr := s.store.ListRecords(ctx, monitorValue.ID, maxWindow-1)
		if loadErr != nil {
			return ExecutionEvaluation{}, loadErr
		}
		reverseRecords(previous)
		previous = append(previous, record)
		samples := BuildSamples(item, previous)
		filtered := samples[:0]
		for _, sample := range samples {
			if !sample.StartedAt.Before(item.RuntimeState.EvaluationStartedAt) {
				filtered = append(filtered, sample)
			}
		}
		state := item.RuntimeState
		if state.Rules == nil {
			state.Rules = map[string]core.TrendRuleState{}
		}
		for _, rule := range item.TrendRules {
			evaluation, detail := EvaluateTrend(rule, filtered)
			previousState := state.Rules[rule.ID]
			eventType := ""
			if evaluation == "true" && !previousState.Active {
				previousState.Active = true
				eventType = "trend_triggered"
			} else if evaluation == "false" && previousState.Active {
				previousState.Active = false
				eventType = "trend_recovered"
			}
			previousState.LastRecordID = record.ID
			state.Rules[rule.ID] = previousState
			if eventType != "" {
				action := "已触发"
				if eventType == "trend_recovered" {
					action = "已恢复"
				}
				summary := fmt.Sprintf("状态看板“%s”的趋势规则“%s”%s：%s", item.Name, rule.Name, action, trendDetailSummary(rule, detail))
				result.Events = append(result.Events, PendingNotification{ChannelIDs: append([]string(nil), item.NotificationChannelIDs...), Event: core.NotificationEvent{
					ID: core.NewID(), Source: "status_trend", EventType: eventType, MonitorID: monitorValue.ID, MonitorName: monitorValue.Name, ModuleType: monitorValue.ModuleType,
					RecordID: record.ID, TriggeredAt: record.FinishedAt, Summary: summary, CurrentResult: record.Result, StatusItemID: item.ID, StatusItemName: item.Name,
					TrendRuleID: rule.ID, TrendRuleName: rule.Name, TrendDetail: detail,
				}})
			}
		}
		result.ItemStates[item.ID] = state
		currentSamples := BuildSamples(item, []core.MonitorRecord{record})
		current := currentSamples[0]
		result.Stream.Items = append(result.Stream.Items, StreamItem{ItemID: item.ID, Sample: current})
	}
	return result, nil
}

func trendDetailSummary(rule core.TrendRule, detail map[string]any) string {
	window := detailInt(detail, "window")
	switch rule.Type {
	case core.TrendConsecutive:
		return fmt.Sprintf("窗口 %d 次，连续异常 %d 次", window, detailInt(detail, "abnormal_count"))
	case core.TrendCount:
		return fmt.Sprintf("窗口 %d 次，异常 %d 次（至少 %d 次）", window, detailInt(detail, "abnormal_count"), detailInt(detail, "minimum"))
	case core.TrendAverage:
		return fmt.Sprintf("窗口 %d 次，平均值 %s %s 阈值 %s", window, detailNumber(detail, "value"), trendOperatorLabel(rule.Operator), detailNumber(detail, "threshold"))
	case core.TrendDelta:
		unit := ""
		if rule.DeltaMode == "percent" {
			unit = "%"
		}
		return fmt.Sprintf("窗口 %d 次，变化量 %s%s %s 阈值 %s%s", window, detailNumber(detail, "value"), unit, trendOperatorLabel(rule.Operator), detailNumber(detail, "threshold"), unit)
	case core.TrendSlope:
		return fmt.Sprintf("窗口 %d 次，趋势斜率 %s %s 阈值 %s", window, detailNumber(detail, "value"), trendOperatorLabel(rule.Operator), detailNumber(detail, "threshold"))
	default:
		return fmt.Sprintf("窗口 %d 次", window)
	}
}

func detailInt(detail map[string]any, key string) int {
	if value, ok := detail[key].(int); ok {
		return value
	}
	if value, ok := detail[key].(float64); ok {
		return int(value)
	}
	return 0
}

func detailNumber(detail map[string]any, key string) string {
	value, ok := detail[key].(float64)
	if !ok {
		if integer, integerOK := detail[key].(int); integerOK {
			return strconv.Itoa(integer)
		}
		return "-"
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func trendOperatorLabel(operator string) string {
	if label := map[string]string{"gt": ">", "gte": ">=", "lt": "<", "lte": "<=", "eq": "=", "neq": "不等于"}[operator]; label != "" {
		return label
	}
	return operator
}

func (s *Service) descriptor(ctx context.Context, value core.Monitor) (core.ModuleDescriptor, error) {
	if descriptor, ok := s.modules.Descriptor(value.ModuleType); ok {
		return descriptor, nil
	}
	return s.store.GetDescriptorSnapshot(ctx, value.ModuleType, value.ModuleVersion)
}

func sourceDetails(sources Sources, item core.StatusBoardItem) (string, string) {
	if item.Source.Kind == core.StatusSourceConditionOverall {
		return "整体条件", ""
	}
	if item.Source.Kind == core.StatusSourceConditionRule {
		for _, source := range sources.Conditions {
			if source.ID == item.Source.RuleID {
				return source.Label, ""
			}
		}
	}
	for _, source := range sources.Results {
		if source.ResultSet == item.Source.ResultSet && source.Field == item.Source.Field {
			label := source.ResultLabel + " · " + source.Label
			if item.Source.Path != "" {
				label += " · " + item.Source.Path
			}
			return label, source.Unit
		}
	}
	return item.Source.Field, ""
}

func reverseRecords(records []core.MonitorRecord) {
	for left, right := 0, len(records)-1; left < right; left, right = left+1, right-1 {
		records[left], records[right] = records[right], records[left]
	}
}

func validateThresholds(values []core.StatusThreshold) error {
	var previous *float64
	for index, value := range values {
		if value.Level != core.StatusLevelSuccess && value.Level != core.StatusLevelWarning && value.Level != core.StatusLevelFailure {
			return errors.New("数值区间状态必须为 success、warning 或 failure")
		}
		if strings.TrimSpace(value.Label) == "" {
			return errors.New("数值区间标签不能为空")
		}
		if value.Color == "" {
			values[index].Color = defaultStatusColor(value.Level)
		} else if !validStatusColor(value.Color) {
			return errors.New("数值区间颜色预设无效")
		}
		if value.Maximum == nil {
			if index != len(values)-1 {
				return errors.New("只有最后一个数值区间可以无上界")
			}
			continue
		}
		if index == len(values)-1 {
			return errors.New("最后一个数值区间必须无上界")
		}
		if previous != nil && *value.Maximum <= *previous {
			return errors.New("数值区间上界必须严格递增")
		}
		maximum := *value.Maximum
		previous = &maximum
	}
	return nil
}

func normalizeAndValidateValueMappings(source *core.StatusItemSource) error {
	if source.ValueType == core.StatusValueBoolean {
		source.ValueMappings = nil
		source.DefaultLevel = ""
		source.DefaultLabel = ""
		source.DefaultColor = ""
		return nil
	}
	if source.DefaultLevel == "" {
		source.DefaultLevel = core.StatusLevelSuccess
	}
	if !validStatusLevel(source.DefaultLevel) {
		return errors.New("默认状态必须为 success、warning 或 failure")
	}
	if strings.TrimSpace(source.DefaultLabel) == "" {
		source.DefaultLabel = statusLevelLabel(source.DefaultLevel)
	}
	if source.DefaultColor == "" {
		source.DefaultColor = defaultStatusColor(source.DefaultLevel)
	} else if !validStatusColor(source.DefaultColor) {
		return errors.New("默认颜色预设无效")
	}
	if source.ValueType == core.StatusValueText && source.ValueMappings == nil {
		source.ValueMappings = []core.StatusValueMapping{{Value: "", Level: core.StatusLevelFailure, Label: "无值", Color: "red"}}
	}
	if len(source.ValueMappings) > 100 {
		return errors.New("值颜色规则不能超过 100 条")
	}
	seen := map[string]bool{}
	for index := range source.ValueMappings {
		mapping := &source.ValueMappings[index]
		matchType := mapping.MatchType
		if matchType == "" {
			matchType = core.StatusMatchExact
		}
		if source.ValueType == core.StatusValueNumber && matchType != core.StatusMatchExact {
			return fmt.Errorf("第 %d 条数值规则只支持精确匹配", index+1)
		}
		if source.ValueType == core.StatusValueText && matchType != core.StatusMatchExact && matchType != core.StatusMatchRegex {
			return fmt.Errorf("第 %d 条文本规则匹配方式无效", index+1)
		}
		if !validStatusLevel(mapping.Level) {
			return fmt.Errorf("第 %d 条值规则状态无效", index+1)
		}
		if strings.TrimSpace(mapping.Label) == "" {
			mapping.Label = statusLevelLabel(mapping.Level)
		}
		if mapping.Color == "" {
			mapping.Color = defaultStatusColor(mapping.Level)
		} else if !validStatusColor(mapping.Color) {
			return fmt.Errorf("第 %d 条值规则颜色预设无效", index+1)
		}
		if source.ValueType == core.StatusValueText && matchType == core.StatusMatchRegex {
			if _, err := regexp.Compile(mapping.Value); err != nil {
				return fmt.Errorf("第 %d 条文本规则正则表达式无效：%w", index+1, err)
			}
			continue
		}
		key := "text:" + mapping.Value
		if source.ValueType == core.StatusValueNumber {
			value, err := strconv.ParseFloat(strings.TrimSpace(mapping.Value), 64)
			if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
				return fmt.Errorf("第 %d 条精确值规则不是有效数值", index+1)
			}
			key = "number:" + strconv.FormatFloat(value, 'g', -1, 64)
		}
		if seen[key] {
			return fmt.Errorf("第 %d 条精确值规则与已有规则重复", index+1)
		}
		seen[key] = true
	}
	return nil
}

func validStatusLevel(level string) bool {
	return level == core.StatusLevelSuccess || level == core.StatusLevelWarning || level == core.StatusLevelFailure
}

func statusLevelLabel(level string) string {
	if level == core.StatusLevelWarning {
		return "警告"
	}
	if level == core.StatusLevelFailure {
		return "失败"
	}
	return "正常"
}

func defaultStatusColor(level string) string {
	if level == core.StatusLevelWarning {
		return "amber"
	}
	if level == core.StatusLevelFailure {
		return "red"
	}
	return "green"
}

func validStatusColor(color string) bool {
	switch color {
	case "green", "lime", "yellow", "amber", "orange", "red":
		return true
	default:
		return false
	}
}

func validateTrendRule(rule core.TrendRule, valueType string) error {
	if rule.Window < 1 || rule.Window > 200 {
		return errors.New("窗口必须在 1 到 200 之间")
	}
	switch rule.Type {
	case core.TrendConsecutive:
		return nil
	case core.TrendCount:
		if rule.Minimum < 1 || rule.Minimum > rule.Window {
			return errors.New("异常次数必须在 1 到窗口大小之间")
		}
		return nil
	case core.TrendAverage, core.TrendDelta, core.TrendSlope:
		if valueType != core.StatusValueNumber {
			return errors.New("该规则仅适用于数值来源")
		}
		if rule.Window < 2 {
			return errors.New("数值统计窗口至少为 2")
		}
		if rule.Operator != "gt" && rule.Operator != "gte" && rule.Operator != "lt" && rule.Operator != "lte" {
			return errors.New("比较操作符无效")
		}
		if rule.Type == core.TrendDelta && rule.DeltaMode != "absolute" && rule.DeltaMode != "percent" {
			return errors.New("变化模式必须为 absolute 或 percent")
		}
		return nil
	default:
		return errors.New("趋势规则类型无效")
	}
}

func normalizeValueType(value string) string {
	switch value {
	case "boolean":
		return core.StatusValueBoolean
	case "number", "integer":
		return core.StatusValueNumber
	case "string", "text":
		return core.StatusValueText
	default:
		return ""
	}
}

func validValueType(value string) bool {
	return value == core.StatusValueBoolean || value == core.StatusValueNumber || value == core.StatusValueText
}

func isPrimitiveType(value string) bool { return normalizeValueType(value) != "" }

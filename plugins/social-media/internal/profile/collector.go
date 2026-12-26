// Package profile manages temporary browser targets and validated DOM snapshots.
package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/hanxuanyu/meerkit/sdk"
)

type Options struct {
	AgentID        string `json:"agent_id,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	CaptureMode    string `json:"capture_mode,omitempty"`
	VerifyLogin    bool   `json:"verify_login"`
}

func Decode(raw json.RawMessage, dest any, platform string) error {
	if len(raw) > 4096 || len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return errors.New("配置必须为非空 JSON 对象，大小不超过 4096 字节")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return fmt.Errorf("无效的%s配置: %w", platform, err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("配置只能包含一个 JSON 对象")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for _, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return errors.New("配置项不能为 null，请省略未填写的可选项")
		}
	}
	return nil
}

func (config Options) Validate() error {
	if len(config.AgentID) > 256 || strings.TrimSpace(config.AgentID) != config.AgentID || strings.ContainsAny(config.AgentID, "\r\n\x00") {
		return errors.New("agent_id 无效")
	}
	if config.TimeoutSeconds < 5 || config.TimeoutSeconds > 180 {
		return errors.New("timeout_seconds 必须在 5 到 180 之间")
	}
	if config.CaptureMode != "background_tab" && config.CaptureMode != "popup" {
		return errors.New("capture_mode 必须为 background_tab 或 popup")
	}
	return nil
}

type Collector struct {
	Browser                   sdk.BrowserClient
	PollInterval              time.Duration
	DetailWait                time.Duration
	Platform, URL, Expression string
	Options
	Parse   func(Snapshot) (map[string]any, error)
	Summary func(map[string]any) string
}

type ExecutionError struct {
	Code string
	err  error
}

func (e *ExecutionError) Error() string { return e.err.Error() }
func (e *ExecutionError) Unwrap() error { return e.err }

func failure(code, message string) error {
	return &ExecutionError{Code: code, err: errors.New(message)}
}

func (m Collector) failed(err error) (sdk.Observation, error) {
	code := "browser_action_failed"
	var typed *ExecutionError
	if errors.As(err, &typed) {
		code = typed.Code
	}
	result := map[string]any{}
	return sdk.Observation{
		Success: false, SchemaVersion: "1", Result: result,
		ResultSets: map[string]map[string]any{"profile": result},
		Summary:    m.Platform + "采集失败", ErrorCode: code, ErrorMessage: err.Error(),
	}, nil // Preserve the failed observation across the SDK RPC boundary.
}

func (m Collector) Execute(ctx context.Context, configErr error) (sdk.Observation, error) {
	started := time.Now()
	if configErr != nil {
		return m.failed(&ExecutionError{Code: "invalid_config", err: configErr})
	}
	if m.Browser == nil {
		return m.failed(failure("browser_unavailable", "浏览器能力不可用"))
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(m.TimeoutSeconds)*time.Second)
	defer cancel()
	result, err := m.collect(runCtx)
	if err != nil {
		if ctx.Err() != nil {
			code := "canceled"
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				code = "timeout"
			}
			err = &ExecutionError{Code: code, err: ctx.Err()}
		} else if runCtx.Err() != nil {
			var typed *ExecutionError
			if !errors.As(err, &typed) {
				err = &ExecutionError{Code: "timeout", err: runCtx.Err()}
			}
		}
		return m.failed(err)
	}
	result["duration_ms"] = time.Since(started).Milliseconds()
	return sdk.Observation{
		Success: true, SchemaVersion: "1", Result: result,
		ResultSets: map[string]map[string]any{"profile": result},
		Summary:    m.Summary(result),
	}, nil
}

func (m Collector) collect(ctx context.Context) (map[string]any, error) {
	targets, err := m.Browser.ListTargets(ctx, m.AgentID)
	if err != nil {
		return nil, &ExecutionError{Code: "browser_unavailable", err: fmt.Errorf("查询浏览器节点失败: %w", err)}
	}
	if targets.AgentID == "" || (m.AgentID != "" && m.AgentID != targets.AgentID) {
		return nil, failure("browser_unavailable", "浏览器未返回所选节点")
	}
	target := sdk.BrowserTarget{AgentID: targets.AgentID}
	for _, window := range targets.Windows {
		if window.Type == "normal" && (target.WindowID == 0 || window.Focused) {
			target.WindowID = window.ID
		}
	}
	// Acquire an owned target before navigation so failures can be cleaned up.
	openAction := "tab.open"
	params := map[string]any{"url": "about:blank", "active": false, "wait": true}
	if m.CaptureMode == "popup" {
		openAction = "window.open"
		target.WindowID = 0
		params = map[string]any{"url": "about:blank", "type": "popup", "state": "normal", "width": 1180, "height": 900}
	}
	opened, err := m.action(ctx, target, "open", openAction, params)
	owned := opened.Target
	if owned.AgentID == "" {
		owned.AgentID = targets.AgentID
	}
	for _, window := range targets.Windows {
		if m.CaptureMode == "popup" && owned.AgentID == targets.AgentID && owned.WindowID == window.ID {
			return nil, failure("invalid_browser_response", "新建窗口返回了已有窗口，已停止采集以保护现有页面")
		}
		for _, tab := range window.Tabs {
			if owned.AgentID == targets.AgentID && owned.TabID == tab.ID {
				return nil, failure("invalid_browser_response", "新建标签页返回了已有标签页，已停止采集以保护现有页面")
			}
		}
	}
	if m.CaptureMode == "popup" && owned.WindowID > 0 && owned.AgentID == targets.AgentID {
		defer m.closeWindow(owned)
	} else if m.CaptureMode != "popup" && owned.TabID > 0 && owned.AgentID == targets.AgentID {
		defer m.closeTab(owned)
	}
	if err != nil {
		return nil, err
	}
	if owned.TabID <= 0 || owned.AgentID != targets.AgentID || (m.CaptureMode == "popup" && owned.WindowID <= 0) {
		return nil, failure("invalid_browser_response", "浏览器未返回新建标签页的有效目标")
	}
	if _, err := m.action(ctx, owned, "navigate", "tab.navigate", map[string]any{"url": m.URL, "wait": true}); err != nil {
		return nil, err
	}
	return m.Poll(ctx, owned)
}

func (m Collector) action(ctx context.Context, target sdk.BrowserTarget, id, action string, params map[string]any) (sdk.BrowserActionResult, error) {
	if err := ctx.Err(); err != nil {
		return sdk.BrowserActionResult{}, err
	}
	timeout := 30 * time.Second
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < timeout {
		timeout = time.Until(deadline)
	}
	ms := max(1000, int(timeout.Milliseconds()))
	result, err := m.Browser.ExecuteAction(ctx, sdk.BrowserActionRequest{
		Target: target, TimeoutMS: ms, Action: sdk.BrowserAction{ID: id, Type: action, Params: params},
	})
	if err != nil {
		return result, fmt.Errorf("浏览器步骤 %s 失败: %w", id, err)
	}
	if !result.Success {
		return result, failure("browser_action_failed", fmt.Sprintf("浏览器步骤 %s 失败: %s", id, result.Error))
	}
	return result, nil
}

func (m Collector) closeTab(target sdk.BrowserTarget) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = m.action(ctx, target, "close", "tab.close", nil)
}

func (m Collector) closeWindow(target sdk.BrowserTarget) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	target.TabID = 0
	_, _ = m.action(ctx, target, "close", "window.close", nil)
}

type MetricNode struct {
	Matches   int    `json:"matches"`
	Visible   bool   `json:"visible"`
	Label     string `json:"label"`
	Raw       string `json:"raw"`
	Truncated bool   `json:"truncated"`
}

type Snapshot struct {
	DetailsOpened  bool                  `json:"details_opened"`
	DetailsReady   bool                  `json:"details_ready"`
	URL            string                `json:"url"`
	AuthState      string                `json:"auth_state"`
	Blocked        bool                  `json:"blocked"`
	ProfileMatches int                   `json:"profile_matches"`
	Nickname       string                `json:"nickname"`
	Handle         string                `json:"handle"`
	Metrics        map[string]MetricNode `json:"metrics"`
}

type PendingError struct{ Reason string }

func (e *PendingError) Error() string { return e.Reason }

func (m Collector) readSnapshot(ctx context.Context, target sdk.BrowserTarget, openDetails bool) (Snapshot, error) {
	args := fmt.Sprintf("%t", m.VerifyLogin)
	if openDetails {
		// Only the verified profile may open its optional statistics panel.
		args += fmt.Sprintf(",%q", m.URL)
	}
	expression := fmt.Sprintf("(%s)(%s)", strings.TrimSpace(m.Expression), args)
	response, err := m.action(ctx, target, "snapshot", "runtime.evaluate", map[string]any{"expression": expression})
	if err != nil {
		return Snapshot{}, err
	}
	value := response.Data["value"]
	encoded, err := json.Marshal(value)
	if err != nil || value == nil || len(encoded) > 16*1024 {
		return Snapshot{}, failure("invalid_browser_response", "浏览器 DOM 快照无效或过大")
	}
	var data Snapshot
	if err := json.Unmarshal(encoded, &data); err != nil || data.URL == "" {
		return Snapshot{}, failure("invalid_browser_response", "浏览器 DOM 快照缺少有效页面信息")
	}
	return data, nil
}

func (m Collector) Inspect(data Snapshot) (map[string]any, error) {
	if m.VerifyLogin && data.AuthState == "logged_out" {
		return nil, failure("login_required", m.Platform+"未登录或登录已失效，请在所选浏览器手动登录")
	}
	if data.Blocked {
		return nil, failure("page_blocked", "页面出现验证或风控，请在浏览器中手动处理")
	}
	if data.URL == "about:blank" {
		return nil, &PendingError{"主页仍在导航"}
	}
	u, err := url.Parse(data.URL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Host == "" || "https://"+u.Host+strings.TrimSuffix(u.EscapedPath(), "/") != m.URL {
		return nil, failure("identity_mismatch", "页面地址与配置的"+m.Platform+"主页不匹配")
	}
	if m.VerifyLogin && data.AuthState != "logged_in" {
		return nil, &PendingError{"无法确认当前浏览器已登录" + m.Platform}
	}
	if data.ProfileMatches != 1 || strings.TrimSpace(data.Nickname) == "" {
		return nil, &PendingError{"博主资料尚未就绪或资料节点不唯一"}
	}
	return m.Parse(data)
}

func (m Collector) Poll(ctx context.Context, target sdk.BrowserTarget) (map[string]any, error) {
	lastReason := "等待页面渲染"
	lastAuth := "unknown"
	timedOut := func() error {
		code := "data_not_ready"
		if m.VerifyLogin && lastAuth != "logged_in" {
			code = "login_state_unknown"
		}
		return &ExecutionError{Code: code, err: fmt.Errorf("%s: %w", lastReason, ctx.Err())}
	}
	ready := false
	var detailDeadline time.Time
	detailsAttempted := false
	// Reserve time for the final profile check even if an optional panel is slow.
	deadline, limited := ctx.Deadline()
	canWait := func() bool { return !limited || time.Until(deadline) > m.PollInterval+time.Second }
	for {
		openDetails := ready && !detailsAttempted && lastAuth == "logged_in" && m.DetailWait > 0 && canWait()
		data, err := m.readSnapshot(ctx, target, openDetails)
		if err != nil {
			if ctx.Err() != nil {
				return nil, timedOut()
			}
			return nil, err
		}
		lastAuth = data.AuthState
		if openDetails {
			detailsAttempted = true
			if data.DetailsOpened {
				detailDeadline = time.Now().Add(m.DetailWait)
			}
		}
		result, err := m.Inspect(data)
		if err != nil {
			var pending *PendingError
			if !errors.As(err, &pending) {
				return nil, err
			}
			ready = false
			lastReason = pending.Reason
		} else if !ready {
			// Recheck identity, login and all counts after the first ready sample.
			ready = true
			continue
		} else if data.DetailsReady || !time.Now().Before(detailDeadline) || !canWait() {
			result["observed_at"] = time.Now().UTC().Format(time.RFC3339Nano)
			return result, nil
		}
		timer := time.NewTimer(m.PollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, timedOut()
		case <-timer.C:
		}
	}
}

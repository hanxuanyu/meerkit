// Package douyin collects account counts from rendered Douyin profile pages.
package douyin

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/hanxuanyu/meerkit/plugins/social-media/metrics"
	"github.com/hanxuanyu/meerkit/sdk"
)

const ModuleType = "social-media-douyin"

//go:embed snapshot.js
var snapshotExpression string

var accountIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Config struct {
	SecUserID      string `json:"sec_user_id"`
	AgentID        string `json:"agent_id,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	CaptureMode    string `json:"capture_mode,omitempty"`
	VerifyLogin    bool   `json:"verify_login"`
}

type Module struct {
	browser      sdk.BrowserClient
	pollInterval time.Duration
}

func New(browser sdk.BrowserClient) *Module {
	return &Module{browser: browser, pollInterval: 500 * time.Millisecond}
}

func decodeConfig(raw json.RawMessage) (Config, error) {
	config := Config{TimeoutSeconds: 60, CaptureMode: "background_tab", VerifyLogin: true}
	if len(raw) > 4096 || len(bytes.TrimSpace(raw)) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return config, errors.New("配置必须为非空 JSON 对象，大小不超过 4096 字节")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&config); err != nil {
		return config, fmt.Errorf("无效的抖音配置: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return config, errors.New("配置只能包含一个 JSON 对象")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return config, err
	}
	for _, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return config, errors.New("配置项不能为 null，请省略未填写的可选项")
		}
	}
	if !accountIDPattern.MatchString(config.SecUserID) || len(config.SecUserID) > 512 || config.SecUserID == "self" {
		return config, errors.New("sec_user_id 必须为 /user/ 后的主页标识，仅允许字母、数字、下划线和连字符，不能使用 self")
	}
	if len(config.AgentID) > 256 || strings.TrimSpace(config.AgentID) != config.AgentID || strings.ContainsAny(config.AgentID, "\r\n\x00") {
		return config, errors.New("agent_id 无效")
	}
	if config.TimeoutSeconds < 5 || config.TimeoutSeconds > 180 {
		return config, errors.New("timeout_seconds 必须在 5 到 180 之间")
	}
	if config.CaptureMode != "background_tab" && config.CaptureMode != "popup" {
		return config, errors.New("capture_mode 必须为 background_tab 或 popup")
	}
	return config, nil
}

func (m *Module) ValidateConfig(raw json.RawMessage) error {
	_, err := decodeConfig(raw)
	return err
}

type executionError struct {
	code string
	err  error
}

func (e *executionError) Error() string { return e.err.Error() }
func (e *executionError) Unwrap() error { return e.err }

func failure(code, message string) error {
	return &executionError{code: code, err: errors.New(message)}
}

func failed(err error) (sdk.Observation, error) {
	code := "browser_action_failed"
	var typed *executionError
	if errors.As(err, &typed) {
		code = typed.code
	}
	result := map[string]any{}
	return sdk.Observation{
		Success: false, SchemaVersion: "1", Result: result,
		ResultSets: map[string]map[string]any{"profile": result},
		Summary:    "抖音采集失败", ErrorCode: code, ErrorMessage: err.Error(),
	}, nil // Preserve the failed observation across the SDK RPC boundary.
}

func (m *Module) Execute(ctx context.Context, raw json.RawMessage) (sdk.Observation, error) {
	started := time.Now()
	config, err := decodeConfig(raw)
	if err != nil {
		return failed(&executionError{code: "invalid_config", err: err})
	}
	if m.browser == nil {
		return failed(failure("browser_unavailable", "浏览器能力不可用"))
	}
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(config.TimeoutSeconds)*time.Second)
	defer cancel()
	result, err := m.collect(runCtx, config)
	if err != nil {
		if ctx.Err() != nil {
			code := "canceled"
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				code = "timeout"
			}
			err = &executionError{code: code, err: ctx.Err()}
		} else if runCtx.Err() != nil {
			var typed *executionError
			if !errors.As(err, &typed) {
				err = &executionError{code: "timeout", err: runCtx.Err()}
			}
		}
		return failed(err)
	}
	result["duration_ms"] = time.Since(started).Milliseconds()
	return sdk.Observation{
		Success: true, SchemaVersion: "1", Result: result,
		ResultSets: map[string]map[string]any{"profile": result},
		Summary:    fmt.Sprintf("%s，粉丝 %s，作品 %s，累计获赞 %s", result["nickname"], result["followers_raw"], result["works_raw"], result["total_likes_raw"]),
	}, nil
}

func profileURL(id string) string { return "https://www.douyin.com/user/" + id }

func (m *Module) collect(ctx context.Context, config Config) (map[string]any, error) {
	targets, err := m.browser.ListTargets(ctx, config.AgentID)
	if err != nil {
		return nil, &executionError{code: "browser_unavailable", err: fmt.Errorf("查询浏览器节点失败: %w", err)}
	}
	if targets.AgentID == "" || (config.AgentID != "" && config.AgentID != targets.AgentID) {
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
	if config.CaptureMode == "popup" {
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
		if config.CaptureMode == "popup" && owned.AgentID == targets.AgentID && owned.WindowID == window.ID {
			return nil, failure("invalid_browser_response", "新建窗口返回了已有窗口，已停止采集以保护现有页面")
		}
		for _, tab := range window.Tabs {
			if owned.AgentID == targets.AgentID && owned.TabID == tab.ID {
				return nil, failure("invalid_browser_response", "新建标签页返回了已有标签页，已停止采集以保护现有页面")
			}
		}
	}
	if config.CaptureMode == "popup" && owned.WindowID > 0 && owned.AgentID == targets.AgentID {
		defer m.closeWindow(owned)
	} else if config.CaptureMode != "popup" && owned.TabID > 0 && owned.AgentID == targets.AgentID {
		defer m.closeTab(owned)
	}
	if err != nil {
		return nil, err
	}
	if owned.TabID <= 0 || owned.AgentID != targets.AgentID || (config.CaptureMode == "popup" && owned.WindowID <= 0) {
		return nil, failure("invalid_browser_response", "浏览器未返回新建标签页的有效目标")
	}
	if _, err := m.action(ctx, owned, "navigate", "tab.navigate", map[string]any{"url": profileURL(config.SecUserID), "wait": true}); err != nil {
		return nil, err
	}
	return m.poll(ctx, owned, config)
}

func (m *Module) action(ctx context.Context, target sdk.BrowserTarget, id, action string, params map[string]any) (sdk.BrowserActionResult, error) {
	if err := ctx.Err(); err != nil {
		return sdk.BrowserActionResult{}, err
	}
	timeout := 30 * time.Second
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < timeout {
		timeout = time.Until(deadline)
	}
	ms := max(1000, int(timeout.Milliseconds()))
	result, err := m.browser.ExecuteAction(ctx, sdk.BrowserActionRequest{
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

func (m *Module) closeTab(target sdk.BrowserTarget) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = m.action(ctx, target, "close", "tab.close", nil)
}

func (m *Module) closeWindow(target sdk.BrowserTarget) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	target.TabID = 0
	_, _ = m.action(ctx, target, "close", "window.close", nil)
}

type metricNode struct {
	Matches   int    `json:"matches"`
	Visible   bool   `json:"visible"`
	Label     string `json:"label"`
	Raw       string `json:"raw"`
	Truncated bool   `json:"truncated"`
}

type snapshot struct {
	URL            string                `json:"url"`
	AuthState      string                `json:"auth_state"`
	Blocked        bool                  `json:"blocked"`
	ProfileMatches int                   `json:"profile_matches"`
	Nickname       string                `json:"nickname"`
	Handle         string                `json:"handle"`
	Metrics        map[string]metricNode `json:"metrics"`
}

type pendingError struct{ reason string }

func (e *pendingError) Error() string { return e.reason }

func (m *Module) readSnapshot(ctx context.Context, target sdk.BrowserTarget, verifyLogin bool) (snapshot, error) {
	expression := fmt.Sprintf("(%s)(%t)", strings.TrimSpace(snapshotExpression), verifyLogin)
	response, err := m.action(ctx, target, "snapshot", "runtime.evaluate", map[string]any{"expression": expression})
	if err != nil {
		return snapshot{}, err
	}
	value := response.Data["value"]
	encoded, err := json.Marshal(value)
	if err != nil || value == nil || len(encoded) > 16*1024 {
		return snapshot{}, failure("invalid_browser_response", "浏览器 DOM 快照无效或过大")
	}
	var data snapshot
	if err := json.Unmarshal(encoded, &data); err != nil || data.URL == "" {
		return snapshot{}, failure("invalid_browser_response", "浏览器 DOM 快照缺少有效页面信息")
	}
	return data, nil
}

func inspect(data snapshot, config Config) (map[string]any, error) {
	if config.VerifyLogin && data.AuthState == "logged_out" {
		return nil, failure("login_required", "抖音未登录或登录已失效，请在所选浏览器手动登录")
	}
	if data.Blocked {
		return nil, failure("page_blocked", "页面出现验证或风控，请在浏览器中手动处理")
	}
	if data.URL == "about:blank" {
		return nil, &pendingError{"主页仍在导航"}
	}
	u, err := url.Parse(data.URL)
	if err != nil || u.Scheme != "https" || u.Host != "www.douyin.com" || u.User != nil || strings.TrimSuffix(u.Path, "/") != "/user/"+config.SecUserID {
		return nil, failure("identity_mismatch", "页面地址与配置的抖音主页不匹配")
	}
	if config.VerifyLogin && data.AuthState != "logged_in" {
		return nil, &pendingError{"无法确认当前浏览器已登录抖音"}
	}
	if data.ProfileMatches != 1 || strings.TrimSpace(data.Nickname) == "" {
		return nil, &pendingError{"博主资料尚未就绪或资料节点不唯一"}
	}
	result := map[string]any{
		"platform": "douyin", "account_id": config.SecUserID, "profile_url": profileURL(config.SecUserID),
		"nickname": data.Nickname, "handle": data.Handle,
	}
	for _, entry := range []struct{ key, label string }{
		{"followers", "粉丝"}, {"works", "作品"}, {"total_likes", "获赞"}, {"following", "关注"},
	} {
		node, exists := data.Metrics[entry.key]
		if !exists || node.Matches != 1 || !node.Visible || node.Truncated || node.Label != entry.label {
			return nil, &pendingError{entry.label + "节点尚未就绪、结构异常或不唯一"}
		}
		count, err := metrics.ParseCount(node.Raw)
		if err != nil {
			return nil, &pendingError{entry.label + "数值尚未就绪或格式不支持"}
		}
		count.AddTo(result, entry.key)
	}
	return result, nil
}

func (m *Module) poll(ctx context.Context, target sdk.BrowserTarget, config Config) (map[string]any, error) {
	lastReason := "等待页面渲染"
	lastAuth := "unknown"
	timedOut := func() error {
		code := "data_not_ready"
		if config.VerifyLogin && lastAuth != "logged_in" {
			code = "login_state_unknown"
		}
		return &executionError{code: code, err: fmt.Errorf("%s: %w", lastReason, ctx.Err())}
	}
	ready := false
	for {
		data, err := m.readSnapshot(ctx, target, config.VerifyLogin)
		if err != nil {
			if ctx.Err() != nil {
				return nil, timedOut()
			}
			return nil, err
		}
		lastAuth = data.AuthState
		result, err := inspect(data, config)
		if err == nil {
			if ready {
				// Recheck identity, login and all counts after the first ready sample.
				result["observed_at"] = time.Now().UTC().Format(time.RFC3339Nano)
				return result, nil
			}
			ready = true
			continue
		}
		var pending *pendingError
		if !errors.As(err, &pending) {
			return nil, err
		}
		ready = false
		lastReason = pending.reason
		timer := time.NewTimer(m.pollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, timedOut()
		case <-timer.C:
		}
	}
}

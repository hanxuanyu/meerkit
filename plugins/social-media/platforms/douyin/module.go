// Package douyin collects account counts from rendered Douyin profile pages.
package douyin

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/hanxuanyu/meerkit/plugins/social-media/internal/profile"
	"github.com/hanxuanyu/meerkit/plugins/social-media/metrics"
	"github.com/hanxuanyu/meerkit/sdk"
)

const ModuleType = "social-media-douyin"

//go:embed snapshot.js
var snapshotExpression string

var accountIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type Config struct {
	SecUserID string `json:"sec_user_id"`
	profile.Options
}

type Module struct {
	browser      sdk.BrowserClient
	pollInterval time.Duration
}

func New(browser sdk.BrowserClient) *Module {
	return &Module{browser: browser, pollInterval: 500 * time.Millisecond}
}

func decodeConfig(raw json.RawMessage) (Config, error) {
	config := Config{Options: profile.Options{TimeoutSeconds: 60, CaptureMode: "background_tab", VerifyLogin: true}}
	if err := profile.Decode(raw, &config, "抖音"); err != nil {
		return config, err
	}
	if !accountIDPattern.MatchString(config.SecUserID) || len(config.SecUserID) > 512 || config.SecUserID == "self" {
		return config, errors.New("sec_user_id 必须为 /user/ 后的主页标识，仅允许字母、数字、下划线和连字符，不能使用 self")
	}
	return config, config.Options.Validate()
}

func (m *Module) ValidateConfig(raw json.RawMessage) error {
	_, err := decodeConfig(raw)
	return err
}

func profileURL(id string) string { return "https://www.douyin.com/user/" + id }

func (m *Module) collector(config Config) profile.Collector {
	return profile.Collector{
		Browser: m.browser, PollInterval: m.pollInterval, Platform: "抖音", URL: profileURL(config.SecUserID), Options: config.Options, Expression: snapshotExpression,
		Parse: func(data profile.Snapshot) (map[string]any, error) { return parse(data, config) },
		Summary: func(result map[string]any) string {
			return fmt.Sprintf("%s，粉丝 %s，作品 %s，累计获赞 %s", result["nickname"], result["followers_raw"], result["works_raw"], result["total_likes_raw"])
		},
	}
}

func (m *Module) Execute(ctx context.Context, raw json.RawMessage) (sdk.Observation, error) {
	config, err := decodeConfig(raw)
	return m.collector(config).Execute(ctx, err)
}

func parse(data profile.Snapshot, config Config) (map[string]any, error) {
	result := map[string]any{
		"platform": "douyin", "account_id": config.SecUserID, "profile_url": profileURL(config.SecUserID),
		"nickname": data.Nickname, "handle": data.Handle,
	}
	for _, entry := range []struct{ key, label string }{
		{"followers", "粉丝"}, {"works", "作品"}, {"total_likes", "获赞"}, {"following", "关注"},
	} {
		node, exists := data.Metrics[entry.key]
		if !exists || node.Matches != 1 || !node.Visible || node.Truncated || node.Label != entry.label {
			return nil, &profile.PendingError{Reason: entry.label + "节点尚未就绪、结构异常或不唯一"}
		}
		count, err := metrics.ParseCount(node.Raw)
		if err != nil {
			return nil, &profile.PendingError{Reason: entry.label + "数值尚未就绪或格式不支持"}
		}
		count.AddTo(result, entry.key)
	}
	return result, nil
}

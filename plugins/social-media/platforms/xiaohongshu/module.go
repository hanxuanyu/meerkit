// Package xiaohongshu reads the public counters on a rendered Xiaohongshu profile.
package xiaohongshu

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hanxuanyu/meerkit/plugins/social-media/internal/profile"
	"github.com/hanxuanyu/meerkit/plugins/social-media/metrics"
	"github.com/hanxuanyu/meerkit/sdk"
)

const ModuleType = "social-media-xiaohongshu"

//go:embed snapshot.js
var snapshotExpression string

var userIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{24}$`)

type Config struct {
	UserID string `json:"user_id"`
	profile.Options
}

type Module struct{ browser sdk.BrowserClient }

func New(browser sdk.BrowserClient) *Module { return &Module{browser: browser} }

func decodeConfig(raw json.RawMessage) (Config, error) {
	config := Config{Options: profile.Options{TimeoutSeconds: 60, CaptureMode: "background_tab", VerifyLogin: true}}
	if err := profile.Decode(raw, &config, "小红书"); err != nil {
		return config, err
	}
	if !userIDPattern.MatchString(config.UserID) {
		return config, errors.New("user_id 必须为小红书主页 /user/profile/ 后的 24 位十六进制标识，请勿填写小红书号或完整链接")
	}
	config.UserID = strings.ToLower(config.UserID)
	return config, config.Options.Validate()
}

func (m *Module) ValidateConfig(raw json.RawMessage) error {
	_, err := decodeConfig(raw)
	return err
}

func (m *Module) collector(config Config) profile.Collector {
	url := "https://www.xiaohongshu.com/user/profile/" + config.UserID
	return profile.Collector{
		Browser: m.browser, PollInterval: 500 * time.Millisecond, Platform: "小红书", URL: url,
		Options: config.Options, Expression: snapshotExpression, DetailWait: 2 * time.Second,
		Parse: func(data profile.Snapshot) (map[string]any, error) { return parse(data, config.UserID, url) },
		Summary: func(result map[string]any) string {
			parts := []string{result["nickname"].(string)}
			for _, item := range profileMetrics {
				raw, ok := result[item.key+"_raw"].(string)
				if !ok {
					continue
				}
				if result[item.key+"_approximate"] == true && !strings.HasSuffix(raw, "+") {
					raw = "约 " + raw
				}
				parts = append(parts, fmt.Sprintf("%s %s", item.label, raw))
			}
			return strings.Join(parts, "，")
		},
	}
}

func (m *Module) Execute(ctx context.Context, raw json.RawMessage) (sdk.Observation, error) {
	config, err := decodeConfig(raw)
	return m.collector(config).Execute(ctx, err)
}

// A trailing plus denotes a lower bound, even when the text has no unit.
// Keep this platform-specific convention out of Douyin's stricter parser.
func parseCount(raw string, loggedIn bool) (metrics.Count, error) {
	raw = strings.TrimSpace(raw)
	number, lowerBound := strings.CutSuffix(raw, "+")
	if strings.TrimSpace(number) != number {
		return metrics.Count{}, errors.New("计数格式无效")
	}
	count, err := metrics.ParseCount(number)
	if err != nil {
		return metrics.Count{}, err
	}
	count.Raw = raw
	count.Approximate = !loggedIn || count.Approximate || lowerBound
	return count, nil
}

var profileMetrics = []struct {
	key, label, pageLabel string
	optional              bool
}{
	{"followers", "粉丝", "粉丝", false},
	{"following", "关注", "关注", false},
	{"likes_and_collects", "获赞与收藏", "获赞与收藏", false},
	{"total_likes", "获赞", "当前获得点赞数", true},
	{"total_collects", "收藏", "当前获得收藏数", true},
	{"works", "笔记总数", "当前发布笔记数", true},
}

func parse(data profile.Snapshot, id, url string) (map[string]any, error) {
	loggedIn := data.AuthState == "logged_in"
	result := map[string]any{"platform": "xiaohongshu", "account_id": id, "profile_url": url, "nickname": data.Nickname, "handle": data.Handle}
	for _, metric := range profileMetrics {
		node, ok := data.Metrics[metric.key]
		tabTotal := metric.key == "works" && node.Label == "笔记"
		if metric.optional && !tabTotal && !loggedIn {
			continue
		}
		if !ok || node.Matches != 1 || !node.Visible || node.Truncated || (!tabTotal && node.Label != metric.pageLabel) {
			if metric.optional {
				continue
			}
			return nil, &profile.PendingError{Reason: metric.label + "节点尚未就绪、结构异常或不唯一"}
		}
		count, err := parseCount(node.Raw, loggedIn)
		if err != nil {
			if metric.optional {
				continue
			}
			return nil, &profile.PendingError{Reason: metric.label + "数值尚未就绪或格式不支持"}
		}
		count.AddTo(result, metric.key)
	}
	return result, nil
}

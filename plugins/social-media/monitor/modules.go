// Package monitor registers platform modules for the social media plugin.
package monitor

import (
	"github.com/hanxuanyu/meerkit/plugins/social-media/platforms/douyin"
	"github.com/hanxuanyu/meerkit/plugins/social-media/platforms/xiaohongshu"
	"github.com/hanxuanyu/meerkit/sdk"
)

// NewModules keeps each platform's navigation, authentication and DOM logic in
// its own package. Shared count parsing and result descriptors live in metrics.
func NewModules(browser sdk.BrowserClient) []sdk.Module {
	return []sdk.Module{douyin.New(browser), xiaohongshu.New(browser)}
}
